package ingest

import (
	"gorm.io/gorm"

	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/storecfg"
)

// pricing: lo necesario para calcular el precio al público de un producto.
type pricing struct {
	tenantID uint
	scale    int64
	level    int
}

func pricingFor(t *models.Tenant) pricing {
	cfg := storecfg.ForTenant(t, false)
	return pricing{tenantID: t.ID, scale: money.ResolveScale(0, t.MonetaryScale), level: cfg.Catalog.PriceLevel}
}

// RawForLevel recorre el nivel hacia atrás hasta un precio vendible, como hace el POS
// con el nivel del cliente (pos/price.level.js): nivel 3 en cero → 2 → 1 → 0.
func RawForLevel(prices [5]int64, level int) int64 {
	if level < 0 || level > 4 {
		level = 0
	}
	for l := level; l >= 0; l-- {
		if prices[l] > 0 {
			return prices[l]
		}
	}
	return 0
}

func (pc pricing) priceCents(p SyncProduct) int64 {
	raw := RawForLevel([5]int64{p.Price0, p.Price1, p.Price2, p.Price3, p.Price4}, pc.level)
	return money.UnitPriceCents(raw, pc.scale, p.MxIva, p.MxIeps, p.PricesIncludesTaxes)
}

// RecomputePrices recalcula price_cents de todo el catálogo (cambio de nivel de
// precio o de escala). La huella por fila no cambia en esos casos, así que la
// ingesta no lo haría sola.
func RecomputePrices(t *models.Tenant) error {
	pc := pricingFor(t)
	db := models.DB()
	var rows []models.Product
	db.Select("id, price0, price1, price2, price3, price4, mx_iva, mx_ieps, prices_include_taxes, price_cents").
		Where("tenant_id = ?", t.ID).Find(&rows)
	return db.Transaction(func(tx *gorm.DB) error {
		for _, p := range rows {
			raw := RawForLevel([5]int64{p.Price0, p.Price1, p.Price2, p.Price3, p.Price4}, pc.level)
			c := money.UnitPriceCents(raw, pc.scale, p.MxIva, p.MxIeps, p.PricesIncludeTaxes)
			if c != p.PriceCents {
				if err := tx.Model(&models.Product{}).Where("id = ?", p.ID).UpdateColumn("price_cents", c).Error; err != nil {
					return err
				}
			}
		}
		models.BumpContentRev(tx, t.ID)
		return nil
	})
}
