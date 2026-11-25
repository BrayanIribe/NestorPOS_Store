package admin

import (
	"os"
	"path/filepath"
	"testing"

	"nestorpos_store/src/models"
)

// Una sola base para el paquete (models.DB() es única por proceso).
func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "nstore-admin-*")
	os.Setenv("STORE_DB_DRIVER", "sqlite")
	os.Setenv("STORE_DB_DSN", "file:"+filepath.Join(dir, "t.db")+"?_pragma=busy_timeout(5000)")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// testTenant — la tienda de la instancia (la crea la primera vez).
func testTenant(t *testing.T) models.Tenant {
	t.Helper()
	tn := models.Tenant{UUID: "nfact-1", Slug: "t", Name: "Tienda", NfactStoreID: 1}
	if err := models.DB().Where(models.Tenant{UUID: "nfact-1"}).FirstOrCreate(&tn).Error; err != nil {
		t.Fatal(err)
	}
	return tn
}
