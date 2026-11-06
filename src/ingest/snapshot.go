package ingest

import (
	"encoding/json"
	"log"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/storecfg"
)

// missingUnpublishAfter: un producto que falta en N snapshots seguidos deja de
// mostrarse (NO se borra). Nunca se borra por ausencia: un snapshot truncado —una
// categoría apagada por error— vaciaría la tienda.
const missingUnpublishAfter = 3

// ApplySnapshot aplica el snapshot completo en el orden obligatorio del contrato
// (branding → familias → subfamilias → departamentos → productos → ofertas →
// existencias) y devuelve las estadísticas por catálogo.
func (a *Applier) ApplySnapshot(t *models.Tenant, p *BranchSyncPayload) (*SyncResponse, error) {
	unlock := lockTenant(t.ID)
	defer unlock()

	resp := &SyncResponse{Ok: true, ConflictsBarcode: []string{}}
	stat := func(name string, total, synced, unchanged int, err error) {
		s := SyncCatalogStat{Catalog: name, Total: total, Synced: synced, Unchanged: unchanged}
		if err != nil {
			s.Errors = 1
			resp.Ok = false
			log.Printf("[ingest] tenant %s: %s: %v", t.Slug, name, err)
		}
		resp.Stats = append(resp.Stats, s)
	}
	db := models.DB()

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := a.applyBusiness(tx, t, p); err != nil {
			return err
		}
		s, u, err := a.upsertFamilies(tx, t.ID, "families", p.ProductFamilies)
		stat("product_families", len(p.ProductFamilies), s, u, err)
		s, u, err = a.upsertFamilies(tx, t.ID, "subfamilies", p.ProductSubfamilies)
		stat("product_subfamilies", len(p.ProductSubfamilies), s, u, err)
		s, u, err = a.upsertSections(tx, t.ID, p.ProductSections)
		stat("product_sections", len(p.ProductSections), s, u, err)

		if len(p.Products) > 0 {
			ex, err := loadExisting(tx, "products", t.ID, nil)
			if err != nil {
				return err
			}
			s, u, err = a.upsertProducts(tx, pricingFor(t), p.Products, ex)
			stat("products", len(p.Products), s, u, err)
			if err == nil {
				err = markMissing(tx, t.ID, p.Products, ex)
			}
			if err != nil {
				return err
			}
		}
		if len(p.Offers) > 0 {
			s, u, err = a.upsertOffers(tx, t.ID, p.Offers)
			stat("offers", len(p.Offers), s, u, err)
		}
		if len(p.SalesRanking) > 0 {
			n, err := applySalesRanking(tx, t.ID, p.SalesRanking)
			stat("sales_ranking", len(p.SalesRanking), n, len(p.SalesRanking)-n, err)
		}
		if p.StockLocations != nil || p.StockItems != nil {
			changed, err := applyStockPhoto(tx, t, p.StockLocations, p.StockItems)
			stat("stocks", len(p.StockItems), len(p.StockItems), max(0, len(p.StockItems)-changed), err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Escala: se resuelve y se vigila, pero NO se autocorrige (ver money.SuspectScale).
	scale := money.ResolveScale(p.MonetaryScale, t.MonetaryScale)
	prices := make([]int64, 0, len(p.Products))
	for _, pr := range p.Products {
		prices = append(prices, pr.Price0)
	}
	suspect := money.SuspectScale(prices, scale)
	if suspect && !t.ScaleSuspect {
		log.Printf("[ingest] tenant %s: la escala %d da precios sospechosos (¿POS anterior a migrate.v2?)", t.Slug, scale)
	}
	now := time.Now().UTC()
	statsJSON, _ := json.Marshal(resp.Stats)
	db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
		"last_snapshot_at": now, "last_snapshot_stats": string(statsJSON), "scale_suspect": suspect,
	})
	RecountDepartments(t.ID)
	models.BumpContentRev(db, t.ID)
	return resp, nil
}

// markMissing lleva la cuenta de productos que no vinieron en el snapshot. Sólo
// escribe las filas cuyo contador cambia (casi ninguna en una ronda normal).
func markMissing(tx *gorm.DB, tenantID uint, items []SyncProduct, ex map[string]existingRow) error {
	present := make(map[string]bool, len(items))
	for _, p := range items {
		present[p.SyncUUID] = true
	}
	var missing []uint
	for uuid, row := range ex {
		if !present[uuid] {
			missing = append(missing, row.ID)
		}
	}
	for i := 0; i < len(missing); i += 500 {
		j := min(i+500, len(missing))
		if err := tx.Model(&models.Product{}).Where("id IN ? AND deleted = ?", missing[i:j], false).
			UpdateColumn("missing_snapshots", gorm.Expr("missing_snapshots + 1")).Error; err != nil {
			return err
		}
	}
	return nil
}

// applyStockPhoto: el bloque de existencias del snapshot es una FOTO COMPLETA. Un
// producto ausente de stock_items tiene cero en todas partes; fusionarlo con la foto
// anterior dejaría un producto agotado con su último valor positivo para siempre.
func applyStockPhoto(tx *gorm.DB, t *models.Tenant, locs []SyncStockLocation, items []SyncProductStock) (changed int, err error) {
	now := time.Now().UTC()
	locMap := map[string]SyncStockLocation{}
	for _, l := range locs {
		if l.Key == "" {
			continue
		}
		locMap[l.Key] = l
		row := models.StockLocation{}
		found := tx.Where("tenant_id = ? AND `key` = ?", t.ID, l.Key).First(&row).Error == nil
		row.TenantID, row.Key, row.Name, row.SystemName, row.Label = t.ID, l.Key, l.Name, l.SystemName, l.Label
		row.IsLocal, row.Stale, row.SyncedAt, row.UpdatedAt = l.IsLocal, l.Stale, l.SyncedAt, now
		if found {
			err = tx.Save(&row).Error
		} else {
			err = tx.Create(&row).Error
		}
		if err != nil {
			return 0, err
		}
	}
	cfg := storecfg.ForTenant(t, false)
	keys := surtibleKeys(cfg.Catalog.StockKeys, locMap)

	type cur struct {
		ID        uint
		SyncUUID  string
		StockJSON string
		Available int64
		Reserved  int64
	}
	var rows []cur
	if err := tx.Model(&models.Product{}).Select("id, sync_uuid, stock_json, available, reserved").
		Where("tenant_id = ? AND (stock_json <> '' OR available <> 0 OR stock_total <> 0 OR reserved <> 0)", t.ID).Scan(&rows).Error; err != nil {
		return 0, err
	}
	had := make(map[string]cur, len(rows))
	for _, r := range rows {
		had[r.SyncUUID] = r
	}
	seen := map[string]bool{}
	for _, it := range items {
		if it.ProductSyncUUID == "" {
			continue
		}
		seen[it.ProductSyncUUID] = true
		b, _ := json.Marshal(it.Values)
		avail := availableFrom(it.Values, keys, locMap) - had[it.ProductSyncUUID].Reserved
		if h, ok := had[it.ProductSyncUUID]; ok && h.StockJSON == string(b) && h.Available == avail {
			continue
		}
		changed++
		if err := tx.Model(&models.Product{}).Where("tenant_id = ? AND sync_uuid = ?", t.ID, it.ProductSyncUUID).
			Updates(map[string]any{"stock_json": string(b), "stock_total": it.Total, "available": avail}).Error; err != nil {
			return changed, err
		}
	}
	for uuid, r := range had {
		if seen[uuid] {
			continue
		}
		changed++
		if err := tx.Model(&models.Product{}).Where("id = ?", r.ID).
			Updates(map[string]any{"stock_json": "", "stock_total": 0, "available": -r.Reserved}).Error; err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// surtibleKeys: las ubicaciones que el comercio eligió; si no eligió, todos los
// almacenes LOCALES de la matriz (nunca otras sucursales por omisión).
func surtibleKeys(chosen []string, locs map[string]SyncStockLocation) map[string]bool {
	out := map[string]bool{}
	for _, k := range chosen {
		out[k] = true
	}
	if len(out) == 0 {
		for k, l := range locs {
			if l.IsLocal {
				out[k] = true
			}
		}
	}
	return out
}

// availableFrom suma las ubicaciones surtibles. Una remota con dato viejo (stale)
// cuenta como cero: mejor "agotado" que vender lo que no hay.
func availableFrom(values map[string]int64, keys map[string]bool, locs map[string]SyncStockLocation) int64 {
	var sum int64
	for k, v := range values {
		if !keys[k] {
			continue
		}
		if l, ok := locs[k]; ok && l.Stale {
			continue
		}
		if v > 0 {
			sum += v
		}
	}
	return sum
}

// RecomputeAvailable recalcula el disponible de todo el catálogo con la
// configuración vigente (al publicar un cambio de ubicaciones surtibles).
func RecomputeAvailable(t *models.Tenant) error {
	db := models.DB()
	var locRows []models.StockLocation
	db.Where("tenant_id = ?", t.ID).Find(&locRows)
	locMap := map[string]SyncStockLocation{}
	for _, l := range locRows {
		locMap[l.Key] = SyncStockLocation{Key: l.Key, IsLocal: l.IsLocal, Stale: l.Stale}
	}
	cfg := storecfg.ForTenant(t, false)
	keys := surtibleKeys(cfg.Catalog.StockKeys, locMap)
	type row struct {
		ID        uint
		StockJSON string
		Available int64
		Reserved  int64
	}
	var rows []row
	db.Model(&models.Product{}).Select("id, stock_json, available, reserved").Where("tenant_id = ? AND stock_json <> ''", t.ID).Scan(&rows)
	return db.Transaction(func(tx *gorm.DB) error {
		for _, r := range rows {
			var values map[string]int64
			_ = json.Unmarshal([]byte(r.StockJSON), &values)
			if avail := availableFrom(values, keys, locMap) - r.Reserved; avail != r.Available {
				if err := tx.Model(&models.Product{}).Where("id = ?", r.ID).UpdateColumn("available", avail).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// RecountDepartments aplica la regla de publicación de los productos de npos y
// actualiza el conteo por departamento (el menú oculta los vacíos).
func RecountDepartments(tenantID uint) {
	db := models.DB()
	if err := ProjectClasses(db, tenantID); err != nil {
		log.Printf("[ingest] tenant %d: clasificaciones: %v", tenantID, err)
	}
	_ = models.ApplyNposPublishRule(db, tenantID)
	_ = models.RecountDepartments(db, tenantID)
}

// ProjectClasses: departamentos, categorías y marca según lo elegido en
// Conectores (storecfg.Catalog.DeptSource / BrandSource).
func ProjectClasses(tx *gorm.DB, tenantID uint) error {
	var t models.Tenant
	if err := tx.First(&t, tenantID).Error; err != nil {
		return err
	}
	cfg := storecfg.ForTenant(&t, false)
	return tx.Transaction(func(tx *gorm.DB) error {
		return models.ProjectPosClasses(tx, tenantID, cfg.Catalog.DeptSource, cfg.Catalog.BrandSource)
	})
}

// MissingUnpublishAfter se exporta para el catálogo público.
func MissingUnpublishAfter() int { return missingUnpublishAfter }

// applySalesRanking: sube sold_units de los productos del POS a lo vendido en caja
// (MAX: las ventas de la propia tienda que ya sumó no se pierden).
func applySalesRanking(tx *gorm.DB, tenantID uint, rows []SyncSalesRank) (int, error) {
	n := 0
	for _, r := range rows {
		if r.ProductSyncUUID == "" || r.Units <= 0 {
			continue
		}
		res := tx.Exec(`UPDATE products SET sold_units = MAX(IFNULL(sold_units,0), ?) WHERE tenant_id = ? AND sync_uuid = ? AND source = 'npos'`,
			r.Units, tenantID, r.ProductSyncUUID)
		if res.Error != nil {
			return n, res.Error
		}
		n += int(res.RowsAffected)
	}
	return n, nil
}
