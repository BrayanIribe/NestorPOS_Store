package models

import "time"

// EditorSession: sesión del editor visual. Fact (o el CLI en desarrollo) pide una
// liga de un solo uso; al abrirla se canjea por una cookie HttpOnly. Sólo se guarda
// el hash del token.
type EditorSession struct {
	ID         uint   `gorm:"primaryKey"`
	TenantID   uint   `gorm:"index"`
	TokenHash  string `gorm:"size:64;uniqueIndex"`
	Kind       string `gorm:"size:12"` // link (un solo uso) | cookie
	CreatedBy  string `gorm:"size:160"`
	ExpiresAt  time.Time
	UsedAt     *time.Time
	LastSeenAt *time.Time
	CreatedAt  time.Time
}

// Asset: imagen subida desde el editor (banners, logo, imagen de departamento).
type Asset struct {
	ID          uint   `gorm:"primaryKey"`
	TenantID    uint   `gorm:"index"`
	Kind        string `gorm:"size:24"`
	Path        string `gorm:"size:255"`
	ContentHash string `gorm:"size:64;index"`
	Width       int
	Height      int
	Bytes       int64
	CreatedAt   time.Time
}

// EditorLock: quién tiene abierto el editor visual de la tienda. Un candado por
// tienda; vale mientras el editor manda su latido (ver EditorLockTTL). Owner =
// sesión del gestor + pestaña, para distinguir dos pestañas del mismo usuario.
type EditorLock struct {
	TenantID    uint   `gorm:"primaryKey;autoIncrement:false"`
	Owner       string `gorm:"size:120"`
	UserID      uint
	UserName    string `gorm:"size:160"`
	HeartbeatAt time.Time
}

// EditorLockTTL: sin latido en este tiempo, el candado queda libre.
const EditorLockTTL = 60 * time.Second

// ConfigVersion: una configuración publicada, para poder regresar a ella. Se
// guardan las últimas ConfigVersionsKept por tienda.
type ConfigVersion struct {
	ID          uint   `gorm:"primaryKey"`
	TenantID    uint   `gorm:"index"`
	Version     int    `gorm:"not null"`
	Config      string `gorm:"type:text"`
	PublishedBy string `gorm:"size:160"`
	CreatedAt   time.Time
}

const ConfigVersionsKept = 20
