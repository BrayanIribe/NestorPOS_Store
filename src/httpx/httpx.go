// Package httpx: utilidades HTTP compartidas.
package httpx

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
)

// WriteJSON responde SIEMPRE JSON. El POS no sabe leer una página HTML de error y la
// reporta como "(el servidor devolvió una página HTML de error)" sin más detalle.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func Error(w http.ResponseWriter, status int, code, msg string) {
	WriteJSON(w, status, map[string]any{"ok": false, "error": code, "message": msg})
}

// trustProxy lo fija main con la configuración (STORE_TRUST_PROXY). Antes se leía del
// entorno al iniciar el paquete, ANTES de cargar el .env: escrito ahí no surtía efecto
// y, detrás de Caddy, la lista blanca veía la IP del proxy y rechazaba a Fact.
var trustProxy bool

// SetTrustProxy: sólo al arrancar, antes de servir.
func SetTrustProxy(v bool) { trustProxy = v }

// ClientIP: con STORE_TRUST_PROXY=1 (detrás del proxy de producción) se toma el
// primer X-Forwarded-For; si no, la IP de la conexión. Confiar en el encabezado sin
// proxy delante permitiría falsificar la IP y saltarse una lista blanca.
func ClientIP(r *http.Request) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			return strings.TrimSpace(strings.Split(xff, ",")[0])
		}
		if xr := r.Header.Get("X-Real-IP"); xr != "" {
			return strings.TrimSpace(xr)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// IPAllowed: lista vacía = cualquiera.
func IPAllowed(csv, ip string) bool {
	csv = strings.TrimSpace(csv)
	if csv == "" {
		return true
	}
	for _, a := range strings.Split(csv, ",") {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if strings.Contains(a, "/") {
			if _, n, err := net.ParseCIDR(a); err == nil && n.Contains(net.ParseIP(ip)) {
				return true
			}
			continue
		}
		if a == ip {
			return true
		}
	}
	return false
}

// HostOnly quita el puerto y normaliza.
func HostOnly(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}
