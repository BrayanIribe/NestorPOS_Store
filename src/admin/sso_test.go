package admin

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	"nestorpos_store/src/models"
)

// «Administrar tienda» desde nfact: un boleto bueno abre la sesión del usuario de
// sistema, que no cuenta como superadmin, no sale en Usuarios y no entra con
// contraseña; uno rechazado no abre nada.
func TestSSOFromNfact(t *testing.T) {
	db := models.DB()
	tn := testTenant(t)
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

	antes := models.CountSuperadmins(tn.ID)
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
	if n := models.CountSuperadmins(tn.ID); n != antes {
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
	db.Model(&models.AdminUser{}).Where("id = ?", u.ID).Update("system", true)
}
