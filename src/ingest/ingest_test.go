package ingest

import "testing"

// El disponible se suma SÓLO de las ubicaciones surtibles y una remota con dato viejo
// no cuenta (mejor "agotado" que sobrevender).
func TestAvailableFrom(t *testing.T) {
	locs := map[string]SyncStockLocation{
		"local:1": {Key: "local:1", IsLocal: true},
		"local:2": {Key: "local:2", IsLocal: true},
		"sys:7:1": {Key: "sys:7:1", Stale: true},
		"sys:8:1": {Key: "sys:8:1"},
	}
	values := map[string]int64{"local:1": 5, "local:2": 3, "sys:7:1": 100, "sys:8:1": 7}
	// Sin elección: todos los almacenes LOCALES (nunca otras sucursales).
	if got := availableFrom(values, surtibleKeys(nil, locs), locs); got != 8 {
		t.Fatalf("default locales: got %d want 8", got)
	}
	// Elección explícita, con una remota vieja que se ignora.
	keys := surtibleKeys([]string{"local:1", "sys:7:1", "sys:8:1"}, locs)
	if got := availableFrom(values, keys, locs); got != 12 {
		t.Fatalf("explícitas: got %d want 12", got)
	}
	// Existencias negativas (inventario del POS descuadrado) no restan.
	if got := availableFrom(map[string]int64{"local:1": -4, "local:2": 2}, surtibleKeys(nil, locs), locs); got != 2 {
		t.Fatalf("negativos: got %d want 2", got)
	}
}

func TestRawForLevelFallsBack(t *testing.T) {
	prices := [5]int64{100, 0, 80, 0, 0}
	if RawForLevel(prices, 3) != 80 || RawForLevel(prices, 1) != 100 || RawForLevel(prices, 0) != 100 {
		t.Fatal("el nivel en cero debe recorrerse hacia atrás como en el POS")
	}
	if RawForLevel([5]int64{}, 2) != 0 {
		t.Fatal("sin precio = 0 (no se publica)")
	}
}

func TestKnownKinds(t *testing.T) {
	for _, k := range []string{KindCatalogBatch, KindProductImageBatch, KindBusinessInfo, KindOfferFull} {
		if !knownKind(k) {
			t.Errorf("%s debería conocerse", k)
		}
	}
	for _, k := range []string{"transfer_request", "kind_del_futuro", ""} {
		if knownKind(k) {
			t.Errorf("%q debería ignorarse con ok:true", k)
		}
	}
}
