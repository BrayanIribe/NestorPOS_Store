package storefront

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"nestorpos_store/src/config"
	"nestorpos_store/src/models"
)

// Tienda suspendida o de baja en nfact: toda página pública responde 503 «no
// disponible» sin llegar al handler (antes seguía vendiendo).
func TestPausedTenantBlocksStorefront(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("STORE_DB_DRIVER", "sqlite")
	os.Setenv("STORE_DB_DSN", "file:"+filepath.Join(dir, "t.db")+"?_pragma=busy_timeout(5000)")
	tn := models.Tenant{UUID: "nfact-9", Slug: "pausa", Name: "Pausa", NfactStoreID: 9, Status: models.TenantActive}
	if err := models.DB().Create(&tn).Error; err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{BaseDomain: "nestor-pos.mx"}
	s := &Server{Cfg: cfg, Resolver: NewResolver(cfg)}
	reached := false
	h := s.withTenant(func(w http.ResponseWriter, r *http.Request) { reached = true })
	get := func() *httptest.ResponseRecorder {
		reached = false
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest("GET", "http://pausa.nestor-pos.mx/checkout", nil))
		return rec
	}
	if rec := get(); !reached || rec.Code != http.StatusOK {
		t.Fatalf("activa: reached=%v code=%d", reached, rec.Code)
	}
	models.DB().Model(&tn).Updates(map[string]any{"status": models.TenantSuspended, "status_reason": "mantenimiento"})
	s.Resolver.Invalidate()
	rec := get()
	if reached || rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("suspendida: reached=%v code=%d", reached, rec.Code)
	}
}
