package models

import "time"

const (
	InboxPending = "pending"
	InboxApplied = "applied"
	InboxIgnored = "ignored" // kind desconocido o fuera de alcance: se acusa ok:true y se descarta
	InboxFailed  = "failed"
)

// InboxMessage es la bandeja de entrada del canal de sucursal.
//
// Regla del contrato: persistir primero, contestar rápido, aplicar después. El
// índice único (tenant_id, message_uuid) es la idempotencia: un reenvío del POS
// (timeout de red) choca contra él y se contesta duplicate:true sin reaplicar.
type InboxMessage struct {
	ID          uint   `gorm:"primaryKey"`
	TenantID    uint   `gorm:"uniqueIndex:ux_inbox_uuid,priority:1;index:ix_inbox_status,priority:1"`
	MessageUUID string `gorm:"size:64;uniqueIndex:ux_inbox_uuid,priority:2"`
	Kind        string `gorm:"size:48"`
	Entity      string `gorm:"size:48"`
	Label       string `gorm:"size:160"`
	Payload     string `gorm:"type:longtext"`
	Status      string `gorm:"size:16;index:ix_inbox_status,priority:2"`
	Error       string `gorm:"size:512"`
	Attempts    int
	// NextAttemptAt: backoff de los errores transitorios (base bloqueada, etc.).
	NextAttemptAt *time.Time
	CreatedAt     time.Time
	AppliedAt     *time.Time
}
