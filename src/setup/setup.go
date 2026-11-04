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
	"embed"
	"encoding/json"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"nestorpos_store/src/httpx"
	"nestorpos_store/src/nfact"
)

//go:embed wizard.html
var files embed.FS

var page = template.Must(template.ParseFS(files, "wizard.html"))

// Wizard atiende el asistente. Activated dice si ya hay identidad; OnActivated
// guarda la identidad y arranca la réplica; Progress describe la primera copia.
type Wizard struct {
	DefaultNfact string
	Activated    func() bool
	OnActivated  func(id *nfact.Identity) error
	Progress     func() map[string]any

	mu sync.Mutex // una activación a la vez
}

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
	})
}

// Status — GET /_setup/estado: ¿activada? y avance de la primera copia.
func (wz *Wizard) Status(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"ok": true, "activated": wz.Activated()}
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
