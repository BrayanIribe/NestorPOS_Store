package models

import "time"

// Cuentas de los compradores de la tienda. Comprar como invitado sigue siendo
// posible: la cuenta sólo guarda datos para no capturarlos cada vez y junta los
// pedidos. Se entra con correo y contraseña; la cuenta se confirma con un código
// que llega por correo o por SMS (a través de nfact).
type Customer struct {
	ID            uint   `gorm:"primaryKey"`
	TenantID      uint   `gorm:"uniqueIndex:ux_customer_email,priority:1"`
	Email         string `gorm:"size:160;uniqueIndex:ux_customer_email,priority:2"` // siempre en minúsculas
	Name          string `gorm:"size:160"`
	Phone         string `gorm:"size:20"`
	PasswordHash  string `gorm:"size:100"`
	EmailVerified bool
	PhoneVerified bool
	// Para facturar (se precargan en el checkout).
	RFC         string `gorm:"size:13"`
	RazonSocial string `gorm:"size:255"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
	LastLoginAt *time.Time
}

// Verified — la cuenta ya se confirmó por algún medio.
func (c *Customer) Verified() bool { return c.EmailVerified || c.PhoneVerified }

type CustomerAddress struct {
	ID         uint   `gorm:"primaryKey"`
	CustomerID uint   `gorm:"index"`
	Label      string `gorm:"size:40"`
	Street     string `gorm:"size:255"`
	Colony     string `gorm:"size:160"`
	Zip        string `gorm:"size:10"`
	City       string `gorm:"size:160"`
	Refs       string `gorm:"size:255"`
	IsDefault  bool
	CreatedAt  time.Time
}

type CustomerSession struct {
	ID         uint   `gorm:"primaryKey"`
	TokenHash  string `gorm:"size:64;uniqueIndex"`
	CustomerID uint   `gorm:"index"`
	ExpiresAt  time.Time
	LastSeenAt time.Time
	CreatedAt  time.Time
}

// CustomerCode — código de un solo uso (confirmar la cuenta o recuperar la
// contraseña). Se guarda su huella, nunca el código.
type CustomerCode struct {
	ID         uint   `gorm:"primaryKey"`
	CustomerID uint   `gorm:"index"`
	Purpose    string `gorm:"size:12"` // verify | reset
	Channel    string `gorm:"size:8"`  // email | sms
	CodeHash   string `gorm:"size:64"`
	Attempts   int
	ExpiresAt  time.Time
	UsedAt     *time.Time
	CreatedAt  time.Time
}
