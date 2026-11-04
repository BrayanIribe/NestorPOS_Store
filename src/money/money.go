// Package money concentra TODAS las conversiones de dinero entre la escala del POS y
// los centavos de la tienda. Si alguna cuenta de dinero aparece fuera de este
// paquete, es un bug esperando a pasar: aquí ya hubo uno de 10× (tasas) y el
// documento de integración de agosto trae otro de 1000× (escala de precios).
package money

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	// ScaleMicro: los builds del POS posteriores a migrate.v2 (9-jun-2026) guardan
	// precios y existencias ×1_000_000 (numbers.Scale). El snapshot de sucursal copia
	// el valor crudo y NO trae la escala.
	ScaleMicro int64 = 1_000_000
	// ScaleMilli: builds anteriores (×1000). El §8.4 del documento de integración
	// todavía la da como vigente; ya no lo es.
	ScaleMilli int64 = 1_000

	// TaxRateUnit: mx_iva/mx_ieps son porcentaje × 10 000, o sea tasa × 1e6
	// (160000 → 0.16). NO es la escala "ValorMax" pequeña del catálogo SAT.
	TaxRateUnit = 1_000_000.0

	// OfferMoneyScale: el discount_value monetario de las ofertas (tipos 1 y 2)
	// siempre va ×1_000_000, sin importar el build (lo fija el modal de ofertas).
	OfferMoneyScale int64 = 1_000_000

	// QtyMilli: la tienda maneja cantidades en milésimas (1 pieza = 1000).
	QtyMilli int64 = 1000
)

// ResolveScale elige la escala de un payload: la explícita (si algún día el POS
// la manda, como ya hace con los tickets), si no la fijada en el tenant, y si no
// la vigente (micro).
func ResolveScale(payloadScale, tenantScale int64) int64 {
	for _, s := range []int64{payloadScale, tenantScale} {
		if s == ScaleMicro || s == ScaleMilli {
			return s
		}
	}
	return ScaleMicro
}

// SuspectScale avisa cuando la escala elegida da precios absurdos: con escala micro
// una mediana menor a $1.00 casi seguro es un POS viejo (milli). No corrige solo
// —un catálogo de dulces sueltos puede tener mediana baja—, sólo marca al tenant
// para que soporte lo revise.
func SuspectScale(prices []int64, scale int64) bool {
	var ps []int64
	for _, p := range prices {
		if p > 0 {
			ps = append(ps, p)
		}
	}
	if len(ps) < 10 {
		return false
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i] < ps[j] })
	median := ps[len(ps)/2]
	if scale == ScaleMicro {
		return median < ScaleMicro // < $1.00
	}
	return median > 1_000_000*ScaleMilli/100 // > $10,000.00 con escala milli
}

// ToCents convierte un monto crudo a centavos (redondeo al más cercano).
func ToCents(raw, scale int64) int64 {
	if scale <= 0 {
		scale = ScaleMicro
	}
	return int64(math.Round(float64(raw) * 100 / float64(scale)))
}

// LineTotalCents calcula el importe de un renglón como lo cobra el POS
// (structs/pos.controller.structs.go):
//
//   - Precio CON impuestos: el bruto (precio × cantidad) se cierra a centavos y es
//     lo que se cobra.
//   - Precio SIN impuestos: el subtotal se cierra a centavos y IEPS e IVA se calculan
//     de forma INDEPENDIENTE sobre ese subtotal (no en cascada), cada uno cerrado a
//     centavos.
//
// Copiar la regla exacta importa: el pedido se convierte en venta en el POS, y un
// centavo de diferencia entre lo que pagó el comprador y lo que el POS cobra es un
// descuadre de corte.
func LineTotalCents(raw, scale, qtyMilli, iva, ieps int64, pricesIncludeTaxes bool) int64 {
	if raw <= 0 || qtyMilli <= 0 {
		return 0
	}
	if scale <= 0 {
		scale = ScaleMicro
	}
	qty := float64(qtyMilli) / float64(QtyMilli)
	amountCents := math.Round(float64(raw) * qty * 100 / float64(scale))
	if pricesIncludeTaxes || (iva <= 0 && ieps <= 0) {
		return int64(amountCents)
	}
	var taxes float64
	if ieps > 0 {
		taxes += math.Round(amountCents * float64(ieps) / TaxRateUnit)
	}
	if iva > 0 {
		taxes += math.Round(amountCents * float64(iva) / TaxRateUnit)
	}
	return int64(amountCents + taxes)
}

// UnitPriceCents: precio al público de UNA unidad (lo que se exhibe).
func UnitPriceCents(raw, scale, iva, ieps int64, pricesIncludeTaxes bool) int64 {
	return LineTotalCents(raw, scale, QtyMilli, iva, ieps, pricesIncludeTaxes)
}

// OfferRaw aplica un descuento de oferta tipo 0 (descuento por producto) al precio
// CRUDO, igual que applyDiscount del motor de ofertas del POS (offer.engine.js): el
// descuento se aplica sobre el precio tal como está guardado (bruto si el producto
// incluye impuestos, base si no) y los impuestos se calculan después. list trae los
// cinco niveles crudos (para el tipo 3). Una "oferta" que subiría el precio no se
// aplica.
func OfferRaw(raw, scale int64, discountType uint, discountValue int64, list [5]int64) int64 {
	if scale <= 0 {
		scale = ScaleMicro
	}
	// El valor monetario de la oferta viene ×1e6 siempre; se lleva a la escala del
	// producto (que en un POS viejo es ×1000).
	toScale := func(v int64) int64 { return int64(math.Round(float64(v) * float64(scale) / float64(OfferMoneyScale))) }
	out := raw
	switch discountType {
	case 0: // porcentaje entero
		if discountValue > 0 && discountValue < 100 {
			out = int64(math.Round(float64(raw) * (1 - float64(discountValue)/100)))
		}
	case 1: // $ menos por unidad
		out = raw - toScale(discountValue)
	case 2: // precio fijo por unidad
		out = toScale(discountValue)
	case 3: // precio de otra lista (índice 0-4)
		if discountValue >= 0 && discountValue <= 4 {
			out = list[discountValue]
		}
	}
	if out <= 0 || out >= raw {
		return raw
	}
	return out
}

// Format: "$1,234.50" (formato mexicano, siempre 2 decimales).
func Format(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	whole := cents / 100
	frac := cents % 100
	s := fmt.Sprintf("%d", whole)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := fmt.Sprintf("$%s.%02d", b.String(), frac)
	if neg {
		return "-" + out
	}
	return out
}

// FormatQty muestra una cantidad en milésimas: "3" o "1.250".
func FormatQty(milli int64, bulk bool) string {
	if !bulk && milli%QtyMilli == 0 {
		return fmt.Sprintf("%d", milli/QtyMilli)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", float64(milli)/float64(QtyMilli)), "0"), ".")
}

// DiscountPercent redondeado para la insignia "-24 %".
func DiscountPercent(before, after int64) int {
	if before <= 0 || after >= before {
		return 0
	}
	return int(math.Round(float64(before-after) * 100 / float64(before)))
}

// RawForLevel recorre el nivel hacia atrás hasta un precio vendible, como hace el
// POS con el nivel del cliente: nivel 3 en cero → 2 → 1 → 0. Con datos de nfact
// sólo viene el nivel 0 (el precio efectivo de la tienda).
func RawForLevel(prices [5]int64, level int) int64 {
	if level < 0 || level > 4 {
		level = 0
	}
	for l := level; l >= 0; l-- {
		if prices[l] > 0 {
			return prices[l]
		}
	}
	return 0
}
