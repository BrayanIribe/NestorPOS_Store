package config

import (
	"os"
	"testing"
)

// unsetForTest deja la variable AUSENTE durante la prueba. t.Setenv sólo sabe
// ponerla; se llama antes para que restaure el valor original al terminar.
func unsetForTest(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}

// En producción STORE_PUBLIC_PORT va vacío (https en 443). Antes el vacío caía en el
// default ":8640" y la liga de cada tienda salía como https://x.tienda...:8640.
func TestPublicPortVacioEnProduccion(t *testing.T) {
	t.Setenv("STORE_PUBLIC_SCHEME", "https")
	t.Setenv("STORE_BASE_DOMAIN", "tienda.nestor-pos.mx")
	t.Setenv("STORE_PUBLIC_PORT", "")
	unsetForTest(t, "STORE_INGEST_BASE_URL")
	c := load()
	if got, want := c.StoreURL("ferreteria-el-tornillo"), "https://ferreteria-el-tornillo.tienda.nestor-pos.mx"; got != want {
		t.Fatalf("StoreURL = %q, quiero %q", got, want)
	}
	if got, want := c.IngestBaseURL, "https://ingest.tienda.nestor-pos.mx"; got != want {
		t.Fatalf("IngestBaseURL = %q, quiero %q", got, want)
	}
}

// STORE_TRUST_PROXY se lee con el resto de la configuración (después del .env), no al
// iniciar el paquete httpx.
func TestTrustProxy(t *testing.T) {
	t.Setenv("STORE_TRUST_PROXY", "1")
	if !load().TrustProxy {
		t.Fatal("STORE_TRUST_PROXY=1 debe encender TrustProxy")
	}
	unsetForTest(t, "STORE_TRUST_PROXY")
	if load().TrustProxy {
		t.Fatal("sin STORE_TRUST_PROXY no se confía en X-Forwarded-For")
	}
}

// Sin la variable, el default de desarrollo sigue siendo ":8640".
func TestPublicPortDefaultDesarrollo(t *testing.T) {
	t.Setenv("STORE_BASE_DOMAIN", "localhost")
	t.Setenv("STORE_PUBLIC_SCHEME", "http")
	unsetForTest(t, "STORE_PUBLIC_PORT")
	if got, want := load().StoreURL("papeleria-estrella"), "http://papeleria-estrella.localhost:8640"; got != want {
		t.Fatalf("StoreURL = %q, quiero %q", got, want)
	}
}
