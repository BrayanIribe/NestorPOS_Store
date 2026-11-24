// Package admin — el gestor de la tienda (/admin): inicio de sesión, usuarios
// con rol y las secciones de administración.
//
// Páginas del servidor (html/template) con formularios: cada POST lleva su token
// CSRF y responde con una redirección (PRG). Sin JavaScript obligatorio.
package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"nestorpos_store/src/httpx"
	"nestorpos_store/src/models"
)

const (
	cookieName   = "nstore_admin"
	sessionIdle  = 12 * time.Hour     // inactividad máxima
	sessionMax   = 7 * 24 * time.Hour // vida máxima
	bcryptCost   = 12
	minPassword  = 10
	loginPerMin  = 10 // intentos por IP por minuto
	emailPerHour = 20 // intentos por correo por hora
)

var (
	ErrWeakPassword = errors.New("la contraseña debe tener al menos 10 caracteres")
	ErrBadLogin     = errors.New("correo o contraseña incorrectos")
	ErrTooMany      = errors.New("demasiados intentos; espera un momento")
)

func randToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// HashPassword valida la política y devuelve el hash bcrypt.
func HashPassword(p string) (string, error) {
	if utf8.RuneCountInString(p) < minPassword {
		return "", ErrWeakPassword
	}
	if len(p) > 72 { // límite de bcrypt
		return "", errors.New("la contraseña es demasiado larga (máximo 72 caracteres)")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(p), bcryptCost)
	return string(h), err
}

// dummyHash — se compara aunque el correo no exista, para que el tiempo de
// respuesta no delate qué correos tienen cuenta.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("nstore-dummy-password"), bcryptCost)

// ── Límite de intentos ───────────────────────────────────────────────────────

type window struct {
	n     int
	reset time.Time
}

type limiter struct {
	mu sync.Mutex
	m  map[string]*window
}

var attempts = &limiter{m: map[string]*window{}}

func (l *limiter) hit(key string, max int, per time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.m) > 10000 { // poda: nunca crece sin tope
		for k, w := range l.m {
			if now.After(w.reset) {
				delete(l.m, k)
			}
		}
	}
	w := l.m[key]
	if w == nil || now.After(w.reset) {
		w = &window{reset: now.Add(per)}
		l.m[key] = w
	}
	w.n++
	return w.n <= max
}

// ── Sesiones ─────────────────────────────────────────────────────────────────

type ctxKey struct{}

// Current — usuario y sesión de la petición.
type Current struct {
	User    *models.AdminUser
	Session *models.AdminSession
}

func FromContext(ctx context.Context) *Current {
	c, _ := ctx.Value(ctxKey{}).(*Current)
	return c
}

func secureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// Login verifica credenciales y abre la sesión.
func Login(w http.ResponseWriter, r *http.Request, tenantID uint, email, password string) (*models.AdminUser, error) {
	email = models.NormalizeEmail(email)
	if !attempts.hit("ip:"+httpx.ClientIP(r), loginPerMin, time.Minute) || !attempts.hit("em:"+email, emailPerHour, time.Hour) {
		return nil, ErrTooMany
	}
	var u models.AdminUser
	err := models.DB().Where("tenant_id = ? AND email = ? AND active = ? AND system = ?", tenantID, email, true, false).First(&u).Error
	if err != nil {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return nil, ErrBadLogin
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return nil, ErrBadLogin
	}
	if err := OpenSession(w, r, &u); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	models.DB().Model(&models.AdminUser{}).Where("id = ?", u.ID).Update("last_login_at", now)
	return &u, nil
}

// OpenSession crea la sesión y pone la cookie.
func OpenSession(w http.ResponseWriter, r *http.Request, u *models.AdminUser) error {
	tok := randToken(32)
	now := time.Now().UTC()
	ua := r.UserAgent()
	if len(ua) > 255 {
		ua = ua[:255]
	}
	s := models.AdminSession{TokenHash: sha(tok), UserID: u.ID, CSRF: randToken(24), IP: httpx.ClientIP(r),
		UserAgent: ua, ExpiresAt: now.Add(sessionMax), LastSeenAt: now}
	if err := models.DB().Create(&s).Error; err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/admin", HttpOnly: true,
		Secure: secureRequest(r), SameSite: http.SameSiteLaxMode, Expires: s.ExpiresAt})
	return nil
}

// Logout cierra la sesión actual.
func Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		models.DB().Where("token_hash = ?", sha(c.Value)).Delete(&models.AdminSession{})
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/admin", HttpOnly: true,
		Secure: secureRequest(r), SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// CloseUserSessions cierra todas las sesiones de un usuario (al desactivarlo o
// cambiarle la contraseña), menos la indicada.
func CloseUserSessions(userID, exceptSessionID uint) {
	q := models.DB().Where("user_id = ?", userID)
	if exceptSessionID > 0 {
		q = q.Where("id <> ?", exceptSessionID)
	}
	q.Delete(&models.AdminSession{})
}

// load resuelve la sesión de la cookie (nil si no hay o venció).
func load(r *http.Request) *Current {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	db := models.DB()
	var s models.AdminSession
	if db.Where("token_hash = ?", sha(c.Value)).First(&s).Error != nil {
		return nil
	}
	now := time.Now().UTC()
	if now.After(s.ExpiresAt) || now.Sub(s.LastSeenAt) > sessionIdle {
		db.Delete(&s)
		return nil
	}
	var u models.AdminUser
	if db.Where("id = ? AND active = ?", s.UserID, true).First(&u).Error != nil {
		db.Delete(&s)
		return nil
	}
	if now.Sub(s.LastSeenAt) > time.Minute {
		db.Model(&models.AdminSession{}).Where("id = ?", s.ID).Update("last_seen_at", now)
	}
	return &Current{User: &u, Session: &s}
}

// ── Permisos por rol ─────────────────────────────────────────────────────────

// Secciones del gestor.
const (
	SecInicio     = "inicio"
	SecCatalogo   = "catalogo"
	SecPedidos    = "pedidos"
	SecPagos      = "pagos"
	SecApariencia = "apariencia"
	SecUsuarios   = "usuarios"
	SecConectores = "conectores"
	SecTienda     = "tienda" // configuración: contacto, entrega, páginas, SEO
)

var roleSections = map[string]map[string]bool{
	models.RoleSuperadmin: {SecInicio: true, SecCatalogo: true, SecPedidos: true, SecPagos: true, SecApariencia: true, SecTienda: true, SecUsuarios: true, SecConectores: true},
	models.RoleAdmin:      {SecInicio: true, SecCatalogo: true, SecPedidos: true, SecApariencia: true, SecTienda: true},
	models.RoleCatalogo:   {SecInicio: true, SecCatalogo: true},
	models.RolePedidos:    {SecInicio: true, SecPedidos: true},
}

// Can — ¿el rol entra a la sección?
func Can(role, section string) bool { return roleSections[role][section] }

// RoleLabel — nombre del rol para la pantalla.
func RoleLabel(role string) string {
	switch role {
	case models.RoleSuperadmin:
		return "Superadministrador"
	case models.RoleAdmin:
		return "Administrador"
	case models.RoleCatalogo:
		return "Catálogo"
	case models.RolePedidos:
		return "Pedidos"
	}
	return role
}

// checkCSRF — el token del formulario (o del encabezado) contra el de la sesión.
func checkCSRF(r *http.Request, cur *Current) bool {
	tok := r.Header.Get("X-CSRF")
	if tok == "" {
		tok = r.PostFormValue("_csrf")
	}
	return tok != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(cur.Session.CSRF)) == 1
}

func bcryptCompare(hash, pass string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass))
}
