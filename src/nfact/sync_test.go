package nfact

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"nestorpos_store/src/models"
)

// fakeNfact implementa GET /store-instance/v1/tienda con datos en memoria. La API
// real está probada en NestorPOS_Fact (TestStoreRegistryAndActivation).
type fakeNfact struct {
	mu    sync.Mutex
	token string
	store Store
}

func (f *fakeNfact) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": "credencial"})
		return
	}
	if r.URL.Path != "/store-instance/v1/tienda" {
		w.WriteHeader(404)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": f.store})
}

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "nstore-sync-*")
	os.Setenv("STORE_DB_DRIVER", "sqlite")
	os.Setenv("STORE_DB_DSN", "file:"+filepath.Join(dir, "t.db")+"?_pragma=busy_timeout(5000)")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestRegistrySync(t *testing.T) {
	f := &fakeNfact{token: "nst_ok", store: Store{ID: 7, Name: "Ferretería El Tornillo", Slug: "ferreteria-el-tornillo", Status: "active", Theme: "fresco"}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	s := &Syncer{Client: &Client{Base: srv.URL, Token: "nst_ok", HTTP: srv.Client()}, StoreID: 7}

	// ── Nace con nombre y plantilla de nfact ──
	s.Once()
	if s.lastErr != "" {
		t.Fatalf("primera consulta: %s", s.lastErr)
	}
	ten := s.Tenant()
	if ten == nil || ten.Name != "Ferretería El Tornillo" || ten.Status != models.TenantActive || !strings.Contains(ten.ConfigPublished, `"theme":"fresco"`) {
		t.Fatalf("tienda nueva: %+v", ten)
	}
	if st := s.Status(); st["ready"] != true {
		t.Fatalf("status: %+v", st)
	}

	// El comercio cambia nombre y plantilla en su gestor (aquí, directo en la base).
	models.DB().Model(&models.Tenant{}).Where("id = ?", ten.ID).Updates(map[string]any{
		"name": "El Tornillo", "config_published": `{"theme":"boutique"}`})

	// ── nfact cambia lo suyo; nombre y plantilla de nfact ya no se aplican ──
	f.mu.Lock()
	f.store.Name, f.store.Theme = "Otro nombre en nfact", "mercado"
	f.store.Status, f.store.StatusReason = "cancelled", "baja"
	f.store.Slug, f.store.CustomDomain = "el-tornillo", "www.eltornillo.mx"
	f.mu.Unlock()
	s.Once()
	ten = s.Tenant()
	if ten.Name != "El Tornillo" || ten.ConfigPublished != `{"theme":"boutique"}` {
		t.Fatalf("nfact pisó lo del gestor: name=%q cfg=%s", ten.Name, ten.ConfigPublished)
	}
	if ten.Status != models.TenantSuspended || ten.StatusReason != "baja" || ten.Slug != "el-tornillo" ||
		ten.CustomDomain == nil || *ten.CustomDomain != "www.eltornillo.mx" {
		t.Fatalf("registro no aplicado: %+v", ten)
	}

	// ── Credencial revocada: se queda con lo último conocido ──
	f.mu.Lock()
	f.token = "otra"
	f.store.Status = "active"
	f.mu.Unlock()
	s.Once()
	if !strings.Contains(s.lastErr, "credencial") {
		t.Fatalf("se esperaba error de credencial, fue %q", s.lastErr)
	}
	if s.Tenant().Status != models.TenantSuspended {
		t.Fatal("una credencial revocada alteró la tienda")
	}
}
