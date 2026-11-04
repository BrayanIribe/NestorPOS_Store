package models

import (
	"time"

	"gorm.io/gorm"
)

// Reseñas de producto. SÓLO de compradores verificados: cada una nace de un
// renglón de un pedido ENTREGADO de esta tienda (OrderID + ProductUUID, únicos).
// El comercio modera (publica u oculta), pero no edita el texto ni la calificación,
// y no hay forma de crear una sin pedido: las estrellas que ve Google son reales.
const (
	ReviewPending   = "pending"
	ReviewPublished = "published"
	ReviewHidden    = "hidden"
)

type Review struct {
	ID          uint   `gorm:"primaryKey"`
	TenantID    uint   `gorm:"index:ix_review_prod,priority:1;uniqueIndex:ux_review_order,priority:1"`
	ProductUUID string `gorm:"size:64;index:ix_review_prod,priority:2;uniqueIndex:ux_review_order,priority:3"`
	OrderID     uint   `gorm:"uniqueIndex:ux_review_order,priority:2"`
	Rating      int    `gorm:"not null"` // 1 a 5
	Body        string `gorm:"type:text"`
	AuthorName  string `gorm:"size:80"` // como lo quiso firmar el comprador
	Status      string `gorm:"size:12;index"`
	ModeratedBy string `gorm:"size:160"`
	CreatedAt   time.Time
	PublishedAt *time.Time
	UpdatedAt   time.Time
}

// RecountRating deja en el producto el conteo y la suma de las reseñas PUBLICADAS.
func RecountRating(tx *gorm.DB, tenantID uint, productUUID string) error {
	var agg struct {
		N   int64
		Sum int64
	}
	if err := tx.Model(&Review{}).Select("COUNT(*) AS n, COALESCE(SUM(rating), 0) AS sum").
		Where("tenant_id = ? AND product_uuid = ? AND status = ?", tenantID, productUUID, ReviewPublished).Scan(&agg).Error; err != nil {
		return err
	}
	return tx.Model(&Product{}).Where("tenant_id = ? AND sync_uuid = ?", tenantID, productUUID).
		Updates(map[string]any{"rating_count": agg.N, "rating_sum": agg.Sum}).Error
}

// SearchUsage — búsquedas atendidas por Algolia, por día. Es la base para cobrar
// el servicio por consumo (se reportará a nfact).
type SearchUsage struct {
	ID       uint   `gorm:"primaryKey"`
	TenantID uint   `gorm:"uniqueIndex:ux_search_usage,priority:1"`
	Day      string `gorm:"size:10;uniqueIndex:ux_search_usage,priority:2"` // YYYY-MM-DD (hora de México)
	Queries  int64  `gorm:"not null;default:0"`
}
