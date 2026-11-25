package admin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func TestNfactUsersAPI(t *testing.T) {
	testTenant(t)
	const key = "llave-de-prueba"
	h := &Handler{NfactKey: func() string { return key }}
	r := mux.NewRouter()
	h.Routes(r)
	n := 0
	call := func(path string, body any, sigKey string, nonce string) (int, map[string]any) {
		b, _ := json.Marshal(body)
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		if nonce == "" {
			n++
			nonce = fmt.Sprintf("nonce-%016d", n)
		}
		req := httptest.NewRequest("POST", path, bytes.NewReader(b))
		req.Header.Set("X-Nfact-Ts", ts)
		req.Header.Set("X-Nfact-Nonce", nonce)
		req.Header.Set("X-Nfact-Staff", "Ana <ana@x>")
		req.Header.Set("X-Nfact-Sig", NfactSignature(sigKey, "POST", path, ts, nonce, "Ana <ana@x>", b))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	if c, _ := call("/admin/api/nfact/users", nil, "otra-llave", ""); c != 401 {
		t.Fatalf("firma con otra llave: %d", c)
	}
	c, out := call("/admin/api/nfact/users/create", map[string]string{"name": "Dueño", "email": "duenio@t.mx", "role": "superadmin"}, key, "")
	if c != 200 {
		t.Fatalf("crear: %d %v", c, out)
	}
	data := out["data"].(map[string]any)
	pass, _ := data["password"].(string)
	if len(pass) != 14 {
		t.Fatalf("contraseña generada: %q", pass)
	}
	id := int(data["user"].(map[string]any)["id"].(float64))
	if c, _ := call("/admin/api/nfact/users", nil, key, "nonce-repetido-0001"); c != 200 {
		t.Fatal("listar")
	}
	if c, _ := call("/admin/api/nfact/users", nil, key, "nonce-repetido-0001"); c != 401 {
		t.Fatal("nonce repetido aceptado")
	}
	if c, _ := call(fmt.Sprintf("/admin/api/nfact/users/%d/update", id), map[string]any{"name": "Dueño", "role": "admin", "active": true}, key, ""); c != 409 {
		t.Fatalf("dejó la tienda sin superadmin: %d", c)
	}
	if c, _ := call(fmt.Sprintf("/admin/api/nfact/users/%d/delete", id), nil, key, ""); c != 409 {
		t.Fatalf("borró al único superadmin: %d", c)
	}
	if c, _ := call("/admin/api/nfact/users/create", map[string]string{"name": "X", "email": SupportEmail, "role": "admin"}, key, ""); c != 400 {
		t.Fatalf("correo de soporte aceptado: %d", c)
	}
	c, out = call(fmt.Sprintf("/admin/api/nfact/users/%d/password", id), map[string]string{"password": "una-clave-larga"}, key, "")
	if c != 200 || out["data"].(map[string]any)["password"] != nil {
		t.Fatalf("contraseña fijada: %d %v", c, out)
	}
	if c, _ := call("/admin/api/nfact/users/create", map[string]string{"name": "Ana", "email": "ana@t.mx", "role": "pedidos", "password": "corta"}, key, ""); c != 400 {
		t.Fatalf("contraseña corta aceptada: %d", c)
	}
	// Sin activar: nada.
	h.NfactKey = func() string { return "" }
	if c, _ := call("/admin/api/nfact/users", nil, "", ""); c != 503 {
		t.Fatalf("sin activar: %d", c)
	}
}
