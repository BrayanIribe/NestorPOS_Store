package storefront

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gorilla/mux"

	"nestorpos_store/src/catalog"
	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/textutil"
)

// Routes registra las páginas públicas sobre el router dado.
func (s *Server) Routes(r *mux.Router) {
	h := func(fn http.HandlerFunc) http.HandlerFunc { return s.withTenant(fn) }
	r.HandleFunc("/", h(s.Home)).Methods("GET", "HEAD")
	r.HandleFunc("/catalogo", h(s.Catalog)).Methods("GET", "HEAD")
	r.HandleFunc("/d/{slug}", h(s.Department)).Methods("GET", "HEAD")
	r.HandleFunc("/buscar", h(s.Search)).Methods("GET", "HEAD")
	r.HandleFunc("/ofertas", h(s.Offers)).Methods("GET", "HEAD")
	r.HandleFunc("/p/{slug}", h(s.Product)).Methods("GET", "HEAD")
	r.HandleFunc("/carrito", h(s.CartPage)).Methods("GET")
	r.HandleFunc("/cuenta", h(s.AccountPanel)).Methods("GET")
	r.HandleFunc("/cuenta", h(s.AccountUpdate)).Methods("POST")
	r.HandleFunc("/login", h(s.AccountLogin)).Methods("GET", "POST")
	// La liga vieja sigue sirviendo (correos y marcadores ya enviados).
	r.HandleFunc("/cuenta/entrar", func(w http.ResponseWriter, r *http.Request) {
		to := "/login"
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusMovedPermanently)
	}).Methods("GET")
	r.HandleFunc("/cuenta/salir", h(s.AccountLogout)).Methods("POST")
	r.HandleFunc("/cuenta/registro", h(s.AccountRegister)).Methods("GET", "POST")
	r.HandleFunc("/cuenta/verificar", h(s.AccountVerify)).Methods("GET", "POST")
	r.HandleFunc("/cuenta/recuperar", h(s.AccountRecover)).Methods("GET", "POST")
	r.HandleFunc("/cuenta/restablecer", h(s.AccountReset)).Methods("GET", "POST")
	r.HandleFunc("/carrito/agregar", h(s.CartAdd)).Methods("POST")
	r.HandleFunc("/carrito/panel", h(s.CartPanel)).Methods("GET")
	r.HandleFunc("/carrito/actualizar", h(s.CartUpdate)).Methods("POST")
	r.HandleFunc("/checkout", h(s.CheckoutPage)).Methods("GET")
	r.HandleFunc("/checkout", h(s.CheckoutSubmit)).Methods("POST")
	r.HandleFunc("/pedido/{token}", h(func(w http.ResponseWriter, r *http.Request) { s.OrderPage(w, r, mux.Vars(r)["token"]) })).Methods("GET")
	r.HandleFunc("/pedido/{token}/resena", h(s.ReviewSubmit)).Methods("POST")
	r.HandleFunc("/pagina/{slug}", h(s.ContentPage)).Methods("GET", "HEAD")
	r.HandleFunc("/sucursales", h(s.Locations)).Methods("GET", "HEAD")
	r.HandleFunc("/api/sugerencias", h(s.Suggest)).Methods("GET")
	r.HandleFunc("/robots.txt", h(s.Robots)).Methods("GET")
	r.HandleFunc("/manifest.webmanifest", h(s.Manifest)).Methods("GET")
	r.HandleFunc("/sitemap.xml", h(s.Sitemap)).Methods("GET")
	r.HandleFunc("/api/pagos/mercadopago/{tenant}", func(w http.ResponseWriter, r *http.Request) {
		s.MercadoPagoWebhook(w, r, mux.Vars(r)["tenant"])
	}).Methods("POST")
}

func (s *Server) Home(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	pd.Sections = HomeSections(pd.Theme, pd.Cfg, cat, pd.Depts)
	pd.Meta.JSONLD = []any{organizationLD(pd), websiteLD(pd)}
	s.render(w, r, pd, "page:home", http.StatusOK)
}

// pageLinks: 1 … 4 5 [6] 7 8 … 20
func pageLinks(path, rawQuery string, cur, total int) []PageLink {
	if total <= 1 {
		return nil
	}
	var out []PageLink
	last := 0
	for n := 1; n <= total; n++ {
		if n == 1 || n == total || (n >= cur-2 && n <= cur+2) {
			if last > 0 && n-last > 1 {
				out = append(out, PageLink{Gap: true})
			}
			out = append(out, PageLink{N: n, URL: pageURL(path, rawQuery, n), Current: n == cur})
			last = n
		}
	}
	return out
}

func pageURL(path, rawQuery string, page int) template.URL {
	q, _ := url.ParseQuery(rawQuery)
	q.Del("page")
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if enc := q.Encode(); enc != "" {
		return template.URL(path + "?" + enc) // #nosec: ParseQuery/Encode escapan
	}
	return template.URL(path) // #nosec
}

func queryInt(r *http.Request, k string) int {
	n, _ := strconv.Atoi(r.URL.Query().Get(k))
	return n
}

func pesosToCents(s string) int64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f <= 0 {
		return 0
	}
	return int64(f * 100)
}

func (s *Server) listing(r *http.Request, cat *catalog.Catalog, q catalog.Query, pd *PageData) {
	q.Page = queryInt(r, "page")
	q.Sort = r.URL.Query().Get("orden")
	q.FamilyUUID = r.URL.Query().Get("familia")
	q.MinCents = pesosToCents(r.URL.Query().Get("min"))
	q.MaxCents = pesosToCents(r.URL.Query().Get("max"))
	q.InStock = r.URL.Query().Get("disponible") == "1"
	res := cat.Search(q)
	pd.Result, pd.Sort, pd.Family, pd.InStock = &res, q.Sort, q.FamilyUUID, q.InStock
	pd.MinQ, pd.MaxQ = r.URL.Query().Get("min"), r.URL.Query().Get("max")
	for _, k := range []string{"q", "familia", "min", "max", "disponible"} {
		if v := r.URL.Query().Get(k); v != "" {
			pd.Hidden = append(pd.Hidden, KV{k, v})
		}
	}
	pd.PageLinks = pageLinks(r.URL.Path, r.URL.RawQuery, res.Page, res.Pages)
	if q.Page > 1 || q.Sort != "" || q.FamilyUUID != "" || q.MinCents > 0 || q.MaxCents > 0 {
		pd.Meta.Robots = "noindex, follow" // filtros: no indexar combinaciones infinitas
	}
}

func (s *Server) Department(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	d := cat.DepartmentBySlug(mux.Vars(r)["slug"])
	if d == nil {
		s.NotFound(w, r)
		return
	}
	pd.Dept, pd.Title = d, d.Name
	s.listing(r, cat, catalog.Query{DeptUUID: d.UUID}, pd)
	pd.Crumbs = []Crumb{{"Inicio", "/"}, {d.Name, d.URL}}
	pd.Meta.Title = d.Name + " · " + pd.S.Name
	pd.Meta.Description = fmt.Sprintf("Compra %s en línea en %s: %d productos.", d.Name, pd.S.Name, pd.Result.Total)
	pd.Meta.JSONLD = []any{breadcrumbLD(pd)}
	s.render(w, r, pd, "page:listing", http.StatusOK)
}

func (s *Server) Search(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	pd.Q, pd.Title = q, "Resultados para «"+q+"»"
	if q == "" {
		pd.Title = "Buscar"
	}
	s.listing(r, cat, catalog.Query{Terms: textutil.SearchTerms(q), Raw: q}, pd)
	pd.Crumbs = []Crumb{{"Inicio", "/"}, {"Búsqueda", ""}}
	pd.Meta.Title = "Buscar «" + q + "» · " + pd.S.Name
	pd.Meta.Robots = "noindex, follow"
	s.render(w, r, pd, "page:listing", http.StatusOK)
}

// Catalog — todo el catálogo publicado, con los departamentos como filtro.
func (s *Server) Catalog(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	pd.Title, pd.ShowDepts = "Catálogo", true
	s.listing(r, cat, catalog.Query{}, pd)
	pd.Crumbs = []Crumb{{"Inicio", "/"}, {"Catálogo", "/catalogo"}}
	pd.Meta.Title = "Catálogo · " + pd.S.Name
	pd.Meta.Description = fmt.Sprintf("Compra en línea en %s: %d productos.", pd.S.Name, pd.Result.Total)
	s.render(w, r, pd, "page:listing", http.StatusOK)
}

func (s *Server) Offers(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	pd.Title = "Ofertas"
	s.listing(r, cat, catalog.Query{OnlyOffers: true}, pd)
	pd.Crumbs = []Crumb{{"Inicio", "/"}, {"Ofertas", "/ofertas"}}
	pd.Meta.Title = "Ofertas · " + pd.S.Name
	s.render(w, r, pd, "page:listing", http.StatusOK)
}

func (s *Server) Product(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	p := cat.ProductBySlug(mux.Vars(r)["slug"])
	if p == nil {
		s.NotFound(w, r)
		return
	}
	pd.Product, pd.Title = p, p.Name
	pd.Floats = floats(pd.Cfg, pd.S, r.URL.Path, p.Name) // el WhatsApp menciona el producto
	pd.Crumbs = []Crumb{{"Inicio", "/"}}
	if p.DeptName != "" {
		pd.Crumbs = append(pd.Crumbs, Crumb{p.DeptName, "/d/" + p.DeptSlug})
	}
	pd.Crumbs = append(pd.Crumbs, Crumb{p.Name, ""})
	relMax := 10
	for _, b := range pd.Cfg.Layout.Product.EffectiveBlocks() {
		if b.Type == "related" && b.Limit > 0 {
			relMax = b.Limit
		}
	}
	for _, rp := range cat.Shelf("featured", p.DeptUUID, relMax+1) {
		if rp.UUID != p.UUID && len(pd.Related) < relMax {
			pd.Related = append(pd.Related, rp)
		}
	}
	pd.Meta.Title = p.Name + " · " + pd.S.Name
	// La tarjeta al compartir: precio (y el de antes, si hay oferta), marca y
	// disponibilidad SIEMPRE, y luego la descripción del producto.
	price := money.Format(p.PriceCents)
	if p.CompareCents > 0 {
		price += " (antes " + money.Format(p.CompareCents) + ")"
	}
	parts := []string{price}
	if p.Brand != "" {
		parts = append(parts, p.Brand)
	}
	avail := "Disponible"
	if !p.InStock {
		avail = "Agotado"
	}
	parts = append(parts, avail)
	desc := strings.Join(parts, " · ")
	if ex := textutil.Excerpt(p.Description, 160); ex != "" {
		desc += ". " + ex
	} else {
		desc += fmt.Sprintf(". Compra en línea en %s y recoge en tienda.", pd.S.Name)
	}
	pd.Meta.Description = desc
	pd.Meta.Image, pd.Meta.ImageAlt = absURL(pd.S.URL, p.ImageLg), p.Name
	if len(p.Gallery) > 0 {
		pd.Meta.Image, pd.Meta.ImageW, pd.Meta.ImageH = absURL(pd.S.URL, p.Gallery[0].Lg), p.Gallery[0].LgW, p.Gallery[0].LgH
		for i, g := range p.Gallery {
			if i > 0 && i < 4 {
				pd.Meta.MoreImages = append(pd.Meta.MoreImages, absURL(pd.S.URL, g.Lg))
			}
		}
	}
	availOG := "in stock"
	if !p.InStock {
		availOG = "out of stock"
	}
	pd.Meta.Product = &ProductOG{Price: fmt.Sprintf("%.2f", float64(p.PriceCents)/100), Availability: availOG, Brand: p.Brand, SKU: p.SKU}
	pd.Meta.OGType = "product"
	pd.Meta.JSONLD = []any{productLD(pd, p), breadcrumbLD(pd)}
	s.render(w, r, pd, "page:product", http.StatusOK)
}

func (s *Server) ContentPage(w http.ResponseWriter, r *http.Request) {
	pd, _, _ := s.base(w, r)
	pg := pd.Cfg.PageBySlug(mux.Vars(r)["slug"])
	if pg == nil {
		s.NotFound(w, r)
		return
	}
	pd.Content, pd.Title = pg, pg.Title
	pd.Crumbs = []Crumb{{"Inicio", "/"}, {pg.Title, ""}}
	pd.Meta.Title = pg.Title + " · " + pd.S.Name
	s.render(w, r, pd, "page:content", http.StatusOK)
}

func (s *Server) Locations(w http.ResponseWriter, r *http.Request) {
	pd, _, _ := s.base(w, r)
	for _, p := range pd.Cfg.Pickup {
		if p.Enabled {
			pd.Pickup = append(pd.Pickup, p)
		}
	}
	pd.Title = "Sucursales"
	pd.Crumbs = []Crumb{{"Inicio", "/"}, {"Sucursales", ""}}
	pd.Meta.Title = "Sucursales · " + pd.S.Name
	s.render(w, r, pd, "page:locations", http.StatusOK)
}

func (s *Server) NotFound(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	pd.Title = "No encontramos esta página"
	pd.Related = cat.Shelf("featured", "", 10)
	pd.Meta.Robots = "noindex"
	s.render(w, r, pd, "page:notfound", http.StatusNotFound)
}

// Suggest: autocompletado del buscador (JSON pequeño).
func (s *Server) Suggest(w http.ResponseWriter, r *http.Request) {
	_, cat, _ := s.base(w, r)
	items := cat.Suggest(r.URL.Query().Get("q"), 6)
	out := make([]map[string]any, 0, len(items))
	for _, p := range items {
		out = append(out, map[string]any{"name": p.Name, "url": p.URL, "image": p.ImageSm, "price": money.Format(p.PriceCents), "dept": p.DeptName})
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// Manifest — para «agregar a la pantalla de inicio»: nombre, colores e íconos de
// la tienda.
func (s *Server) Manifest(w http.ResponseWriter, r *http.Request) {
	pd, _, _ := s.base(w, r)
	icons := []map[string]string{}
	for _, ic := range []struct{ url, size string }{{pd.Cfg.Brand.Icon192, "192x192"}, {pd.Cfg.Brand.Icon512, "512x512"}} {
		if ic.url != "" {
			icons = append(icons, map[string]string{"src": ic.url, "sizes": ic.size, "type": mimeFor(ic.url), "purpose": "any"})
		}
	}
	short := []rune(pd.S.Name)
	if len(short) > 12 {
		short = short[:12]
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_ = json.NewEncoder(w).Encode(map[string]any{"name": pd.S.Name, "short_name": string(short), "start_url": "/", "scope": "/",
		"display": "standalone", "background_color": "#ffffff", "theme_color": pd.PrimaryColor, "lang": "es-MX", "icons": icons})
}

func mimeFor(u string) string {
	if strings.HasSuffix(u, ".png") {
		return "image/png"
	}
	return "image/jpeg"
}

func (s *Server) Robots(w http.ResponseWriter, r *http.Request) {
	pd, _, _ := s.base(w, r)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nDisallow: /carrito\nDisallow: /checkout\nDisallow: /pedido/\nDisallow: /buscar\nDisallow: /_editor\nDisallow: /admin\nAllow: /\n\nSitemap: %s/sitemap.xml\n", pd.S.URL)
}

func (s *Server) Sitemap(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	type u struct {
		Loc     string `xml:"loc"`
		LastMod string `xml:"lastmod,omitempty"`
	}
	type set struct {
		XMLName xml.Name `xml:"urlset"`
		NS      string   `xml:"xmlns,attr"`
		URLs    []u      `xml:"url"`
	}
	out := set{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	out.URLs = append(out.URLs, u{Loc: pd.S.URL + "/"}, u{Loc: pd.S.URL + "/catalogo"})
	for _, d := range pd.Depts {
		out.URLs = append(out.URLs, u{Loc: pd.S.URL + d.URL})
	}
	for _, p := range cat.AllPublished(45000) {
		lm := ""
		if !p.UpdatedAt.IsZero() {
			lm = p.UpdatedAt.UTC().Format("2006-01-02")
		}
		out.URLs = append(out.URLs, u{pd.S.URL + p.URL, lm})
	}
	for _, pg := range pd.Cfg.Pages {
		out.URLs = append(out.URLs, u{Loc: pd.S.URL + "/pagina/" + pg.Slug})
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(out)
}

// NotFoundFor: 404 con la plantilla de la tienda para rutas que no existen.
func (s *Server) NotFoundFor(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	s.withTenant(s.NotFound)(w, r)
}
