package payments

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const mpAPIBase = "https://api.mercadopago.com"

// MercadoPago: Checkout Pro (redirección a init_point). Es el flujo ONLINE para web;
// lo que hoy existe en Fact es sólo la terminal Point (pago presencial).
//
// Portado de NestorPOS_StoreApi/src/store/payments/mercadopago.gateway.go. Cambios:
// el token llega como parámetro (descifrado por quien llama) y el webhook sigue
// verificándose contra la API, no contra el cuerpo recibido.
type MercadoPago struct{}

func init() { Register(&MercadoPago{}) }

func (g *MercadoPago) Provider() string { return MethodMercadoPago }

func (g *MercadoPago) CreateCheckout(token string, req CheckoutRequest) (*CheckoutResult, error) {
	if token == "" {
		return nil, ErrGatewayNotConfigured
	}
	items := make([]map[string]any, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, map[string]any{"title": it.Title, "quantity": it.Quantity, "unit_price": float64(it.UnitCents) / 100, "currency_id": "MXN"})
	}
	if len(items) == 0 {
		items = append(items, map[string]any{"title": req.Description, "quantity": 1, "unit_price": float64(req.AmountCents) / 100, "currency_id": "MXN"})
	}
	body := map[string]any{
		"items":                items,
		"external_reference":   req.OrderUUID,
		"payer":                map[string]any{"email": req.PayerEmail},
		"back_urls":            map[string]any{"success": req.SuccessURL, "failure": req.FailureURL, "pending": req.PendingURL},
		"auto_return":          "approved",
		"notification_url":     req.NotifyURL,
		"statement_descriptor": "TIENDA",
	}
	var resp struct {
		ID               string `json:"id"`
		InitPoint        string `json:"init_point"`
		SandboxInitPoint string `json:"sandbox_init_point"`
	}
	if err := mpDo(token, http.MethodPost, "/checkout/preferences", body, &resp); err != nil {
		return nil, err
	}
	redirect := resp.InitPoint
	if req.Sandbox && resp.SandboxInitPoint != "" {
		redirect = resp.SandboxInitPoint
	}
	return &CheckoutResult{RedirectURL: redirect, ExternalID: resp.ID}, nil
}

func (g *MercadoPago) VerifyWebhook(token string, r *http.Request) (*WebhookEvent, error) {
	kind := firstNonEmpty(r.URL.Query().Get("type"), r.URL.Query().Get("topic"))
	paymentID := firstNonEmpty(r.URL.Query().Get("data.id"), r.URL.Query().Get("id"))
	if paymentID == "" {
		var payload struct {
			Type string `json:"type"`
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20)); len(b) > 0 {
			_ = json.Unmarshal(b, &payload)
			if kind == "" {
				kind = payload.Type
			}
			paymentID = payload.Data.ID
		}
	}
	if kind != "" && kind != "payment" {
		return &WebhookEvent{}, nil // merchant_order, etc.: se ignoran
	}
	if paymentID == "" {
		return nil, fmt.Errorf("mercadopago: webhook sin id de pago")
	}
	var pay struct {
		Status            string `json:"status"`
		ExternalReference string `json:"external_reference"`
	}
	if err := mpDo(token, http.MethodGet, "/v1/payments/"+paymentID, nil, &pay); err != nil {
		return nil, err
	}
	return &WebhookEvent{OrderRef: pay.ExternalReference, Status: mapMpStatus(pay.Status), ExternalID: paymentID}, nil
}

func mapMpStatus(s string) string {
	switch s {
	case "approved":
		return "paid"
	case "rejected", "cancelled":
		return "failed"
	case "refunded", "charged_back":
		return "refunded"
	}
	return "pending"
}

func mpDo(token, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, mpAPIBase+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("mercadopago: HTTP %d: %s", resp.StatusCode, string(raw))
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
