package ingest

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/httpx"
	"nestorpos_store/src/models"
	"nestorpos_store/src/notify"
	"nestorpos_store/src/stock"
)

// Pedidos hacia el POS. La tienda no puede alcanzar al POS (vive detrás de NAT), así
// que es el POS quien JALA, con la misma URL y la misma X-Branch-Key del sistema
// conectado. Es el patrón de la agenda digital (el POS sólo llama hacia afuera) sobre
// el canal que ya existe para el catálogo.
//
//	GET  /api/v1/branch/store/orders          pedidos nuevos sin acuse
//	POST /api/v1/branch/store/orders/ack      {"order_uuids": [...]}
//	POST /api/v1/branch/store/orders/status   {"order_uuid", "status", "note", "ticket_sync_uuid", "ticket_folio"}

func (h *Handlers) PendingOrders(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var orders []models.Order
	models.DB().Preload("Items").
		Where("tenant_id = ? AND status = ? AND pos_acked_at IS NULL", t.ID, models.OrderNew).
		Order("id").Limit(limit).Find(&orders)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "orders": orders})
}

func (h *Handlers) AckOrders(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	var body struct {
		OrderUUIDs []string `json:"order_uuids"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil || len(body.OrderUUIDs) == 0 {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "order_uuids requerido"})
		return
	}
	now := time.Now().UTC()
	res := models.DB().Model(&models.Order{}).
		Where("tenant_id = ? AND uuid IN ? AND pos_acked_at IS NULL", t.ID, body.OrderUUIDs).
		Update("pos_acked_at", now)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "acked": res.RowsAffected})
}

// transiciones permitidas desde el POS.
var posTransitions = map[string][]string{
	models.OrderNew:       {models.OrderPreparing, models.OrderReady, models.OrderShipped, models.OrderDelivered, models.OrderCancelled},
	models.OrderPreparing: {models.OrderReady, models.OrderShipped, models.OrderDelivered, models.OrderCancelled},
	models.OrderReady:     {models.OrderDelivered, models.OrderCancelled},
	models.OrderShipped:   {models.OrderDelivered, models.OrderCancelled},
}

func (h *Handlers) OrderStatus(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	var body struct {
		OrderUUID      string `json:"order_uuid"`
		Status         string `json:"status"`
		Note           string `json:"note"`
		TicketSyncUUID string `json:"ticket_sync_uuid"`
		TicketFolio    string `json:"ticket_folio"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil || body.OrderUUID == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "order_uuid y status requeridos"})
		return
	}
	db := models.DB()
	var o models.Order
	if err := db.Where("tenant_id = ? AND uuid = ?", t.ID, body.OrderUUID).First(&o).Error; err != nil {
		httpx.WriteJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "pedido inexistente"})
		return
	}
	vals := map[string]any{}
	if body.Status != "" && body.Status != o.Status {
		allowed := false
		for _, s := range posTransitions[o.Status] {
			if s == body.Status {
				allowed = true
			}
		}
		if !allowed {
			httpx.WriteJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "transición inválida", "from": o.Status, "to": body.Status})
			return
		}
		vals["status"] = body.Status
	}
	if body.Note != "" {
		vals["status_note"] = truncate(strings.TrimSpace(body.Note), 255)
	}
	if body.TicketSyncUUID != "" {
		vals["ticket_sync_id"] = body.TicketSyncUUID
	}
	if body.TicketFolio != "" {
		vals["ticket_folio"] = body.TicketFolio
	}
	prevStatus := o.Status
	if len(vals) > 0 {
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&o).Updates(vals).Error; err != nil {
				return err
			}
			detail, _ := json.Marshal(vals)
			if err := tx.Create(&models.OrderEvent{OrderID: o.ID, Kind: "pos_update", Detail: truncate(string(detail), 500)}).Error; err != nil {
				return err
			}
			// Existencias: cancelar devuelve; venta registrada o entregado libera
			// los apartados (y, si se paga al recoger, descuenta lo del gestor).
			if body.Status != "" && body.Status != prevStatus {
				if k := notify.KindForStatus(body.Status); k != "" {
					cp := o
					if body.Note != "" {
						cp.StatusNote = body.Note
					}
					notify.Order(tx, &cp, k)
				}
			}
			switch {
			case body.Status == models.OrderCancelled:
				return stock.Cancelled(tx, &o)
			case body.TicketSyncUUID != "" || body.Status == models.OrderDelivered:
				return stock.HandedToPOS(tx, &o)
			}
			return nil
		})
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
