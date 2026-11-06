// Package config carga la configuración del servicio desde el entorno (.env en
// desarrollo). Se lee UNA vez al arrancar: el resto del código recibe *Config y no
// vuelve a tocar os.Getenv, así una variable mal escrita se detecta en el arranque y
// no a media venta.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Port string

	// Base de datos. sqlite para desarrollo (un archivo, sin Docker); mysql en
	// producción, igual que Fact.
	DBDriver string
	DBDSN    string

	// BaseDomain es el dominio bajo el que vive cada tienda: <slug>.<BaseDomain>.
	// En desarrollo "localhost": Chrome resuelve *.localhost a 127.0.0.1 sin tocar
	// /etc/hosts, así que http://papeleria.localhost:8640 funciona tal cual.
	BaseDomain   string
	PublicScheme string
	// PublicPort se agrega a las ligas que arma el servicio (":8640" en desarrollo,
	// vacío detrás del proxy de producción).
	PublicPort string

	// InstanceFile guarda la identidad de esta instancia ante nfact (URL, credencial
	// e id de la tienda). Se escribe al activar (nstore -activar) con permisos 0600.
	InstanceFile string
	// SyncEvery: cada cuánto se pregunta a nfact si hay cambios.
	SyncEvery time.Duration
	// NfactURL: la dirección de nfact que propone el asistente de bienvenida.
	NfactURL string
	// ActivationCode: activación desatendida. Si la instancia arranca sin
	// identidad y con este código, se activa sola (lo usa el instalador del gestor).
	ActivationCode string
	// URLBase: dónde vive esta instancia, para reportarlo a nfact al activarse
	// sola (STORE_URL_BASE, p. ej. https://mitienda.nestor-pos.mx). Vacío =
	// http://127.0.0.1:<puerto> (desarrollo).
	URLBase string
	// TrustProxy: tomar la IP del cliente de X-Forwarded-For (sólo detrás del proxy de
	// producción; sin proxy delante permitiría falsificar la IP).
	TrustProxy bool

	// SecretKey firma las cookies (carrito, sesión del editor) y cifra los secretos
	// por tienda (token de MercadoPago). Se deriva con SHA-256 del valor del entorno.
	SecretKey []byte

	MediaDir string

	// DevTenant: slug que se usa cuando el host no resuelve a ninguna tienda. SÓLO
	// desarrollo; vacío en producción para que un host desconocido sea 404.
	DevTenant string

	// InvoicePortalBase: portal de autofacturación de Nestor (el mismo que usan los
	// tickets del POS).
	InvoicePortalBase string

	Location *time.Location
}

var (
	once sync.Once
	cfg  *Config
)

// Get devuelve la configuración (la carga la primera vez).
func Get() *Config {
	once.Do(func() {
		_ = godotenv.Load()
		cfg = load()
	})
	return cfg
}

func load() *Config {
	c := &Config{
		Port:              env("STORE_PORT", "8640"),
		DBDriver:          strings.ToLower(env("STORE_DB_DRIVER", "sqlite")),
		DBDSN:             env("STORE_DB_DSN", "file:nestor_store.db?_pragma=busy_timeout(8000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(0)"),
		BaseDomain:        strings.ToLower(env("STORE_BASE_DOMAIN", "localhost")),
		PublicScheme:      env("STORE_PUBLIC_SCHEME", "http"),
		PublicPort:        envKeepEmpty("STORE_PUBLIC_PORT", ":8640"),
		TrustProxy:        env("STORE_TRUST_PROXY", "0") == "1",
		MediaDir:          env("STORE_MEDIA_DIR", "media"),
		DevTenant:         env("STORE_DEV_TENANT", ""),
		InvoicePortalBase: strings.TrimRight(env("STORE_INVOICE_PORTAL_BASE", "https://facturacion.nestor-pos.mx"), "/"),
	}
	c.InstanceFile = env("STORE_INSTANCE_FILE", "data/instancia.json")
	// Por omisión el nfact LOCAL (desarrollo, puerto de Fact). En producción el
	// instalador escribe STORE_NFACT_URL=https://pos-api.tecpyme.mx; si faltara,
	// la instancia no se conecta a nada (falla cerrada), nunca a otro servidor.
	c.NfactURL = strings.TrimRight(env("STORE_NFACT_URL", "http://localhost:8530"), "/")
	c.ActivationCode = env("STORE_ACTIVATION_CODE", "")
	c.URLBase = strings.TrimRight(env("STORE_URL_BASE", ""), "/")
	c.SyncEvery = 30 * time.Second
	if d, err := time.ParseDuration(env("STORE_SYNC_EVERY", "30s")); err == nil && d >= 5*time.Second {
		c.SyncEvery = d
	}

	secret := env("STORE_SECRET_KEY", "")
	if secret == "" {
		// Sin secreto propio las cookies firmadas se invalidan en cada reinicio; en
		// desarrollo da igual, en producción es un error de despliegue.
		log.Println("[config] STORE_SECRET_KEY vacío: se usa una llave de desarrollo (NO usar así en producción)")
		secret = "nestor-store-dev-secret"
	}
	sum := sha256.Sum256([]byte(secret))
	c.SecretKey = sum[:]

	tz := env("STORE_TZ", "America/Mexico_City")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		log.Printf("[config] zona horaria %q inválida (%v); se usa UTC", tz, err)
		loc = time.UTC
	}
	c.Location = loc
	return c
}

// StoreURL arma la URL pública de una tienda por su slug.
func (c *Config) StoreURL(slug string) string {
	return fmt.Sprintf("%s://%s.%s%s", c.PublicScheme, slug, c.BaseDomain, c.PublicPort)
}

// SecretFingerprint sirve para logs: identifica el secreto sin revelarlo.
func (c *Config) SecretFingerprint() string {
	return hex.EncodeToString(c.SecretKey[:4])
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// envKeepEmpty: como env, pero una variable PRESENTE y vacía se respeta. Es para
// STORE_PUBLIC_PORT, que en producción (https detrás de 443) va vacío; con env el
// vacío caía en ":8640" y todas las ligas que recibe el POS salían con puerto.
func envKeepEmpty(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return def
}
