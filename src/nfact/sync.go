package nfact

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/secrets"
	"nestorpos_store/src/storecfg"
)

// Syncer mantiene al día el REGISTRO de la tienda que guarda nfact.
//
// La instancia es dueña de sus datos (catálogo, pedidos, pagos, apariencia,
// usuarios). De nfact sólo toma lo que decide la plataforma: el estado comercial
// (activa / suspendida / de baja), la dirección (slug) y el dominio propio. El
// nombre y la plantilla se toman de nfact SÓLO al nacer la tienda; después los
// cambia el comercio en su gestor y nfact ya no los pisa.
//
// Si nfact no responde, la tienda sigue con el último estado conocido: una caída
// de la plataforma no apaga ninguna tienda.
type Syncer struct {
	Client     *Client
	StoreID    uint
	Invalidate func() // olvida la caché del resolver tras un cambio
	OnDeleted  func() // la tienda se eliminó en nfact: la instancia se apaga
	// BranchKey: llave del conector que trae la instalación desde nfact
	// (STORE_BRANCH_KEY). La tienda la adopta si nace sin llave; con ella nfact
	// la precarga desde un respaldo del POS y, después, el POS se conecta.
	BranchKey string

	mu       sync.Mutex
	lastErr  string
	lastPull time.Time
}

// Status — para /api/v1/system/status y el asistente.
func (s *Syncer) Status() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, _ := s.tenant()
	out := map[string]any{"nfact_store_id": s.StoreID, "last_error": s.lastErr}
	if !s.lastPull.IsZero() {
		out["last_pull_at"] = s.lastPull.UTC()
	}
	out["ready"] = t != nil && t.LastPullAt != nil
	if t != nil {
		out["slug"] = t.Slug
		out["status"] = t.Status
	}
	return out
}

func (s *Syncer) tenant() (*models.Tenant, error) {
	var t models.Tenant
	if err := models.DB().Where("nfact_store_id = ?", s.StoreID).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// Tenant — la tienda de esta instancia (nil si todavía no se registra).
func (s *Syncer) Tenant() *models.Tenant {
	t, err := s.tenant()
	if err != nil {
		return nil
	}
	return t
}

// Run consulta el registro hasta que se cancele el contexto.
func (s *Syncer) Run(ctx context.Context, every time.Duration) {
	s.Once()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Once()
		}
	}
}

// Once — una consulta. Un error se registra y se reintenta en la siguiente.
func (s *Syncer) Once() {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.Client.Store()
	if err == nil {
		err = s.apply(st)
	}
	if err != nil {
		if s.lastErr != err.Error() {
			log.Printf("[nfact] %v", err)
		}
		s.lastErr = err.Error()
		if errors.Is(err, ErrUnauthorized) {
			log.Printf("[nfact] la credencial ya no sirve: otra instancia se activó para esta tienda")
		}
		if errors.Is(err, ErrStoreDeleted) && s.OnDeleted != nil {
			// Fuera del candado: OnDeleted detiene este mismo Syncer.
			go s.OnDeleted()
		}
		return
	}
	s.lastErr = ""
	s.lastPull = time.Now()
}

// apply crea la tienda la primera vez y luego sólo actualiza lo que decide la
// plataforma.
func (s *Syncer) apply(st *Store) error {
	db := models.DB()
	status, reason := models.TenantActive, ""
	if st.Status != "active" {
		// nstore sólo distingue activa/suspendida: una baja también se ve «en pausa».
		status, reason = models.TenantSuspended, st.StatusReason
	}
	var domain *string
	if d := strings.TrimSpace(st.CustomDomain); d != "" {
		domain = &d
	}
	now := time.Now().UTC()

	t, err := s.tenant()
	if errors.Is(err, gorm.ErrRecordNotFound) {
		theme := st.Theme
		if theme == "" {
			theme = storecfg.DefaultTheme
		}
		t = &models.Tenant{UUID: fmt.Sprintf("nfact-%d", st.ID), Slug: st.Slug, Name: st.Name,
			NfactStoreID: st.ID, Status: status, StatusReason: reason, CustomDomain: domain,
			MonetaryScale: money.ScaleMicro, LastPullAt: &now}
		if k := strings.TrimSpace(s.BranchKey); len(k) >= 16 {
			t.BranchKeyHash, t.BranchKeyHint = models.HashBranchKey(k), k[len(k)-4:]
		}
		c := storecfg.FallbackForTenant(t, theme)
		if sd := st.Seed; sd != nil {
			c.Catalog.DeptSource, c.Catalog.BrandSource = sd.DeptSource, sd.BrandSource
			if c.Catalog.DeptSource == "section" {
				c.Catalog.DeptSource = ""
			}
			if len(sd.StockKeys) > 0 {
				c.Catalog.StockKeys = sd.StockKeys
			}
			if sd.PriceLevel != nil && *sd.PriceLevel >= 0 && *sd.PriceLevel <= 4 {
				c.Catalog.PriceLevel = *sd.PriceLevel
			}
		}
		cfg := c.JSON()
		t.ConfigPublished, t.ConfigDraft = cfg, cfg
		if err := db.Create(t).Error; err != nil {
			return err
		}
		log.Printf("[nfact] tienda «%s» registrada en esta instancia (plantilla %s)", st.Name, theme)
		s.invalidate()
		return applySearch(t, st.Search)
	}
	if err != nil {
		return err
	}
	changed := t.Slug != st.Slug || t.Status != status || t.StatusReason != reason ||
		strings.TrimSpace(ptr(t.CustomDomain)) != strings.TrimSpace(ptr(domain))
	if err := db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
		"slug": st.Slug, "status": status, "status_reason": reason, "custom_domain": domain, "last_pull_at": now,
	}).Error; err != nil {
		return err
	}
	if changed {
		log.Printf("[nfact] registro actualizado: %s, estado %s", st.Slug, status)
		s.invalidate()
	}
	return applySearch(t, st.Search)
}

// applySearch guarda (o quita) la búsqueda avanzada que contrató la tienda. Un
// índice o una llave distintos obligan a reconstruir el índice desde cero.
func applySearch(t *models.Tenant, sv *SearchService) error {
	db := models.DB()
	if sv == nil || sv.Provider != "algolia" || sv.AppID == "" || sv.APIKey == "" || sv.Index == "" {
		if t.SearchIndex == "" {
			return nil
		}
		log.Printf("[nfact] búsqueda avanzada apagada: vuelve la búsqueda normal")
		if err := secrets.Set(t.ID, secrets.AlgoliaKey, ""); err != nil {
			return err
		}
		return db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
			"search_app_id": "", "search_index": "", "search_synced_at": nil, "search_full_at": nil,
			"search_records": 0, "search_error": ""}).Error
	}
	cur, _ := secrets.Get(t.ID, secrets.AlgoliaKey)
	if cur == sv.APIKey && t.SearchIndex == sv.Index && t.SearchAppID == sv.AppID {
		return nil
	}
	if err := secrets.Set(t.ID, secrets.AlgoliaKey, sv.APIKey); err != nil {
		return err
	}
	log.Printf("[nfact] búsqueda avanzada encendida (índice %s): se indexa el catálogo", sv.Index)
	return db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
		"search_app_id": sv.AppID, "search_index": sv.Index, "search_synced_at": nil, "search_full_at": nil, "search_error": ""}).Error
}

func ptr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (s *Syncer) invalidate() {
	if s.Invalidate != nil {
		s.Invalidate()
	}
}
