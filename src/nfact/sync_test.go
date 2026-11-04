package nfact

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
)

// fakeNfact implementa el contrato /store-instance/v1 con datos en memoria. La API
// real está probada en NestorPOS_Fact (TestStoreInstanceAPI); aquí se prueba que la
// instancia la consume bien.
type fakeNfact struct {
	mu       sync.Mutex
	token    string
	store    Store
	cats     map[uint]Category
	prods    map[uint]Product
	images   map[uint][]byte
	changes  []Change
	imgCalls int
}

func (f *fakeNfact) bump(entity string, id uint) {
	f.store.Rev++
	f.changes = append(f.changes, Change{Rev: f.store.Rev, Entity: entity, ID: id, Op: "upsert"})
}

func ok(w http.ResponseWriter, data any) {
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
}

func ids(raw string) map[uint]bool {
	out := map[uint]bool{}
	for _, p := range strings.Split(raw, ",") {
		if n, err := strconv.Atoi(p); err == nil {
			out[uint(n)] = true
		}
	}
	return out
}

func (f *fakeNfact) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": "credencial"})
		return
	}
	q := r.URL.Query()
	switch {
	case r.URL.Path == "/store-instance/v1/tienda":
		ok(w, f.store)
	case r.URL.Path == "/store-instance/v1/cambios":
		since, _ := strconv.ParseInt(q.Get("desde"), 10, 64)
		out := []Change{}
		for _, c := range f.changes {
			if c.Rev > since {
				out = append(out, c)
			}
		}
		ok(w, map[string]any{"rev": f.store.Rev, "cambios": out, "mas": false})
	case r.URL.Path == "/store-instance/v1/categorias":
		want := ids(q.Get("ids"))
		out := []Category{}
		for id, c := range f.cats {
			if len(want) == 0 || want[id] {
				out = append(out, c)
			}
		}
		ok(w, out)
	case r.URL.Path == "/store-instance/v1/productos":
		want := ids(q.Get("ids"))
		out := []Product{}
		for id, p := range f.prods {
			if q.Get("ids") == "" || want[id] {
				out = append(out, p)
			}
		}
		ok(w, map[string]any{"productos": out, "mas": false})
	case strings.HasPrefix(r.URL.Path, "/store-instance/v1/imagenes/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/store-instance/v1/imagenes/"))
		f.imgCalls++
		w.Header().Set("Content-Type", "image/png")
		w.Write(f.images[uint(id)])
	default:
		w.WriteHeader(404)
	}
}

func pngOf(t *testing.T, size int) ([]byte, string) {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, size, size)))
	sum := sha256.Sum256(b.Bytes())
	return b.Bytes(), hex.EncodeToString(sum[:])
}

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "nstore-sync-*")
	os.Setenv("STORE_DB_DRIVER", "sqlite")
	os.Setenv("STORE_DB_DSN", "file:"+filepath.Join(dir, "t.db")+"?_pragma=busy_timeout(5000)")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestSyncFullIncrementalAndRevoked(t *testing.T) {
	img1, h1 := pngOf(t, 20)
	img2, h2 := pngOf(t, 30)
	cat := uint(5)
	f := &fakeNfact{
		token: "nst_ok",
		store: Store{ID: 7, Name: "Ferretería El Tornillo", Slug: "ferreteria-el-tornillo", Status: "active", Theme: "fresco", Rev: 3},
		cats:  map[uint]Category{5: {ID: 5, Name: "Herramienta", Visible: true}},
		prods: map[uint]Product{
			10: {ID: 10, Name: "Martillo", PriceMx: 100_000_000, IvaMx: 160_000, CategoryID: &cat, Active: true, Published: true,
				Images: []Image{{ID: 1, Hash: h1, ContentType: "image/png"}}},
			11: {ID: 11, Name: "Oculto", PriceMx: 5_000_000, Active: true, Published: false},
			12: {ID: 12, Name: "Con existencia", PriceMx: 10_000_000, Active: true, Published: true, TrackStock: true, StockMx: 3_000_000},
		},
		images: map[uint][]byte{1: img1, 2: img2},
	}
	srv := httptest.NewServer(f)
	defer srv.Close()

	mediaDir := t.TempDir()
	s := &Syncer{Client: &Client{Base: srv.URL, Token: "nst_ok", HTTP: srv.Client()}, Media: media.New(mediaDir), StoreID: 7}

	// ── Completa ──
	s.Once()
	if s.lastErr != "" {
		t.Fatalf("réplica completa: %s", s.lastErr)
	}
	ten, err := s.tenant()
	if err != nil || ten.NfactRev != 3 || ten.Slug != "ferreteria-el-tornillo" || ten.Status != models.TenantActive {
		t.Fatalf("tenant: %+v %v", ten, err)
	}
	var cfg map[string]any
	json.Unmarshal([]byte(ten.ConfigPublished), &cfg)
	if cfg["theme"] != "fresco" {
		t.Fatalf("plantilla = %v", cfg["theme"])
	}
	var p10, p11, p12 models.Product
	models.DB().Where("sync_uuid = ?", "p10").First(&p10)
	models.DB().Where("sync_uuid = ?", "p11").First(&p11)
	models.DB().Where("sync_uuid = ?", "p12").First(&p12)
	if p10.PriceCents != 11600 || p10.DepartmentUUID != "c5" || p10.IsHidden || !p10.HasImage {
		t.Fatalf("martillo: cents=%d dept=%s hidden=%v img=%v", p10.PriceCents, p10.DepartmentUUID, p10.IsHidden, p10.HasImage)
	}
	if !p11.IsHidden {
		t.Fatal("un producto no publicado quedó visible")
	}
	if p12.Available != 3_000_000 {
		t.Fatalf("existencia = %d", p12.Available)
	}
	if p10.Available < 1_000_000_000_000 {
		t.Fatal("sin control de existencias el producto debe venderse sin tope")
	}
	var locs int64
	models.DB().Model(&models.StockLocation{}).Count(&locs)
	if locs != 1 {
		t.Fatalf("ubicaciones = %d", locs)
	}
	if f.imgCalls != 1 {
		t.Fatalf("fotos bajadas = %d", f.imgCalls)
	}

	// ── Incremental: cambia precio y foto del martillo; categoría oculta; pausa ──
	f.mu.Lock()
	m := f.prods[10]
	m.PriceMx = 200_000_000
	m.Images = []Image{{ID: 2, Hash: h2, ContentType: "image/png"}}
	f.prods[10] = m
	f.bump("product", 10)
	c := f.cats[5]
	c.Visible = false
	f.cats[5] = c
	f.bump("category", 5)
	f.store.Status, f.store.StatusReason = "suspended", "falta de pago"
	f.bump("status", 0)
	f.mu.Unlock()

	s.Once()
	if s.lastErr != "" {
		t.Fatalf("incremental: %s", s.lastErr)
	}
	models.DB().Where("sync_uuid = ?", "p10").First(&p10)
	if p10.PriceCents != 23200 {
		t.Fatalf("precio tras cambio = %d", p10.PriceCents)
	}
	var d models.Department
	models.DB().Where("sync_uuid = ?", "c5").First(&d)
	if !d.IsDisabled {
		t.Fatal("la categoría oculta sigue visible")
	}
	ten, _ = s.tenant()
	if ten.Status != models.TenantSuspended || ten.NfactRev != 6 {
		t.Fatalf("tras incremental: status=%s rev=%d", ten.Status, ten.NfactRev)
	}
	if f.imgCalls != 2 {
		t.Fatalf("la foto nueva no se bajó (o se bajaron de más): %d", f.imgCalls)
	}
	// Un ciclo sin cambios no baja nada.
	s.Once()
	if f.imgCalls != 2 {
		t.Fatal("se volvió a bajar una foto sin cambios")
	}

	// ── Credencial revocada: no rompe lo que ya se sirve ──
	f.mu.Lock()
	f.token = "otra"
	f.mu.Unlock()
	s.Once()
	if !strings.Contains(s.lastErr, "credencial") {
		t.Fatalf("se esperaba error de credencial, fue %q", s.lastErr)
	}
	models.DB().Where("sync_uuid = ?", "p10").First(&p10)
	if p10.PriceCents != 23200 {
		t.Fatal("una credencial revocada alteró el catálogo")
	}
	_ = fmt.Sprint
}
