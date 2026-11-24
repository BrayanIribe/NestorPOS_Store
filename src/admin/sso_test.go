package admin

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	"nestorpos_store/src/models"
)

// «Administrar tienda» desde nfact: un boleto bueno abre la sesión del usuario de
// sistema, que no cuenta como superadmin, no sale en Usuarios y no entra con
// contraseña; uno rechazado no abre nada.
func TestSSOFromNfact(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STORE_DB_DRIVER", "sqlite")
	t.Setenv("STORE_DB_DSN", "file:"+filepath.Join(dir, "t.db")+"?_pragma=busy_timeout(5000)")
	db := models.DB()
	tn := models.Tenant{UUID: "nfact-1", Slug: "t", Name: "Tienda", NfactStoreID: 1}
	if err := db.Create(&tn).Error; err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	h := &Handler{VerifyEntry: func(tk string) (string, string, error) {
		if tk != strings.Repeat("a", 64) || used[tk] {
			return "", "", errors.New("rechazado")
		}
		used[tk] = true
		return "Ana Staff", "ana@nestor.test", nil
	}}
	r := mux.NewRouter()
	h.Routes(r)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}

	rec := get("/admin/sso?t=" + strings.Repeat("a", 64))
	if rec.Code != http.StatusSeeOther && rec.Code != http.StatusFound {
		t.Fatalf("boleto bueno: HTTP %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), cookieName+"=") {
		t.Fatal("boleto bueno: sin cookie de sesión")
	}
	var u models.AdminUser
	if err := db.Where("tenant_id = ? AND email = ?", tn.ID, SupportEmail).First(&u).Error; err != nil {
		t.Fatal(err)
	}
	if !u.System || u.Role != models.RoleSuperadmin || u.Name != "Soporte Nestor · Ana Staff" {
		t.Fatalf("usuario de soporte: %+v", u)
	}
	if n := models.CountSuperadmins(tn.ID); n != 0 {
		t.Fatalf("el de soporte cuenta como superadmin: %d", n)
	}

	rec = get("/admin/sso?t=" + strings.Repeat("a", 64))
	if rec.Code != http.StatusOK || strings.Contains(rec.Header().Get("Set-Cookie"), cookieName+"=") {
		t.Fatalf("boleto reusado abrió sesión: HTTP %d", rec.Code)
	}
	if rec = get("/admin/sso?t=corto"); strings.Contains(rec.Header().Get("Set-Cookie"), cookieName+"=") {
		t.Fatal("boleto mal formado abrió sesión")
	}

	// Un comercio con un usuario normal en ese correo: no se le toma la cuenta.
	db.Model(&models.AdminUser{}).Where("id = ?", u.ID).Update("system", false)
	if _, err := supportUser(tn.ID, "X"); err == nil {
		t.Fatal("tomó la cuenta normal de soporte@")
	}
}
