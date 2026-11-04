package admin

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"gorm.io/gorm"

	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/notify"
	"nestorpos_store/src/stock"
)

// Pedidos del gestor. El comercio ve, cobra (pagos fuera de línea), avanza y
// cancela. Con Nestor POS conectado, la caja también avanza el pedido (ingest
// OrderStatus); las dos vías pasan por las mismas reglas de existencia (stock).

const ordersPerPage = 40

var orderStatusLabel = map[string]string{
	models.OrderPendingPayment: "Esperando pago", models.OrderNew: "Nuevo", models.OrderPreparing: "Preparando",
	models.OrderReady: "Listo para recoger", models.OrderShipped: "En camino", models.OrderDelivered: "Entregado",
	models.OrderCancelled: "Cancelado",
}

var payStatusLabel = map[string]string{
	models.PaymentPending: "Pago pendiente", models.PaymentPaid: "Pagado", models.PaymentFailed: "Pago rechazado",
	models.PaymentRefunded: "Reembolsado", models.PaymentOffline: "Por cobrar",
}

var payMethodLabel = map[string]string{
	"transfer": "Transferencia / depósito", "cash_on_pickup": "Pago al recoger", "cash_on_delivery": "Efectivo contra entrega",
	"card_on_delivery": "Tarjeta contra entrega", "whatsapp": "Por WhatsApp", "mercadopago": "Mercado Pago",
}

// Filtros (pills) del listado.
var orderFilters = []struct{ Key, Label string }{
	{"atender", "Por atender"}, {"pago", "Esperando pago"}, {"entregados", "Entregados"}, {"cancelados", "Cancelados"}, {"todos", "Todos"},
}

func orderFilter(q *gorm.DB, key string) *gorm.DB {
	switch key {
	case "pago":
		return q.Where("status = ?", models.OrderPendingPayment)
	case "entregados":
		return q.Where("status = ?", models.OrderDelivered)
	case "cancelados":
		return q.Where("status = ?", models.OrderCancelled)
	case "todos":
		return q
	}
	return q.Where("status IN ?", []string{models.OrderNew, models.OrderPreparing, models.OrderReady, models.OrderShipped})
}

type orderRow struct {
	models.Order
	StatusLabel, PayLabel, MethodLabel, Total, When string
}

func (h *Handler) rowOf(o models.Order) orderRow {
	return orderRow{Order: o, StatusLabel: orderStatusLabel[o.Status], PayLabel: payStatusLabel[o.PaymentStatus],
		MethodLabel: firstNonEmpty(payMethodLabel[o.PaymentMethod], o.PaymentMethod), Total: money.Format(o.TotalCents),
		When: o.CreatedAt.In(h.loc()).Format("02/01/2006 15:04")}
}

func (h *Handler) pedidos(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Pedidos", SecPedidos)
	db := models.DB()
	f := r.URL.Query().Get("f")
	if f == "" {
		f = "atender"
	}
	qs := strings.TrimSpace(r.URL.Query().Get("q"))
	base := func() *gorm.DB {
		q := db.Model(&models.Order{}).Where("tenant_id = ?", v.Tenant.ID)
		if qs != "" {
			like := "%" + strings.NewReplacer("%", "", "_", "").Replace(qs) + "%"
			q = q.Where("number LIKE ? OR customer_name LIKE ? OR customer_phone LIKE ? OR customer_email LIKE ?", like, like, like, like)
		}
		return q
	}
	counts := map[string]int64{}
	for _, of := range orderFilters {
		var n int64
		orderFilter(base(), of.Key).Count(&n)
		counts[of.Key] = n
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("p"))
	if page < 1 {
		page = 1
	}
	var os []models.Order
	orderFilter(base(), f).Order("id DESC").Limit(ordersPerPage).Offset((page - 1) * ordersPerPage).Find(&os)
	rows := make([]orderRow, 0, len(os))
	for _, o := range os {
		rows = append(rows, h.rowOf(o))
	}
	v.Data["pedidos"], v.Data["filtros"], v.Data["conteos"], v.Data["f"], v.Data["q"] = rows, orderFilters, counts, f, qs
	if total := counts[f]; int64(page*ordersPerPage) < total {
		v.Data["siguiente"] = page + 1
	}
	if page > 1 {
		v.Data["anterior"] = page - 1
	}
	render(w, tPedidos, v)
}

func (h *Handler) loadOrder(r *http.Request, tenantID uint) (*models.Order, error) {
	id, _ := strconv.Atoi(mux.Vars(r)["id"])
	var o models.Order
	err := models.DB().Preload("Items").Where("id = ? AND tenant_id = ?", id, tenantID).First(&o).Error
	return &o, err
}

// acciones posibles según el estado.
type orderAction struct{ Key, Label, Class string }

func orderActions(o *models.Order) []orderAction {
	var out []orderAction
	payable := o.PaymentStatus != models.PaymentPaid && o.PaymentStatus != models.PaymentRefunded && o.PaymentMethod != "mercadopago"
	if o.Status != models.OrderCancelled && o.Status != models.OrderDelivered && payable {
		out = append(out, orderAction{"pagado", "Marcar como pagado", "primary"})
	}
	next := map[string][]string{
		models.OrderNew:       {models.OrderPreparing},
		models.OrderPreparing: {models.OrderReady},
		models.OrderReady:     {models.OrderDelivered},
		models.OrderShipped:   {models.OrderDelivered},
	}[o.Status]
	if o.DeliveryMethod == "delivery" && o.Status == models.OrderPreparing {
		next = []string{models.OrderShipped}
	}
	for _, s := range next {
		label := map[string]string{models.OrderPreparing: "Empezar a preparar", models.OrderReady: "Listo para recoger",
			models.OrderShipped: "Enviado", models.OrderDelivered: "Entregado"}[s]
		out = append(out, orderAction{"estado:" + s, label, ""})
	}
	return out
}

func (h *Handler) pedidoVer(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Pedido", SecPedidos)
	o, err := h.loadOrder(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h.renderPedido(w, v, o)
}

type itemRow struct {
	Name, Code, Qty, Unit, Total string
}

type eventRow struct{ When, Text string }

func (h *Handler) renderPedido(w http.ResponseWriter, v *view, o *models.Order) {
	v.Title = "Pedido " + o.Number
	v.Data["o"] = h.rowOf(*o)
	items := make([]itemRow, 0, len(o.Items))
	for _, it := range o.Items {
		items = append(items, itemRow{Name: it.Name, Code: it.Barcode, Qty: money.FormatQty(it.QtyMilli, it.IsBulk),
			Unit: money.Format(it.UnitPriceCents), Total: money.Format(it.LineTotalCents)})
	}
	v.Data["items"] = items
	v.Data["subtotal"], v.Data["envio"] = money.Format(o.SubtotalCents), money.Format(o.ShippingCents)
	v.Data["acciones"] = orderActions(o)
	v.Data["cancelable"] = o.Status != models.OrderCancelled && o.Status != models.OrderDelivered
	v.Data["enCaja"] = o.POSAckedAt != nil
	var evs []models.OrderEvent
	models.DB().Where("order_id = ?", o.ID).Order("id DESC").Limit(50).Find(&evs)
	rows := make([]eventRow, 0, len(evs))
	for _, e := range evs {
		rows = append(rows, eventRow{When: e.CreatedAt.In(h.loc()).Format("02/01 15:04"), Text: eventText(e)})
	}
	v.Data["eventos"] = rows
	render(w, tPedido, v)
}

func eventText(e models.OrderEvent) string {
	switch e.Kind {
	case "created":
		return "Pedido recibido (" + firstNonEmpty(orderStatusLabel[e.Detail], e.Detail) + ")"
	case "payment":
		return "Pasarela: " + e.Detail
	case "pos_update":
		return "Nestor POS: " + e.Detail
	case "stock":
		return "Existencias: " + e.Detail
	case "admin":
		return e.Detail
	}
	return e.Kind + ": " + e.Detail
}

func (h *Handler) pedidoAccion(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Pedido", SecPedidos)
	o, err := h.loadOrder(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	who := v.User.Name
	if who == "" {
		who = v.User.Email
	}
	acc := r.PostFormValue("accion")
	allowed := acc == "cancelar"
	for _, a := range orderActions(o) {
		if a.Key == acc {
			allowed = true
		}
	}
	if acc == "cancelar" && (o.Status == models.OrderCancelled || o.Status == models.OrderDelivered) {
		allowed = false
	}
	if !allowed {
		v.Error = "Esa acción ya no aplica a este pedido (puede que lo haya movido la caja). Revisa su estado."
		h.renderPedido(w, v, o)
		return
	}
	err = models.DB().Transaction(func(tx *gorm.DB) error {
		vals := map[string]any{"updated_at": time.Now().UTC()}
		var note string
		switch {
		case acc == "pagado":
			vals["payment_status"] = models.PaymentPaid
			if o.Status == models.OrderPendingPayment {
				vals["status"] = models.OrderNew
			}
			note = "Marcado como pagado por " + who
		case acc == "cancelar":
			motivo := strings.TrimSpace(r.PostFormValue("motivo"))
			if utf8.RuneCountInString(motivo) > 200 {
				motivo = string([]rune(motivo)[:200])
			}
			vals["status"], vals["status_note"] = models.OrderCancelled, motivo
			note = "Cancelado por " + who
			if motivo != "" {
				note += ": " + motivo
			}
		case strings.HasPrefix(acc, "estado:"):
			st := strings.TrimPrefix(acc, "estado:")
			vals["status"] = st
			note = fmt.Sprintf("%s → %s (%s)", orderStatusLabel[o.Status], orderStatusLabel[st], who)
		}
		if err := tx.Model(&models.Order{}).Where("id = ?", o.ID).Updates(vals).Error; err != nil {
			return err
		}
		if err := tx.Create(&models.OrderEvent{OrderID: o.ID, Kind: "admin", Detail: truncateStr(note, 500)}).Error; err != nil {
			return err
		}
		switch {
		case acc == "pagado":
			if o.Status == models.OrderPendingPayment { // ahora sí es un pedido
				o.Status = models.OrderNew
				notify.Order(tx, o, notify.KindNew)
				notify.Order(tx, o, notify.KindReceived)
			}
			return stock.Paid(tx, o)
		case acc == "cancelar":
			o.StatusNote = fmt.Sprint(vals["status_note"])
			notify.Order(tx, o, notify.KindCancelled)
			return stock.Cancelled(tx, o)
		case strings.HasPrefix(acc, "estado:"):
			if k := notify.KindForStatus(strings.TrimPrefix(acc, "estado:")); k != "" {
				notify.Order(tx, o, k)
			}
			if acc == "estado:"+models.OrderDelivered {
				return stock.HandedToPOS(tx, o) // entregado = venta concretada
			}
		}
		return nil
	})
	if err != nil {
		v.Error = "No se pudo guardar: " + err.Error()
		h.renderPedido(w, v, o)
		return
	}
	h.touch(v.Tenant.ID) // existencias
	redirect(w, r, fmt.Sprintf("/admin/pedidos/%d?aviso=guardado", o.ID))
}

func truncateStr(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
