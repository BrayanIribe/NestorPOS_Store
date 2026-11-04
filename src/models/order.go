package models

import "time"

// Estados del pedido. El POS los avanza (preparando → listo → entregado) al
// surtirlo; la tienda sólo crea y, con pago en línea, confirma.
const (
	OrderPendingPayment = "pending_payment" // esperando la pasarela (MercadoPago)
	OrderNew            = "new"             // listo para que el POS lo tome
	OrderPreparing      = "preparing"
	OrderReady          = "ready" // listo para recoger
	OrderShipped        = "shipped"
	OrderDelivered      = "delivered"
	OrderCancelled      = "cancelled"

	PaymentPending  = "pending"
	PaymentPaid     = "paid"
	PaymentFailed   = "failed"
	PaymentRefunded = "refunded"
	PaymentOffline  = "offline" // se cobra al recoger / contra entrega / transferencia por validar
)

// Order: todo el dinero en CENTAVOS (int64) y con impuestos incluidos, que es como
// se exhibe en México. La conversión desde la escala del POS ocurre una sola vez,
// al calcular el precio (ver money.PublicPriceCents).
type Order struct {
	ID          uint   `gorm:"primaryKey" json:"-"`
	TenantID    uint   `gorm:"index:ix_order_tenant,priority:1" json:"-"`
	UUID        string `gorm:"size:36;uniqueIndex" json:"uuid"`
	Number      string `gorm:"size:20" json:"number"` // folio legible por tienda: W-000123
	Seq         int64  `json:"-"`
	PublicToken string `gorm:"size:40;uniqueIndex" json:"-"` // liga de seguimiento del comprador

	Status        string `gorm:"size:20;index:ix_order_tenant,priority:2" json:"status"`
	PaymentMethod string `gorm:"size:32" json:"payment_method"`
	PaymentStatus string `gorm:"size:16" json:"payment_status"`
	PaymentRef    string `gorm:"size:128" json:"payment_ref"` // id del pago en la pasarela

	DeliveryMethod string `gorm:"size:16" json:"delivery_method"` // pickup | delivery
	PickupKey      string `gorm:"size:64" json:"pickup_location_key"`
	PickupName     string `gorm:"size:160" json:"pickup_location_name"`

	CustomerID    *uint  `gorm:"index" json:"-"` // cuenta del comprador (nil = invitado)
	CustomerName  string `gorm:"size:160" json:"customer_name"`
	CustomerPhone string `gorm:"size:32" json:"customer_phone"`
	CustomerEmail string `gorm:"size:160" json:"customer_email"`
	AddrStreet    string `gorm:"size:255" json:"addr_street"`
	AddrColony    string `gorm:"size:160" json:"addr_colony"`
	AddrZip       string `gorm:"size:10" json:"addr_zip"`
	AddrCity      string `gorm:"size:160" json:"addr_city"`
	AddrRefs      string `gorm:"size:255" json:"addr_references"`
	Notes         string `gorm:"size:500" json:"notes"`

	InvoiceRequested bool   `json:"invoice_requested"`
	InvoiceRFC       string `gorm:"size:13" json:"invoice_rfc"`

	SubtotalCents int64 `json:"subtotal_cents"`
	ShippingCents int64 `json:"shipping_cents"`
	TotalCents    int64 `json:"total_cents"`

	// Lo que regresa el POS al convertir el pedido en venta.
	POSAckedAt   *time.Time `json:"pos_acked_at"`
	TicketSyncID string     `gorm:"size:64" json:"ticket_sync_uuid"`
	TicketFolio  string     `gorm:"size:40" json:"ticket_folio"`
	StatusNote   string     `gorm:"size:255" json:"status_note"`
	// StockState: qué tanto ha movido este pedido la existencia (ver package stock).
	StockState string      `gorm:"size:12;not null;default:''" json:"-"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
	Items      []OrderItem `gorm:"foreignKey:OrderID" json:"items"`
}

type OrderItem struct {
	ID          uint   `gorm:"primaryKey" json:"-"`
	OrderID     uint   `gorm:"index" json:"-"`
	ProductUUID string `gorm:"size:64" json:"product_sync_uuid"`
	Name        string `gorm:"size:255" json:"name"`
	Barcode     string `gorm:"size:64" json:"barcode"`
	// Cantidad en milésimas: 1 pieza = 1000; 0.5 kg = 500. Granel sin flotantes.
	QtyMilli       int64 `json:"qty_milli"`
	UnitPriceCents int64 `json:"unit_price_cents"` // con impuestos
	LineTotalCents int64 `json:"line_total_cents"`
	MxIva          int64 `json:"mx_iva"`
	MxIeps         int64 `json:"mx_ieps"`
	IsBulk         bool  `json:"is_bulk"`
}

// OrderEvent: bitácora del pedido (cambios de estado, pagos, notas del POS).
type OrderEvent struct {
	ID        uint   `gorm:"primaryKey"`
	OrderID   uint   `gorm:"index"`
	Kind      string `gorm:"size:32"`
	Detail    string `gorm:"size:500"`
	CreatedAt time.Time
}

// Notification — un aviso (correo o SMS) en cola para mandarse por nfact.
type Notification struct {
	ID        uint      `gorm:"primaryKey"`
	TenantID  uint      `gorm:"index"`
	OrderID   uint      `gorm:"index"`
	Kind      string    `gorm:"size:40"` // tienda_pedido_…
	Channel   string    `gorm:"size:8"`  // email | sms
	To        string    `gorm:"size:160"`
	Subject   string    `gorm:"size:200"`
	Body      string    `gorm:"type:text"`
	Status    string    `gorm:"size:12;index:ix_notif_due,priority:1"` // pending | sent | no_balance | failed
	NextAt    time.Time `gorm:"index:ix_notif_due,priority:2"`
	Attempts  int
	LastError string `gorm:"size:255"`
	SentAt    *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

const (
	NotifyPending   = "pending"
	NotifySent      = "sent"
	NotifyNoBalance = "no_balance"
	NotifyFailed    = "failed"
)
