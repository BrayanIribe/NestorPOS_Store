// Package notify — avisos de pedidos por correo y SMS, enviados a través de nfact
// (la instancia no tiene SMTP ni Bonsaif: nfact manda con la cuenta del negocio y
// cobra los SMS de su paquete).
//
// Cada aviso entra a una cola en la base de la tienda (models.Notification) y un
// trabajador la vacía: si nfact no responde se reintenta con espera creciente, así
// que ningún aviso se pierde por una caída. Un SMS sin saldo no se reintenta.
package notify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/nfact"
	"nestorpos_store/src/storecfg"
)

// Tipos (los mismos que nfact acepta y reporta en su bitácora, módulo «tienda»).
const (
	KindNew       = "tienda_pedido_nuevo"     // al comercio
	KindReceived  = "tienda_pedido_recibido"  // al comprador
	KindReady     = "tienda_pedido_listo"     // listo para recoger
	KindShipped   = "tienda_pedido_en_camino" // envío a domicilio
	KindDelivered = "tienda_pedido_entregado"
	KindCancelled = "tienda_pedido_cancelado"
)

// StoreURL — la dirección pública de la tienda (para las ligas de los avisos).
var StoreURL func(t *models.Tenant) string

func storeName(t *models.Tenant, cfg *storecfg.Config) string {
	for _, s := range []string{cfg.Brand.Name, t.Name, t.POSName} {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return "Tu tienda"
}

func orderURL(t *models.Tenant, o *models.Order) string {
	base := ""
	if StoreURL != nil {
		base = strings.TrimRight(StoreURL(t), "/")
	}
	return base + "/pedido/" + o.PublicToken
}

// ── Contenido ────────────────────────────────────────────────────────────────

type mailData struct {
	Store, Title, Intro, URL, CTA, Number, Total, Delivery, Note string
	Lines                                                        []mailLine
	ForMerchant                                                  bool
	Customer, Phone, Email, Payment                              string
}

type mailLine struct{ Qty, Name, Total string }

// El cuerpo es sólo el contenido: nfact lo envuelve con el logo y los colores del
// negocio (mailer.SendBranded).
var mailTmpl = template.Must(template.New("m").Parse(`
<h2 style="margin:0 0 8px;font-size:20px">{{.Title}}</h2>
<p style="margin:0 0 16px;color:#374151">{{.Intro}}</p>
<table role="presentation" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:14px">
<tr><td colspan="2" style="padding:6px 0;color:#6b7280">Pedido <b style="color:#111827">{{.Number}}</b></td></tr>
{{range .Lines}}<tr><td style="padding:6px 0;border-top:1px solid #e5e7eb">{{.Qty}} × {{.Name}}</td><td style="padding:6px 0;border-top:1px solid #e5e7eb;text-align:right;white-space:nowrap">{{.Total}}</td></tr>{{end}}
<tr><td style="padding:10px 0;border-top:2px solid #111827"><b>Total</b></td><td style="padding:10px 0;border-top:2px solid #111827;text-align:right"><b>{{.Total}}</b></td></tr>
</table>
<p style="margin:16px 0 4px;color:#374151">{{.Delivery}}</p>
{{if .ForMerchant}}<p style="margin:4px 0;color:#374151">{{.Customer}}{{with .Phone}} · {{.}}{{end}}{{with .Email}} · {{.}}{{end}}<br>Pago: {{.Payment}}</p>{{end}}
{{with .Note}}<p style="margin:8px 0;color:#6b7280">{{.}}</p>{{end}}
{{if .URL}}<p style="margin:20px 0"><a href="{{.URL}}" style="display:inline-block;background:#111827;color:#ffffff;text-decoration:none;padding:12px 22px;border-radius:999px;font-weight:600">{{.CTA}}</a></p>{{end}}
`))

var payNames = map[string]string{
	"transfer": "transferencia / depósito", "cash_on_pickup": "al recoger", "cash_on_delivery": "efectivo contra entrega",
	"card_on_delivery": "tarjeta contra entrega", "whatsapp": "por WhatsApp", "mercadopago": "en línea (Mercado Pago)",
}

func render(t *models.Tenant, cfg *storecfg.Config, o *models.Order, kind string, merchant bool) (subject, html, sms string) {
	name := storeName(t, cfg)
	d := mailData{Store: name, Number: o.Number, Total: money.Format(o.TotalCents), ForMerchant: merchant,
		Customer: o.CustomerName, Phone: o.CustomerPhone, Email: o.CustomerEmail, Payment: payNames[o.PaymentMethod]}
	for _, it := range o.Items {
		d.Lines = append(d.Lines, mailLine{Qty: money.FormatQty(it.QtyMilli, it.IsBulk), Name: it.Name, Total: money.Format(it.LineTotalCents)})
	}
	if o.DeliveryMethod == "delivery" {
		d.Delivery = fmt.Sprintf("Envío a domicilio: %s, %s, CP %s %s.", o.AddrStreet, o.AddrColony, o.AddrZip, o.AddrCity)
	} else {
		d.Delivery = "Recoger en " + firstNonEmpty(o.PickupName, "tienda") + "."
	}
	link := orderURL(t, o)
	d.URL, d.CTA = link, "Ver mi pedido"
	first := strings.Fields(o.CustomerName)
	hola := "Hola"
	if len(first) > 0 {
		hola = "Hola, " + first[0]
	}
	switch kind {
	case KindNew:
		subject = "Pedido nuevo " + o.Number + " · " + money.Format(o.TotalCents)
		d.Title, d.Intro, d.CTA = "Tienes un pedido nuevo", "Llegó un pedido a tu tienda en línea "+name+".", "Abrir en el gestor"
		if StoreURL != nil {
			d.URL = strings.TrimRight(StoreURL(t), "/") + fmt.Sprintf("/admin/pedidos/%d", o.ID)
		}
		sms = fmt.Sprintf("%s: pedido nuevo %s de %s por %s.", name, o.Number, firstNonEmpty(first...), money.Format(o.TotalCents))
	case KindReceived:
		subject = "Recibimos tu pedido " + o.Number
		d.Title, d.Intro = "¡Gracias por tu pedido!", hola+". Recibimos tu pedido en "+name+"; te avisaremos cuando esté listo."
		d.Note = cfg.Checkout.ConfirmationNote
		sms = fmt.Sprintf("%s: recibimos tu pedido %s. Síguelo en %s", name, o.Number, link)
	case KindReady:
		subject = "Tu pedido " + o.Number + " está listo"
		d.Title, d.Intro = "Tu pedido está listo para recoger", hola+". Ya puedes pasar por tu pedido a "+firstNonEmpty(o.PickupName, name)+"."
		sms = fmt.Sprintf("%s: tu pedido %s está listo para recoger.", name, o.Number)
	case KindShipped:
		subject = "Tu pedido " + o.Number + " va en camino"
		d.Title, d.Intro = "Tu pedido va en camino", hola+". Tu pedido de "+name+" salió a entrega."
		sms = fmt.Sprintf("%s: tu pedido %s va en camino.", name, o.Number)
	case KindDelivered:
		subject = "Entregamos tu pedido " + o.Number
		d.Title, d.Intro = "Pedido entregado", hola+". Gracias por comprar en "+name+". Si quieres, cuéntanos qué te parecieron los productos."
		d.CTA = "Calificar mi compra"
		sms = fmt.Sprintf("%s: entregamos tu pedido %s. ¡Gracias por tu compra!", name, o.Number)
	case KindCancelled:
		subject = "Tu pedido " + o.Number + " fue cancelado"
		d.Title, d.Intro = "Pedido cancelado", hola+". Tu pedido "+o.Number+" en "+name+" fue cancelado."
		d.Note = o.StatusNote
		sms = fmt.Sprintf("%s: tu pedido %s fue cancelado. %s", name, o.Number, o.StatusNote)
	}
	var buf bytes.Buffer
	_ = mailTmpl.Execute(&buf, d)
	return subject, buf.String(), strings.TrimSpace(sms)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// ── Encolar ──────────────────────────────────────────────────────────────────

func smsOn(cfg *storecfg.Config, kind string) bool {
	n := cfg.Notify
	switch kind {
	case KindNew:
		return n.SmsNew
	case KindReceived:
		return n.SmsReceived
	case KindReady, KindShipped:
		return n.SmsReady
	case KindDelivered:
		return n.SmsDelivered
	case KindCancelled:
		return n.SmsCancelled
	}
	return false
}

// Order encola los avisos de un evento del pedido (correo siempre que haya a
// dónde; SMS si el comercio lo encendió para ese aviso). Nunca falla el flujo que
// lo llama: un error al encolar sólo se registra.
func Order(tx *gorm.DB, o *models.Order, kind string) {
	if tx == nil {
		tx = models.DB()
	}
	var t models.Tenant
	if err := tx.First(&t, o.TenantID).Error; err != nil {
		return
	}
	if len(o.Items) == 0 {
		tx.Where("order_id = ?", o.ID).Find(&o.Items)
	}
	cfg := storecfg.ForTenant(&t, false)
	merchant := kind == KindNew
	email, phone := o.CustomerEmail, o.CustomerPhone
	if merchant {
		email = firstNonEmpty(cfg.Notify.MerchantEmail, cfg.Contact.Email)
		phone = cfg.Notify.MerchantPhone
	}
	subject, html, sms := render(&t, cfg, o, kind, merchant)
	var rows []models.Notification
	if email != "" {
		rows = append(rows, models.Notification{TenantID: t.ID, OrderID: o.ID, Kind: kind, Channel: "email", To: email, Subject: subject, Body: html})
	}
	if phone != "" && smsOn(cfg, kind) {
		rows = append(rows, models.Notification{TenantID: t.ID, OrderID: o.ID, Kind: kind, Channel: "sms", To: phone, Body: sms})
	}
	now := time.Now().UTC()
	for i := range rows {
		rows[i].Status, rows[i].NextAt = models.NotifyPending, now
		if err := tx.Create(&rows[i]).Error; err != nil {
			log.Printf("[notify] encolar %s: %v", kind, err)
		}
	}
}

// KindForStatus — el aviso al comprador que corresponde a un estado nuevo.
func KindForStatus(status string) string {
	switch status {
	case models.OrderReady:
		return KindReady
	case models.OrderShipped:
		return KindShipped
	case models.OrderDelivered:
		return KindDelivered
	case models.OrderCancelled:
		return KindCancelled
	}
	return ""
}

// ── Trabajador ───────────────────────────────────────────────────────────────

const maxAttempts = 8

// Run vacía la cola hasta que se cancele el contexto. client devuelve el cliente
// de nfact (nil mientras la instancia no esté activada).
func Run(ctx context.Context, client func() *nfact.Client) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		c := client()
		if c == nil {
			continue
		}
		var rows []models.Notification
		models.DB().Where("status = ? AND next_at <= ?", models.NotifyPending, time.Now().UTC()).Order("id").Limit(20).Find(&rows)
		for i := range rows {
			deliver(c, &rows[i])
		}
	}
}

func deliver(c *nfact.Client, n *models.Notification) {
	m := nfact.Message{Canal: n.Channel, Tipo: n.Kind, Destino: n.To}
	if n.Channel == "email" {
		m.Asunto, m.HTML = n.Subject, n.Body
	} else {
		m.Texto = n.Body
	}
	err := c.SendMessage(m)
	db := models.DB()
	now := time.Now().UTC()
	vals := map[string]any{"attempts": n.Attempts + 1, "updated_at": now}
	var rej *nfact.ErrRejected
	switch {
	case err == nil:
		vals["status"], vals["sent_at"], vals["last_error"] = models.NotifySent, now, ""
	case errors.Is(err, nfact.ErrNoBalance):
		vals["status"], vals["last_error"] = models.NotifyNoBalance, "sin saldo de SMS"
	case errors.As(err, &rej), errors.Is(err, nfact.ErrStoreDeleted), n.Attempts+1 >= maxAttempts:
		vals["status"], vals["last_error"] = models.NotifyFailed, truncate(err.Error(), 250)
	default:
		// nfact no respondió: 30 s, 1, 2, 4… hasta ~1 h.
		wait := time.Duration(30<<n.Attempts) * time.Second
		if wait > time.Hour {
			wait = time.Hour
		}
		vals["next_at"], vals["last_error"] = now.Add(wait), truncate(err.Error(), 250)
	}
	db.Model(&models.Notification{}).Where("id = ?", n.ID).Updates(vals)
	if err != nil {
		log.Printf("[notify] %s %s a %s: %v", n.Channel, n.Kind, n.To, err)
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
