package main

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Pruebas de aceptación del contrato de sucursal (§11 de
// INTEGRACION_TIENDA_SISTEMA_CONECTADO.md) más el ciclo de un pedido. Corren contra
// una tienda de prueba aparte para no ensuciar los demos.

var testStore = demoStore{
	Slug: "prueba-contrato", Name: "Prueba de Contrato", Preset: "generico", Style: "box",
	Phone: "8100000000", WhatsApp: "8100000000", Address: "Calle Falsa 123", Hours: "9 a 18",
	Primary: "#334155", Second: "#e3002b",
	Depts: []demoDept{{"Pruebas", "#334155", []demoProduct{
		{"Producto A con existencia", 100, "Fam", "", false, false, 10, 0, false},
		{"Producto B sin impuestos incluidos", 100, "Fam", "", false, true, 5, 0, false},
		{"Producto C que se borra", 50, "Fam", "", false, false, 3, 0, false},
		{"Producto D que falta en el snapshot", 70, "Fam", "", false, false, 4, 0, false},
		{"Producto E que se agota", 30, "Fam", "", false, false, 2, 0, false},
	}}},
}

type checker struct{ ok, fail int }

func (c *checker) check(name string, cond bool, detail string) {
	if cond {
		c.ok++
		fmt.Printf("  OK     %s\n", name)
	} else {
		c.fail++
		fmt.Printf("  FALLA  %s — %s\n", name, detail)
	}
}

func page(p provisioned, path string) (int, string) {
	st, raw := call("GET", p.StoreURL+path, nil, nil, nil)
	return st, string(raw)
}

func runChecks() {
	fmt.Println("\n== Pruebas de aceptación del contrato (tienda «prueba-contrato»)")
	c := &checker{}
	s := &testStore
	p := provision(s)
	pid := func(name string) string { return uid(s.Slug, "prod", name) }
	prodA, prodB, prodC := pid("Producto A con existencia"), pid("Producto B sin impuestos incluidos"), pid("Producto C que se borra")
	prodD, prodE := pid("Producto D que falta en el snapshot"), pid("Producto E que se agota")

	// 11.1 Ping y autenticación
	st, _ := call("GET", p.IngestURL+"/api/v1/branch/ping", nil, nil, nil)
	c.check("ping sin X-Branch-Key → 401", st == 401, fmt.Sprint(st))
	st, _ = call("GET", p.IngestURL+"/api/v1/branch/ping", map[string]string{"X-Branch-Key": strings.Repeat("0", 64)}, nil, nil)
	c.check("ping con clave incorrecta → 401", st == 401, fmt.Sprint(st))
	var ping map[string]any
	st, _ = branch(p, "GET", "/ping", nil, &ping)
	c.check("ping válido → 200 con is_master:false", st == 200 && ping["is_master"] == false, fmt.Sprint(st, ping))
	other := provision(&demoStore{Slug: "prueba-otro", Name: "Otra tienda", Preset: "generico"})
	st, _ = call("GET", p.StoreURL+"/api/v1/branch/ping", map[string]string{"X-Branch-Key": other.BranchAPIKey}, nil, nil)
	c.check("clave de OTRA tienda en el host de ésta → 401 (no cruza datos)", st == 401, fmt.Sprint(st))

	// Snapshot inicial
	var snap struct {
		Ok    bool
		Stats []struct {
			Catalog                  string
			Total, Synced, Unchanged int
		}
	}
	st, _ = branch(p, "POST", "/receive-sync", snapshot(s, nil, nil), &snap)
	c.check("snapshot → 200 ok:true con stats[]", st == 200 && snap.Ok && len(snap.Stats) > 0, fmt.Sprint(st))
	st, body := page(p, "/buscar?q=producto")
	c.check("los productos se ven en la tienda", st == 200 && strings.Contains(body, "Producto A con existencia"), fmt.Sprint(st))
	// Precio sin impuestos: base 86.21 + IVA 16 % = $100.00 al público.
	_, body = page(p, "/buscar?q=sin+impuestos")
	c.check("precio SIN impuestos incluidos se publica con IVA ($100.00)", strings.Contains(body, "$100.00"), "no aparece $100.00")
	c.check("el costo nunca aparece en la tienda ($62.00)", !strings.Contains(body, "$62.00") && !strings.Contains(body, "62000000"), "aparece el costo")

	// 11.7 Snapshot repetido → unchanged ≈ total
	st, _ = branch(p, "POST", "/receive-sync", snapshot(s, nil, nil), &snap)
	unchangedOK := false
	for _, x := range snap.Stats {
		if x.Catalog == "products" {
			unchangedOK = x.Unchanged == x.Total && x.Total == 5
		}
	}
	c.check("mismo snapshot dos veces → products unchanged == total", unchangedOK, fmt.Sprintf("%+v", snap.Stats))

	// 11.2 / 11.3 / 11.4 / 11.6 Cola: lote válido, idempotencia, kind desconocido, un result por mensaje
	secMsg := map[string]any{"message_uuid": "test-sec-" + p.UUID[:8], "kind": "catalog_batch", "entity": "section",
		"payload": map[string]any{"entity": "section", "op": "upsert", "items": []any{map[string]any{"ref": "sec-nuevo-1",
			"data": map[string]any{"sync_uuid": "sec-nuevo-1", "name": "Temporada", "description": "", "is_disabled": false, "show_in_pos": true, "deleted": false}}}}}
	unknown := map[string]any{"message_uuid": "test-unk-" + p.UUID[:8], "kind": "kind_del_futuro", "payload": map[string]any{"x": 1}}
	newPrice := map[string]any{"message_uuid": "test-price-" + p.UUID[:8], "kind": "catalog_batch", "entity": "product",
		"payload": map[string]any{"entity": "product", "op": "upsert", "items": []any{map[string]any{"ref": prodA, "data": productData(s, "Producto A con existencia", 123.45)}}}}
	var ack struct {
		Ok      bool `json:"ok"`
		Results []struct {
			MessageUUID string `json:"message_uuid"`
			Ok          bool   `json:"ok"`
			Duplicate   bool   `json:"duplicate"`
		} `json:"results"`
	}
	st, _ = branch(p, "POST", "/sync/inbox", map[string]any{"origin_name": "Prueba", "messages": []any{secMsg, unknown, newPrice}}, &ack)
	c.check("lote de 3 mensajes → 200 con 3 results[] y su message_uuid", st == 200 && len(ack.Results) == 3 && ack.Results[0].MessageUUID == secMsg["message_uuid"], fmt.Sprintf("%d %+v", st, ack.Results))
	c.check("kind desconocido → ok:true (nunca 4xx)", len(ack.Results) == 3 && ack.Results[1].Ok, fmt.Sprintf("%+v", ack.Results))
	st, _ = branch(p, "POST", "/sync/inbox", map[string]any{"origin_name": "Prueba", "messages": []any{secMsg}}, &ack)
	c.check("reenvío idéntico → duplicate:true", st == 200 && len(ack.Results) == 1 && ack.Results[0].Duplicate, fmt.Sprintf("%+v", ack.Results))
	_, body = page(p, "/buscar?q=existencia")
	c.check("cambio de precio por la cola se ve en la tienda ($123.45)", strings.Contains(body, "$123.45"), "no aparece $123.45")

	// Borrado explícito por la cola
	del := map[string]any{"message_uuid": "test-del-" + p.UUID[:8], "kind": "catalog_batch", "entity": "product",
		"payload": map[string]any{"entity": "product", "op": "delete", "items": []any{map[string]any{"ref": prodC, "data": map[string]any{"sync_uuid": prodC}}}}}
	branch(p, "POST", "/sync/inbox", map[string]any{"messages": []any{del}}, nil)
	_, body = page(p, "/buscar?q=borra")
	c.check("op:delete explícito → el producto deja de publicarse", !strings.Contains(body, "Producto C que se borra"), "sigue visible")

	// 11.7 No borrar por ausencia + 11.10 foto de existencias
	branch(p, "POST", "/receive-sync", snapshot(s, map[string]bool{prodD: true, prodC: true}, map[string]float64{prodE: 0}), nil)
	_, body = page(p, "/buscar?q=falta")
	c.check("producto ausente de UN snapshot NO se borra", strings.Contains(body, "Producto D que falta en el snapshot"), "desapareció")
	st, body = page(p, "/buscar?q=agota")
	c.check("producto que sale de stock_items queda AGOTADO (foto completa, no delta)", strings.Contains(body, "Agotado"), "no aparece «Agotado»")

	// Imagen por el canal multipart (builds de POS en campo)
	stImg := uploadBranchImage(p, prodA, productImage("box", "Producto A", "Pruebas", "#334155", 1))
	_, body = page(p, "/buscar?q=existencia")
	c.check("imagen por POST /sync/product-image (multipart) queda en el producto", stImg == 200 && strings.Contains(body, "/media/"+p.UUID), fmt.Sprint(stImg))

	// Ciclo del pedido: tienda → POS → tienda
	form := url.Values{"u": {prodB}, "q": {"2"}}
	st, _ = call("POST", p.StoreURL+"/carrito/agregar", map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Accept": "application/json"}, []byte(form.Encode()), nil)
	c.check("agregar al carrito → 200", st == 200, fmt.Sprint(st))
	// El navegador manda FormData (multipart); ya hubo un bug que sólo pasaba así.
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	_ = mw.WriteField("u", prodA)
	_ = mw.WriteField("q", "1")
	_ = mw.Close()
	var addRes struct {
		Ok    bool `json:"ok"`
		Count int  `json:"count"`
	}
	call("POST", p.StoreURL+"/carrito/agregar", map[string]string{"Content-Type": mw.FormDataContentType(), "Accept": "application/json"}, &mp, &addRes)
	c.check("agregar con FormData multipart (como el navegador) → ok", addRes.Ok && addRes.Count == 3, fmt.Sprintf("%+v", addRes))
	// Se quita para que el pedido de abajo sea sólo el producto B.
	call("POST", p.StoreURL+"/carrito/actualizar", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(url.Values{"u": {prodA}, "remove": {"1"}}.Encode()), nil)
	order := url.Values{"delivery": {"pickup"}, "pickup": {"store"}, "name": {"Cliente de Prueba"}, "phone": {"8112345678"}, "payment": {"cash_on_pickup"}}
	stOrd, _ := call("POST", p.StoreURL+"/checkout", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(order.Encode()), nil)
	c.check("confirmar pedido → 303 a la página del pedido", stOrd == http.StatusSeeOther, fmt.Sprint(stOrd))
	var pending struct {
		Orders []struct {
			UUID       string `json:"uuid"`
			Number     string `json:"number"`
			TotalCents int64  `json:"total_cents"`
			Items      []struct {
				ProductSyncUUID string `json:"product_sync_uuid"`
				QtyMilli        int64  `json:"qty_milli"`
			} `json:"items"`
		} `json:"orders"`
	}
	branch(p, "GET", "/store/orders", nil, &pending)
	gotOrder := len(pending.Orders) == 1 && pending.Orders[0].TotalCents == 20000 && pending.Orders[0].Items[0].ProductSyncUUID == prodB
	c.check("el POS jala el pedido (2 × $100.00 = $200.00, por sync_uuid)", gotOrder, fmt.Sprintf("%+v", pending.Orders))
	if len(pending.Orders) == 1 {
		o := pending.Orders[0]
		branch(p, "POST", "/store/orders/ack", map[string]any{"order_uuids": []string{o.UUID}}, nil)
		branch(p, "GET", "/store/orders", nil, &pending)
		c.check("tras el acuse ya no se vuelve a entregar", len(pending.Orders) == 0, fmt.Sprint(len(pending.Orders)))
		var stRes map[string]any
		branch(p, "POST", "/store/orders/status", map[string]any{"order_uuid": o.UUID, "status": "ready", "note": "Pasa a caja 2", "ticket_sync_uuid": "ticket-demo-123"}, &stRes)
		c.check("el POS marca el pedido «listo para recoger»", stRes["ok"] == true, fmt.Sprint(stRes))
		stBad, _ := branch(p, "POST", "/store/orders/status", map[string]any{"order_uuid": o.UUID, "status": "pending_payment"}, nil)
		c.check("transición inválida → 409", stBad == http.StatusConflict, fmt.Sprint(stBad))
	}

	// Suspensión por licencia (Fact): el canal contesta reintentable y la tienda avisa.
	internal("PUT", "/tenants/"+p.UUID+"/license", map[string]any{"active": false, "reason": "add-on vencido"}, nil)
	var rej struct {
		Ok        bool `json:"ok"`
		Retryable bool `json:"retryable"`
	}
	time.Sleep(50 * time.Millisecond)
	branch(p, "POST", "/sync/inbox", map[string]any{"messages": []any{map[string]any{"message_uuid": "susp-1", "kind": "catalog_batch", "payload": map[string]any{}}}}, &rej)
	c.check("tienda suspendida → rechazo global reintentable (el POS conserva la cola)", !rej.Ok && rej.Retryable, fmt.Sprintf("%+v", rej))
	internal("PUT", "/tenants/"+p.UUID+"/license", map[string]any{"active": true}, nil)

	fmt.Printf("\n  Resultado: %d correctas, %d fallidas\n", c.ok, c.fail)
}

// uploadBranchImage usa el canal multipart individual (POST /sync/product-image).
func uploadBranchImage(p provisioned, productUUID string, data []byte) int {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("product_sync_uuid", productUUID)
	_ = mw.WriteField("extension", "jpg")
	_ = mw.WriteField("deleted", "false")
	fw, _ := mw.CreateFormFile("image", "foto.jpg")
	_, _ = fw.Write(data)
	_ = mw.Close()
	st, _ := call("POST", p.IngestURL+"/api/v1/branch/sync/product-image",
		map[string]string{"X-Branch-Key": p.BranchAPIKey, "Content-Type": mw.FormDataContentType()}, &buf, nil)
	return st
}

// productData: un SyncProduct suelto (para eventos de la cola).
func productData(s *demoStore, name string, price float64) map[string]any {
	full := snapshot(s, nil, nil)["products"].([]map[string]any)
	for _, p := range full {
		if p["name"] == name {
			p["price_0"] = raw(price)
			return p
		}
	}
	return nil
}
