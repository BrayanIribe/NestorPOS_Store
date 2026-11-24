package models

import (
	"strings"
	"time"
)

// Usuarios y sesiones del gestor de la tienda (/admin).
//
// El superadmin se crea en el asistente de instalación (o con un código de acceso
// que genera staff en nfact); él da de alta a los demás. Ver src/admin.

const (
	RoleSuperadmin = "superadmin" // todo, incluidos usuarios y pagos
	RoleAdmin      = "admin"      // todo menos usuarios y pagos
	RoleCatalogo   = "catalogo"   // catálogo
	RolePedidos    = "pedidos"    // pedidos
)

// AdminRoles — los roles válidos, en el orden en que se ofrecen.
var AdminRoles = []string{RoleSuperadmin, RoleAdmin, RoleCatalogo, RolePedidos}

func ValidAdminRole(r string) bool {
	for _, x := range AdminRoles {
		if x == r {
			return true
		}
	}
	return false
}

type AdminUser struct {
	ID           uint   `gorm:"primaryKey"`
	TenantID     uint   `gorm:"uniqueIndex:ux_admin_email,priority:1;index"`
	Email        string `gorm:"size:190;uniqueIndex:ux_admin_email,priority:2"` // siempre en minúsculas
	Name         string `gorm:"size:160"`
	PasswordHash string `gorm:"size:100"`
	Role         string `gorm:"size:16"`
	Active       bool   `gorm:"not null;default:true"`
	// System — el usuario «Soporte Nestor»: entra sólo con un boleto de nfact
	// (/admin/sso), no tiene contraseña, no cuenta como superadmin del comercio y
	// no aparece en Usuarios.
	System      bool `gorm:"not null;default:false"`
	LastLoginAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// AdminSession — una sesión abierta. Del token sólo se guarda su SHA-256.
type AdminSession struct {
	ID         uint   `gorm:"primaryKey"`
	TokenHash  string `gorm:"size:64;uniqueIndex"`
	UserID     uint   `gorm:"index"`
	CSRF       string `gorm:"size:64"`
	IP         string `gorm:"size:64"`
	UserAgent  string `gorm:"size:255"`
	ExpiresAt  time.Time
	LastSeenAt time.Time
	CreatedAt  time.Time
}

// CountSuperadmins — superadmins activos de la tienda.
func CountSuperadmins(tenantID uint) int64 {
	var n int64
	DB().Model(&AdminUser{}).Where("tenant_id = ? AND role = ? AND active = ? AND system = ?", tenantID, RoleSuperadmin, true, false).Count(&n)
	return n
}

// InstanceTenant — la tienda de esta instancia (nil si aún no se registra).
func InstanceTenant() *Tenant {
	var t Tenant
	if err := DB().Where("nfact_store_id > 0").Order("id").First(&t).Error; err != nil {
		return nil
	}
	return &t
}
