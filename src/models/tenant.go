package models

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	TenantActive    = "active"
	TenantSuspended = "suspended" // licencia vencida / add-on apagado en Fact
)

// Tenant es una tienda = un negocio de Nestor (su POS matriz).
type Tenant struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	UUID       string `gorm:"size:36;uniqueIndex" json:"uuid"`
	Slug       string `gorm:"size:40;uniqueIndex" json:"slug"`
	Name       string `gorm:"size:160" json:"name"`
	CustomerID uint   `gorm:"index" json:"customer_id"` // customers.id en Fact
	LicenseID  uint   `gorm:"index" json:"license_id"`  // licencia de la matriz en Fact

	Status       string `gorm:"size:16;default:active" json:"status"`
	StatusReason string `gorm:"size:255" json:"status_reason"`

	// La api key del canal de sucursal NO se guarda en claro: sólo su SHA-256. El POS
	// la manda en cada request (X-Branch-Key) y se compara en tiempo constante.
	BranchKeyHash string `gorm:"size:64;index" json:"-"`
	BranchKeyHint string `gorm:"size:8" json:"branch_key_hint"`
	// AllowedIPs: lista opcional (coma) de IPs desde las que puede empujar el POS.
	AllowedIPs string `gorm:"size:512" json:"allowed_ips"`

	CustomDomain *string `gorm:"size:190;uniqueIndex" json:"custom_domain"`

	// Configuración de la tienda (plantilla, marca, secciones, pagos…) como JSON.
	// El borrador es lo que edita el comercio; lo publicado es lo que ve el público.
	ConfigDraft     string     `gorm:"type:mediumtext" json:"-"`
	ConfigPublished string     `gorm:"type:mediumtext" json:"-"`
	ConfigVersion   int        `json:"config_version"`
	PublishedAt     *time.Time `json:"published_at"`

	// Lo que llega del POS por el snapshot (business_branding / business_general).
	POSName        string `gorm:"size:160" json:"pos_name"`
	BrandPrimary   string `gorm:"size:16" json:"brand_primary"`
	BrandSecondary string `gorm:"size:16" json:"brand_secondary"`
	LogoPath       string `gorm:"size:255" json:"logo_path"`
	LogoWide       bool   `json:"logo_wide"`
	BusinessJSON   string `gorm:"type:text" json:"-"`

	// MonetaryScale: 1_000_000 (builds del POS posteriores a migrate.v2, jun-2026) o
	// 1000 (anteriores). 0 = usar el default. Ver money.ResolveScale.
	MonetaryScale int64 `json:"monetary_scale"`
	ScaleSuspect  bool  `json:"scale_suspect"`

	LastSnapshotAt    *time.Time `json:"last_snapshot_at"`
	LastInboxAt       *time.Time `json:"last_inbox_at"`
	LastSnapshotStats string     `gorm:"type:text" json:"-"`

	// Registro en nfact (la instancia sirve UNA tienda). NfactStoreID es el id de
	// la tienda en nfact; LastPullAt, la última vez que se consultó su registro.
	NfactStoreID uint       `gorm:"index" json:"nfact_store_id"`
	LastPullAt   *time.Time `json:"last_pull_at"`

	// ContentRev sube con cada cambio de catálogo o de configuración. Sirve de
	// versión para cachés (ETag) sin tener que rastrear qué cambió.
	ContentRev int64 `json:"content_rev"`

	// Búsqueda avanzada (Algolia, cuenta de Nestor). La llave llega del registro
	// de nfact y vive cifrada en tenant_secrets (secrets.AlgoliaKey). SearchIndex
	// vacío = servicio apagado.
	SearchAppID    string     `gorm:"size:40;not null;default:''" json:"-"`
	SearchIndex    string     `gorm:"size:120;not null;default:''" json:"-"`
	SearchSyncedAt *time.Time `json:"-"` // último envío de cambios
	SearchFullAt   *time.Time `json:"-"` // última reconstrucción completa
	SearchRecords  int64      `gorm:"not null;default:0" json:"-"`
	SearchError    string     `gorm:"size:255;not null;default:''" json:"-"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TenantSecret guarda secretos por tienda cifrados (AES-GCM con STORE_SECRET_KEY):
// el access token de MercadoPago no debe vivir en el JSON de configuración, que el
// editor lee y devuelve completo.
type TenantSecret struct {
	ID        uint   `gorm:"primaryKey"`
	TenantID  uint   `gorm:"uniqueIndex:ux_tenant_secret,priority:1"`
	Name      string `gorm:"size:64;uniqueIndex:ux_tenant_secret,priority:2"`
	Cipher    string `gorm:"type:text"`
	UpdatedAt time.Time
}

func HashBranchKey(key string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(key)))
	return hex.EncodeToString(sum[:])
}

// FindTenantByBranchKey resuelve el tenant por la api key del POS. Busca por hash
// (índice) y vuelve a comparar en tiempo constante.
func FindTenantByBranchKey(key string) (*Tenant, error) {
	key = strings.TrimSpace(key)
	if len(key) < 16 {
		return nil, errors.New("api key ausente o demasiado corta")
	}
	h := HashBranchKey(key)
	var t Tenant
	if err := DB().Where("branch_key_hash = ?", h).First(&t).Error; err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(t.BranchKeyHash), []byte(h)) != 1 {
		return nil, errors.New("api key inválida")
	}
	return &t, nil
}

func FindTenantBySlug(slug string) (*Tenant, error) {
	var t Tenant
	err := DB().Where("slug = ?", strings.ToLower(strings.TrimSpace(slug))).First(&t).Error
	return &t, err
}

func FindTenantByUUID(uuid string) (*Tenant, error) {
	var t Tenant
	err := DB().Where("uuid = ?", strings.TrimSpace(uuid)).First(&t).Error
	return &t, err
}

func FindTenantByDomain(host string) (*Tenant, error) {
	var t Tenant
	err := DB().Where("custom_domain = ?", strings.ToLower(host)).First(&t).Error
	return &t, err
}

// BumpContentRev invalida cachés de la tienda.
func BumpContentRev(tx *gorm.DB, tenantID uint) {
	tx.Model(&Tenant{}).Where("id = ?", tenantID).UpdateColumn("content_rev", gorm.Expr("content_rev + 1"))
}

func (t *Tenant) IsActive() bool { return t.Status == TenantActive }
