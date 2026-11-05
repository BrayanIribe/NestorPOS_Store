package storefront

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"nestorpos_store/src/catalog"
	"nestorpos_store/src/httpx"
	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/notify"
	"nestorpos_store/src/payments"
	"nestorpos_store/src/secrets"
	"nestorpos_store/src/stock"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/theme"
)

type CheckoutView struct {
	Cart            *CartView
	Addresses       []models.CustomerAddress // de la cuenta (comprador con sesión)
	PickupOn        bool
	DeliveryOn      bool
	PickupMethods   []payments.Method
	DeliveryMethods []payments.Method
	Pickup          []storecfg.PickupPoint
	ShippingCents   int64
	TotalPickup     int64
	TotalDelivery   int64
	Form            map[string]string
	Errors          map[string]string
}

// saveCheckoutAddress guarda en la cuenta la dirección de un pedido a domicilio
// (si el comprador lo pidió y no la tenía ya).
func saveCheckoutAddress(c *models.Customer, o *models.Order) {
	db := models.DB()
	var n int64
	db.Model(&models.CustomerAddress{}).Where("customer_id = ? AND street = ? AND zip = ?", c.ID, o.AddrStreet, o.AddrZip).Count(&n)
	if n > 0 {
		return
	}
	var total int64
	db.Model(&models.CustomerAddress{}).Where("customer_id = ?", c.ID).Count(&total)
	if total >= 10 {
		return
	}
	db.Create(&models.CustomerAddress{CustomerID: c.ID, Street: o.AddrStreet, Colony: o.AddrColony, Zip: o.AddrZip, City: o.AddrCity,
		Refs: o.AddrRefs, IsDefault: total == 0})
}

func (s *Server) checkoutView(cat *catalog.Catalog, cfg *storecfg.Config, t *models.Tenant, cv *CartView) *CheckoutView {
	mpReady := cfg.Checkout.Payments.MercadoPago.Enabled && secrets.Has(t.ID, secrets.MercadoPagoToken)
	co := &CheckoutView{Cart: cv, PickupOn: cfg.Checkout.Pickup, DeliveryOn: cfg.Checkout.Delivery,
		PickupMethods:   payments.Available(cfg.Checkout.Payments, "pickup", mpReady),
		DeliveryMethods: payments.Available(cfg.Checkout.Payments, "delivery", mpReady),
		Form:            map[string]string{}, Errors: map[string]string{}}
	for _, p := range cfg.Pickup {
		if p.Enabled {
			co.Pickup = append(co.Pickup, p)
		}
	}
	if co.PickupOn && len(co.Pickup) == 0 {
		// Sin puntos configurados: el negocio mismo (dirección del POS).
		co.Pickup = []storecfg.PickupPoint{{Key: "store", Name: "En tienda", Address: cfg.Contact.Address, Hours: cfg.Contact.Hours, Enabled: true}}
	}
	co.ShippingCents = shippingFor(cfg, cv.SubtotalCents)
	co.TotalPickup = cv.SubtotalCents
	co.TotalDelivery = cv.SubtotalCents + co.ShippingCents
	return co
}

func shippingFor(cfg *storecfg.Config, subtotal int64) int64 {
	if cfg.Checkout.FreeDeliveryOverCents > 0 && subtotal >= cfg.Checkout.FreeDeliveryOverCents {
		return 0
	}
	return cfg.Checkout.DeliveryFeeCents
}

func (s *Server) CheckoutPage(w http.ResponseWriter, r *http.Request) {
	pd, cat, t := s.base(w, r)
	c := readCart(r, s.Cfg.SecretKey)
	cv, changed := buildCartView(cat, pd.Cfg, c)
	if changed {
		c.write(w, s.Cfg.SecretKey, s.secure())
	}
	if len(cv.Lines) == 0 && pd.Edit {
		// En el editor visual el checkout se ve con un carrito de ejemplo (no se
		// guarda: es sólo para acomodar los textos).
		sample := &cart{}
		for _, p := range cat.Shelf("featured", "", 2) {
			sample.Lines = append(sample.Lines, cartLine{U: p.UUID, Q: 1000})
		}
		cv, _ = buildCartView(cat, pd.Cfg, sample)
	}
	if len(cv.Lines) == 0 {
		http.Redirect(w, r, "/cart", http.StatusSeeOther)
		return
	}
	pd.Checkout = s.checkoutView(cat, pd.Cfg, t, cv)
	pd.Checkout.Form["delivery"] = defaultDelivery(pd.Checkout)
	if c := pd.Customer; c != nil {
		f := pd.Checkout.Form
		f["name"], f["phone"], f["email"], f["rfc"] = c.Name, c.Phone, c.Email, c.RFC
		models.DB().Where("customer_id = ?", c.ID).Order("is_default DESC, id").Find(&pd.Checkout.Addresses)
		if len(pd.Checkout.Addresses) > 0 {
			a := pd.Checkout.Addresses[0]
			f["street"], f["colony"], f["zip"], f["city"], f["refs"] = a.Street, a.Colony, a.Zip, a.City, a.Refs
		}
	}
	pd.Cart.Count = cv.Count
	pd.Title = "Confirmar pedido"
	pd.Meta.Title = "Confirmar pedido · " + pd.S.Name
	pd.Meta.Robots = "noindex"
	s.render(w, r, pd, "page:checkout", http.StatusOK)
}

func defaultDelivery(co *CheckoutView) string {
	if co.PickupOn {
		return "pickup"
	}
	return "delivery"
}

var phoneRe = regexp.MustCompile(`\D`)

func (s *Server) CheckoutSubmit(w http.ResponseWriter, r *http.Request) {
	pd, cat, t := s.base(w, r)
	if !s.limiter.allow("order:"+httpx.ClientIP(r), 12, time.Hour) {
		http.Error(w, "Demasiados pedidos seguidos. Intenta en unos minutos.", http.StatusTooManyRequests)
		return
	}
	parseForm(r)
	c := readCart(r, s.Cfg.SecretKey)
	cv, _ := buildCartView(cat, pd.Cfg, c)
	if len(cv.Lines) == 0 {
		http.Redirect(w, r, "/cart", http.StatusSeeOther)
		return
	}
	co := s.checkoutView(cat, pd.Cfg, t, cv)
	f := map[string]string{}
	for _, k := range []string{"name", "phone", "email", "delivery", "pickup", "street", "colony", "zip", "city", "refs", "notes", "payment", "rfc"} {
		f[k] = strings.TrimSpace(r.FormValue(k))
	}
	f["invoice"] = r.FormValue("invoice")
	co.Form = f
	errs := co.Errors
	if len([]rune(f["name"])) < 3 {
		errs["name"] = "Escribe tu nombre"
	}
	phone := phoneRe.ReplaceAllString(f["phone"], "")
	if len(phone) < 10 {
		errs["phone"] = "Escribe un teléfono de 10 dígitos"
	}
	if f["email"] != "" {
		if _, err := mail.ParseAddress(f["email"]); err != nil {
			errs["email"] = "Correo no válido"
		}
	}
	delivery := f["delivery"]
	if (delivery == "pickup" && !co.PickupOn) || (delivery == "delivery" && !co.DeliveryOn) || (delivery != "pickup" && delivery != "delivery") {
		delivery = defaultDelivery(co)
	}
	var pickup *storecfg.PickupPoint
	if delivery == "pickup" {
		for i := range co.Pickup {
			if co.Pickup[i].Key == f["pickup"] || (f["pickup"] == "" && i == 0) {
				pickup = &co.Pickup[i]
				break
			}
		}
		if pickup == nil {
			errs["pickup"] = "Elige dónde recoger"
		}
	} else {
		if f["street"] == "" {
			errs["street"] = "Escribe la calle y número"
		}
		zip := phoneRe.ReplaceAllString(f["zip"], "")
		if len(zip) != 5 {
			errs["zip"] = "Código postal de 5 dígitos"
		} else if len(pd.Cfg.Checkout.DeliveryZips) > 0 && !contains(pd.Cfg.Checkout.DeliveryZips, zip) {
			errs["zip"] = "Por ahora no entregamos en ese código postal"
		}
	}
	methods := co.PickupMethods
	if delivery == "delivery" {
		methods = co.DeliveryMethods
	}
	var method *payments.Method
	for i := range methods {
		if methods[i].ID == f["payment"] {
			method = &methods[i]
		}
	}
	if method == nil {
		errs["payment"] = "Elige cómo pagar"
	}
	if cv.BelowMin {
		errs["form"] = "El pedido mínimo es de " + money.Format(cv.MinOrderCents)
	}
	invoice := f["invoice"] != "" && pd.Cfg.Checkout.AllowInvoiceRequest
	if invoice && len(f["rfc"]) < 12 {
		errs["rfc"] = "RFC de 12 o 13 caracteres"
	}
	if len(errs) > 0 {
		co.Form["delivery"] = delivery
		pd.Checkout, pd.CartView, pd.Title = co, cv, "Confirmar pedido"
		pd.Meta.Robots = "noindex"
		s.render(w, r, pd, "page:checkout", http.StatusUnprocessableEntity)
		return
	}

	shipping := int64(0)
	if delivery == "delivery" {
		shipping = co.ShippingCents
	}
	order := &models.Order{
		TenantID: t.ID, UUID: uuid.NewString(), PublicToken: randomToken(),
		PaymentMethod: method.ID, DeliveryMethod: delivery,
		CustomerName: f["name"], CustomerPhone: phone, CustomerEmail: f["email"],
		Notes: limit(f["notes"], 500), InvoiceRequested: invoice, InvoiceRFC: strings.ToUpper(limit(f["rfc"], 13)),
		SubtotalCents: cv.SubtotalCents, ShippingCents: shipping, TotalCents: cv.SubtotalCents + shipping,
	}
	if pd.Customer != nil {
		order.CustomerID = &pd.Customer.ID
	}
	if pickup != nil {
		order.PickupKey, order.PickupName = pickup.Key, pickup.Name
	} else {
		order.AddrStreet, order.AddrColony, order.AddrZip, order.AddrCity, order.AddrRefs =
			limit(f["street"], 255), limit(f["colony"], 160), phoneRe.ReplaceAllString(f["zip"], ""), limit(f["city"], 160), limit(f["refs"], 255)
	}
	if method.Online {
		order.Status, order.PaymentStatus = models.OrderPendingPayment, models.PaymentPending
	} else {
		order.Status, order.PaymentStatus = models.OrderNew, models.PaymentOffline
	}
	for _, l := range cv.Lines {
		order.Items = append(order.Items, models.OrderItem{ProductUUID: l.P.UUID, Name: l.P.Name, Barcode: l.P.Barcode,
			QtyMilli: l.QtyMilli, UnitPriceCents: l.P.PriceCents, LineTotalCents: l.LineCents,
			MxIva: l.P.MxIva, MxIeps: l.P.MxIeps, IsBulk: l.P.IsBulk})
	}
	if err := createOrder(order); err != nil {
		log.Printf("[checkout] %s: no se pudo crear el pedido: %v", t.Slug, err)
		co.Errors["form"] = "No pudimos registrar tu pedido. Intenta de nuevo en un momento."
		pd.Checkout = co
		s.render(w, r, pd, "page:checkout", http.StatusInternalServerError)
		return
	}
	if pd.Customer != nil && order.DeliveryMethod == "delivery" && r.FormValue("guardar_dir") == "1" {
		saveCheckoutAddress(pd.Customer, order)
	}
	if order.Status == models.OrderNew { // con pago en línea, al confirmarse el pago
		notify.Order(nil, order, notify.KindNew)
		notify.Order(nil, order, notify.KindReceived)
	}
	c.Lines = nil
	c.write(w, s.Cfg.SecretKey, s.secure())

	if method.ID == payments.MethodMercadoPago {
		if redirect, err := s.startMercadoPago(t, pd, order); err == nil {
			http.Redirect(w, r, redirect, http.StatusSeeOther)
			return
		} else {
			log.Printf("[checkout] %s: MercadoPago: %v", t.Slug, err)
			models.DB().Create(&models.OrderEvent{OrderID: order.ID, Kind: "payment_error", Detail: limit(err.Error(), 500)})
		}
	}
	http.Redirect(w, r, "/order/"+order.PublicToken+"?new=1", http.StatusSeeOther)
}

// createOrder asigna el folio por tienda dentro de la transacción. En MySQL el
// renglón del tenant se bloquea (FOR UPDATE) para que dos pedidos simultáneos no
// saquen el mismo número; SQLite ya serializa las escrituras.
func createOrder(o *models.Order) error {
	return models.DB().Transaction(func(tx *gorm.DB) error {
		var t models.Tenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, o.TenantID).Error; err != nil {
			return err
		}
		var maxSeq int64
		tx.Model(&models.Order{}).Where("tenant_id = ?", o.TenantID).Select("COALESCE(MAX(seq), 0)").Scan(&maxSeq)
		o.Seq = maxSeq + 1
		o.Number = fmt.Sprintf("W-%06d", o.Seq)
		if err := tx.Create(o).Error; err != nil {
			return err
		}
		for _, it := range o.Items {
			tx.Model(&models.Product{}).Where("tenant_id = ? AND sync_uuid = ?", o.TenantID, it.ProductUUID).
				UpdateColumn("sold_units", gorm.Expr("sold_units + ?", (it.QtyMilli+999)/1000))
		}
		return tx.Create(&models.OrderEvent{OrderID: o.ID, Kind: "created", Detail: o.Status}).Error
	})
}

func (s *Server) startMercadoPago(t *models.Tenant, pd *PageData, o *models.Order) (string, error) {
	token, err := secrets.Get(t.ID, secrets.MercadoPagoToken)
	if err != nil {
		return "", err
	}
	gw := payments.Get(payments.MethodMercadoPago)
	base := pd.S.URL
	req := payments.CheckoutRequest{
		OrderUUID: o.UUID, AmountCents: o.TotalCents, Description: "Pedido " + o.Number + " · " + pd.S.Name,
		PayerEmail: o.CustomerEmail, Sandbox: pd.Cfg.Checkout.Payments.MercadoPago.Sandbox,
		SuccessURL: base + "/order/" + o.PublicToken + "?payment=ok",
		FailureURL: base + "/order/" + o.PublicToken + "?payment=error",
		PendingURL: base + "/order/" + o.PublicToken + "?payment=pending",
		NotifyURL:  base + "/api/payments/mercadopago/" + t.UUID,
	}
	for _, it := range o.Items {
		q := it.QtyMilli / 1000
		unit := it.UnitPriceCents
		if it.IsBulk || it.QtyMilli%1000 != 0 { // MercadoPago no acepta cantidades fraccionarias
			q, unit = 1, it.LineTotalCents
		}
		req.Items = append(req.Items, payments.CheckoutItem{Title: it.Name, Quantity: q, UnitCents: unit})
	}
	if o.ShippingCents > 0 {
		req.Items = append(req.Items, payments.CheckoutItem{Title: "Envío", Quantity: 1, UnitCents: o.ShippingCents})
	}
	res, err := gw.CreateCheckout(token, req)
	if err != nil {
		return "", err
	}
	models.DB().Model(o).Update("payment_ref", res.ExternalID)
	return res.RedirectURL, nil
}

// MercadoPagoWebhook: la URL lleva el UUID del tenant (MercadoPago llama al dominio de
// la tienda pero sin cookies ni encabezados propios).
func (s *Server) MercadoPagoWebhook(w http.ResponseWriter, r *http.Request, tenantUUID string) {
	t, err := models.FindTenantByUUID(tenantUUID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false})
		return
	}
	token, err := secrets.Get(t.ID, secrets.MercadoPagoToken)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "sin token"})
		return
	}
	ev, err := payments.Get(payments.MethodMercadoPago).VerifyWebhook(token, r)
	if err != nil {
		log.Printf("[mp-webhook] %s: %v", t.Slug, err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false}) // MP reintenta
		return
	}
	if ev.OrderRef == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	db := models.DB()
	var o models.Order
	if db.Where("tenant_id = ? AND uuid = ?", t.ID, ev.OrderRef).First(&o).Error != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	vals := map[string]any{"payment_ref": ev.ExternalID}
	switch ev.Status {
	case "paid":
		vals["payment_status"] = models.PaymentPaid
		if o.Status == models.OrderPendingPayment {
			vals["status"] = models.OrderNew // ahora sí lo ve el POS
		}
	case "failed":
		vals["payment_status"] = models.PaymentFailed
	case "refunded":
		vals["payment_status"] = models.PaymentRefunded
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&o).Updates(vals).Error; err != nil {
			return err
		}
		if err := tx.Create(&models.OrderEvent{OrderID: o.ID, Kind: "payment", Detail: ev.Status + " " + ev.ExternalID}).Error; err != nil {
			return err
		}
		if ev.Status == "paid" && o.Status != models.OrderCancelled {
			if o.Status == models.OrderPendingPayment && o.StockState == "" {
				// Pagado en línea: ahora sí es un pedido (avisos al comercio y al comprador).
				o.Status = models.OrderNew
				notify.Order(tx, &o, notify.KindNew)
				notify.Order(tx, &o, notify.KindReceived)
			}
			return stock.Paid(tx, &o) // al pagarse se descuenta / aparta
		}
		return nil
	})
	if err != nil {
		log.Printf("[mp-webhook] %s: %v", t.Slug, err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false}) // MP reintenta
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- Página del pedido ----

type OrderStep struct {
	Label  string
	Done   bool
	Active bool
}

type OrderView struct {
	O            models.Order
	New          bool
	StatusLabel  string
	PayLabel     string
	Steps        []OrderStep
	Transfer     storecfg.Transfer
	ShowTransfer bool
	WhatsAppURL  template.URL
	SendOnWA     bool
	InvoiceURL   string
	Pickup       *storecfg.PickupPoint
	PayResult    string
	Reviews      []ReviewItem // productos por calificar (pedido entregado)
	ReviewMsg    string
}

var statusLabels = map[string]string{
	models.OrderPendingPayment: "Esperando pago", models.OrderNew: "Recibido", models.OrderPreparing: "Preparando",
	models.OrderReady: "Listo para recoger", models.OrderShipped: "En camino", models.OrderDelivered: "Entregado",
	models.OrderCancelled: "Cancelado",
}

var payLabels = map[string]string{
	payments.MethodTransfer: "Transferencia / depósito", payments.MethodCashOnPickup: "Pago al recoger",
	payments.MethodCashOnDelivery: "Efectivo contra entrega", payments.MethodCardOnDelivery: "Tarjeta contra entrega",
	payments.MethodWhatsApp: "Por WhatsApp", payments.MethodMercadoPago: "Mercado Pago",
}

func (s *Server) OrderPage(w http.ResponseWriter, r *http.Request, token string) {
	pd, _, t := s.base(w, r)
	var o models.Order
	if err := models.DB().Preload("Items").Where("tenant_id = ? AND public_token = ?", t.ID, token).First(&o).Error; err != nil {
		s.NotFound(w, r)
		return
	}
	ov := &OrderView{O: o, New: r.URL.Query().Get("new") == "1", StatusLabel: statusLabels[o.Status], PayLabel: payLabels[o.PaymentMethod],
		Transfer: pd.Cfg.Checkout.Payments.Transfer, PayResult: r.URL.Query().Get("payment")}
	ov.ShowTransfer = o.PaymentMethod == payments.MethodTransfer && ov.Transfer.CLABE != ""
	flow := []string{models.OrderNew, models.OrderPreparing, models.OrderReady, models.OrderDelivered}
	if o.DeliveryMethod == "delivery" {
		flow = []string{models.OrderNew, models.OrderPreparing, models.OrderShipped, models.OrderDelivered}
	}
	reached := -1
	for i, st := range flow {
		if st == o.Status {
			reached = i
		}
	}
	if o.Status == models.OrderDelivered {
		reached = len(flow) - 1
	}
	for i, st := range flow {
		ov.Steps = append(ov.Steps, OrderStep{Label: statusLabels[st], Done: i <= reached, Active: i == reached})
	}
	if pd.Cfg.Contact.WhatsApp != "" {
		ov.WhatsAppURL = theme.WhatsAppLink(pd.Cfg.Contact.WhatsApp, whatsappSummary(pd.S.Name, &o))
		ov.SendOnWA = o.PaymentMethod == payments.MethodWhatsApp
	}
	if o.TicketSyncID != "" {
		ov.InvoiceURL = s.Cfg.InvoicePortalBase + "/" + o.TicketSyncID
	}
	if o.DeliveryMethod == "pickup" {
		for i := range pd.Cfg.Pickup {
			if pd.Cfg.Pickup[i].Key == o.PickupKey {
				ov.Pickup = &pd.Cfg.Pickup[i]
			}
		}
	}
	ov.Reviews = reviewItems(&o, pd.Cfg)
	ov.ReviewMsg = map[string]string{
		"thanks":    "Gracias por tu reseña. La tienda la publicará en cuanto la revise.",
		"published": "Gracias por tu reseña. Ya está publicada.", "duplicate": "Ya habías calificado ese producto.",
		"missing": "Elige de 1 a 5 estrellas.", "closed": "Este pedido todavía no se puede calificar.", "error": "No se pudo guardar tu reseña; intenta de nuevo.",
	}[r.URL.Query().Get("review")]
	pd.Order = ov
	pd.Title = "Pedido " + o.Number
	pd.Meta.Title = "Pedido " + o.Number + " · " + pd.S.Name
	pd.Meta.Robots = "noindex, nofollow"
	s.render(w, r, pd, "page:order", http.StatusOK)
}

// whatsappSummary: el mensaje prellenado para el comercio. Lleva folio y renglones
// para que quien atiende el chat no tenga que abrir nada más.
func whatsappSummary(store string, o *models.Order) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Hola %s, hice el pedido %s en la tienda en línea:\n", store, o.Number)
	for _, it := range o.Items {
		fmt.Fprintf(&b, "• %s × %s — %s\n", money.FormatQty(it.QtyMilli, it.IsBulk), it.Name, money.Format(it.LineTotalCents))
	}
	if o.ShippingCents > 0 {
		fmt.Fprintf(&b, "Envío: %s\n", money.Format(o.ShippingCents))
	}
	fmt.Fprintf(&b, "Total: %s\n", money.Format(o.TotalCents))
	if o.DeliveryMethod == "pickup" {
		fmt.Fprintf(&b, "Recojo en: %s\n", o.PickupName)
	} else {
		fmt.Fprintf(&b, "Entregar en: %s, %s, CP %s\n", o.AddrStreet, o.AddrColony, o.AddrZip)
	}
	fmt.Fprintf(&b, "A nombre de: %s", o.CustomerName)
	return b.String()
}

func randomToken() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func limit(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if strings.TrimSpace(x) == v {
			return true
		}
	}
	return false
}

// ---- Limitador por IP (memoria) ----

type rateLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newRateLimiter() *rateLimiter { return &rateLimiter{hits: map[string][]time.Time{}} }

func (l *rateLimiter) allow(key string, max int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	// Poda ocasional: el mapa no debe crecer sin fin con IPs de internet abierto.
	if len(l.hits) > 20000 {
		for k, v := range l.hits {
			if len(v) == 0 || now.Sub(v[len(v)-1]) > window {
				delete(l.hits, k)
			}
		}
	}
	return true
}
