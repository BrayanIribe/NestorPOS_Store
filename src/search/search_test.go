package search

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"nestorpos_store/src/catalog"
	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/secrets"
	"nestorpos_store/src/storecfg"
)

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "nstore-search-*")
	os.Setenv("STORE_DB_DRIVER", "sqlite")
	os.Setenv("STORE_DB_DSN", "file:"+filepath.Join(dir, "t.db")+"?_pragma=busy_timeout(5000)")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// fakeAlgolia — índices en memoria; "query" coincide si el texto aparece en el
// nombre o en un código (sin acentos ni mayúsculas, como lo haría Algolia).
type fakeAlgolia struct {
	mu      sync.Mutex
	indexes map[string]map[string]map[string]any
	calls   []string
	down    bool
}

func (f *fakeAlgolia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if f.down {
		w.WriteHeader(503)
		return
	}
	if r.Header.Get("X-Algolia-API-Key") != "store-key" {
		w.WriteHeader(403)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/1/indexes/"), "/")
	idx, op := parts[0], ""
	if len(parts) > 1 {
		op = parts[1]
	}
	if f.indexes[idx] == nil && (op == "batch" || op == "settings") {
		f.indexes[idx] = map[string]map[string]any{}
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch {
	case op == "settings":
		w.Write([]byte(`{"taskID":1}`))
	case op == "batch":
		for _, rq := range body["requests"].([]any) {
			m := rq.(map[string]any)
			obj := m["body"].(map[string]any)
			if m["action"] == "deleteObject" {
				delete(f.indexes[idx], obj["objectID"].(string))
			} else {
				f.indexes[idx][obj["objectID"].(string)] = obj
			}
		}
		w.Write([]byte(`{"taskID":2}`))
	case op == "task":
		w.Write([]byte(`{"status":"published"}`))
	case op == "operation":
		f.indexes[body["destination"].(string)] = f.indexes[idx]
		delete(f.indexes, idx)
		w.Write([]byte(`{"taskID":3}`))
	case op == "query":
		q := strings.ToLower(body["query"].(string))
		var hits []map[string]any
		var ids []string
		for id, o := range f.indexes[idx] {
			txt := strings.ToLower(o["name"].(string))
			for _, c := range o["codes"].([]any) {
				txt += " " + strings.ToLower(c.(string))
			}
			if strings.Contains(txt, q) {
				ids = append(ids, id)
			}
		}
		// «relevancia»: el de más ventas primero
		sort.Slice(ids, func(i, j int) bool {
			return f.indexes[idx][ids[i]]["sold_units"].(float64) > f.indexes[idx][ids[j]]["sold_units"].(float64)
		})
		for _, id := range ids {
			hits = append(hits, map[string]any{"objectID": id})
		}
		json.NewEncoder(w).Encode(map[string]any{"hits": hits})
	default:
		w.WriteHeader(404)
	}
}

func TestIndexAndSearch(t *testing.T) {
	fake := &fakeAlgolia{indexes: map[string]map[string]map[string]any{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	os.Setenv("STORE_ALGOLIA_BASE", srv.URL)
	defer os.Unsetenv("STORE_ALGOLIA_BASE")

	db := models.DB()
	ten := models.Tenant{UUID: "s1", Slug: "s1", Name: "S1", MonetaryScale: money.ScaleMicro, NfactStoreID: 1, SearchAppID: "APP", SearchIndex: "nstore_1_productos"}
	db.Create(&ten)
	if err := secrets.Set(ten.ID, secrets.AlgoliaKey, "store-key"); err != nil {
		t.Fatal(err)
	}
	mk := func(uuid, name string, sold int64, hidden bool) {
		db.Create(&models.Product{TenantID: ten.ID, SyncUUID: uuid, Slug: uuid, Name: name, PriceCents: 1000, Price0: 10_000_000,
			SoldUnits: sold, IsHidden: hidden, SearchText: strings.ToLower(name), Source: "manual"})
	}
	mk("a", "Refresco de cola 600 ml", 5, false)
	mk("b", "Refresco de naranja 2 L", 50, false)
	mk("c", "Refresco oculto", 99, true)
	mk("d", "Galletas de avena", 1, false)

	e := New(time.UTC)
	tn := func() *models.Tenant { return models.InstanceTenant() }
	ctx := context.Background()
	if err := e.syncOnce(ctx, tn()); err != nil {
		t.Fatal(err)
	}
	if got := len(fake.indexes["nstore_1_productos"]); got != 3 || fake.indexes["nstore_1_productos_tmp"] != nil {
		t.Fatalf("índice completo: %d registros (oculto fuera), tmp movido: %v", got, fake.indexes)
	}
	cur := tn()
	if cur.SearchFullAt == nil || cur.SearchRecords != 3 {
		t.Fatalf("estado tras reconstruir: %+v", cur)
	}

	// La tienda busca con Algolia: orden por relevancia (más ventas) y el oculto
	// nunca sale aunque el índice lo trajera.
	catalog.TextSearch = e.Query
	defer func() { catalog.TextSearch = nil }()
	cat := catalog.New(cur, storecfg.FallbackForTenant(cur, ""), time.UTC)
	res := cat.Search(catalog.Query{Terms: []string{"refresco"}, Raw: "refresco", Page: 1, PerPage: 10})
	if len(res.Items) != 2 || res.Items[0].UUID != "b" || res.Items[1].UUID != "a" || res.Total != 2 {
		t.Fatalf("búsqueda avanzada: %+v", res.Items)
	}

	// Cambios: uno se oculta, otro nuevo; el envío de cambios los refleja.
	time.Sleep(10 * time.Millisecond)
	db.Model(&models.Product{}).Where("sync_uuid = ?", "a").Updates(map[string]any{"is_hidden": true, "updated_at": time.Now().UTC()})
	mk("e", "Refresco de limón", 7, false)
	if err := e.syncOnce(ctx, tn()); err != nil {
		t.Fatal(err)
	}
	idx := fake.indexes["nstore_1_productos"]
	if _, ok := idx["a"]; ok || idx["e"] == nil {
		t.Fatalf("cambios: %v", idx)
	}

	// Algolia caído: la tienda sigue buscando (SQL) y no insiste durante un minuto.
	fake.mu.Lock()
	fake.down = true
	fake.calls = nil
	fake.mu.Unlock()
	cat = catalog.New(tn(), storecfg.FallbackForTenant(tn(), ""), time.UTC)
	res = cat.Search(catalog.Query{Terms: []string{"refresco"}, Raw: "refresco", Page: 1, PerPage: 10})
	if res.Total != 2 { // b y e (a quedó oculto, c oculto)
		t.Fatalf("respaldo SQL: %d %+v", res.Total, res.Items)
	}
	n := len(fake.calls)
	cat.Search(catalog.Query{Terms: []string{"refresco"}, Raw: "refresco", Page: 1, PerPage: 10})
	if len(fake.calls) != n {
		t.Fatalf("con Algolia caído no debe reintentar en cada búsqueda: %v", fake.calls)
	}

	// Conteo de búsquedas para el cobro.
	e.flushUsage(ten.ID)
	var u models.SearchUsage
	db.Where("tenant_id = ?", ten.ID).First(&u)
	if u.Queries != 1 {
		t.Fatalf("búsquedas contadas: %+v", u)
	}
}
