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
