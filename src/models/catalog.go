package models

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// Department = product_section del POS ("departamento").
type Department struct {
	ID          uint   `gorm:"primaryKey"`
	TenantID    uint   `gorm:"uniqueIndex:ux_dept_uuid,priority:1;uniqueIndex:ux_dept_slug,priority:1"`
	SyncUUID    string `gorm:"size:64;uniqueIndex:ux_dept_uuid,priority:2"`
	Slug        string `gorm:"size:120;uniqueIndex:ux_dept_slug,priority:2"`
	Name        string `gorm:"size:160"`
	Description string `gorm:"type:text"`
	IsDisabled  bool
	Deleted     bool
	RowHash     string `gorm:"size:64"`
	// ImageURL lo sube el comercio desde el editor. El POS tiene imagen por
	// departamento pero NO la replica (SyncProductSection no la lleva).
	ImageURL     string `gorm:"size:255"`
	ProductCount int
	UpdatedAt    time.Time
}

// Family / Subfamily: en el POS son planas (la subfamilia no apunta a su familia),
// así que en la tienda se usan como facetas de filtro, no como árbol.
type Family struct {
	ID       uint   `gorm:"primaryKey"`
	TenantID uint   `gorm:"uniqueIndex:ux_fam_uuid,priority:1"`
	SyncUUID string `gorm:"size:64;uniqueIndex:ux_fam_uuid,priority:2"`
	// DepartmentUUID: el departamento al que pertenece en el gestor (Departamento ›
	// Familia). Vacía = suelta (las del POS no traen padre).
	DepartmentUUID string `gorm:"size:64;index"`
	Name           string `gorm:"size:160"`
	IsDisabled     bool
	Deleted        bool
	RowHash        string `gorm:"size:64"`
	UpdatedAt      time.Time
}

type Subfamily struct {
	ID         uint   `gorm:"primaryKey"`
	TenantID   uint   `gorm:"uniqueIndex:ux_subfam_uuid,priority:1"`
	SyncUUID   string `gorm:"size:64;uniqueIndex:ux_subfam_uuid,priority:2"`
	Name       string `gorm:"size:160"`
	IsDisabled bool
	Deleted    bool
	RowHash    string `gorm:"size:64"`
	UpdatedAt  time.Time
}

// Product es la copia del producto del POS más lo que la tienda calcula.
//
// El costo (cost/cost_info) NO se persiste: viaja en el payload porque el canal es el
// de una sucursal, pero es margen interno. La forma más segura de no exponerlo en
// ninguna superficie pública es no tenerlo.
type Product struct {
	ID           uint   `gorm:"primaryKey"`
	TenantID     uint   `gorm:"uniqueIndex:ux_prod_uuid,priority:1;uniqueIndex:ux_prod_slug,priority:1;index:ix_prod_dept,priority:1"`
	SyncUUID     string `gorm:"size:64;uniqueIndex:ux_prod_uuid,priority:2"`
	Slug         string `gorm:"size:190;uniqueIndex:ux_prod_slug,priority:2"`
	Name         string `gorm:"size:255"`
	Description  string `gorm:"type:text"`
	Barcode      string `gorm:"size:64;index"`
	AlternCode   string `gorm:"size:64"`
	SupplierCode string `gorm:"size:64"`

	DepartmentUUID string `gorm:"size:64;index:ix_prod_dept,priority:2"`
	FamilyUUID     string `gorm:"size:64"`
	SubfamilyUUID  string `gorm:"size:64"`
	// Clasificaciones crudas de npos (ver posclass.go). DepartmentUUID y
	// FamilyUUID de un producto de npos salen de aquí según lo que eligió el
	// comercio en Conectores; PosBrand, si eligió una clasificación como marca.
	PosSectionUUID   string `gorm:"size:64;default:''"`
	PosFamilyUUID    string `gorm:"size:64;default:''"`
	PosSubfamilyUUID string `gorm:"size:64;default:''"`
	PosBrand         string `gorm:"size:160;default:''"`

	// Tasas como las guarda el POS: porcentaje × 10 000 (160000 = 16 %).
	MxIva              int64
	MxIeps             int64
	PricesIncludeTaxes bool
	// Precios crudos en la escala del POS (ver Tenant.MonetaryScale).
	Price0, Price1, Price2, Price3, Price4 int64
	PriceQty1, PriceQty2, PriceQty3        int64
	// PriceCents: precio al público (nivel elegido + impuestos, sin ofertas) ya en
	// centavos. Existe para ordenar y filtrar por precio en SQL; lo recalculan la
	// ingesta y la publicación de un cambio de nivel de precio.
	PriceCents int64 `gorm:"index"`
	IsBulk     bool
	IsHidden   bool
	// Featured: destacado por el comercio (aparece primero en la portada).
	Featured bool
	// Brand: marca (dato de la web; el conector de npos no la pisa).
	Brand string `gorm:"size:120;index"`
	// Source: "manual" (capturado en el gestor) o "npos" (conector). De un
	// producto de npos el comercio sólo cambia lo de la web: publicar, destacar,
	// fotos, descripción y marca; lo demás lo manda la caja.
	Source string `gorm:"size:16;default:manual;index"`
	// StockTracked: el producto controla existencia (Available); sin control se
	// vende sin tope.
	StockTracked bool
	// PosHidden: el producto está oculto EN LA CAJA (bandera de npos). IsHidden es
	// la visibilidad en la TIENDA, que para productos de npos sigue la regla de
	// ApplyNposPublishRule mientras el comercio no decida (PublishLocked).
	PosHidden     bool
	PublishLocked bool
	Deleted       bool
	UnitCode      string `gorm:"size:16"`

	RowHash    string `gorm:"size:64"`
	SearchText string `gorm:"type:text"`

	HasImage     bool
	ImageVersion int64

	// Existencias: foto completa por ubicación (JSON llave→cantidad, escala del POS)
	// y el disponible ya calculado con las ubicaciones surtibles de la tienda.
	StockJSON  string `gorm:"type:text"`
	StockTotal int64
	Available  int64
	// Reserved: apartado por pedidos pagados de la tienda que la caja todavía no
	// registra (sólo productos de npos). Available ya lo tiene restado.
	Reserved int64 `gorm:"not null;default:0"`

	// Convergencia del snapshot: nunca se borra por ausencia; se cuenta.
	LastSeenAt       *time.Time
	MissingSnapshots int

	// Popularidad propia de la tienda (pedidos). Alimenta "Más vendidos" mientras el
	// POS no mande su ranking.
	SoldUnits int64

	// Reseñas PUBLICADAS (ver Review / RecountRating).
	RatingCount int64 `gorm:"not null;default:0"`
	RatingSum   int64 `gorm:"not null;default:0"`

	CreatedAt time.Time
	UpdatedAt time.Time
}

// ProductImage — una foto de la galería del producto. La de menor Position es la
// principal (Product.HasImage/ImageVersion la reflejan). Version identifica los
// archivos en el almacén de medios.
type ProductImage struct {
	ID          uint   `gorm:"primaryKey"`
	TenantID    uint   `gorm:"index:ix_img_prod,priority:1"`
	ProductUUID string `gorm:"size:64;index:ix_img_prod,priority:2"`
	Ext         string `gorm:"size:8"`
	ContentHash string `gorm:"size:64"`
	Width       int
	Height      int
	Version     int64
	Position    int
	// FromSource: la mandó la caja (conector npos). Es la única que el conector
	// reemplaza o borra; las que sube el comercio en el gestor no las toca.
	FromSource bool
	UpdatedAt  time.Time
}

// StockLocation: la llave es COMPUESTA (local:1, up:1, sys:7:1) porque los
// almacenes del POS no tienen sync_uuid y sus ids no son globales.
type StockLocation struct {
	ID         uint   `gorm:"primaryKey"`
	TenantID   uint   `gorm:"uniqueIndex:ux_loc_key,priority:1"`
	Key        string `gorm:"size:64;uniqueIndex:ux_loc_key,priority:2"`
	Name       string `gorm:"size:160"`
	SystemName string `gorm:"size:160"`
	Label      string `gorm:"size:255"`
	IsLocal    bool
	Stale      bool
	SyncedAt   *time.Time
	UpdatedAt  time.Time
}

// Offer: encabezado de la oferta del POS. Sólo el tipo 0 (descuento por producto)
// se refleja en la tienda; los demás (mix&match, regalo, NxM) se guardan para la
// fase 2 pero no cambian precios.
type Offer struct {
	ID         uint   `gorm:"primaryKey"`
	TenantID   uint   `gorm:"uniqueIndex:ux_offer_uuid,priority:1"`
	SyncUUID   string `gorm:"size:64;uniqueIndex:ux_offer_uuid,priority:2"`
	Name       string `gorm:"size:160"`
	StartDate  string `gorm:"size:10"` // YYYY-MM-DD
	EndDate    string `gorm:"size:10"`
	StartHour  string `gorm:"size:5"` // HH:MM
	EndHour    string `gorm:"size:5"`
	ActiveDays uint   // bitmask Lu=1 … Do=64 (0 = todos)
	OfferType  uint
	// Descuento de la oferta (sólo las del gestor: una oferta = un descuento para
	// todos sus productos). Las de la caja lo llevan por producto.
	DiscountType  uint   `gorm:"not null;default:0"`
	DiscountValue int64  `gorm:"not null;default:0"`
	Color         string `gorm:"size:16"`
	Deleted       bool
	RowHash       string `gorm:"size:64"`
	UpdatedAt     time.Time
}

type OfferProductDiscount struct {
	ID              uint   `gorm:"primaryKey"`
	TenantID        uint   `gorm:"index:ix_opd,priority:1"`
	OfferUUID       string `gorm:"size:64;index:ix_opd,priority:2"`
	ProductUUID     string `gorm:"size:64;index"`
	DiscountType    uint   // 0=% · 1=$ menos por unidad · 2=precio fijo · 3=índice de lista
	DiscountValue   int64  // % entero, o dinero ×1_000_000 (escala del motor de ofertas)
	MinQty          int64
	ApplicationMode uint
}

// SyncMainImage — la foto de menor posición es la principal del producto
// (Product.HasImage / ImageVersion la reflejan para el sitio).
func SyncMainImage(tx *gorm.DB, tenantID uint, productUUID string) error {
	var first ProductImage
	err := tx.Where("tenant_id = ? AND product_uuid = ?", tenantID, productUUID).Order("position, id").First(&first).Error
	upd := map[string]any{"has_image": false, "image_version": 0}
	if err == nil {
		upd = map[string]any{"has_image": true, "image_version": first.Version}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return tx.Model(&Product{}).Where("tenant_id = ? AND sync_uuid = ?", tenantID, productUUID).Updates(upd).Error
}

// ApplyNposPublishRule — visibilidad en la tienda de los productos de npos:
//
//   - falta en 3 fotos completas seguidas de la caja (o se borró): oculto siempre;
//   - el comercio ya decidió en el gestor (PublishLocked): se respeta;
//   - si no: publicado sólo si la caja no lo oculta, tiene precio y tiene foto.
func ApplyNposPublishRule(tx *gorm.DB, tenantID uint) error {
	return tx.Exec(`UPDATE products SET is_hidden = CASE
		WHEN deleted = 1 OR missing_snapshots >= 3 THEN 1
		WHEN publish_locked = 1 THEN is_hidden
		WHEN pos_hidden = 0 AND price_cents > 0 AND has_image = 1 THEN 0
		ELSE 1 END
		WHERE tenant_id = ? AND source = 'npos'`, tenantID).Error
}

// RecountDepartments — productos visibles por departamento (el sitio oculta los
// departamentos vacíos).
func RecountDepartments(tx *gorm.DB, tenantID uint) error {
	return tx.Exec(`UPDATE departments SET product_count = (
		SELECT COUNT(*) FROM products p WHERE p.tenant_id = departments.tenant_id
		AND p.department_uuid = departments.sync_uuid AND p.deleted = 0 AND p.is_hidden = 0 AND p.price_cents > 0)
		WHERE tenant_id = ?`, tenantID).Error
}

// EffectiveBrand: la escrita en la tienda gana; si no hay, la que sale de npos.
func (p *Product) EffectiveBrand() string {
	if p.Brand != "" {
		return p.Brand
	}
	return p.PosBrand
}
