package stock

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
)

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "nstore-stock-*")
	os.Setenv("STORE_DB_DRIVER", "sqlite")
	os.Setenv("STORE_DB_DSN", "file:"+filepath.Join(dir, "t.db")+"?_pragma=busy_timeout(5000)")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

const u = money.ScaleMicro // una pieza

var seq int64

func prod(t *testing.T, tenant uint, uuid, source string, avail int64, tracked bool) {
	t.Helper()
	p := models.Product{TenantID: tenant, SyncUUID: uuid, Name: uuid, Slug: uuid, Source: source, StockTracked: tracked,
		Available: avail, StockTotal: avail}
	if source == "manual" {
		p.StockJSON = `{"local":` + itoa(avail) + `}`
	}
	if err := models.DB().Create(&p).Error; err != nil {
		t.Fatal(err)
	}
}

func itoa(n int64) string   { return strconv.FormatInt(n, 10) }
func fmtInt(n int64) string { return strconv.FormatInt(n, 10) }

func get(t *testing.T, tenant uint, uuid string) models.Product {
	t.Helper()
	var p models.Product
	if err := models.DB().Where("tenant_id = ? AND sync_uuid = ?", tenant, uuid).First(&p).Error; err != nil {
		t.Fatal(err)
	}
	return p
}

func order(t *testing.T, tenant uint, items ...models.OrderItem) *models.Order {
	t.Helper()
	seq++
	o := &models.Order{TenantID: tenant, UUID: "o-" + fmtInt(seq), PublicToken: "tk-" + fmtInt(seq), Items: items}
	if err := models.DB().Create(o).Error; err != nil {
		t.Fatal(err)
	}
	return o
}

func TestOrderStock(t *testing.T) {
	db := models.DB()
	ten := models.Tenant{UUID: "t1", Slug: "t1", Name: "T1", MonetaryScale: money.ScaleMicro}
	db.Create(&ten)
	prod(t, ten.ID, "man", "manual", 10*u, true)
	prod(t, ten.ID, "pos", "npos", 8*u, true)
	prod(t, ten.ID, "libre", "manual", 0, false)

	// ── Pago en línea: el del gestor se descuenta; el de la caja se aparta ──
	o := order(t, ten.ID,
		models.OrderItem{ProductUUID: "man", QtyMilli: 2000},
		models.OrderItem{ProductUUID: "pos", QtyMilli: 1500}, // granel: 1.5
		models.OrderItem{ProductUUID: "libre", QtyMilli: 5000})
	if err := Paid(db, o); err != nil {
		t.Fatal(err)
	}
	_ = Paid(db, o) // idempotente
	if p := get(t, ten.ID, "man"); p.Available != 8*u || p.StockTotal != 8*u || p.StockJSON != `{"local":8000000}` {
		t.Fatalf("manual tras pago: %+v", p)
	}
	if p := get(t, ten.ID, "pos"); p.Available != 8*u-1500000 || p.Reserved != 1500000 {
		t.Fatalf("npos tras pago: avail %d reserved %d", p.Available, p.Reserved)
	}
	if p := get(t, ten.ID, "libre"); p.Available != 0 {
		t.Fatalf("sin control no se toca: %d", p.Available)
	}

	// ── La caja registra la venta: se libera el apartado (la caja ya descuenta) ──
	if err := HandedToPOS(db, o); err != nil {
		t.Fatal(err)
	}
	if p := get(t, ten.ID, "pos"); p.Available != 8*u || p.Reserved != 0 {
		t.Fatalf("npos tras venta en caja: avail %d reserved %d", p.Available, p.Reserved)
	}
	if p := get(t, ten.ID, "man"); p.Available != 8*u {
		t.Fatalf("manual no se descuenta dos veces: %d", p.Available)
	}
	// Cancelar después: lo del gestor regresa; lo de la caja lo devuelve la caja.
	if err := Cancelled(db, o); err != nil {
		t.Fatal(err)
	}
	if p := get(t, ten.ID, "man"); p.Available != 10*u {
		t.Fatalf("manual tras cancelar: %d", p.Available)
	}
	if p := get(t, ten.ID, "pos"); p.Available != 8*u || p.Reserved != 0 {
		t.Fatalf("npos tras cancelar: avail %d reserved %d", p.Available, p.Reserved)
	}

	// ── Pago al recoger: nada hasta que la caja registra; ahí el del gestor ──
	o2 := order(t, ten.ID, models.OrderItem{ProductUUID: "man", QtyMilli: 3000}, models.OrderItem{ProductUUID: "pos", QtyMilli: 1000})
	if p := get(t, ten.ID, "man"); p.Available != 10*u {
		t.Fatalf("crear no toca: %d", p.Available)
	}
	if err := HandedToPOS(db, o2); err != nil {
		t.Fatal(err)
	}
	if p := get(t, ten.ID, "man"); p.Available != 7*u {
		t.Fatalf("manual al recoger: %d", p.Available)
	}
	if p := get(t, ten.ID, "pos"); p.Available != 8*u || p.Reserved != 0 {
		t.Fatalf("npos al recoger no se aparta: %d/%d", p.Available, p.Reserved)
	}

	// ── Pagado y cancelado antes de la caja: todo regresa ──
	o3 := order(t, ten.ID, models.OrderItem{ProductUUID: "pos", QtyMilli: 2000}, models.OrderItem{ProductUUID: "man", QtyMilli: 1000})
	_ = Paid(db, o3)
	if err := Cancelled(db, o3); err != nil {
		t.Fatal(err)
	}
	_ = Cancelled(db, o3)
	if p := get(t, ten.ID, "pos"); p.Available != 8*u || p.Reserved != 0 {
		t.Fatalf("npos pagado y cancelado: %d/%d", p.Available, p.Reserved)
	}
	if p := get(t, ten.ID, "man"); p.Available != 7*u {
		t.Fatalf("manual pagado y cancelado: %d", p.Available)
	}
}
