// Package servers arma el router HTTP del servicio.
package servers

import (
	"io/fs"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"nestorpos_store/src/admin"
	"nestorpos_store/src/config"
	"nestorpos_store/src/editor"
	"nestorpos_store/src/httpx"
	"nestorpos_store/src/ingest"
	"nestorpos_store/src/media"
	"nestorpos_store/src/storefront"
	"nestorpos_store/src/theme"
)

type Deps struct {
	Cfg      *config.Config
	Themes   *theme.Registry
	Media    *media.Store
	Resolver *storefront.Resolver
	Static   fs.FS
	Admin    *admin.Handler   // el gestor (/admin); nil = sin gestor
	Ingest   *ingest.Handlers // canal de sucursal (conector de npos); nil = sin conector
	Build    string
	Status   func() map[string]any // estado de la réplica (nil si no hay)
}

func NewRouter(d Deps) http.Handler {
	r := mux.NewRouter()
	r.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "time": time.Now().UTC()})
	}).Methods("GET")

	// Estado de la instancia: lo sondea nfact (salud y versión) con la misma forma
	// que el /api/v1/system/status del POS.
	r.HandleFunc("/api/v1/system/status", func(w http.ResponseWriter, _ *http.Request) {
		out := map[string]any{"ok": true, "product": "nstore", "build_commit": d.Build, "version": d.Build}
		if d.Status != nil {
			for k, v := range d.Status() {
				out[k] = v
			}
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	}).Methods("GET")

	// El editor visual vive en el gestor (/admin/editor, admin/editor.go). La
	// instancia es dueña de su configuración: nfact sólo la siembra al crear la
	// tienda. El /_editor viejo (liga desde Nestor POS) sigue desmontado.

	// Canal de sucursal: el conector de Nestor POS (sistema conectado) empuja el
	// catálogo y jala los pedidos con su X-Branch-Key (se genera en el gestor,
	// Conectores).
	if d.Ingest != nil {
		b := r.PathPrefix("/api/v1/branch").Subrouter()
		b.HandleFunc("/ping", d.Ingest.Auth(d.Ingest.Ping)).Methods("GET")
		b.HandleFunc("/sync/inbox", d.Ingest.Auth(d.Ingest.Inbox)).Methods("POST")
		b.HandleFunc("/receive-sync", d.Ingest.Auth(d.Ingest.ReceiveSync)).Methods("POST")
		b.HandleFunc("/sync/product-image", d.Ingest.Auth(d.Ingest.ProductImage)).Methods("POST")
		b.HandleFunc("/sync/section-image", d.Ingest.Auth(d.Ingest.SectionImage)).Methods("POST")
		b.HandleFunc("/sync/price-check-ads", d.Ingest.Auth(d.Ingest.PriceCheckAds)).Methods("POST")
		b.HandleFunc("/sync/price-check-ad-media", d.Ingest.Auth(d.Ingest.PriceCheckAdMedia)).Methods("POST")
		b.HandleFunc("/store/orders", d.Ingest.Auth(d.Ingest.PendingOrders)).Methods("GET")
		b.HandleFunc("/store/orders/ack", d.Ingest.Auth(d.Ingest.AckOrders)).Methods("POST")
		b.HandleFunc("/store/orders/status", d.Ingest.Auth(d.Ingest.OrderStatus)).Methods("POST")
		// Cualquier otra ruta /api/v1/branch/* → 404 JSON (nunca HTML: el POS lo
		// reporta como "página HTML de error" sin más detalle).
		b.PathPrefix("/").HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			httpx.WriteJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not_found"})
		})
	}

	// El gestor va ANTES de las rutas de la tienda: /admin nunca es una página.
	if d.Admin != nil {
		d.Admin.Routes(r)
	}

	staticFS, _ := fs.Sub(d.Static, "static")
	r.PathPrefix("/static/").Handler(cacheFor(30*24*time.Hour, http.StripPrefix("/static/", http.FileServer(http.FS(staticFS)))))
	r.PathPrefix("/media/").Handler(mediaHandler(d.Media.Dir))

	sf := storefront.NewServer(d.Cfg, d.Themes, d.Resolver, d.Media, editor.Check)
	sf.Vista = editor.ValidVista
	sf.Routes(r)
	r.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if t := d.Resolver.ForRequest(req); t != nil {
			sf.NotFoundFor(w, req, t)
			return
		}
		http.NotFound(w, req)
	})

	return recoverer(securityHeaders(logRequests(r)))
}

// mediaHandler sirve las imágenes (y los videos del carrusel) con nombre versionado (cache de un año) y con una
// CSP de sandbox: aunque alguien lograra subir un archivo activo, abierto directo en
// el navegador no ejecutaría nada en el origen de la tienda.
func mediaHandler(dir string) http.Handler {
	fsrv := http.StripPrefix("/media/", http.FileServer(http.Dir(dir)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "..") || strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		switch strings.ToLower(filepath.Ext(r.URL.Path)) {
		case ".jpg", ".jpeg", ".png", ".webp":
		case ".mp4": // videos del carrusel (FileServer atiende Range: Safari lo exige)
			w.Header().Set("Content-Type", "video/mp4")
		case ".webm":
			w.Header().Set("Content-Type", "video/webm")
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fsrv.ServeHTTP(w, r)
	})
}

func cacheFor(d time.Duration, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age="+itoa(int(d.Seconds())))
		h.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	csp := strings.Join([]string{
		"default-src 'self'",
		// blob: = vista previa local de lo que el comercio va a subir (carrusel del gestor).
		"img-src 'self' data: https: blob:",
		"media-src 'self' blob:",
		// Sección «Video»: YouTube sin cookies, sólo cuando el comprador lo reproduce.
		"frame-src 'self' https://www.youtube-nocookie.com",
		"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
		"font-src 'self' https://fonts.gstatic.com",
		// Analítica (sólo se carga si el comercio la configuró: static/analytics.js).
		"script-src 'self' https://www.googletagmanager.com https://connect.facebook.net",
		"connect-src 'self' https://*.google-analytics.com https://*.analytics.google.com https://www.googletagmanager.com https://www.facebook.com",
		"frame-ancestors 'self'",
		"base-uri 'self'",
		// MercadoPago: el checkout redirige allá tras el POST del formulario, y Chrome
		// aplica form-action también a las redirecciones.
		"form-action 'self' https://www.mercadopago.com.mx https://*.mercadopago.com.mx https://*.mercadopago.com https://sandbox.mercadopago.com.mx",
	}, "; ")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if !strings.HasPrefix(r.URL.Path, "/media/") {
			h.Set("Content-Security-Policy", csp)
		}
		next.ServeHTTP(w, r)
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[panic] %s %s: %v", r.Method, r.URL.Path, rec)
				if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/internal/") {
					httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "internal"})
					return
				}
				http.Error(w, "Error interno", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) { s.status = code; s.ResponseWriter.WriteHeader(code) }

// logRequests: una línea por request de API o error; las páginas y estáticos sólo
// si fallan (el ruido de cada imagen no ayuda a diagnosticar).
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		api := strings.HasPrefix(r.URL.Path, "/api/v1/branch") || strings.HasPrefix(r.URL.Path, "/internal/") || strings.HasPrefix(r.URL.Path, "/_editor/api")
		if api || sw.status >= 500 {
			log.Printf("[http] %s %s%s → %d (%s)", r.Method, r.Host, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
