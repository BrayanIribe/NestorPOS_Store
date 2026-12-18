package storefront

import (
	"bytes"
	"context"
	"html/template"
	"log"
	"net/http"
	"strings"

	"nestorpos_store/src/catalog"
	"nestorpos_store/src/config"
	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/theme"
)

// PreviewChecker: ¿este request trae una sesión válida del editor para la tienda?
// (la vista previa muestra el BORRADOR).
type PreviewChecker func(r *http.Request, t *models.Tenant) bool

type Server struct {
	Cfg      *config.Config
	Themes   *theme.Registry
	Resolver *Resolver
	Media    *media.Store
	Preview  PreviewChecker
	// Vista: ¿la liga de vista previa (token de la cookie nc_vista) vale para esta
	// tienda? Quien la abre ve el BORRADOR en toda la tienda, sin poder editar.
	Vista   func(token string, t *models.Tenant) bool
	limiter *rateLimiter
}

const vistaCookie = "nc_vista"

func (s *Server) vistaOn(r *http.Request, t *models.Tenant) bool {
	if s.Vista == nil {
		return false
	}
	c, err := r.Cookie(vistaCookie)
	return err == nil && len(c.Value) >= 32 && s.Vista(c.Value, t)
}

func NewServer(cfg *config.Config, themes *theme.Registry, res *Resolver, m *media.Store, prev PreviewChecker) *Server {
	return &Server{Cfg: cfg, Themes: themes, Resolver: res, Media: m, Preview: prev, limiter: newRateLimiter()}
}

type StoreInfo struct {
	Name, Slug, URL, LogoURL string
	Contact                  storecfg.Contact
	Social                   storecfg.Social
	InvoiceURL               string
	Initials                 string
	// LogoWide: el logo ya trae el nombre escrito (proporción ≥ 1.8:1); con un logo
	// cuadrado se muestra el nombre al lado.
	LogoWide bool
}

type Meta struct {
	Title, Description, Canonical, Image, Robots, OGType string
	JSONLD                                               []any
	// Para la tarjeta al compartir (WhatsApp, Facebook): medidas y texto de la
	// imagen, fotos extra y los datos de producto que lee Facebook.
	ImageW, ImageH int
	ImageAlt       string
	MoreImages     []string
	Product        *ProductOG
}

type ProductOG struct {
	Price, Availability, Brand, SKU string
}

type Crumb struct{ Name, URL string }

type CartSummary struct {
	Count      int
	TotalCents int64
}

// PageData: lo que recibe cualquier plantilla de página.
type PageData struct {
	Customer     *models.Customer // comprador con sesión (nil = invitado)
	Account      *AccountView
	PrimaryColor string // color primario efectivo (manifiesto, theme-color)
	S            *StoreInfo
	Cfg          *storecfg.Config
	Theme        *theme.Theme
	CSS          template.CSS
	FontHref     string
	Meta         Meta
	Depts        []catalog.DeptView
	Cart         CartSummary
	Preview      bool
	Edit         bool            // dentro del editor visual: marcas data-block y script puente
	Vista        bool            // liga de vista previa del borrador (sólo lectura)
	Header       storecfg.Header // encabezado efectivo (por huecos)
	Footer       []FooterView    // pie por bloques (sin los vacíos)
	Floats       []FloatView     // botones flotantes de esta página
	LayoutCSS    template.CSS    // colores del editor visual (generados y validados)
	Path         string
	RawQuery     string
	TracksStock  bool

	Title     string
	MinQ      string
	MaxQ      string
	Hidden    []KV
	PageLinks []PageLink
	Sections  []RenderedSection
	Dept      *catalog.DeptView
	ShowDepts bool // /catalogo: departamentos como filtro (ligas a /d/…)
	Result    *catalog.Result
	Q         string
	Sort      string
	Family    string
	InStock   bool
	Product   *catalog.ProductView
	Related   []catalog.ProductView
	Crumbs    []Crumb
	CartView  *CartView
	Checkout  *CheckoutView
	Order     *OrderView
	Content   *storecfg.Page
	Pickup    []storecfg.PickupPoint
	Error     string
}

// KV: un parámetro de la consulta que se conserva en un formulario (ordenar).
type KV struct{ K, V string }

// PageLink: un número de la paginación (Gap = "…").
type PageLink struct {
	N       int
	URL     template.URL
	Current bool
	Gap     bool
}

type ctxKey int

const tenantKey ctxKey = 1

func tenantFrom(r *http.Request) *models.Tenant {
	t, _ := r.Context().Value(tenantKey).(*models.Tenant)
	return t
}

// withTenant resuelve la tienda o responde 404/503 con una página propia.
func (s *Server) withTenant(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := s.Resolver.ForRequest(r)
		if t == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_ = noStoreTmpl.Execute(w, map[string]string{"Host": r.Host})
			return
		}
		// Suspendida o dada de baja en nfact: el sitio público se apaga (páginas,
		// carrito, checkout y cuentas). El gestor, el conector del POS y el webhook
		// del pago no pasan por aquí y siguen funcionando.
		if !t.IsActive() {
			pausedPage(w)
			return
		}
		// En desarrollo, ?store= se recuerda en cookie para navegar sin repetirlo.
		if q := r.URL.Query().Get("store"); q != "" && s.Cfg.BaseDomain == "localhost" {
			http.SetCookie(w, &http.Cookie{Name: "nc_dev_tienda", Value: q, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
		}
		// Liga de vista previa: ?_share=<token> deja la cookie y limpia la URL;
		// ?_share=salir la quita.
		if v := r.URL.Query().Get("_share"); v != "" && s.Vista != nil {
			q := r.URL.Query()
			q.Del("_share")
			back := r.URL.Path
			if enc := q.Encode(); enc != "" {
				back += "?" + enc
			}
			if v == "exit" {
				http.SetCookie(w, &http.Cookie{Name: vistaCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
			} else if s.Vista(v, t) {
				http.SetCookie(w, &http.Cookie{Name: vistaCookie, Value: v, Path: "/", MaxAge: 7 * 24 * 3600, HttpOnly: true,
					SameSite: http.SameSiteLaxMode, Secure: s.Cfg.PublicScheme == "https"})
			}
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, back, http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), tenantKey, t)
		next(w, r.WithContext(ctx))
	}
}

// base arma lo común de todas las páginas.
func (s *Server) base(w http.ResponseWriter, r *http.Request) (*PageData, *catalog.Catalog, *models.Tenant) {
	t := tenantFrom(r)
	preview := s.Preview != nil && r.URL.Query().Get("_preview") == "1" && s.Preview(r, t)
	edit := preview && r.URL.Query().Get("_edit") == "1"
	vista := !preview && s.vistaOn(r, t)
	cfg := storecfg.ForTenant(t, preview || vista)
	th := s.Themes.Get(cfg.Theme)
	tk := theme.Effective(th, cfg, t.BrandPrimary, t.BrandSecondary)
	cat := catalog.New(t, cfg, s.Cfg.Location)

	name := firstNonEmpty(cfg.Brand.Name, t.Name, t.POSName, "Mi tienda")
	logo := firstNonEmpty(cfg.Brand.LogoURL, t.LogoPath)
	logoWide := t.LogoWide
	if cfg.Brand.LogoURL != "" {
		logoWide = cfg.Brand.LogoWide
	}
	pd := &PageData{
		PrimaryColor: tk.Primary,
		S: &StoreInfo{Name: name, Slug: t.Slug, URL: s.storeURL(t), LogoURL: logo, Contact: cfg.Contact, Social: cfg.Social,
			InvoiceURL: s.Cfg.InvoicePortalBase, Initials: initials(name), LogoWide: logoWide},
		Cfg: cfg, Theme: th, CSS: theme.CSSVars(tk), FontHref: theme.FontHref(tk),
		Depts: cat.Departments(), Cart: readCart(r, s.Cfg.SecretKey).summary(), Preview: preview || vista, Edit: edit, Vista: vista, Header: cfg.EffectiveHeader(),
		Path: r.URL.Path, RawQuery: r.URL.RawQuery, TracksStock: cat.TracksStock(),
	}
	pd.Customer = s.currentCustomer(r, t)
	pd.Footer = footerViews(cfg, pd.S)
	pd.Floats = floats(cfg, pd.S, r.URL.Path, "")
	pd.LayoutCSS = layoutCSS(cfg, len(pd.Footer), pd.Floats)
	pd.Meta = Meta{Title: firstNonEmpty(cfg.SEO.Title, name), Description: firstNonEmpty(cfg.SEO.Description, "Compra en línea en "+name+". Recoge en tienda o recibe a domicilio."),
		Canonical: pd.S.URL + r.URL.Path, Image: absURL(pd.S.URL, cfg.SEO.ShareImage), OGType: "website"}
	if preview || vista {
		pd.Meta.Robots = "noindex, nofollow"
	}
	return pd, cat, t
}

func (s *Server) storeURL(t *models.Tenant) string {
	if t.CustomDomain != nil && *t.CustomDomain != "" {
		return "https://" + *t.CustomDomain
	}
	return s.Cfg.StoreURL(t.Slug)
}

// render ejecuta la plantilla en un buffer: un error a la mitad no deja una página
// cortada en el navegador.
func (s *Server) render(w http.ResponseWriter, r *http.Request, pd *PageData, page string, status int) {
	var buf bytes.Buffer
	if err := pd.Theme.Render(&buf, page, pd); err != nil {
		log.Printf("[storefront] %s %s: %v", pd.S.Slug, page, err)
		http.Error(w, "Error al mostrar la página", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	// La página es cacheable por un CDN mientras el visitante no tenga carrito (el
	// contador del carrito va en el HTML). Con carrito o en vista previa, privada.
	if pd.Preview || pd.Cart.Count > 0 || status != http.StatusOK || r.Method != http.MethodGet || strings.HasPrefix(page, "cart:") {
		h.Set("Cache-Control", "private, no-cache")
	} else {
		h.Set("Cache-Control", "public, max-age=60, s-maxage=60, stale-while-revalidate=600")
	}
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		if r := []rune(w); len(r) > 0 && len(out) < 2 {
			out = append(out, r[0])
		}
	}
	return strings.ToUpper(string(out))
}

func absURL(base, u string) string {
	if u == "" || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(u, "/")
}

// pausedPage — la tienda está suspendida o de baja. 503 + Retry-After para que
// los buscadores no la den por muerta; no muestra el motivo (es interno).
func pausedPage(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Retry-After", "3600")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(pausedHTML))
}

const pausedHTML = `<!doctype html><html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>Tienda no disponible</title><style>body{font-family:system-ui,sans-serif;display:grid;place-items:center;min-height:100vh;margin:0;background:#f4f6fa;color:#1b2230}main{max-width:420px;padding:32px;text-align:center}h1{font-size:22px}p{color:#5b6475;line-height:1.5}</style></head><body><main><h1>Tienda no disponible</h1><p>Esta tienda en línea no está recibiendo pedidos por el momento. Para cualquier duda, comunícate directamente con el negocio.</p></main></body></html>`

var noStoreTmpl = template.Must(template.New("nostore").Parse(`<!doctype html><html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Tienda no encontrada</title><style>body{font-family:system-ui,sans-serif;display:grid;place-items:center;min-height:100vh;margin:0;background:#f4f6fa;color:#1b2230}main{max-width:420px;padding:32px;text-align:center}h1{font-size:22px}p{color:#5b6475;line-height:1.5}</style></head><body><main><h1>Esta tienda no existe</h1><p>No encontramos una tienda en <strong>{{.Host}}</strong>. Revisa la dirección o pide la liga directamente al negocio.</p></main></body></html>`))
