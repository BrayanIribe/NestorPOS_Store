package nfact

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/textutil"
)

// Syncer replica la tienda de nfact en la base local.
//
//  1. Al arrancar sin réplica (NfactRev = 0) hace un recorrido COMPLETO: lee la
//     revisión actual de nfact ANTES de bajar nada, baja todo y se queda en esa
//     revisión. Lo que cambie mientras tanto queda después de ella y lo recoge el
//     paso incremental: nunca se pierde un cambio, a lo más se aplica dos veces
//     (idempotente).
//  2. Luego, cada SyncEvery, pide la bitácora desde su revisión y vuelve a bajar
//     sólo las entidades tocadas.
//
// Los identificadores locales llevan prefijo de entidad ("c12" categoría, "p34"
// producto) para no chocar con los sync_uuid que el modelo heredó del POS.
type Syncer struct {
	Client     *Client
	Media      *media.Store
	StoreID    uint
	Invalidate func() // olvida la caché del resolver tras aplicar cambios

	mu       sync.Mutex // un ciclo a la vez (el ticker y Poke)
	lastErr  string
	lastPull time.Time
}

// Status — para /api/v1/system/status.
func (s *Syncer) Status() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, _ := s.tenant()
	out := map[string]any{"nfact_store_id": s.StoreID, "last_error": s.lastErr}
	if !s.lastPull.IsZero() {
		out["last_pull_at"] = s.lastPull.UTC()
	}
	if t != nil {
		out["nfact_rev"] = t.NfactRev
		out["slug"] = t.Slug
		out["status"] = t.Status
	}
	return out
}

func catUUID(id uint) string  { return fmt.Sprintf("c%d", id) }
func prodUUID(id uint) string { return fmt.Sprintf("p%d", id) }

func (s *Syncer) tenant() (*models.Tenant, error) {
	var t models.Tenant
	err := models.DB().Where("nfact_store_id = ?", s.StoreID).First(&t).Error
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// Run sincroniza hasta que se cancele el contexto.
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

// Once — un ciclo. Los errores se registran y se reintenta en el siguiente: la
// tienda sigue sirviendo con lo último que tenía.
func (s *Syncer) Once() {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.cycle()
	if err != nil {
		if s.lastErr != err.Error() {
			log.Printf("[nfact] %v", err)
		}
		s.lastErr = err.Error()
		if errors.Is(err, ErrUnauthorized) {
			log.Printf("[nfact] la credencial ya no sirve: activa de nuevo con «nstore -activar <código>»")
		}
		return
	}
	s.lastErr = ""
	s.lastPull = time.Now()
}

func (s *Syncer) cycle() error {
	t, err := s.tenant()
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if t == nil || t.NfactRev == 0 {
		return s.full()
	}
	return s.incremental(t)
}

// full — recorrido completo.
func (s *Syncer) full() error {
	st, err := s.Client.Store()
	if err != nil {
		return err
	}
	t, err := s.applyStore(st)
	if err != nil {
		return err
	}
	cats, err := s.Client.Categories(nil)
	if err != nil {
		return err
	}
	if err := s.applyCategories(t, cats); err != nil {
		return err
	}
	var after uint
	total := 0
	for {
		page, more, err := s.Client.ProductsPage(after)
		if err != nil {
			return err
		}
		if err := s.applyProducts(t, page); err != nil {
			return err
		}
		total += len(page)
		if len(page) > 0 {
			after = page[len(page)-1].ID
		}
		if !more || len(page) == 0 {
			break
		}
	}
	if err := models.DB().Model(&models.Tenant{}).Where("id = ?", t.ID).
		Updates(map[string]any{"nfact_rev": st.Rev, "last_pull_at": time.Now().UTC()}).Error; err != nil {
		return err
	}
	s.invalidate(t.ID)
	log.Printf("[nfact] réplica completa de «%s»: %d categorías, %d productos, revisión %d", st.Name, len(cats), total, st.Rev)
	return nil
}

// incremental — la bitácora desde la revisión local.
func (s *Syncer) incremental(t *models.Tenant) error {
	since := t.NfactRev
	for {
		_, changes, more, err := s.Client.Changes(since)
		if err != nil {
			return err
		}
		if len(changes) == 0 {
			return nil
		}
		var storeChanged bool
		catIDs, prodIDs := map[uint]bool{}, map[uint]bool{}
		for _, c := range changes {
			switch c.Entity {
			case "config", "status":
				storeChanged = true
			case "category":
				catIDs[c.ID] = true
			case "product":
				prodIDs[c.ID] = true
			}
			// "gateway" y "order" los atiende el siguiente paso (pagos y pedidos).
		}
		if storeChanged {
			st, err := s.Client.Store()
			if err != nil {
				return err
			}
			if t, err = s.applyStore(st); err != nil {
				return err
			}
		}
		if len(catIDs) > 0 {
			cats, err := s.Client.Categories(keys(catIDs))
			if err != nil {
				return err
			}
			if err := s.applyCategories(t, cats); err != nil {
				return err
			}
		}
		ids := keys(prodIDs)
		for len(ids) > 0 {
			n := len(ids)
			if n > 400 {
				n = 400
			}
			prods, err := s.Client.ProductsByID(ids[:n])
			if err != nil {
				return err
			}
			if err := s.applyProducts(t, prods); err != nil {
				return err
			}
			ids = ids[n:]
		}
		since = changes[len(changes)-1].Rev
		if err := models.DB().Model(&models.Tenant{}).Where("id = ?", t.ID).
			Updates(map[string]any{"nfact_rev": since, "last_pull_at": time.Now().UTC()}).Error; err != nil {
			return err
		}
		s.invalidate(t.ID)
		log.Printf("[nfact] %d cambio(s) aplicados, revisión %d", len(changes), since)
		if !more {
			return nil
		}
	}
}

func keys(m map[uint]bool) []uint {
	out := make([]uint, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func (s *Syncer) invalidate(tenantID uint) {
	models.BumpContentRev(models.DB(), tenantID)
	if s.Invalidate != nil {
		s.Invalidate()
	}
}

// ── Tienda ───────────────────────────────────────────────────────────────────

// applyStore crea o actualiza el único tenant de la instancia.
func (s *Syncer) applyStore(st *Store) (*models.Tenant, error) {
	db := models.DB()
	t, err := s.tenant()
	if errors.Is(err, gorm.ErrRecordNotFound) {
		t = &models.Tenant{UUID: fmt.Sprintf("nfact-%d", st.ID), Slug: st.Slug, Name: st.Name,
			NfactStoreID: st.ID, Status: models.TenantActive, MonetaryScale: money.ScaleMicro}
		if err := db.Create(t).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	status, reason := models.TenantActive, ""
	if st.Status != "active" {
		// nstore sólo distingue activa/suspendida: una baja también se ve «en pausa».
		status, reason = models.TenantSuspended, st.StatusReason
	}
	t.Name = st.Name
	// La apariencia publicada en nfact, con la plantilla de nfact encima (se elige
	// aparte). Sin apariencia publicada: los defaults de esa plantilla.
	theme := st.Theme
	if theme == "" {
		theme = storecfg.DefaultTheme
	}
	cfg := storecfg.Parse(string(st.Config), storecfg.FallbackForTenant(t, theme))
	cfg.Theme = theme
	cfgJSON := cfg.JSON()
	var domain *string
	if d := strings.TrimSpace(st.CustomDomain); d != "" {
		domain = &d
	}
	err = db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
		"slug": st.Slug, "name": st.Name, "status": status, "status_reason": reason,
		"config_published": cfgJSON, "config_draft": cfgJSON, "config_version": st.ConfigVersion,
		"custom_domain": domain, "monetary_scale": money.ScaleMicro,
	}).Error
	if err != nil {
		return nil, err
	}
	return s.tenant()
}

// ── Catálogo ─────────────────────────────────────────────────────────────────

func uniqueDeptSlug(tx *gorm.DB, tenantID uint, base, uuid string) string {
	if base == "" {
		base = "departamento"
	}
	slug := base
	for i := 2; i < 500; i++ {
		var n int64
		tx.Model(&models.Department{}).Where("tenant_id = ? AND slug = ? AND sync_uuid <> ?", tenantID, slug, uuid).Count(&n)
		if n == 0 {
			return slug
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return base + "-" + uuid
}

// applyCategories — en la fase 1 cada categoría es un departamento (la
// jerarquía de nfact se aplana; las familias del POS no se usan).
func (s *Syncer) applyCategories(t *models.Tenant, cats []Category) error {
	return models.DB().Transaction(func(tx *gorm.DB) error {
		for _, c := range cats {
			uuid := catUUID(c.ID)
			var d models.Department
			err := tx.Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).First(&d).Error
			vals := map[string]any{"name": strings.TrimSpace(c.Name), "is_disabled": !c.Visible,
				"deleted": c.Removed, "updated_at": time.Now().UTC()}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				d = models.Department{TenantID: t.ID, SyncUUID: uuid, Slug: uniqueDeptSlug(tx, t.ID, textutil.Slugify(c.Name, 80), uuid)}
				if err := tx.Create(&d).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			if err := tx.Model(&models.Department{}).Where("id = ?", d.ID).Updates(vals).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

const stockLocationKey = "nfact"

func productSlug(name, uuid string) string {
	sum := sha1.Sum([]byte(uuid))
	return textutil.Slugify(name, 90) + "-" + hex.EncodeToString(sum[:])[:8]
}

// applyProducts — escribe los productos y baja las fotos que cambiaron.
func (s *Syncer) applyProducts(t *models.Tenant, prods []Product) error {
	if len(prods) == 0 {
		return nil
	}
	db := models.DB()
	err := db.Transaction(func(tx *gorm.DB) error {
		for _, p := range prods {
			uuid := prodUUID(p.ID)
			dept := ""
			if p.CategoryID != nil {
				dept = catUUID(*p.CategoryID)
			}
			// Sin control de existencias en nfact, la tienda no pone tope: se anota
			// una existencia que nunca se agota. Con control, la de nfact.
			available := int64(1_000_000_000) * money.ScaleMicro
			stockJSON := ""
			if p.TrackStock {
				available = p.StockMx
				b, _ := json.Marshal(map[string]int64{stockLocationKey: p.StockMx})
				stockJSON = string(b)
			}
			desc := p.Description
			if len(desc) > 400 {
				desc = desc[:400]
			}
			vals := map[string]any{
				"name": strings.TrimSpace(p.Name), "description": p.Description, "barcode": p.Barcode,
				"altern_code": p.SKU, "department_uuid": dept, "family_uuid": "", "subfamily_uuid": "",
				"mx_iva": p.IvaMx, "mx_ieps": p.IepsMx, "prices_include_taxes": false,
				"price0": p.PriceMx, "price1": 0, "price2": 0, "price3": 0, "price4": 0,
				"is_bulk": p.IsBulk, "is_hidden": !p.Published, "deleted": !p.Active, "unit_code": p.Unit,
				"search_text": textutil.Fold(strings.Join([]string{p.Name, p.Barcode, p.SKU, desc}, " ")),
				"price_cents": money.UnitPriceCents(p.PriceMx, money.ScaleMicro, p.IvaMx, p.IepsMx, false),
				"stock_json":  stockJSON, "stock_total": available, "available": available,
				"missing_snapshots": 0, "updated_at": time.Now().UTC(),
			}
			var row models.Product
			err := tx.Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).First(&row).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				row = models.Product{TenantID: t.ID, SyncUUID: uuid, Slug: productSlug(p.Name, uuid)}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			if err := tx.Model(&models.Product{}).Where("id = ?", row.ID).Updates(vals).Error; err != nil {
				return err
			}
		}
		return s.ensureStockLocation(tx, t, prods)
	})
	if err != nil {
		return err
	}
	for _, p := range prods {
		if err := s.applyImage(t, p); err != nil {
			if errors.Is(err, ErrUnauthorized) {
				return err
			}
			// Una foto que no baja no detiene el catálogo: queda sin foto y se
			// reintenta cuando el producto vuelva a cambiar.
			log.Printf("[nfact] foto del producto %d: %v", p.ID, err)
		}
	}
	return nil
}

// ensureStockLocation — el sitio sólo respeta existencias si hay al menos una
// ubicación. Se crea la primera vez que un producto llega con control.
func (s *Syncer) ensureStockLocation(tx *gorm.DB, t *models.Tenant, prods []Product) error {
	tracks := false
	for _, p := range prods {
		if p.TrackStock {
			tracks = true
			break
		}
	}
	if !tracks {
		return nil
	}
	var n int64
	tx.Model(&models.StockLocation{}).Where("tenant_id = ? AND `key` = ?", t.ID, stockLocationKey).Count(&n)
	if n > 0 {
		return nil
	}
	now := time.Now().UTC()
	return tx.Create(&models.StockLocation{TenantID: t.ID, Key: stockLocationKey, Name: "Existencia",
		Label: "Existencia", IsLocal: true, SyncedAt: &now}).Error
}

// applyImage — la tienda muestra UNA foto por producto: la primera de nfact. Se
// baja sólo si su hash cambió (nfact y nstore hashean el original igual: sha256).
func (s *Syncer) applyImage(t *models.Tenant, p Product) error {
	db := models.DB()
	uuid := prodUUID(p.ID)
	var cur models.ProductImage
	found := db.Where("tenant_id = ? AND product_uuid = ?", t.ID, uuid).First(&cur).Error == nil

	if len(p.Images) == 0 {
		if !found {
			return nil
		}
		if s.Media != nil {
			s.Media.DeleteProductImage(t.UUID, uuid, cur.Version)
		}
		db.Delete(&cur)
		return db.Model(&models.Product{}).Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).
			Updates(map[string]any{"has_image": false, "image_version": 0}).Error
	}
	first := p.Images[0]
	for _, im := range p.Images[1:] {
		if im.Position < first.Position {
			first = im
		}
	}
	if found && cur.ContentHash == first.Hash {
		return nil
	}
	data, err := s.Client.ImageBytes(first.ID)
	if err != nil {
		return err
	}
	version := time.Now().UnixMilli()
	var w, h int
	if s.Media != nil {
		if w, h, err = s.Media.SaveProductImage(t.UUID, uuid, version, data); err != nil {
			return err
		}
	}
	ext := strings.TrimPrefix(first.ContentType, "image/")
	row := models.ProductImage{TenantID: t.ID, ProductUUID: uuid, Ext: ext, ContentHash: media.Hash(data), Width: w, Height: h, Version: version}
	if found {
		row.ID = cur.ID
		err = db.Save(&row).Error
	} else {
		err = db.Create(&row).Error
	}
	if err != nil {
		return err
	}
	if found && s.Media != nil && cur.Version != version {
		s.Media.DeleteProductImage(t.UUID, uuid, cur.Version)
	}
	return db.Model(&models.Product{}).Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).
		Updates(map[string]any{"has_image": true, "image_version": version}).Error
}
