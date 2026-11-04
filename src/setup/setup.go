// Package setup — el asistente de bienvenida de una instancia sin activar.
//
// Una instancia recién instalada no sabe qué tienda sirve. En vez de exigir la
// terminal, mientras no esté activada responde CUALQUIER página con este
// asistente: pide la dirección de nfact y el código de activación de un solo uso
// (lo genera staff en ncfdi › Tiendas en línea › Conectar instancia), lo canjea
// por la credencial y arranca la réplica en caliente, sin reiniciar.
//
// Seguridad (decisión de diseño, nov-2026):
//   - El asistente lo puede abrir cualquiera hasta que la instancia se active;
//     lo que protege es el código: secreto, de un solo uso y con vigencia de 15
//     minutos. Una vez activada, el asistente desaparece para siempre.
//   - La dirección de nfact viene prellenada (STORE_NFACT_URL) y SÓLO se puede
//     cambiar desde la red local (desarrollo). Desde Internet nadie puede apuntar
//     la instancia a un nfact falso y servir su contenido en este dominio.
//     Detrás del proxy de producción hace falta STORE_TRUST_PROXY=1, o todo el
//     tráfico parecería venir de la red privada del proxy.
package setup

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"nestorpos_store/src/admin"
	"nestorpos_store/src/httpx"
	"nestorpos_store/src/models"
	"nestorpos_store/src/nfact"
)

//go:embed wizard.html
var files embed.FS

var page = template.Must(template.ParseFS(files, "wizard.html"))

// Wizard atiende el asistente. Activated dice si ya hay identidad; OnActivated
// guarda la identidad y arranca la consulta del registro; EnsureTenant espera a
// que la tienda quede registrada en la instancia; NeedsAdmin dice si todavía no
// hay superadministrador.
type Wizard struct {
	DefaultNfact string
	Activated    func() bool
	OnActivated  func(id *nfact.Identity) error
	Progress     func() map[string]any
	EnsureTenant func() (*models.Tenant, error)
	NeedsAdmin   func() bool

	mu sync.Mutex // una activación (o alta de cuenta) a la vez

	// Cookie de un solo uso que recibe el navegador que activó: sólo él puede
	// crear el superadmin desde el asistente. Si se pierde, la cuenta se crea con
	// un código de acceso de nfact (/admin/recuperar).
	//
	// Se guarda en TokenFile (sólo su SHA-256 y su vencimiento) para que un
	// reinicio entre la activación y la cuenta no deje al instalador sin poder
	// terminar. Vacío = sólo en memoria.
	TokenFile string
}

const setupCookie = "nstore_setup"

// IsLocal — loopback o red privada (10/8, 172.16/12, 192.168/16, fc00::/7).
func IsLocal(r *http.Request) bool {
	ip := net.ParseIP(httpx.ClientIP(r))
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// Page sirve el asistente (cualquier GET mientras no esté activada).
func (wz *Wizard) Page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	// Se sirve antes del router de la tienda, así que pone sus propias cabeceras.
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_ = page.Execute(w, map[string]any{
		"NfactURL":      wz.DefaultNfact,
		"NfactEditable": IsLocal(r),
		"Activated":     wz.Activated(),
		"PuedeCuenta":   wz.Activated() && wz.hasSetupCookie(r),
	})
}

// Status — GET /_setup/estado: ¿activada?, ¿registrada? y ¿falta la cuenta?
func (wz *Wizard) Status(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"ok": true, "activated": wz.Activated(), "needs_admin": wz.Activated() && wz.NeedsAdmin()}
	if wz.Activated() && wz.Progress != nil {
		out["progress"] = wz.Progress()
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, out)
}

// sameOrigin — el POST debe venir de la propia página (defensa CSRF): un sitio
// ajeno no puede activar la instancia a nombre de quien la tenga abierta.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return r.Header.Get("X-Nstore-Setup") == "1"
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// Activate — POST /_setup/activar {nfact_url, codigo}.
func (wz *Wizard) Activate(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) || r.Header.Get("X-Nstore-Setup") != "1" {
		httpx.Error(w, http.StatusForbidden, "origin", "Petición rechazada: ábrela desde el asistente.")
		return
	}
	wz.mu.Lock()
	defer wz.mu.Unlock()
	if wz.Activated() {
		httpx.Error(w, http.StatusConflict, "ya_activada", "Esta instancia ya está activada.")
		return
	}
	var req struct {
		NfactURL string `json:"nfact_url"`
		Codigo   string `json:"codigo"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "cuerpo", "Datos inválidos.")
		return
	}
	nf := strings.TrimRight(strings.TrimSpace(req.NfactURL), "/")
	if nf == "" {
		nf = wz.DefaultNfact
	}
	if nf != strings.TrimRight(wz.DefaultNfact, "/") && !IsLocal(r) {
		httpx.Error(w, http.StatusForbidden, "nfact_fija", "La dirección de nfact sólo se puede cambiar desde la red local.")
		return
	}
	if u, err := url.Parse(nf); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		httpx.Error(w, http.StatusBadRequest, "nfact_url", "La dirección de nfact no es válida.")
		return
	}
	if strings.TrimSpace(req.Codigo) == "" {
		httpx.Error(w, http.StatusBadRequest, "codigo", "Escribe el código de activación.")
		return
	}
	id, st, err := nfact.Activate(nf, req.Codigo, requestOrigin(r))
	if err != nil {
		log.Printf("[setup] activación rechazada: %v", err)
		httpx.Error(w, http.StatusBadGateway, "nfact", friendly(err))
		return
	}
	if err := wz.OnActivated(id); err != nil {
		log.Printf("[setup] activada pero no se pudo guardar: %v", err)
		httpx.Error(w, http.StatusInternalServerError, "guardar", "Se activó, pero no se pudo guardar la credencial en esta instancia.")
		return
	}
	log.Printf("[setup] instancia activada para «%s» (tienda %d) desde %s", st.Name, st.ID, httpx.ClientIP(r))
	tok, until := randToken(), time.Now().Add(2*time.Hour)
	wz.saveSetup(tok, until)
	http.SetCookie(w, &http.Cookie{Name: setupCookie, Value: tok, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil, Expires: until})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "store": map[string]any{
		"name": st.Name, "slug": st.Slug, "public_url": st.PublicURL, "theme": st.Theme}})
}

// friendly — el motivo en palabras de quien instala.
func friendly(err error) string {
	m := err.Error()
	switch {
	case strings.Contains(m, "venció"):
		return "El código venció. Genera otro en ncfdi (Tiendas en línea, Conectar instancia)."
	case strings.Contains(m, "inválido o ya usado"):
		return "El código no es válido o ya se usó. Revisa que esté bien escrito o genera otro."
	case strings.Contains(m, "forma inválida"):
		return "El código debe tener la forma NST-XXXX-XXXX."
	case strings.Contains(m, "HTTP 429"):
		return "Demasiados intentos. Espera un minuto y vuelve a intentar."
	case strings.Contains(m, "connection refused"), strings.Contains(m, "no such host"), strings.Contains(m, "timeout"):
		return "No se pudo contactar a nfact en esa dirección. Revisa que esté en línea."
	}
	return "nfact rechazó la activación: " + m
}

func randToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (wz *Wizard) hasSetupCookie(r *http.Request) bool {
	c, err := r.Cookie(setupCookie)
	if err != nil || c.Value == "" {
		return false
	}
	hash, until, ok := wz.loadSetup()
	return ok && time.Now().Before(until) && subtle.ConstantTimeCompare([]byte(sha(c.Value)), []byte(hash)) == 1
}

// Account — POST /_setup/cuenta {nombre, email, password, password2}: crea el
// superadmin y abre su sesión. Sólo con la cookie del navegador que activó y
// mientras la tienda no tenga superadmin.
func (wz *Wizard) Account(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) || r.Header.Get("X-Nstore-Setup") != "1" {
		httpx.Error(w, http.StatusForbidden, "origin", "Petición rechazada: ábrela desde el asistente.")
		return
	}
	wz.mu.Lock()
	defer wz.mu.Unlock()
	if !wz.Activated() {
		httpx.Error(w, http.StatusConflict, "sin_activar", "Primero activa la tienda.")
		return
	}
	if !wz.NeedsAdmin() {
		httpx.Error(w, http.StatusConflict, "ya_hay", "La tienda ya tiene administrador: entra en /admin.")
		return
	}
	if !wz.hasSetupCookie(r) {
		httpx.Error(w, http.StatusForbidden, "sin_permiso", "Para crear la cuenta desde aquí usa el mismo navegador con el que activaste, o pide un código de acceso a Nestor.")
		return
	}
	var req struct {
		Nombre    string `json:"nombre"`
		Email     string `json:"email"`
		Password  string `json:"password"`
		Password2 string `json:"password2"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "cuerpo", "Datos inválidos.")
		return
	}
	email := models.NormalizeEmail(req.Email)
	if strings.TrimSpace(req.Nombre) == "" {
		httpx.Error(w, http.StatusBadRequest, "nombre", "Escribe tu nombre.")
		return
	}
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email || !strings.Contains(email, ".") {
		httpx.Error(w, http.StatusBadRequest, "email", "Escribe un correo válido.")
		return
	}
	if req.Password != req.Password2 {
		httpx.Error(w, http.StatusBadRequest, "password", "Las contraseñas no coinciden.")
		return
	}
	hash, err := admin.HashPassword(req.Password)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "password", err.Error())
		return
	}
	t, err := wz.EnsureTenant()
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, "registro", "La tienda todavía se está registrando; intenta en unos segundos.")
		return
	}
	u, err := admin.CreateUser(t.ID, req.Nombre, email, hash, models.RoleSuperadmin)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "crear", err.Error())
		return
	}
	if err := admin.OpenSession(w, r, u); err != nil {
		log.Printf("[setup] cuenta creada pero no se abrió la sesión: %v", err)
	}
	wz.clearSetup() // un solo uso
	http.SetCookie(w, &http.Cookie{Name: setupCookie, Value: "", Path: "/", MaxAge: -1})
	log.Printf("[setup] superadmin %s creado desde el asistente (%s)", email, httpx.ClientIP(r))
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "redirect": "/admin?aviso=bienvenida"})
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Estado del permiso del asistente: «<sha256> <vencimiento RFC3339>».
var memSetup string

func (wz *Wizard) saveSetup(tok string, until time.Time) {
	line := sha(tok) + " " + until.UTC().Format(time.RFC3339)
	memSetup = line
	if wz.TokenFile != "" {
		_ = os.WriteFile(wz.TokenFile, []byte(line), 0o600)
	}
}

func (wz *Wizard) loadSetup() (hash string, until time.Time, ok bool) {
	line := memSetup
	if wz.TokenFile != "" {
		if b, err := os.ReadFile(wz.TokenFile); err == nil {
			line = strings.TrimSpace(string(b))
		}
	}
	parts := strings.Fields(line)
	if len(parts) != 2 {
		return "", time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, parts[1])
	return parts[0], t, err == nil
}

func (wz *Wizard) clearSetup() {
	memSetup = ""
	if wz.TokenFile != "" {
		_ = os.Remove(wz.TokenFile)
	}
}
