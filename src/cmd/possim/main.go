// possim — simulador de NestorPOS + Fact contra NestorPOS_Store.
//
// Ensaya de punta a punta el flujo de producción sin tocar un POS real (una copia de
// nestor.db empuja a PRODUCCIÓN a los 10 s de arrancar):
//
//  1. Hace de FACT: da de alta la tienda (POST /internal/v1/tenants).
//  2. Hace de POS: ping, snapshot (receive-sync) y cola (sync/inbox) con el contrato
//     de sucursal real, incluidas las imágenes (product_image_batch).
//  3. Hace de COMERCIO: llena el contenido con la API del editor y publica.
//  4. Corre las pruebas de aceptación del contrato (§11 del documento de integración)
//     contra una tienda de prueba aparte.
//
// Uso: go run ./src/cmd/possim [-store http://localhost:8640] [-only papeleria-estrella] [-checks=false]
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"time"
)

var (
	storeBase = flag.String("store", "http://localhost:8640", "URL del servicio (ingesta y API interna)")
	secret    = flag.String("secret", envOr("STORE_INTERNAL_SECRET", "dev-internal-secret-cambiar"), "STORE_INTERNAL_SECRET")
	only      = flag.String("only", "", "sólo esta tienda demo (slug)")
	checks    = flag.Bool("checks", true, "correr las pruebas de aceptación del contrato")
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// client: cualquier host (papeleria-estrella.localhost) se marca a 127.0.0.1 con el
// mismo puerto, igual que hace Chrome con *.localhost.
var client = func() *http.Client {
	jar, _ := cookiejar.New(nil)
	d := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, _ := net.SplitHostPort(addr)
		return d.DialContext(ctx, network, "127.0.0.1:"+port)
	}}
	return &http.Client{Transport: tr, Jar: jar, Timeout: 120 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}()

type provisioned struct {
	UUID          string `json:"tenant_uuid"`
	Slug          string `json:"slug"`
	StoreURL      string `json:"store_url"`
	IngestURL     string `json:"ingest_url"`
	BranchAPIKey  string `json:"branch_api_key"`
	AlreadyExists bool   `json:"already_exists"`
}

func call(method, u string, hdr map[string]string, body any, out any) (int, []byte) {
	var rd io.Reader
	ctype := ""
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case *bytes.Buffer:
		rd = b
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
		ctype = "application/json"
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		log.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Fatalf("%s %s: %v (¿está corriendo el servicio?)", method, u, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		_ = json.Unmarshal(raw, out)
	}
	return resp.StatusCode, raw
}

func internal(method, path string, body, out any) int {
	st, raw := call(method, strings.TrimRight(*storeBase, "/")+"/internal/v1"+path, map[string]string{"Authorization": "Bearer " + *secret}, body, out)
	if st >= 300 {
		log.Printf("  internal %s %s → %d %s", method, path, st, strings.TrimSpace(string(raw)))
	}
	return st
}

var custSeq uint = 9000

// provision: lo que haría Fact al recibir "Activar tienda" del POS.
func provision(s *demoStore) provisioned {
	custSeq++
	var p provisioned
	internal("POST", "/tenants", map[string]any{"customer_id": custSeq, "license_id": custSeq * 10, "business_name": s.Name, "slug": s.Slug, "ui_preset": s.Preset}, &p)
	if p.AlreadyExists {
		// La llave sólo se entrega al crear; para re-ejecutar el demo se rota.
		internal("POST", "/tenants/"+p.UUID+"/rotate-key", nil, &p)
	}
	return p
}

func branch(p provisioned, method, path string, body any, out any) (int, []byte) {
	return call(method, p.IngestURL+"/api/v1/branch"+path, map[string]string{"X-Branch-Key": p.BranchAPIKey}, body, out)
}

const scale = 1_000_000.0

func raw(v float64) int64 { return int64(math.Round(v * scale)) }

// snapshot arma el BranchSyncPayload como lo arma el POS (branch.payload.builder.go),
// INCLUIDO el costo: viaja porque el canal es el de una sucursal, y la tienda debe
// descartarlo.
func snapshot(s *demoStore, skip map[string]bool, stockOverride map[string]float64) map[string]any {
	fams := map[string]bool{}
	var families, sections, products []map[string]any
	var discounts []map[string]any
	var items []map[string]any
	seq := 0
	for _, d := range s.Depts {
		secID := uid(s.Slug, "sec", d.Name)
		sections = append(sections, map[string]any{"sync_uuid": secID, "name": d.Name, "description": "", "is_disabled": false, "show_in_pos": true, "deleted": false})
		for _, p := range d.Products {
			seq++
			pid := uid(s.Slug, "prod", p.Name)
			if skip[pid] {
				continue
			}
			famID := uid(s.Slug, "fam", p.Family)
			if !fams[famID] {
				fams[famID] = true
				families = append(families, map[string]any{"sync_uuid": famID, "name": p.Family, "description": "", "is_disabled": false, "deleted": false})
			}
			iva, ieps := int64(160000), int64(0)
			if s.IEPS && (d.Name == "Dulces" || d.Name == "Chocolates" || d.Name == "Botanas" || d.Name == "Granel") {
				ieps = 80000
			}
			if s.Style == "cafe" && d.Name != "Bebidas frías" {
				iva = 0 // alimentos preparados para llevar: el demo los trata como tasa 0
			}
			includes := !p.NoTax
			price := p.Price
			if p.NoTax { // el POS guarda la BASE y suma el IVA al cobrar
				price = p.Price / (1 + float64(iva+ieps)/1_000_000)
			}
			unit := "H87"
			if p.Bulk {
				unit = "KGM"
			}
			products = append(products, map[string]any{
				"sync_uuid": pid, "family_sync_uuid": famID, "subfamily_sync_uuid": "", "section_sync_uuid": secID,
				"price_book_sync_uuid": "", "supplier_sync_uuid": "", "name": p.Name, "description": p.Desc, "location": "",
				"type": 0, "mx_iva": iva, "mx_ieps": ieps, "inventory_min": 0, "inventory_max": 0, "box_content": 1,
				"barcode": ean13(seq*7 + len(s.Slug)), "altern_code": fmt.Sprintf("%02d%06d", len(s.Depts), seq*37%999999),
				"supplier_code": "", "mx_unidad_medida": unit, "mx_clave_produccion": "44121700", "price_type": 0,
				"cost": raw(price * 0.62), "cost_info": raw(price * 0.62),
				"price_0": raw(price), "price_1": raw(price * 0.94), "price_2": 0, "price_3": 0, "price_4": 0,
				"price_qty_0": 0, "price_qty_1": 6, "price_qty_2": 0, "price_qty_3": 0, "price_qty_4": 0,
				"price_apply_mode": 0, "is_bulk": p.Bulk, "is_common": false, "is_hidden": false,
				"prices_includes_taxes": includes, "mx_obj_imp": true, "deleted": false,
			})
			if p.Offer > 0 {
				discounts = append(discounts, map[string]any{"sync_uuid": uid(s.Slug, "disc", p.Name), "product_sync_uuid": pid,
					"discount_type": 0, "discount_value": p.Offer, "min_qty": 0, "application_mode": 0})
			}
			stock := p.Stock
			if v, ok := stockOverride[pid]; ok {
				stock = v
			}
			if stock > 0 && s.Style != "cafe" {
				local := math.Round(stock * 0.7 * scale)
				items = append(items, map[string]any{"product_sync_uuid": pid,
					"values": map[string]int64{"local:1": int64(local), "sys:2:1": raw(stock) - int64(local)}, "total": raw(stock)})
			}
		}
	}
	today := time.Now()
	logo := "data:image/png;base64," + base64.StdEncoding.EncodeToString(logoPNG(initialsOf(s.Name), s.Primary, s.Second))
	out := map[string]any{
		"sent_at": time.Now().Format(time.RFC3339), "master_name": s.Name,
		"branding_primary_color": s.Primary, "branding_secondary_color": s.Second, "logo": logo, "logo_ticket": "",
		"business": map[string]any{"general": map[string]any{"name": s.Name, "business_line": s.Preset, "email": "ventas@" + s.Slug + ".mx",
			"phone": s.Phone, "addr_street": s.Address, "addr_colony": "", "addr_zip_code": "", "addr_number": "", "addr_locality": "",
			"addr_city": "", "addr_state": "", "addr_country": "México"}},
		"settings": []any{}, "product_families": families, "product_subfamilies": []any{}, "product_sections": sections,
		"product_price_books": []any{}, "products": products, "product_assemblies": []any{}, "customers": []any{},
		"suppliers": []any{}, "mix_matches": []any{}, "mix_match_products": []any{}, "users": []any{}, "pos_cat_movimientos": []any{},
		"tablajeria_processes": []any{}, "tablajeria_process_parts": []any{}, "production_processes": []any{}, "production_process_items": []any{},
		"offers": []map[string]any{{"sync_uuid": uid(s.Slug, "offer", "temporada"), "name": "Ofertas de temporada",
			"start_date": today.AddDate(0, 0, -5).Format("2006-01-02"), "end_date": today.AddDate(0, 0, 25).Format("2006-01-02"),
			"start_hour": "", "end_hour": "", "active_days": 0, "offer_type": 0, "color": s.Second, "deleted": false,
			"has_detail": true, "product_discounts": discounts}},
	}
	if s.Style != "cafe" { // la cafetería simula un POS SIN la categoría de existencias
		syncedAt := time.Now().Add(-3 * time.Minute).Format(time.RFC3339)
		out["stock_locations"] = []map[string]any{
			{"key": "local:1", "name": "Principal", "label": "Principal", "depot_id": 1, "is_local": true},
			{"key": "sys:2:1", "name": "Principal", "system_name": "Sucursal Norte", "label": "Sucursal Norte · Principal", "depot_id": 1, "connected_system_id": 2, "is_local": false, "synced_at": syncedAt, "stale": false},
		}
		out["stock_items"] = items
		out["stock_generated_at"] = time.Now().Format(time.RFC3339)
	}
	return out
}

func initialsOf(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		if len(w) > 2 && len(out) < 2 {
			out = append(out, []rune(strings.ToUpper(w))[0])
		}
	}
	return string(out)
}

// pushImages manda las fotos por la cola, en lotes que no pasen de ~2.5 MB (el POS
// corta en 3 MiB por request).
func pushImages(p provisioned, s *demoStore, nonce string) int {
	var batch []map[string]any
	size, sent, msgN := 0, 0, 0
	flush := func() {
		if len(batch) == 0 {
			return
		}
		msgN++
		msg := map[string]any{"message_uuid": uid(s.Slug, "img", nonce, fmt.Sprint(msgN)), "kind": "product_image_batch",
			"entity": "product_image", "label": fmt.Sprintf("%d imágenes", len(batch)),
			"payload": map[string]any{"entity": "product_image", "op": "upsert", "items": batch}}
		var ack struct {
			Ok      bool `json:"ok"`
			Results []struct {
				Ok, Queued bool
				Error      string
			} `json:"results"`
		}
		st, raw := branch(p, "POST", "/sync/inbox", map[string]any{"origin_name": s.Name, "messages": []any{msg}}, &ack)
		if st != 200 || !ack.Ok {
			log.Printf("  imágenes: HTTP %d %s", st, raw)
		}
		sent += len(batch)
		batch, size = nil, 0
	}
	i := 0
	for _, d := range s.Depts {
		for _, pr := range d.Products {
			i++
			if pr.NoImage {
				continue
			}
			img := productImage(s.Style, pr.Name, d.Name, d.Color, i)
			b64 := base64.StdEncoding.EncodeToString(img)
			pid := uid(s.Slug, "prod", pr.Name)
			batch = append(batch, map[string]any{"ref": pid, "data": map[string]any{"product_sync_uuid": pid, "extension": "jpg", "blob_b64": b64}})
			size += len(b64)
			if len(batch) >= 25 || size > 2_400_000 {
				flush()
			}
		}
	}
	flush()
	return sent
}

func waitInbox() {
	for i := 0; i < 120; i++ {
		var st struct {
			InboxPending int `json:"inbox_pending"`
		}
		internal("GET", "/stats", nil, &st)
		if st.InboxPending == 0 {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// editorSession: como el comercio al tocar "Personalizar tienda" en el POS.
func editorSession(p provisioned) {
	var es struct {
		URL string `json:"url"`
	}
	internal("POST", "/tenants/"+p.UUID+"/editor-session", map[string]any{"created_by": "possim"}, &es)
	st, _ := call("GET", es.URL, nil, nil, nil)
	if st != http.StatusSeeOther {
		log.Fatalf("  canje de la liga del editor: HTTP %d", st)
	}
}

func editorCall(p provisioned, method, path string, body any, out any) int {
	st, raw := call(method, p.StoreURL+"/_editor/api"+path, map[string]string{"X-Editor": "1"}, body, out)
	if st >= 300 {
		log.Printf("  editor %s %s → %d %s", method, path, st, raw)
	}
	return st
}

func uploadAsset(p provisioned, kind, name string, data []byte) string {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("kind", kind)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	var out struct {
		URL string `json:"url"`
	}
	st, raw := call("POST", p.StoreURL+"/_editor/api/assets", map[string]string{"X-Editor": "1", "Content-Type": mw.FormDataContentType()}, &buf, &out)
	if st != 200 {
		log.Printf("  asset %s: %d %s", name, st, raw)
	}
	return out.URL
}

func main() {
	flag.Parse()
	start := time.Now()
	nonce := fmt.Sprint(time.Now().UnixNano())
	type row struct{ name, url, editor string }
	var rows []row
	for _, s := range demoStores {
		if *only != "" && s.Slug != *only {
			continue
		}
		fmt.Printf("\n== %s (%s)\n", s.Name, s.Slug)
		p := provision(s)
		fmt.Printf("  Fact → alta: %s · ingesta %s · llave …%s\n", p.StoreURL, p.IngestURL, p.BranchAPIKey[len(p.BranchAPIKey)-4:])

		var ping map[string]any
		st, _ := branch(p, "GET", "/ping", nil, &ping)
		fmt.Printf("  POS → ping: HTTP %d is_master=%v\n", st, ping["is_master"])

		var resp struct {
			Ok    bool `json:"ok"`
			Stats []struct {
				Catalog                  string
				Total, Synced, Unchanged int
			} `json:"stats"`
		}
		t0 := time.Now()
		st, raw := branch(p, "POST", "/receive-sync", snapshot(s, nil, nil), &resp)
		if st != 200 || !resp.Ok {
			log.Fatalf("  snapshot: HTTP %d %s", st, raw)
		}
		var parts []string
		for _, x := range resp.Stats {
			parts = append(parts, fmt.Sprintf("%s %d", x.Catalog, x.Total))
		}
		fmt.Printf("  POS → snapshot en %s: %s\n", time.Since(t0).Round(time.Millisecond), strings.Join(parts, " · "))
		n := pushImages(p, s, nonce)
		waitInbox()
		fmt.Printf("  POS → %d imágenes por la cola (product_image_batch)\n", n)

		if s.SinContenido {
			fmt.Println("  Comercio → sin personalizar: la tienda queda con los valores por omisión")
		} else {
			editorSession(p)
			var state struct {
				Draft map[string]any `json:"draft"`
			}
			editorCall(p, "GET", "/state", nil, &state)
			applyContent(p, s, state.Draft)
			editorCall(p, "PUT", "/draft", state.Draft, nil)
			var pub struct{ Version int }
			editorCall(p, "POST", "/publish", nil, &pub)
			fmt.Printf("  Comercio → contenido cargado y publicado (versión %d)\n", pub.Version)
		}

		var es struct {
			URL string `json:"url"`
		}
		internal("POST", "/tenants/"+p.UUID+"/editor-session", map[string]any{"created_by": "demo"}, &es)
		rows = append(rows, row{s.Name, p.StoreURL, es.URL})
	}
	if *checks && *only == "" {
		runChecks()
	}
	fmt.Printf("\nListo en %s.\n\n", time.Since(start).Round(time.Millisecond))
	for _, r := range rows {
		fmt.Printf("%-24s %s\n%-24s %s\n\n", r.name, r.url, "  editor (15 min):", r.editor)
	}
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

// applyContent: lo que el comercio capturaría en el editor.
func applyContent(p provisioned, s *demoStore, d map[string]any) {
	up := func(kind, name string, data []byte) string { return uploadAsset(p, kind, name, data) }
	img := func(url, link, alt string) map[string]any {
		return map[string]any{"url": url, "link": link, "alt": alt}
	}
	contact := asMap(d["contact"])
	contact["whatsapp"], contact["phone"], contact["address"], contact["hours"] = s.WhatsApp, s.Phone, s.Address, s.Hours
	contact["email"], contact["floating_whatsapp"] = "ventas@"+s.Slug+".mx", true
	co := asMap(d["checkout"])
	pay := asMap(co["payments"])
	cat := asMap(d["catalog"])
	banners := map[string]any{"hero": []any{}, "side": []any{}, "promo": []any{}}
	switch s.Slug {
	case "papeleria-estrella":
		banners["hero"] = []any{
			img(up("banner", "h1.jpg", banner(1600, 1000, "#1d4ed8", "#e3002b", "Regreso a clases", "Hasta 25 % de descuento en útiles escolares", "Ver útiles")), "/d/escolar", "Regreso a clases"),
			img(up("banner", "h2.jpg", banner(1600, 1000, "#0f766e", "#14409a", "Todo para tu oficina", "Papel, archivo y escritorio al mejor precio", "Comprar")), "/d/oficina", "Oficina"),
			img(up("banner", "h3.jpg", banner(1600, 1000, "#7c3aed", "#db2777", "Imprime en casa", "Tintas y multifuncionales con envío gratis", "Ver más")), "/d/computo-e-impresion", "Impresión"),
		}
		banners["side"] = []any{
			img(up("side", "s1.jpg", banner(1000, 560, "#e3002b", "#f97316", "Cuadernos desde $24.50", "", "Comprar")), "/buscar?q=cuaderno", "Cuadernos"),
			img(up("side", "s2.jpg", banner(1000, 560, "#db2777", "#7c3aed", "Arte y manualidades", "", "Ver más")), "/d/arte-y-manualidades", "Arte"),
		}
		banners["promo"] = []any{
			img(up("promo", "p1.jpg", banner(1200, 500, "#14409a", "#0ea5e9", "Papel bond carta", "500 hojas · ahora $79.04", "")), "/buscar?q=papel+bond", "Papel bond"),
			img(up("promo", "p2.jpg", banner(1200, 500, "#ea580c", "#e3002b", "Mochilas con ruedas", "10 % de descuento", "")), "/buscar?q=mochila", "Mochilas"),
			img(up("promo", "p3.jpg", banner(1200, 500, "#16a34a", "#0f766e", "Pinturas acrílicas", "12 colores", "")), "/d/arte-y-manualidades", "Pinturas"),
		}
		var brands []any
		for i, b := range []string{"Estrella", "Scriptum", "Colorín", "Trazo", "Oficio", "Papyra"} {
			cols := []string{"#14409a", "#334155", "#db2777", "#0f766e", "#7c3aed", "#ea580c"}
			brands = append(brands, img(up("brand", b+".png", wordmark(b, cols[i])), "/buscar?q="+url.QueryEscape(strings.ToLower(b)), b))
		}
		d["brands"] = brands
		d["announcement"] = map[string]any{"enabled": true, "messages": []any{"¡Hasta 25 % de descuento en útiles escolares!", "Recoge en tienda sin costo · Envío gratis desde $999"}}
		d["slogan"] = "Los mejores precios de papelería en Monterrey"
		d["trust"] = []any{
			map[string]any{"icon": "truck", "title": "Envío gratis", "text": "En compras mayores a $999"},
			map[string]any{"icon": "lock", "title": "Compra segura", "text": "Tus datos están protegidos"},
			map[string]any{"icon": "store", "title": "Recoge en 2 horas", "text": "En cualquiera de nuestras tiendas"},
		}
		co["delivery"], co["delivery_fee_cents"], co["free_delivery_over_cents"] = true, 6900, 99900
		pay["card_on_delivery"], pay["transfer"] = true, map[string]any{"enabled": true, "bank": "BBVA", "holder": s.Name, "clabe": "012580001234567891", "note": "Envía tu comprobante por WhatsApp."}
		d["pickup"] = []any{
			map[string]any{"key": "local:1", "name": "Matriz Centro", "address": s.Address, "hours": s.Hours, "enabled": true},
			map[string]any{"key": "sys:2:1", "name": "Sucursal Norte", "address": "Av. Universidad 2300, San Nicolás de los Garza, N.L.", "hours": "Lun a Sáb 9:00 a 19:00", "enabled": true},
		}
		cat["stock_keys"] = []any{"local:1", "sys:2:1"}
		nav := asMap(d["nav"])
		nav["links"] = []any{map[string]any{"label": "Mayoreo", "url": "/pagina/mayoreo"}}
		pages, _ := d["pages"].([]any)
		d["pages"] = append(pages, map[string]any{"title": "Mayoreo", "slug": "mayoreo", "in_footer": true,
			"body": "## Precios de mayoreo para escuelas y empresas\nA partir de 6 piezas aplica **precio de mayoreo** en la mayoría de los artículos.\n\n- Cotizaciones por WhatsApp\n- Facturación inmediata\n- Entrega en tu negocio"})
	case "dulceria-golosa":
		banners["hero"] = []any{
			img(up("banner", "h1.jpg", banner(1600, 520, "#0f7b4f", "#ff7a1a", "Dulces para tu fiesta", "Arma tus bolos con precio de mayoreo", "Ver dulces")), "/d/dulces", "Fiesta"),
			img(up("banner", "h2.jpg", banner(1600, 520, "#ff7a1a", "#e11d48", "Granel por kilo", "Gomitas, lunetas y mazapán", "Pedir")), "/d/granel", "Granel"),
		}
		d["announcement"] = map[string]any{"enabled": true, "messages": []any{"Pedidos por WhatsApp · Entrega el mismo día en el centro", "Precios de mayoreo desde 6 piezas"}}
		d["trust"] = []any{
			map[string]any{"icon": "clock", "title": "Listo en 1 hora", "text": "Recoge tu pedido sin filas"},
			map[string]any{"icon": "truck", "title": "Entrega el mismo día", "text": "Gratis desde $500"},
			map[string]any{"icon": "whatsapp", "title": "Te atendemos por WhatsApp", "text": "Cotiza bolos y mesas de dulces"},
		}
		co["delivery"], co["delivery_fee_cents"], co["free_delivery_over_cents"] = true, 4500, 50000
		pay["cash_on_delivery"] = true
		d["pickup"] = []any{map[string]any{"key": "local:1", "name": "Tienda Centro", "address": s.Address, "hours": s.Hours, "enabled": true}}
		cat["stock_keys"] = []any{"local:1"}
		cat["show_sku"] = false
	case "boutique-aurora":
		banners["hero"] = []any{
			img(up("banner", "h1.jpg", banner(1800, 790, "#2b2420", "#b07a4f", "Nueva colección", "Lino y algodón para la temporada", "Descubrir")), "/d/vestidos", "Colección"),
			img(up("banner", "h2.jpg", banner(1800, 790, "#5b4636", "#c9a227", "Plata .925", "Joyería hecha a mano", "Ver joyería")), "/d/joyeria", "Joyería"),
		}
		banners["promo"] = []any{
			img(up("promo", "p1.jpg", banner(1200, 680, "#7c5a43", "#c08a6e", "Bolsas artesanales", "Palma y piel", "")), "/d/bolsas", "Bolsas"),
			img(up("promo", "p2.jpg", banner(1200, 680, "#1f1b18", "#9a8c7d", "Básicos de algodón", "Para todos los días", "")), "/d/blusas", "Blusas"),
		}
		d["announcement"] = map[string]any{"enabled": true, "messages": []any{"Envío gratis en compras mayores a $1,500", "Cambios sin costo en tienda"}}
		d["trust"] = []any{
			map[string]any{"icon": "gift", "title": "Envoltura de regalo", "text": "Sin costo en toda la tienda"},
			map[string]any{"icon": "package", "title": "Cambios fáciles", "text": "Hasta 15 días en tienda"},
			map[string]any{"icon": "whatsapp", "title": "Asesoría de tallas", "text": "Escríbenos por WhatsApp"},
		}
		co["delivery"], co["delivery_fee_cents"], co["free_delivery_over_cents"] = true, 9900, 150000
		pay["transfer"] = map[string]any{"enabled": true, "bank": "Santander", "holder": s.Name, "clabe": "014180655012345678"}
		d["pickup"] = []any{map[string]any{"key": "local:1", "name": "Boutique Condesa", "address": s.Address, "hours": s.Hours, "enabled": true}}
		cat["show_sku"] = false
		d["social"] = map[string]any{"instagram": "https://instagram.com/aurora.boutique", "facebook": "https://facebook.com/aurora.boutique"}
	case "cafe-esquina":
		// Sin banners a propósito: enseña el héroe de texto automático.
		d["announcement"] = map[string]any{"enabled": true, "messages": []any{"Pide en línea y recoge sin hacer fila"}}
		cat["inventory_mode"], cat["show_sku"] = "ignore", false
		d["pickup"] = []any{map[string]any{"key": "store", "name": "Café La Esquina", "address": s.Address, "hours": s.Hours, "enabled": true}}
		d["trust"] = []any{}
	}
	d["banners"] = banners
	d["contact"], d["checkout"], d["catalog"] = contact, co, cat
	co["payments"] = pay
}
