package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nestorpos_store/src/config"
	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/nfact"
	"nestorpos_store/src/setup"
)

// instance — el estado de la instancia ante nfact: sin activar (asistente) o
// activada (réplica corriendo). Pasa de una a otra en caliente.
type instance struct {
	cfg        *config.Config
	media      *media.Store
	invalidate func()
	ctx        context.Context

	mu     sync.RWMutex
	syncer *nfact.Syncer
	stop   context.CancelFunc // detiene la consulta del registro
}

// deletedMarker — existe si la tienda de esta instancia se eliminó en nfact:
// sobrevive reinicios y apaga el sitio hasta que se active otra tienda.
func (in *instance) deletedMarker() string {
	return filepath.Join(filepath.Dir(in.cfg.InstanceFile), "tienda-eliminada")
}

func (in *instance) deleted() bool {
	_, err := os.Stat(in.deletedMarker())
	return err == nil
}

// onDeleted — nfact dijo que la tienda se eliminó: se detiene la consulta, se
// borra la credencial (ya no sirve) y queda la marca. Los datos locales se quedan.
func (in *instance) onDeleted() {
	in.mu.Lock()
	if in.stop != nil {
		in.stop()
	}
	in.syncer, in.stop = nil, nil
	in.mu.Unlock()
	_ = os.WriteFile(in.deletedMarker(), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	_ = os.Remove(in.cfg.InstanceFile)
	models.DB().Model(&models.Tenant{}).Where("nfact_store_id > 0").
		Updates(map[string]any{"status": models.TenantSuspended, "status_reason": "Tienda eliminada", "nfact_store_id": 0})
	if in.invalidate != nil {
		in.invalidate()
	}
	log.Printf("[nfact] la tienda fue ELIMINADA en nfact: el sitio queda apagado. Para usar esta instancia con otra tienda abre /instalar")
}

func (in *instance) activated() bool {
	in.mu.RLock()
	defer in.mu.RUnlock()
	return in.syncer != nil
}

// start arranca la réplica con una identidad ya guardada.
func (in *instance) start(id *nfact.Identity) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.syncer != nil {
		return
	}
	ctx, stop := context.WithCancel(in.ctx)
	in.syncer = &nfact.Syncer{Client: nfact.NewClient(id), StoreID: id.StoreID, Invalidate: in.invalidate, OnDeleted: in.onDeleted,
		BranchKey: os.Getenv("STORE_BRANCH_KEY")}
	in.stop = stop
	go in.syncer.Run(ctx, in.cfg.SyncEvery)
}

// adopt guarda la identidad recién obtenida y arranca la réplica desde cero.
func (in *instance) adopt(id *nfact.Identity) error {
	if err := id.Save(in.cfg.InstanceFile); err != nil {
		return err
	}
	_ = os.Remove(in.deletedMarker()) // otra tienda: el sitio vuelve a encender
	// Si la carpeta traía otra tienda, deja de ser «la tienda de la instancia». La
	// misma tienda reactivada (instancia reinstalada) conserva sus datos.
	models.DB().Model(&models.Tenant{}).Where("nfact_store_id <> ?", id.StoreID).Update("nfact_store_id", 0)
	if in.invalidate != nil {
		in.invalidate()
	}
	in.start(id)
	return nil
}

// activate — activación desatendida (código en el entorno).
func (in *instance) activate(nfactURL, code, urlBase string) error {
	id, _, err := nfact.Activate(nfactURL, code, urlBase)
	if err != nil {
		return err
	}
	return in.adopt(id)
}

func (in *instance) status() map[string]any {
	in.mu.RLock()
	s := in.syncer
	in.mu.RUnlock()
	if s == nil {
		return map[string]any{"activated": false}
	}
	out := s.Status()
	out["activated"] = true
	return out
}

// client — el cliente de nfact de la instancia (nil si no está activada).
func (in *instance) client() *nfact.Client {
	in.mu.RLock()
	defer in.mu.RUnlock()
	if in.syncer == nil {
		return nil
	}
	return in.syncer.Client
}

// progress — para el asistente: ¿ya quedó registrada la tienda?
func (in *instance) progress() map[string]any { return in.status() }

// ensureTenant — la tienda registrada; si la primera consulta aún no corre, la
// hace en este momento.
func (in *instance) ensureTenant() (*models.Tenant, error) {
	if t := models.InstanceTenant(); t != nil {
		return t, nil
	}
	in.mu.RLock()
	s := in.syncer
	in.mu.RUnlock()
	if s == nil {
		return nil, errors.New("sin activar")
	}
	s.Once()
	if t := models.InstanceTenant(); t != nil {
		return t, nil
	}
	return nil, errors.New("la tienda todavía no se registra")
}

// needsAdmin — activada, pero sin superadministrador.
func (in *instance) needsAdmin() bool {
	t := models.InstanceTenant()
	return t == nil || models.CountSuperadmins(t.ID) == 0
}

// verifyAccess — canjea un código de acceso en nfact (nil si no está activada).
func (in *instance) verifyAccess(code string) error {
	in.mu.RLock()
	s := in.syncer
	in.mu.RUnlock()
	if s == nil {
		return errors.New("sin activar")
	}
	return s.Client.VerifyAccess(code)
}

// verifyEntry — canjea en nfact el boleto de «Administrar tienda».
func (in *instance) verifyEntry(ticket string) (string, string, error) {
	in.mu.RLock()
	s := in.syncer
	in.mu.RUnlock()
	if s == nil {
		return "", "", errors.New("sin activar")
	}
	return s.Client.VerifyEntry(ticket)
}

// nfactKey — SHA-256 hex de la credencial: lo único que nfact guarda de ella, y
// con lo que firma lo que le pide a la instancia.
func (in *instance) nfactKey() string {
	in.mu.RLock()
	s := in.syncer
	in.mu.RUnlock()
	if s == nil || s.Client.Token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(s.Client.Token))
	return hex.EncodeToString(sum[:])
}

// setupGate — tres estados:
//
//   - sin activar: toda página es el asistente;
//   - activada sin superadmin: el asistente (paso «Crea tu cuenta») salvo /admin,
//     donde funcionan entrar y recuperar (código de acceso de nfact);
//   - lista: tienda y gestor.
//
// Estáticos, salud y el propio asistente pasan siempre.
func setupGate(in *instance, wz *setup.Wizard, shop http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/_setup/estado":
			wz.Status(w, r)
			return
		case p == "/_setup/activar" && r.Method == http.MethodPost:
			wz.Activate(w, r)
			return
		case p == "/_setup/account" && r.Method == http.MethodPost:
			wz.Account(w, r)
			return
		}
		always := strings.HasPrefix(p, "/static/") || p == "/healthz" || p == "/api/v1/system/status"
		// Tienda eliminada en nfact: todo apagado; el asistente sólo en /instalar.
		if !always && !in.activated() && in.deleted() {
			if p == "/instalar" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
				wz.Page(w, r)
				return
			}
			unavailable(w)
			return
		}
		branch := strings.HasPrefix(p, "/api/v1/branch/")
		// Instalada desde nfact (tiendas en la nube): nace pública y el dueño crea
		// su cuenta con la invitación (código de acceso en /admin/forgot-password),
		// así que no se muestra el asistente aunque aún no haya superadmin.
		openEarly := os.Getenv("STORE_OPEN_WITHOUT_ADMIN") == "1"
		if always || (in.activated() && (branch || openEarly || !in.needsAdmin() || p == "/admin" || strings.HasPrefix(p, "/admin/"))) {
			shop.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Tienda en preparación", http.StatusServiceUnavailable)
			return
		}
		wz.Page(w, r)
	})
}

// unavailable — la página de una tienda eliminada.
func unavailable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.WriteHeader(http.StatusGone)
	_, _ = w.Write([]byte(`<!doctype html><html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>Tienda no disponible</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f4f6fa;color:#1b2230;font:15px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}main{max-width:420px;text-align:center}h1{font-size:22px;margin:0 0 8px}p{color:#5b6475;margin:0}</style></head><body><main><h1>Esta tienda ya no está disponible</h1><p>La tienda en línea que buscas fue dada de baja.</p></main></body></html>`))
}
