package money

import "testing"

func TestUnitPriceScales(t *testing.T) {
	cases := []struct {
		name       string
		raw, scale int64
		iva, ieps  int64
		includes   bool
		want       int64
	}{
		// Dato real de producción (bin/nestor.db): BOMBON ... price0 = 42000000.
		{"micro con impuestos", 42_000_000, ScaleMicro, 0, 0, true, 4200},
		{"milli (POS viejo)", 15_500, ScaleMilli, 160000, 0, true, 1550},
		{"sin impuestos IVA 16", 100_000_000, ScaleMicro, 160000, 0, false, 11600},
		// IVA e IEPS INDEPENDIENTES sobre la base: 100 + 8 + 16, no 100 × 1.08 × 1.16.
		{"IEPS 8 + IVA 16", 100_000_000, ScaleMicro, 160000, 80000, false, 12400},
		{"frontera IVA 8", 50_000_000, ScaleMicro, 80000, 0, false, 5400},
		{"exento", 23_500_000, ScaleMicro, 0, 0, false, 2350},
		{"precio cero", 0, ScaleMicro, 160000, 0, false, 0},
	}
	for _, c := range cases {
		if got := UnitPriceCents(c.raw, c.scale, c.iva, c.ieps, c.includes); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
}

func TestLineTotalBulkClosesToCents(t *testing.T) {
	// 1.055 kg × $77.00 = $81.235 → el POS cobra $81.24 (cierra el bruto a centavos).
	if got := LineTotalCents(77_000_000, ScaleMicro, 1055, 0, 0, true); got != 8124 {
		t.Fatalf("granel: got %d want 8124", got)
	}
}

func TestLineTotalTaxesPerComponent(t *testing.T) {
	// 3 × $10.333 sin impuestos con IVA 16: subtotal 31.00 (30.999 → 31.00), IVA 4.96.
	if got := LineTotalCents(10_333_000, ScaleMicro, 3000, 160000, 0, false); got != 3596 {
		t.Fatalf("got %d want 3596", got)
	}
}

func TestResolveScale(t *testing.T) {
	if ResolveScale(0, 0) != ScaleMicro {
		t.Fatal("default debe ser micro")
	}
	if ResolveScale(0, ScaleMilli) != ScaleMilli {
		t.Fatal("override del tenant")
	}
	if ResolveScale(ScaleMicro, ScaleMilli) != ScaleMicro {
		t.Fatal("el payload manda")
	}
	if ResolveScale(777, 0) != ScaleMicro {
		t.Fatal("escala basura se ignora")
	}
}

func TestSuspectScale(t *testing.T) {
	milliPrices := []int64{15_500, 22_000, 8_000, 120_000, 45_000, 9_900, 33_000, 18_000, 60_000, 12_000, 7_500}
	if !SuspectScale(milliPrices, ScaleMicro) {
		t.Fatal("precios de un POS viejo leídos como micro deben levantar sospecha")
	}
	microPrices := make([]int64, len(milliPrices))
	for i, p := range milliPrices {
		microPrices[i] = p * 1000
	}
	if SuspectScale(microPrices, ScaleMicro) {
		t.Fatal("precios normales no son sospechosos")
	}
}

func TestOfferRaw(t *testing.T) {
	list := [5]int64{100_000_000, 90_000_000, 0, 0, 0} // $100 / $90 a escala micro
	if got := OfferRaw(100_000_000, ScaleMicro, 0, 24, list); got != 76_000_000 {
		t.Errorf("%%: got %d", got)
	}
	if got := OfferRaw(100_000_000, ScaleMicro, 1, 15_000_000, list); got != 85_000_000 {
		t.Errorf("$ menos: got %d", got)
	}
	if got := OfferRaw(100_000_000, ScaleMicro, 2, 79_900_000, list); got != 79_900_000 {
		t.Errorf("fijo: got %d", got)
	}
	if got := OfferRaw(100_000_000, ScaleMicro, 3, 1, list); got != 90_000_000 {
		t.Errorf("lista: got %d", got)
	}
	if got := OfferRaw(100_000_000, ScaleMicro, 2, 120_000_000, list); got != 100_000_000 {
		t.Errorf("un precio 'de oferta' mayor al normal no se aplica: got %d", got)
	}
	// POS viejo (×1000): el valor de la oferta sigue llegando ×1e6 y se reescala.
	if got := OfferRaw(100_000, ScaleMilli, 2, 79_900_000, [5]int64{100_000}); got != 79_900 {
		t.Errorf("fijo en escala milli: got %d", got)
	}
	// Producto SIN impuestos: el precio fijo es base y el IVA va encima.
	base := OfferRaw(100_000_000, ScaleMicro, 2, 50_000_000, list)
	if got := UnitPriceCents(base, ScaleMicro, 160000, 0, false); got != 5800 {
		t.Errorf("fijo + IVA: got %d want 5800", got)
	}
}

func TestFormat(t *testing.T) {
	for cents, want := range map[int64]string{0: "$0.00", 7890: "$78.90", 1185631: "$11,856.31", 100000000: "$1,000,000.00", -550: "-$5.50"} {
		if got := Format(cents); got != want {
			t.Errorf("Format(%d) = %s, want %s", cents, got, want)
		}
	}
}
