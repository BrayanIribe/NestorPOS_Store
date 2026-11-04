// Package stock — existencias que mueven los pedidos de la tienda.
//
// Regla (decidida con el comercio, nov-2026):
//
//   - La existencia se toca cuando el pedido se PAGA, no al crearlo: un carrito
//     abandonado no aparta mercancía. Con pago en línea es la confirmación de la
//     pasarela; con pago al recoger / contra entrega es cuando la caja registra la
//     venta (ticket) o lo entrega.
//   - Producto capturado en el gestor (Source manual): la tienda es dueña de su
//     existencia y la descuenta de verdad (Available, StockTotal, StockJSON local).
//   - Producto de Nestor POS: la existencia la manda la caja. La tienda APARTA
//     (Reserved) y el disponible es lo de la caja menos lo apartado, hasta que la
//     caja registra la venta; ahí se libera el apartado y manda la caja.
//   - Cancelar devuelve lo que el pedido había tocado.
//   - Sólo cuentan los productos que controlan existencia (StockTracked).
//
// Order.StockState lleva la cuenta para que cada paso se aplique una sola vez:
// "" (nada) → committed (descontado/apartado) → handed (la caja ya tiene la venta;
// apartados liberados) → released (cancelado; devuelto).
package stock

import (
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
)

const (
	StateNone      = ""
	StateCommitted = "committed"
	StateHanded    = "handed"
	StateReleased  = "released"
)

type line struct {
	p   models.Product
	qty int64 // en la escala del producto (la de la tienda)
}

func lines(tx *gorm.DB, o *models.Order) ([]line, error) {
	var t models.Tenant
	if err := tx.Select("id, monetary_scale").First(&t, o.TenantID).Error; err != nil {
		return nil, err
	}
	scale := t.MonetaryScale
	if scale <= 0 {
		scale = money.ScaleMicro
	}
	items := o.Items
	if items == nil {
		if err := tx.Where("order_id = ?", o.ID).Find(&items).Error; err != nil {
			return nil, err
		}
	}
	out := make([]line, 0, len(items))
	for _, it := range items {
		var p models.Product
		if tx.Where("tenant_id = ? AND sync_uuid = ?", o.TenantID, it.ProductUUID).First(&p).Error != nil || !p.StockTracked {
			continue
		}
		out = append(out, line{p: p, qty: it.QtyMilli * scale / money.QtyMilli})
	}
	return out, nil
}

func isPOS(p models.Product) bool { return p.Source == "npos" }

// moveLocal suma delta a la existencia de un producto del gestor.
func moveLocal(tx *gorm.DB, p models.Product, delta int64) error {
	values := map[string]int64{}
	_ = json.Unmarshal([]byte(p.StockJSON), &values)
	values["local"] += delta
	b, _ := json.Marshal(values)
	return tx.Model(&models.Product{}).Where("id = ?", p.ID).Updates(map[string]any{
		"available": gorm.Expr("available + ?", delta), "stock_total": gorm.Expr("stock_total + ?", delta),
		"stock_json": string(b),
	}).Error
}

// reserve aparta (delta > 0) o libera (delta < 0) un producto de la caja.
func reserve(tx *gorm.DB, p models.Product, delta int64) error {
	if delta < 0 && -delta > p.Reserved {
		delta = -p.Reserved // nunca bajo cero (un ajuste a mano o datos viejos)
	}
	if delta == 0 {
		return nil
	}
	return tx.Model(&models.Product{}).Where("id = ?", p.ID).Updates(map[string]any{
		"reserved": gorm.Expr("reserved + ?", delta), "available": gorm.Expr("available - ?", delta),
	}).Error
}

func setState(tx *gorm.DB, o *models.Order, state, detail string) error {
	if err := tx.Model(&models.Order{}).Where("id = ?", o.ID).Update("stock_state", state).Error; err != nil {
		return err
	}
	o.StockState = state
	return tx.Create(&models.OrderEvent{OrderID: o.ID, Kind: "stock", Detail: detail}).Error
}

// Paid — el pedido se pagó en línea: descuenta lo del gestor y aparta lo de la caja.
func Paid(tx *gorm.DB, o *models.Order) error {
	if o.StockState != StateNone {
		return nil
	}
	ls, err := lines(tx, o)
	if err != nil {
		return err
	}
	for _, l := range ls {
		if isPOS(l.p) {
			err = reserve(tx, l.p, l.qty)
		} else {
			err = moveLocal(tx, l.p, -l.qty)
		}
		if err != nil {
			return err
		}
	}
	return setState(tx, o, StateCommitted, fmt.Sprintf("pagado: %d renglón(es) con existencia", len(ls)))
}

// HandedToPOS — la caja registró la venta (o entregó el pedido). Lo de la caja ya
// lo descuenta ella: se liberan los apartados. Un pedido que llega aquí sin pago en
// línea (paga al recoger) descuenta en este momento lo del gestor.
func HandedToPOS(tx *gorm.DB, o *models.Order) error {
	if o.StockState == StateHanded || o.StockState == StateReleased {
		return nil
	}
	ls, err := lines(tx, o)
	if err != nil {
		return err
	}
	for _, l := range ls {
		switch {
		case isPOS(l.p) && o.StockState == StateCommitted:
			err = reserve(tx, l.p, -l.qty)
		case !isPOS(l.p) && o.StockState == StateNone:
			err = moveLocal(tx, l.p, -l.qty)
		}
		if err != nil {
			return err
		}
	}
	return setState(tx, o, StateHanded, "venta registrada en la caja")
}

// Cancelled — el pedido se canceló: devuelve lo que había tocado. Lo de la caja,
// si ella ya tenía la venta, lo devuelve la caja al cancelarla allá.
func Cancelled(tx *gorm.DB, o *models.Order) error {
	if o.StockState == StateNone || o.StockState == StateReleased {
		return nil
	}
	ls, err := lines(tx, o)
	if err != nil {
		return err
	}
	for _, l := range ls {
		switch {
		case isPOS(l.p) && o.StockState == StateCommitted:
			err = reserve(tx, l.p, -l.qty)
		case !isPOS(l.p):
			err = moveLocal(tx, l.p, l.qty)
		}
		if err != nil {
			return err
		}
	}
	return setState(tx, o, StateReleased, "cancelado: existencia devuelta")
}
