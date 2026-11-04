package storefront

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"nestorpos_store/src/httpx"
	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/nfact"
)

// Cuentas de comprador (/cuenta/…). Correo y contraseña; la cuenta se confirma
// con un código de 6 dígitos que llega por correo o SMS (nfact). Comprar como
// invitado sigue siendo posible.

// SendMessage — manda un correo o SMS por nfact (lo pone main; nil = sin activar).
var SendMessage func(nfact.Message) error

const (
	custCookie    = "nstore_cliente"
	pendingCookie = "nstore_pendiente"
	custSession   = 30 * 24 * time.Hour
	codeTTL       = 15 * time.Minute
	minPassword   = 8
)

var errNoMessenger = errors.New("la tienda todavía no puede mandar mensajes")

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func randToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func normEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func mxDigits(s string) string {
	d := phoneRe.ReplaceAllString(s, "")
	if len(d) == 12 && strings.HasPrefix(d, "52") {
		d = d[2:]
	}
	return d
}

// sameOrigin — los formularios de la cuenta sólo se aceptan desde la propia tienda.
func sameOrigin(r *http.Request) bool {
	for _, h := range []string{r.Header.Get("Origin"), r.Header.Get("Referer")} {
		if h == "" {
			continue
		}
		u, err := url.Parse(h)
		return err == nil && strings.EqualFold(u.Host, r.Host)
	}
	return false
}

// ── Sesión ───────────────────────────────────────────────────────────────────

func (s *Server) currentCustomer(r *http.Request, t *models.Tenant) *models.Customer {
	ck, err := r.Cookie(custCookie)
	if err != nil || ck.Value == "" || t == nil {
		return nil
	}
	db := models.DB()
	var ses models.CustomerSession
	if db.Where("token_hash = ?", sha(ck.Value)).First(&ses).Error != nil || time.Now().After(ses.ExpiresAt) {
		return nil
	}
	var c models.Customer
	if db.Where("id = ? AND tenant_id = ?", ses.CustomerID, t.ID).First(&c).Error != nil {
		return nil
	}
	if time.Since(ses.LastSeenAt) > time.Hour {
		db.Model(&models.CustomerSession{}).Where("id = ?", ses.ID).Update("last_seen_at", time.Now().UTC())
	}
	return &c
}

func (s *Server) openCustomerSession(w http.ResponseWriter, c *models.Customer) error {
	tok := randToken(32)
	now := time.Now().UTC()
	if err := models.DB().Create(&models.CustomerSession{TokenHash: sha(tok), CustomerID: c.ID, ExpiresAt: now.Add(custSession), LastSeenAt: now}).Error; err != nil {
		return err
	}
	models.DB().Model(&models.Customer{}).Where("id = ?", c.ID).Update("last_login_at", now)
	http.SetCookie(w, &http.Cookie{Name: custCookie, Value: tok, Path: "/", HttpOnly: true, Secure: s.secure(),
		SameSite: http.SameSiteLaxMode, Expires: now.Add(custSession)})
	return nil
}

func (s *Server) closeCustomerSession(w http.ResponseWriter, r *http.Request) {
	if ck, err := r.Cookie(custCookie); err == nil {
		models.DB().Where("token_hash = ?", sha(ck.Value)).Delete(&models.CustomerSession{})
	}
	http.SetCookie(w, &http.Cookie{Name: custCookie, Value: "", Path: "/", HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// Cookie firmada de «código pendiente» (confirmar o restablecer): quién, para qué
// y por dónde se mandó. No da acceso: sólo dice qué cuenta espera su código.
func (s *Server) setPending(w http.ResponseWriter, id uint, purpose, channel string) {
	exp := time.Now().Add(codeTTL + 5*time.Minute).Unix()
	v := fmt.Sprintf("%d|%s|%s|%d", id, purpose, channel, exp)
	m := hmac.New(sha256.New, s.Cfg.SecretKey)
	m.Write([]byte(v))
	http.SetCookie(w, &http.Cookie{Name: pendingCookie, Value: base64.RawURLEncoding.EncodeToString([]byte(v)) + "." + hex.EncodeToString(m.Sum(nil)),
		Path: "/cuenta", HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode, Expires: time.Unix(exp, 0)})
}

func (s *Server) getPending(r *http.Request) (id uint, purpose, channel string, ok bool) {
	ck, err := r.Cookie(pendingCookie)
	if err != nil {
		return
	}
	parts := strings.SplitN(ck.Value, ".", 2)
	if len(parts) != 2 {
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return
	}
	m := hmac.New(sha256.New, s.Cfg.SecretKey)
	m.Write(raw)
	if !hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(parts[1])) {
		return
	}
	f := strings.Split(string(raw), "|")
	if len(f) != 4 {
		return
	}
	n, _ := strconv.Atoi(f[0])
	exp, _ := strconv.ParseInt(f[3], 10, 64)
	if time.Now().Unix() > exp {
		return
	}
	return uint(n), f[1], f[2], true
}

func (s *Server) clearPending(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: pendingCookie, Value: "", Path: "/cuenta", HttpOnly: true, Secure: s.secure(), MaxAge: -1})
}

// ── Códigos ──────────────────────────────────────────────────────────────────

func newCode() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000))
	return fmt.Sprintf("%06d", n.Int64())
}

func codeHash(c *models.Customer, purpose, code string) string {
	return sha(fmt.Sprintf("%d:%s:%s", c.ID, purpose, code))
}

// sendCode manda un código nuevo. Si el SMS no sale (sin saldo, sin teléfono), se
// manda por correo. Devuelve el canal por el que sí salió.
func (s *Server) sendCode(store string, c *models.Customer, purpose, channel string) (string, error) {
	if SendMessage == nil {
		return "", errNoMessenger
	}
	if !s.limiter.allow(fmt.Sprintf("code1:%d", c.ID), 1, 45*time.Second) {
		return "", errors.New("Espera un momento antes de pedir otro código.")
	}
	if !s.limiter.allow(fmt.Sprintf("code:%d", c.ID), 6, time.Hour) {
		return "", errors.New("Pediste demasiados códigos; intenta en una hora.")
	}
	code := newCode()
	db := models.DB()
	now := time.Now().UTC()
	db.Model(&models.CustomerCode{}).Where("customer_id = ? AND purpose = ? AND used_at IS NULL", c.ID, purpose).Update("used_at", now)
	kind := "tienda_cuenta_codigo"
	subject, intro := "Tu código para confirmar tu cuenta en "+store, "Usa este código para confirmar tu cuenta"
	if purpose == "reset" {
		kind, subject, intro = "tienda_cuenta_recuperar", "Tu código para cambiar tu contraseña en "+store, "Usa este código para crear una contraseña nueva"
	}
	send := func(ch string) error {
		if ch == "sms" {
			return SendMessage(nfact.Message{Canal: "sms", Tipo: kind, Destino: c.Phone,
				Texto: fmt.Sprintf("%s: tu código es %s. Vence en 15 minutos. No lo compartas.", store, code)})
		}
		html := fmt.Sprintf(`<p style="margin:0 0 12px;color:#374151">%s:</p><p style="margin:0 0 16px;font-size:32px;font-weight:700;letter-spacing:8px;color:#111827">%s</p><p style="margin:0;color:#6b7280">Vence en 15 minutos. Si no lo pediste, ignora este correo: nadie puede entrar a tu cuenta sin él.</p>`, intro, code)
		return SendMessage(nfact.Message{Canal: "email", Tipo: kind, Destino: c.Email, Asunto: subject, HTML: html})
	}
	used := channel
	err := send(channel)
	if err != nil && channel == "sms" {
		log.Printf("[cuentas] SMS a %s no salió (%v): va por correo", c.Phone, err)
		used, err = "email", send("email")
	}
	if err != nil {
		log.Printf("[cuentas] código %s a la cuenta %d: %v", purpose, c.ID, err)
		return "", errors.New("No pudimos mandar el código. Intenta de nuevo en un momento.")
	}
	db.Create(&models.CustomerCode{CustomerID: c.ID, Purpose: purpose, Channel: used, CodeHash: codeHash(c, purpose, code), ExpiresAt: now.Add(codeTTL)})
	return used, nil
}

// checkCode — el último código vigente; 5 intentos.
func checkCode(c *models.Customer, purpose, code string) bool {
	code = strings.TrimSpace(strings.ReplaceAll(code, " ", ""))
	db := models.DB()
	var cc models.CustomerCode
	if db.Where("customer_id = ? AND purpose = ? AND used_at IS NULL AND expires_at > ?", c.ID, purpose, time.Now().UTC()).
		Order("id DESC").First(&cc).Error != nil || cc.Attempts >= 5 {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(cc.CodeHash), []byte(codeHash(c, purpose, code))) != 1 {
		db.Model(&models.CustomerCode{}).Where("id = ?", cc.ID).Update("attempts", cc.Attempts+1)
		return false
	}
	now := time.Now().UTC()
	db.Model(&models.CustomerCode{}).Where("id = ?", cc.ID).Update("used_at", now)
	return true
}

// ── Vistas ───────────────────────────────────────────────────────────────────

type AccountView struct {
	Mode     string // entrar | registro | verificar | recuperar | restablecer | panel
	Form     map[string]string
	Error    string
	Notice   string
	Channel  string // por dónde se mandó el código
	SentTo   string // correo o teléfono enmascarado
	Return   string
	Orders   []AccountOrder
	Addrs    []models.CustomerAddress
	CanSMS   bool
	Customer *models.Customer
}

type AccountOrder struct {
	Number, When, Status, Total, URL string
}

func maskEmail(e string) string {
	at := strings.Index(e, "@")
	if at < 2 {
		return e
	}
	return e[:1] + strings.Repeat("•", at-1) + e[at:]
}

func maskPhone(p string) string {
	if len(p) < 4 {
		return p
	}
	return strings.Repeat("•", len(p)-4) + p[len(p)-4:]
}

func safeReturn(v string) string {
	if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") && !strings.HasPrefix(v, "/cuenta/") {
		return v
	}
	return ""
}

func (s *Server) renderAccount(w http.ResponseWriter, r *http.Request, pd *PageData, av *AccountView, status int) {
	if av.Form == nil {
		av.Form = map[string]string{}
	}
	pd.Account = av
	pd.Title = map[string]string{"entrar": "Entrar", "registro": "Crear cuenta", "verificar": "Confirma tu cuenta",
		"recuperar": "Recuperar contraseña", "restablecer": "Nueva contraseña", "panel": "Mi cuenta"}[av.Mode]
	pd.Meta.Title = pd.Title + " · " + pd.S.Name
	pd.Meta.Robots = "noindex, nofollow"
	s.render(w, r, pd, "page:account", status)
}

func formOf(r *http.Request, keys ...string) map[string]string {
	m := map[string]string{}
	for _, k := range keys {
		m[k] = strings.TrimSpace(r.FormValue(k))
	}
	return m
}

// ── Entrar / salir ───────────────────────────────────────────────────────────

func (s *Server) AccountLogin(w http.ResponseWriter, r *http.Request) {
	pd, _, t := s.base(w, r)
	if pd.Customer != nil {
		http.Redirect(w, r, "/cuenta", http.StatusSeeOther)
		return
	}
	av := &AccountView{Mode: "entrar", Return: safeReturn(r.URL.Query().Get("volver"))}
	if r.URL.Query().Get("listo") == "1" {
		av.Notice = "Tu contraseña quedó cambiada. Ya puedes entrar."
	}
	if r.Method != http.MethodPost {
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	parseForm(r)
	av.Form = formOf(r, "email")
	av.Return = safeReturn(r.FormValue("volver"))
	email := normEmail(r.FormValue("email"))
	if !sameOrigin(r) {
		http.Error(w, "Solicitud inválida", http.StatusForbidden)
		return
	}
	if !s.limiter.allow("login:"+httpx.ClientIP(r), 10, time.Minute) || !s.limiter.allow("loginm:"+email, 20, time.Hour) {
		av.Error = "Demasiados intentos. Espera unos minutos."
		s.renderAccount(w, r, pd, av, http.StatusTooManyRequests)
		return
	}
	var c models.Customer
	found := models.DB().Where("tenant_id = ? AND email = ?", t.ID, email).First(&c).Error == nil
	if !found || bcrypt.CompareHashAndPassword([]byte(c.PasswordHash), []byte(r.FormValue("password"))) != nil {
		if !found {
			_ = bcrypt.CompareHashAndPassword([]byte("$2a$12$C6UzMDM.H6dfI/f/IKcEeO4tK1h8T0eQ5j3e5gZQhzS3fB5c5wW2W"), []byte("x")) // mismo tiempo
		}
		av.Error = "Correo o contraseña incorrectos."
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	if !c.Verified() {
		ch, err := s.sendCode(pd.S.Name, &c, "verify", "email")
		if err != nil {
			av.Error = err.Error()
			s.renderAccount(w, r, pd, av, http.StatusOK)
			return
		}
		s.setPending(w, c.ID, "verify", ch)
		http.Redirect(w, r, "/cuenta/verificar?volver="+url.QueryEscape(av.Return), http.StatusSeeOther)
		return
	}
	if err := s.openCustomerSession(w, &c); err != nil {
		av.Error = "No se pudo iniciar sesión."
		s.renderAccount(w, r, pd, av, http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, firstNonEmpty(av.Return, "/cuenta"), http.StatusSeeOther)
}

func (s *Server) AccountLogout(w http.ResponseWriter, r *http.Request) {
	if sameOrigin(r) {
		s.closeCustomerSession(w, r)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ── Crear cuenta ─────────────────────────────────────────────────────────────

func (s *Server) AccountRegister(w http.ResponseWriter, r *http.Request) {
	pd, _, t := s.base(w, r)
	if pd.Customer != nil {
		http.Redirect(w, r, "/cuenta", http.StatusSeeOther)
		return
	}
	av := &AccountView{Mode: "registro", Return: safeReturn(r.URL.Query().Get("volver")), Form: map[string]string{"canal": "email"}}
	if r.Method != http.MethodPost {
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	parseForm(r)
	if !sameOrigin(r) {
		http.Error(w, "Solicitud inválida", http.StatusForbidden)
		return
	}
	av.Form = formOf(r, "name", "email", "phone", "canal")
	av.Return = safeReturn(r.FormValue("volver"))
	fail := func(msg string) { av.Error = msg; s.renderAccount(w, r, pd, av, http.StatusOK) }
	if !s.limiter.allow("signup:"+httpx.ClientIP(r), 6, time.Hour) {
		fail("Demasiados registros desde tu conexión. Intenta más tarde.")
		return
	}
	name, email, phone := av.Form["name"], normEmail(av.Form["email"]), mxDigits(av.Form["phone"])
	pass := r.FormValue("password")
	switch {
	case utf8.RuneCountInString(name) < 3 || utf8.RuneCountInString(name) > 160:
		fail("Escribe tu nombre.")
		return
	case func() bool {
		_, err := mail.ParseAddress(email)
		return err != nil || strings.ContainsAny(email, " ,;")
	}():
		fail("Escribe un correo válido.")
		return
	case phone != "" && len(phone) != 10:
		fail("El teléfono va a 10 dígitos.")
		return
	case utf8.RuneCountInString(pass) < minPassword || len(pass) > 72:
		fail(fmt.Sprintf("La contraseña debe tener al menos %d caracteres.", minPassword))
		return
	case pass != r.FormValue("password2"):
		fail("Las contraseñas no coinciden.")
		return
	case r.FormValue("privacidad") != "1":
		fail("Para crear tu cuenta acepta el aviso de privacidad.")
		return
	}
	channel := "email"
	if av.Form["canal"] == "sms" {
		if phone == "" {
			fail("Para recibir el código por SMS escribe tu teléfono.")
			return
		}
		channel = "sms"
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(pass), 12)
	db := models.DB()
	var c models.Customer
	if db.Where("tenant_id = ? AND email = ?", t.ID, email).First(&c).Error == nil {
		if c.Verified() {
			fail("Ya existe una cuenta con ese correo. Entra o recupera tu contraseña.")
			return
		}
		// Registro que nunca se confirmó: se reescribe (quien tenga el correo manda).
		db.Model(&models.Customer{}).Where("id = ?", c.ID).Updates(map[string]any{"name": name, "phone": phone, "password_hash": string(hash)})
		c.Name, c.Phone = name, phone
	} else {
		c = models.Customer{TenantID: t.ID, Email: email, Name: name, Phone: phone, PasswordHash: string(hash)}
		if err := db.Create(&c).Error; err != nil {
			fail("No se pudo crear la cuenta. Intenta de nuevo.")
			return
		}
	}
	ch, err := s.sendCode(pd.S.Name, &c, "verify", channel)
	if err != nil {
		fail(err.Error())
		return
	}
	s.setPending(w, c.ID, "verify", ch)
	http.Redirect(w, r, "/cuenta/verificar?volver="+url.QueryEscape(av.Return), http.StatusSeeOther)
}

// ── Confirmar con el código ──────────────────────────────────────────────────

func (s *Server) pendingCustomer(r *http.Request, t *models.Tenant, purpose string) (*models.Customer, string) {
	id, p, ch, ok := s.getPending(r)
	if !ok || p != purpose {
		return nil, ""
	}
	var c models.Customer
	if models.DB().Where("id = ? AND tenant_id = ?", id, t.ID).First(&c).Error != nil {
		return nil, ""
	}
	return &c, ch
}

func sentTo(c *models.Customer, ch string) string {
	if ch == "sms" {
		return "al teléfono " + maskPhone(c.Phone)
	}
	return "al correo " + maskEmail(c.Email)
}

func (s *Server) AccountVerify(w http.ResponseWriter, r *http.Request) {
	pd, _, t := s.base(w, r)
	c, ch := s.pendingCustomer(r, t, "verify")
	if c == nil {
		http.Redirect(w, r, "/cuenta/entrar", http.StatusSeeOther)
		return
	}
	av := &AccountView{Mode: "verificar", Channel: ch, SentTo: sentTo(c, ch), Return: safeReturn(r.URL.Query().Get("volver")), CanSMS: c.Phone != ""}
	if r.Method != http.MethodPost {
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	parseForm(r)
	if !sameOrigin(r) {
		http.Error(w, "Solicitud inválida", http.StatusForbidden)
		return
	}
	av.Return = safeReturn(r.FormValue("volver"))
	if to := r.FormValue("reenviar"); to != "" {
		if to != "sms" || c.Phone == "" {
			to = "email"
		}
		used, err := s.sendCode(pd.S.Name, c, "verify", to)
		if err != nil {
			av.Error = err.Error()
		} else {
			s.setPending(w, c.ID, "verify", used)
			av.Channel, av.SentTo, av.Notice = used, sentTo(c, used), "Te mandamos un código nuevo."
		}
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	if !checkCode(c, "verify", r.FormValue("codigo")) {
		av.Error = "El código no es correcto o ya venció. Revisa o pide otro."
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	db := models.DB()
	vals := map[string]any{}
	if ch == "sms" {
		vals["phone_verified"] = true
	} else {
		vals["email_verified"] = true
		// Los pedidos que hizo como invitado con este correo pasan a su cuenta.
		db.Model(&models.Order{}).Where("tenant_id = ? AND customer_id IS NULL AND LOWER(customer_email) = ?", t.ID, c.Email).Update("customer_id", c.ID)
	}
	db.Model(&models.Customer{}).Where("id = ?", c.ID).Updates(vals)
	s.clearPending(w)
	if err := s.openCustomerSession(w, c); err != nil {
		http.Redirect(w, r, "/cuenta/entrar", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, firstNonEmpty(av.Return, "/cuenta?bienvenida=1"), http.StatusSeeOther)
}

// ── Recuperar la contraseña ──────────────────────────────────────────────────

func (s *Server) AccountRecover(w http.ResponseWriter, r *http.Request) {
	pd, _, t := s.base(w, r)
	av := &AccountView{Mode: "recuperar", Form: map[string]string{"canal": "email"}}
	if r.Method != http.MethodPost {
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	parseForm(r)
	if !sameOrigin(r) {
		http.Error(w, "Solicitud inválida", http.StatusForbidden)
		return
	}
	av.Form = formOf(r, "email", "canal")
	if !s.limiter.allow("recover:"+httpx.ClientIP(r), 8, time.Hour) {
		av.Error = "Demasiadas solicitudes. Intenta más tarde."
		s.renderAccount(w, r, pd, av, http.StatusTooManyRequests)
		return
	}
	email := normEmail(av.Form["email"])
	var c models.Customer
	if models.DB().Where("tenant_id = ? AND email = ?", t.ID, email).First(&c).Error != nil {
		// No se revela si el correo tiene cuenta: misma respuesta.
		av.Notice = "Si ese correo tiene cuenta, te mandamos un código."
		s.setPending(w, 0, "reset", "email")
		http.Redirect(w, r, "/cuenta/restablecer", http.StatusSeeOther)
		return
	}
	ch := "email"
	if av.Form["canal"] == "sms" && c.Phone != "" {
		ch = "sms"
	}
	used, err := s.sendCode(pd.S.Name, &c, "reset", ch)
	if err != nil {
		av.Error = err.Error()
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	s.setPending(w, c.ID, "reset", used)
	http.Redirect(w, r, "/cuenta/restablecer", http.StatusSeeOther)
}

func (s *Server) AccountReset(w http.ResponseWriter, r *http.Request) {
	pd, _, t := s.base(w, r)
	c, ch := s.pendingCustomer(r, t, "reset")
	av := &AccountView{Mode: "restablecer", Channel: ch}
	if c != nil {
		av.SentTo = sentTo(c, ch)
	} else if _, p, _, ok := s.getPending(r); !ok || p != "reset" {
		http.Redirect(w, r, "/cuenta/recuperar", http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodPost {
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	parseForm(r)
	if !sameOrigin(r) {
		http.Error(w, "Solicitud inválida", http.StatusForbidden)
		return
	}
	pass := r.FormValue("password")
	switch {
	case c == nil || !checkCode(c, "reset", r.FormValue("codigo")):
		av.Error = "El código no es correcto o ya venció."
	case utf8.RuneCountInString(pass) < minPassword || len(pass) > 72:
		av.Error = fmt.Sprintf("La contraseña debe tener al menos %d caracteres.", minPassword)
	case pass != r.FormValue("password2"):
		av.Error = "Las contraseñas no coinciden."
	}
	if av.Error != "" {
		s.renderAccount(w, r, pd, av, http.StatusOK)
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(pass), 12)
	db := models.DB()
	vals := map[string]any{"password_hash": string(hash)}
	if ch == "sms" {
		vals["phone_verified"] = true
	} else {
		vals["email_verified"] = true
	}
	db.Model(&models.Customer{}).Where("id = ?", c.ID).Updates(vals)
	db.Where("customer_id = ?", c.ID).Delete(&models.CustomerSession{}) // cierra todas las sesiones
	s.clearPending(w)
	http.Redirect(w, r, "/cuenta/entrar?listo=1", http.StatusSeeOther)
}

// ── Mi cuenta ────────────────────────────────────────────────────────────────

var orderStatusText = map[string]string{
	models.OrderPendingPayment: "Esperando pago", models.OrderNew: "Recibido", models.OrderPreparing: "Preparando",
	models.OrderReady: "Listo para recoger", models.OrderShipped: "En camino", models.OrderDelivered: "Entregado", models.OrderCancelled: "Cancelado",
}

func (s *Server) AccountPanel(w http.ResponseWriter, r *http.Request) {
	pd, _, _ := s.base(w, r)
	c := pd.Customer
	if c == nil {
		http.Redirect(w, r, "/cuenta/entrar?volver=/cuenta", http.StatusSeeOther)
		return
	}
	av := &AccountView{Mode: "panel", Customer: c, Form: map[string]string{"name": c.Name, "phone": c.Phone, "rfc": c.RFC, "razon": c.RazonSocial}}
	switch r.URL.Query().Get("aviso") {
	case "datos":
		av.Notice = "Tus datos quedaron guardados."
	case "contrasena":
		av.Notice = "Tu contraseña quedó cambiada."
	case "direccion":
		av.Notice = "Tus direcciones quedaron guardadas."
	}
	if r.URL.Query().Get("bienvenida") == "1" {
		av.Notice = "Tu cuenta quedó confirmada. ¡Bienvenido!"
	}
	if e := r.URL.Query().Get("error"); e != "" {
		av.Error = e
	}
	s.fillPanel(pd, av)
	s.renderAccount(w, r, pd, av, http.StatusOK)
}

func (s *Server) fillPanel(pd *PageData, av *AccountView) {
	db := models.DB()
	var os []models.Order
	db.Where("customer_id = ?", av.Customer.ID).Order("id DESC").Limit(50).Find(&os)
	for _, o := range os {
		av.Orders = append(av.Orders, AccountOrder{Number: o.Number, When: o.CreatedAt.In(s.Cfg.Location).Format("02/01/2006"),
			Status: orderStatusText[o.Status], Total: money.Format(o.TotalCents), URL: "/pedido/" + o.PublicToken})
	}
	db.Where("customer_id = ?", av.Customer.ID).Order("is_default DESC, id").Find(&av.Addrs)
}

// AccountUpdate — datos, contraseña, direcciones y borrar la cuenta.
func (s *Server) AccountUpdate(w http.ResponseWriter, r *http.Request) {
	pd, _, _ := s.base(w, r)
	c := pd.Customer
	if !sameOrigin(r) {
		http.Error(w, "Solicitud inválida", http.StatusForbidden)
		return
	}
	if c == nil {
		http.Redirect(w, r, "/cuenta/entrar", http.StatusSeeOther)
		return
	}
	parseForm(r)
	db := models.DB()
	back := func(q string) { http.Redirect(w, r, "/cuenta?"+q, http.StatusSeeOther) }
	bad := func(msg string) { back("error=" + url.QueryEscape(msg)) }
	switch r.FormValue("accion") {
	case "datos":
		name, phone := strings.TrimSpace(r.FormValue("name")), mxDigits(r.FormValue("phone"))
		rfc := strings.ToUpper(strings.TrimSpace(r.FormValue("rfc")))
		if utf8.RuneCountInString(name) < 3 || (phone != "" && len(phone) != 10) || (rfc != "" && (len(rfc) < 12 || len(rfc) > 13)) {
			bad("Revisa tu nombre, el teléfono (10 dígitos) o el RFC (12 o 13 caracteres).")
			return
		}
		vals := map[string]any{"name": name, "phone": phone, "rfc": rfc, "razon_social": strings.TrimSpace(r.FormValue("razon"))}
		if phone != c.Phone {
			vals["phone_verified"] = false
		}
		db.Model(&models.Customer{}).Where("id = ?", c.ID).Updates(vals)
		back("aviso=datos")
	case "contrasena":
		pass := r.FormValue("password")
		if bcrypt.CompareHashAndPassword([]byte(c.PasswordHash), []byte(r.FormValue("actual"))) != nil {
			bad("Tu contraseña actual no es correcta.")
			return
		}
		if utf8.RuneCountInString(pass) < minPassword || len(pass) > 72 || pass != r.FormValue("password2") {
			bad(fmt.Sprintf("La contraseña nueva debe tener al menos %d caracteres y coincidir.", minPassword))
			return
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte(pass), 12)
		db.Model(&models.Customer{}).Where("id = ?", c.ID).Update("password_hash", string(hash))
		if ck, err := r.Cookie(custCookie); err == nil { // cierra las demás sesiones
			db.Where("customer_id = ? AND token_hash <> ?", c.ID, sha(ck.Value)).Delete(&models.CustomerSession{})
		}
		back("aviso=contrasena")
	case "direccion":
		a := models.CustomerAddress{CustomerID: c.ID, Label: clipText(r.FormValue("label"), 40), Street: clipText(r.FormValue("street"), 255),
			Colony: clipText(r.FormValue("colony"), 160), Zip: mxZip(r.FormValue("zip")), City: clipText(r.FormValue("city"), 160), Refs: clipText(r.FormValue("refs"), 255)}
		if a.Street == "" || len(a.Zip) != 5 {
			bad("La dirección necesita calle y código postal de 5 dígitos.")
			return
		}
		var n int64
		db.Model(&models.CustomerAddress{}).Where("customer_id = ?", c.ID).Count(&n)
		if n >= 10 {
			bad("Hasta 10 direcciones.")
			return
		}
		a.IsDefault = n == 0
		db.Create(&a)
		back("aviso=direccion")
	case "direccion_borrar", "direccion_principal":
		id, _ := strconv.Atoi(r.FormValue("id"))
		_ = db.Transaction(func(tx *gorm.DB) error {
			if r.FormValue("accion") == "direccion_borrar" {
				return tx.Where("id = ? AND customer_id = ?", id, c.ID).Delete(&models.CustomerAddress{}).Error
			}
			tx.Model(&models.CustomerAddress{}).Where("customer_id = ?", c.ID).Update("is_default", false)
			return tx.Model(&models.CustomerAddress{}).Where("id = ? AND customer_id = ?", id, c.ID).Update("is_default", true).Error
		})
		back("aviso=direccion")
	case "eliminar":
		if bcrypt.CompareHashAndPassword([]byte(c.PasswordHash), []byte(r.FormValue("actual"))) != nil {
			bad("Para eliminar tu cuenta escribe tu contraseña.")
			return
		}
		// Los pedidos se conservan (son de la tienda), sin liga a la cuenta.
		_ = db.Transaction(func(tx *gorm.DB) error {
			tx.Model(&models.Order{}).Where("customer_id = ?", c.ID).Update("customer_id", nil)
			tx.Where("customer_id = ?", c.ID).Delete(&models.CustomerAddress{})
			tx.Where("customer_id = ?", c.ID).Delete(&models.CustomerSession{})
			tx.Where("customer_id = ?", c.ID).Delete(&models.CustomerCode{})
			return tx.Delete(&models.Customer{}, c.ID).Error
		})
		s.closeCustomerSession(w, r)
		http.Redirect(w, r, "/?cuenta=eliminada", http.StatusSeeOther)
	default:
		bad("Acción desconocida.")
	}
}

func clipText(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func mxZip(s string) string {
	d := phoneRe.ReplaceAllString(s, "")
	if len(d) > 5 {
		d = d[:5]
	}
	return d
}
