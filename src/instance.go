package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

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
	in.syncer = &nfact.Syncer{Client: nfact.NewClient(id), StoreID: id.StoreID, Invalidate: in.invalidate}
	go in.syncer.Run(in.ctx, in.cfg.SyncEvery)
}

// adopt guarda la identidad recién obtenida y arranca la réplica desde cero.
func (in *instance) adopt(id *nfact.Identity) error {
	if err := id.Save(in.cfg.InstanceFile); err != nil {
		return err
	}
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
		case p == "/_setup/cuenta" && r.Method == http.MethodPost:
			wz.Account(w, r)
			return
		}
		always := strings.HasPrefix(p, "/static/") || p == "/healthz" || p == "/api/v1/system/status"
		if always || (in.activated() && (!in.needsAdmin() || p == "/admin" || strings.HasPrefix(p, "/admin/"))) {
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
