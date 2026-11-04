package main

import (
	"context"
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
	in.syncer = &nfact.Syncer{Client: nfact.NewClient(id), Media: in.media, StoreID: id.StoreID, Invalidate: in.invalidate}
	go in.syncer.Run(in.ctx, in.cfg.SyncEvery)
}

// adopt guarda la identidad recién obtenida y arranca la réplica desde cero.
func (in *instance) adopt(id *nfact.Identity) error {
	if err := id.Save(in.cfg.InstanceFile); err != nil {
		return err
	}
	// Si la carpeta traía otra tienda, deja de ser «la tienda de la instancia»; y
	// la misma tienda reactivada vuelve a copiarse completa.
	db := models.DB()
	db.Model(&models.Tenant{}).Where("nfact_store_id <> ?", id.StoreID).Update("nfact_store_id", 0)
	db.Model(&models.Tenant{}).Where("nfact_store_id = ?", id.StoreID).Update("nfact_rev", 0)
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

// progress — para el paso 3 del asistente: revisión aplicada y cuántos productos
// van copiados.
func (in *instance) progress() map[string]any {
	out := in.status()
	var n int64
	models.DB().Model(&models.Product{}).
		Where("tenant_id IN (?)", models.DB().Model(&models.Tenant{}).Select("id").Where("nfact_store_id > 0")).
		Count(&n)
	out["products"] = n
	return out
}

// setupGate — sin activar, toda página es el asistente; lo demás (estáticos, salud
// y el propio asistente) pasa. Ya activada, el asistente sólo responde su estado.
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
		}
		if in.activated() || strings.HasPrefix(p, "/static/") || p == "/healthz" || p == "/api/v1/system/status" {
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
