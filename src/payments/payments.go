// Package payments: métodos de pago de la tienda.
//
// Dos familias:
//   - Fuera de línea (transferencia, efectivo/tarjeta al recoger o contra entrega,
//     pedido por WhatsApp): cero integración, es lo que el comercio ya hace hoy en
//     mostrador. El pedido nace "nuevo" y el POS lo cobra al surtirlo.
//   - En línea (pasarelas): la interfaz Gateway viene del proyecto deprecado
//     NestorPOS_StoreApi (store/payments/gateway.go) y se conserva para sumar Getnet
//     Santander, Openpay o Clip sin tocar el checkout.
package payments

import (
	"errors"
	"net/http"

	"nestorpos_store/src/storecfg"
)

// Method describe un método disponible en el checkout.
type Method struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Online      bool   `json:"online"`
	Pickup      bool   `json:"-"` // aplica a recoger en tienda
	Delivery    bool   `json:"-"` // aplica a envío
}

const (
	MethodTransfer       = "transfer"
	MethodCashOnPickup   = "cash_on_pickup"
	MethodCashOnDelivery = "cash_on_delivery"
	MethodCardOnDelivery = "card_on_delivery"
	MethodWhatsApp       = "whatsapp"
	MethodMercadoPago    = "mercadopago"
)

// Available lista los métodos habilitados para un tipo de entrega.
func Available(p storecfg.Payments, delivery string, mpReady bool) []Method {
	all := []Method{
		{ID: MethodCashOnPickup, Label: "Pago al recoger", Description: "Efectivo o tarjeta en mostrador", Icon: "store", Pickup: true},
		{ID: MethodCashOnDelivery, Label: "Efectivo contra entrega", Description: "Paga al recibir tu pedido", Icon: "cash", Delivery: true},
		{ID: MethodCardOnDelivery, Label: "Tarjeta contra entrega", Description: "Llevamos terminal", Icon: "card", Delivery: true},
		{ID: MethodTransfer, Label: "Transferencia / depósito", Description: "Te mostramos los datos al confirmar", Icon: "bank", Pickup: true, Delivery: true},
		{ID: MethodMercadoPago, Label: "Pagar en línea", Description: "Tarjeta, OXXO o saldo con Mercado Pago", Icon: "lock", Online: true, Pickup: true, Delivery: true},
		{ID: MethodWhatsApp, Label: "Enviar pedido por WhatsApp", Description: "Confirmamos disponibilidad y forma de pago por chat", Icon: "whatsapp", Pickup: true, Delivery: true},
	}
	enabled := map[string]bool{
		MethodCashOnPickup:   p.CashOnPickup,
		MethodCashOnDelivery: p.CashOnDelivery,
		MethodCardOnDelivery: p.CardOnDelivery,
		MethodTransfer:       p.Transfer.Enabled,
		MethodMercadoPago:    p.MercadoPago.Enabled && mpReady,
		MethodWhatsApp:       p.WhatsApp,
	}
	var out []Method
	for _, m := range all {
		if !enabled[m.ID] {
			continue
		}
		if (delivery == "pickup" && !m.Pickup) || (delivery == "delivery" && !m.Delivery) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// ---- Pasarelas en línea ----

var ErrGatewayNotConfigured = errors.New("payments: la pasarela no está configurada")

type CheckoutItem struct {
	Title     string
	Quantity  int64
	UnitCents int64
}

type CheckoutRequest struct {
	OrderUUID   string
	AmountCents int64
	Description string
	PayerEmail  string
	Items       []CheckoutItem
	SuccessURL  string
	FailureURL  string
	PendingURL  string
	NotifyURL   string
	Sandbox     bool
}

type CheckoutResult struct {
	RedirectURL string
	ExternalID  string
}

// WebhookEvent: resultado neutral de una notificación de la pasarela.
type WebhookEvent struct {
	OrderRef   string
	Status     string // paid | pending | failed | refunded
	ExternalID string
}

type Gateway interface {
	Provider() string
	CreateCheckout(accessToken string, req CheckoutRequest) (*CheckoutResult, error)
	// VerifyWebhook NO confía en el cuerpo: vuelve a consultar el pago en la API del
	// proveedor con el token del comercio. Así una notificación falsificada no puede
	// marcar un pedido como pagado.
	VerifyWebhook(accessToken string, r *http.Request) (*WebhookEvent, error)
}

var registry = map[string]Gateway{}

func Register(g Gateway)          { registry[g.Provider()] = g }
func Get(provider string) Gateway { return registry[provider] }
