// Package storefront: las páginas públicas de cada tienda.
package storefront

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"nestorpos_store/src/config"
	"nestorpos_store/src/httpx"
	"nestorpos_store/src/models"
)

// Resolver encuentra la tienda de un request por su host:
//
//	<slug>.<STORE_BASE_DOMAIN>  → por slug
//	cualquier otro host          → dominio propio registrado (tienda.minegocio.mx)
//	?store=<slug>                 → sólo en desarrollo (BaseDomain = localhost)
//
// Cachea 15 s: cada página pediría la fila del tenant y eso es la consulta más
// repetida del servicio. Publicar en el editor invalida la entrada.
type Resolver struct {
	cfg   *config.Config
	mu    sync.Mutex
	cache map[string]cachedTenant
}

type cachedTenant struct {
	t   *models.Tenant
	exp time.Time
}

func NewResolver(cfg *config.Config) *Resolver {
	return &Resolver{cfg: cfg, cache: map[string]cachedTenant{}}
}

// SlugFromHost devuelve el slug si el host es <slug>.<base>.
func (r *Resolver) SlugFromHost(host string) string {
	host = httpx.HostOnly(host)
	suffix := "." + r.cfg.BaseDomain
	if !strings.HasSuffix(host, suffix) {
		return ""
	}
	slug := strings.TrimSuffix(host, suffix)
	if slug == "" || strings.Contains(slug, ".") {
		return ""
	}
	return slug
}

// ByHost: la tienda del host; en una instancia, la única tienda si el host no dice nada.
func (r *Resolver) ByHost(host string) *models.Tenant {
	host = httpx.HostOnly(host)
	key := "h:" + host
	if t := r.get(key); t != nil {
		return t
	}
	var t *models.Tenant
	if slug := r.SlugFromHost(host); slug != "" {
		if found, err := models.FindTenantBySlug(slug); err == nil {
			t = found
		}
	} else if host != r.cfg.BaseDomain && host != "localhost" && host != "127.0.0.1" {
		if found, err := models.FindTenantByDomain(strings.TrimPrefix(host, "www.")); err == nil {
			t = found
		} else if found, err := models.FindTenantByDomain(host); err == nil {
			t = found
		}
	}
	// Una instancia sirve UNA tienda: cualquier host que no resolvió arriba
	// (localhost:8641, la IP del nodo, un dominio aún no registrado) es ella.
	if t == nil {
		var single models.Tenant
		if err := models.DB().Where("nfact_store_id > 0").Order("id").First(&single).Error; err == nil {
			t = &single
		}
	}
	if t != nil {
		r.put(key, t)
	}
	return t
}

// ForRequest agrega el respaldo de desarrollo.
func (r *Resolver) ForRequest(req *http.Request) *models.Tenant {
	if t := r.ByHost(req.Host); t != nil {
		return t
	}
	if r.cfg.BaseDomain == "localhost" {
		slug := req.URL.Query().Get("store")
		if slug == "" {
			if c, err := req.Cookie("nc_dev_tienda"); err == nil {
				slug = c.Value
			}
		}
		if slug == "" {
			slug = r.cfg.DevTenant
		}
		if slug != "" {
			if t, err := models.FindTenantBySlug(slug); err == nil {
				return t
			}
		}
	}
	return nil
}

// Invalidate olvida la caché (al publicar o cambiar estado).
func (r *Resolver) Invalidate() {
	r.mu.Lock()
	r.cache = map[string]cachedTenant{}
	r.mu.Unlock()
}

func (r *Resolver) get(key string) *models.Tenant {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.cache[key]; ok && time.Now().Before(c.exp) {
		cp := *c.t
		return &cp
	}
	return nil
}

func (r *Resolver) put(key string, t *models.Tenant) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *t
	r.cache[key] = cachedTenant{t: &cp, exp: time.Now().Add(15 * time.Second)}
}
