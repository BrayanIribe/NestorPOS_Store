// Package catalog: consultas del catálogo PÚBLICO de una tienda.
//
// Regla de precedencia acordada con el POS: las banderas del POS deciden la
// ELEGIBILIDAD (borrado, oculto, sin precio) y la curación de la tienda decide la
// VISIBILIDAD entre lo elegible (departamentos excluidos, sin imagen, agotados).
// Nunca al revés.
package catalog

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/textutil"
)

type Catalog struct {
	T     *models.Tenant
	Cfg   *storecfg.Config
	Scale int64
	Loc   *time.Location

	once      sync.Once
	depts     []models.Department
	deptByID  map[string]*models.Department
	offers    map[string]activeDiscount
	hasStocks bool
}

type activeDiscount struct {
	OfferName string
	Type      uint
	Value     int64
	Color     string
	EndDate   string // YYYY-MM-DD (priceValidUntil)
}

func New(t *models.Tenant, cfg *storecfg.Config, loc *time.Location) *Catalog {
	return &Catalog{T: t, Cfg: cfg, Scale: money.ResolveScale(0, t.MonetaryScale), Loc: loc}
}

func (c *Catalog) load() {
	c.once.Do(func() {
		db := models.DB()
		db.Where("tenant_id = ?", c.T.ID).Order("name").Find(&c.depts)
		c.deptByID = map[string]*models.Department{}
		for i := range c.depts {
			c.deptByID[c.depts[i].SyncUUID] = &c.depts[i]
		}
		var n int64
		db.Model(&models.StockLocation{}).Where("tenant_id = ?", c.T.ID).Count(&n)
		c.hasStocks = n > 0
		c.offers = c.loadOffers()
	})
}

// TracksStock: la tienda respeta existencias sólo si el comercio lo eligió Y el POS
// manda la categoría `stocks` (si no, todo saldría "agotado").
func (c *Catalog) TracksStock() bool {
	c.load()
	return c.Cfg.Catalog.InventoryMode == "track" && c.hasStocks
}

// hiddenDepts: departamentos fuera de la tienda (deshabilitados/borrados en el POS o
// excluidos por el comercio).
func (c *Catalog) hiddenDepts() []string {
	c.load()
	var out []string
	for _, d := range c.depts {
		if d.Deleted || d.IsDisabled || c.Cfg.IsExcluded(d.SyncUUID) {
			out = append(out, d.SyncUUID)
		}
	}
	return out
}

// base: el filtro de "publicado".
// base: lo que se lista (catálogo, búsqueda, vitrinas, sugerencias, sitemap).
// Con «ocultar agotados» deja fuera lo que no tiene existencia.
func (c *Catalog) base() *gorm.DB {
	q := c.baseAnyStock()
	if c.Cfg.Catalog.HideOutOfStock && c.TracksStock() {
		q = q.Where("(stock_tracked = ? OR available > 0)", false)
	}
	return q
}

// baseAnyStock: visible aunque esté agotado. La ficha abierta por su liga y el
// carrito la usan: un agotado oculto de los listados sigue mostrando «Agotado
// por ahora» en vez de «no encontrado».
func (c *Catalog) baseAnyStock() *gorm.DB {
	q := models.DB().Model(&models.Product{}).
		Where("tenant_id = ? AND deleted = ? AND is_hidden = ? AND price_cents > 0",
			c.T.ID, false, false)
	if hd := c.hiddenDepts(); len(hd) > 0 {
		q = q.Where("department_uuid NOT IN ?", hd)
	}
	if c.Cfg.Catalog.HideWithoutImage {
		q = q.Where("has_image = ?", true)
	}
	return q
}

// ---- Vistas ----

type ProductView struct {
	UUID, Slug, Name, Description string
	Barcode, SKU                  string
	URL                           string
	Image, ImageSm, ImageLg       string
	HasImage                      bool
	PriceCents                    int64
	CompareCents                  int64
	DiscountPct                   int
	OfferName                     string
	OfferColor                    string
	InStock                       bool
	AvailableUnits                float64
	LowStock                      bool
	IsBulk                        bool
	UnitLabel                     string
	DeptUUID, DeptName, DeptSlug  string
	MxIva, MxIeps                 int64
	PricesIncludeTaxes            bool
	RawPrice                      int64 // crudo del nivel elegido (para el pedido)
	Brand                         string
	Gallery                       []GalleryImage // todas las fotos (sólo en la ficha)
	CreatedAt, UpdatedAt          time.Time
	OfferEnds                     string // último día de la oferta vigente (YYYY-MM-DD)

	// Reseñas publicadas. ShowRating: la tienda las muestra (encendidas y con el
	// mínimo que pidió el comercio).
	RatingCount int64
	RatingAvg   float64 // 1 decimal
	RatingPct   int     // 0-100, para pintar las estrellas
	ShowRating  bool
	Reviews     []ReviewView // sólo en la ficha
}

type ReviewView struct {
	Author, Body, Date string
	DateISO            string
	Rating             int
	RatingPct          int
}

func (c *Catalog) view(p *models.Product) ProductView {
	c.load()
	v := ProductView{
		UUID: p.SyncUUID, Slug: p.Slug, Name: p.Name, Description: p.Description,
		Barcode: p.Barcode, SKU: firstNonEmpty(p.AlternCode, p.Barcode),
		URL: "/p/" + p.Slug, HasImage: p.HasImage, IsBulk: p.IsBulk,
		MxIva: p.MxIva, MxIeps: p.MxIeps, PricesIncludeTaxes: p.PricesIncludeTaxes,
		DeptUUID: p.DepartmentUUID, CreatedAt: p.CreatedAt, Brand: p.EffectiveBrand(),
	}
	if d := c.deptByID[p.DepartmentUUID]; d != nil {
		v.DeptName, v.DeptSlug = d.Name, d.Slug
	}
	if p.HasImage {
		v.ImageSm = "/media/" + media.ProductImageRel(c.T.UUID, p.SyncUUID, p.ImageVersion, "sm")
		v.Image = "/media/" + media.ProductImageRel(c.T.UUID, p.SyncUUID, p.ImageVersion, "md")
		v.ImageLg = "/media/" + media.ProductImageRel(c.T.UUID, p.SyncUUID, p.ImageVersion, "lg")
	}
	list := [5]int64{p.Price0, p.Price1, p.Price2, p.Price3, p.Price4}
	raw := money.RawForLevel(list, c.Cfg.Catalog.PriceLevel)
	v.RawPrice = raw
	v.PriceCents = money.UnitPriceCents(raw, c.Scale, p.MxIva, p.MxIeps, p.PricesIncludeTaxes)
	if od, ok := c.offers[p.SyncUUID]; ok {
		discRaw := money.OfferRaw(raw, c.Scale, od.Type, od.Value, list)
		if discRaw < raw {
			v.CompareCents = v.PriceCents
			v.PriceCents = money.UnitPriceCents(discRaw, c.Scale, p.MxIva, p.MxIeps, p.PricesIncludeTaxes)
			v.RawPrice = discRaw
			v.DiscountPct = money.DiscountPercent(v.CompareCents, v.PriceCents)
			v.OfferName, v.OfferColor, v.OfferEnds = od.OfferName, od.Color, od.EndDate
		}
	}
	v.UpdatedAt = p.UpdatedAt
	if p.RatingCount > 0 {
		v.RatingCount = p.RatingCount
		avg := float64(p.RatingSum) / float64(p.RatingCount)
		v.RatingAvg = math.Round(avg*10) / 10
		v.RatingPct = int(math.Round(avg * 20))
		v.ShowRating = !c.Cfg.Reviews.Off && p.RatingCount >= int64(c.Cfg.Reviews.MinToShow)
	}
	if c.TracksStock() && p.StockTracked {
		v.AvailableUnits = float64(p.Available) / float64(c.Scale)
		v.InStock = p.Available > 0
		v.LowStock = v.InStock && v.AvailableUnits <= 3
	} else {
		v.InStock = true
	}
	v.UnitLabel = unitLabel(p.UnitCode, p.IsBulk)
	return v
}

func unitLabel(code string, bulk bool) string {
	switch strings.ToUpper(code) {
	case "KGM":
		return "kg"
	case "GRM":
		return "g"
	case "LTR":
		return "L"
	case "MTR":
		return "m"
	case "XBX":
		return "caja"
	case "XPK":
		return "paquete"
	}
	if bulk {
		return "kg"
	}
	return "pza"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ---- Departamentos ----

type DeptView struct {
	UUID, Slug, Name, Description string
	URL, ImageURL, Icon           string
	Count                         int
}

// Departments: visibles y con productos, en el orden que eligió el comercio (los
// no ordenados van después, alfabéticos).
func (c *Catalog) Departments() []DeptView {
	c.load()
	order := map[string]int{}
	for i, id := range c.Cfg.Catalog.DepartmentOrder {
		order[id] = i + 1
	}
	// Con «ocultar agotados» el conteo es de lo que se ve (un departamento con
	// todo agotado no aparece).
	var visible map[string]int
	if c.Cfg.Catalog.HideOutOfStock && c.TracksStock() {
		var rows []struct {
			DepartmentUUID string
			N              int
		}
		c.base().Select("department_uuid, COUNT(*) AS n").Group("department_uuid").Scan(&rows)
		visible = map[string]int{}
		for _, r := range rows {
			visible[r.DepartmentUUID] = r.N
		}
	}
	var out []DeptView
	for _, d := range c.depts {
		if visible != nil {
			d.ProductCount = visible[d.SyncUUID]
		}
		if d.Deleted || d.IsDisabled || d.ProductCount == 0 || c.Cfg.IsExcluded(d.SyncUUID) {
			continue
		}
		img := c.Cfg.Catalog.DepartmentImages[d.SyncUUID]
		if img == "" {
			img = d.ImageURL
		}
		out = append(out, DeptView{UUID: d.SyncUUID, Slug: d.Slug, Name: d.Name, Description: d.Description,
			URL: "/d/" + d.Slug, ImageURL: img, Icon: IconFor(d.Name), Count: d.ProductCount})
	}
	sort.SliceStable(out, func(i, j int) bool {
		oi, oj := order[out[i].UUID], order[out[j].UUID]
		switch {
		case oi > 0 && oj > 0:
			return oi < oj
		case oi > 0:
			return true
		case oj > 0:
			return false
		}
		return textutil.Fold(out[i].Name) < textutil.Fold(out[j].Name)
	})
	return out
}

func (c *Catalog) DepartmentBySlug(slug string) *DeptView {
	for _, d := range c.Departments() {
		if d.Slug == slug {
			d := d
			return &d
		}
	}
	return nil
}

// ---- Consultas de productos ----

// TextSearch — búsqueda avanzada (package search). Devuelve los sync_uuid que
// coinciden, en orden de relevancia; ok=false = usar la búsqueda normal (SQL).
var TextSearch func(t *models.Tenant, q string, limit int) (ids []string, ok bool)

type Query struct {
	DeptUUID   string
	Terms      []string
	Raw        string // lo que escribió el comprador (para la búsqueda avanzada)
	FamilyUUID string
	MinCents   int64
	MaxCents   int64
	InStock    bool
	OnlyOffers bool
	Sort       string // relevance | price_asc | price_desc | name | new
	Page       int
	PerPage    int
}

type Facet struct {
	UUID, Name string
	Count      int
}

type Result struct {
	Items    []ProductView
	Total    int64
	Page     int
	Pages    int
	PerPage  int
	Families []Facet
	PriceMin int64
	PriceMax int64
}

func (c *Catalog) Search(q Query) Result {
	c.load()
	if q.PerPage <= 0 {
		q.PerPage = c.Cfg.Catalog.ProductsPerPage
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	db := c.base()
	if q.DeptUUID != "" {
		db = db.Where("department_uuid = ?", q.DeptUUID)
	}
	// Con búsqueda avanzada, Algolia decide qué coincide y en qué orden; lo demás
	// (visibilidad, filtros, precio, existencia) sigue siendo esta consulta.
	var ranked []string
	if len(q.Terms) > 0 && TextSearch != nil {
		raw := strings.TrimSpace(q.Raw)
		if raw == "" {
			raw = strings.Join(q.Terms, " ")
		}
		if ids, ok := TextSearch(c.T, raw, 1000); ok {
			ranked = ids
			if len(ids) == 0 {
				ids = []string{""} // nada coincide
			}
			db = db.Where("sync_uuid IN ?", ids)
		}
	}
	if ranked == nil {
		for _, term := range q.Terms {
			db = db.Where("search_text LIKE ? ESCAPE '!'", "%"+escapeLike(term)+"%")
		}
	}
	if q.OnlyOffers {
		ids := c.offerProductUUIDs()
		if len(ids) == 0 {
			return Result{Page: 1, Pages: 1, PerPage: q.PerPage}
		}
		db = db.Where("sync_uuid IN ?", ids)
	}
	// Facetas y rango de precio se calculan ANTES de aplicar esos mismos filtros, para
	// que el comprador vea las opciones disponibles y no sólo la que eligió.
	res := Result{Page: q.Page, PerPage: q.PerPage}
	type fc struct {
		FamilyUUID string
		N          int
	}
	var fcs []fc
	db.Session(&gorm.Session{}).Select("family_uuid, COUNT(*) AS n").Group("family_uuid").Scan(&fcs)
	if len(fcs) > 1 {
		var fams []models.Family
		models.DB().Where("tenant_id = ? AND deleted = ?", c.T.ID, false).Find(&fams)
		names := map[string]string{}
		for _, f := range fams {
			names[f.SyncUUID] = f.Name
		}
		for _, f := range fcs {
			if n := names[f.FamilyUUID]; n != "" {
				res.Families = append(res.Families, Facet{UUID: f.FamilyUUID, Name: n, Count: f.N})
			}
		}
		sort.Slice(res.Families, func(i, j int) bool { return res.Families[i].Count > res.Families[j].Count })
		if len(res.Families) > 14 {
			res.Families = res.Families[:14]
		}
	}
	var mm struct{ Mn, Mx int64 }
	db.Session(&gorm.Session{}).Select("MIN(price_cents) AS mn, MAX(price_cents) AS mx").Scan(&mm)
	res.PriceMin, res.PriceMax = mm.Mn, mm.Mx

	if q.FamilyUUID != "" {
		db = db.Where("family_uuid = ?", q.FamilyUUID)
	}
	if q.MinCents > 0 {
		db = db.Where("price_cents >= ?", q.MinCents)
	}
	if q.MaxCents > 0 {
		db = db.Where("price_cents <= ?", q.MaxCents)
	}
	if q.InStock && c.TracksStock() {
		db = db.Where("(stock_tracked = ? OR available > 0)", false)
	}
	db.Session(&gorm.Session{}).Count(&res.Total)
	res.Pages = int((res.Total + int64(q.PerPage) - 1) / int64(q.PerPage))
	if res.Pages == 0 {
		res.Pages = 1
	}

	if ranked != nil && q.Sort == "" {
		return c.rankedPage(db, ranked, q, res)
	}
	switch q.Sort {
	case "price_asc":
		db = db.Order("price_cents ASC")
	case "price_desc":
		db = db.Order("price_cents DESC")
	case "name":
		db = db.Order("name ASC")
	case "new":
		db = db.Order("created_at DESC")
	default:
		if len(q.Terms) > 0 {
			// El código EXACTO rankea primero; no excluye (es la regla del POS).
			raw := strings.Join(q.Terms, " ")
			db = db.Order(gorm.Expr("CASE WHEN barcode = ? OR altern_code = ? THEN 0 WHEN search_text LIKE ? ESCAPE '!' THEN 1 ELSE 2 END", raw, raw, escapeLike(q.Terms[0])+"%"))
		}
		db = db.Order("has_image DESC")
		if c.TracksStock() {
			db = db.Order(gorm.Expr("CASE WHEN stock_tracked = ? OR available > 0 THEN 0 ELSE 1 END", false))
		}
		db = db.Order("sold_units DESC").Order("name ASC")
	}
	var rows []models.Product
	db.Offset((q.Page - 1) * q.PerPage).Limit(q.PerPage).Find(&rows)
	for i := range rows {
		res.Items = append(res.Items, c.view(&rows[i]))
	}
	return res
}

// rankedPage ordena por la relevancia de Algolia (lo agotado al final) y pagina en
// memoria: son a lo más 1 000 coincidencias.
func (c *Catalog) rankedPage(db *gorm.DB, ranked []string, q Query, res Result) Result {
	pos := make(map[string]int, len(ranked))
	for i, id := range ranked {
		pos[id] = i
	}
	type row struct {
		SyncUUID     string
		StockTracked bool
		Available    int64
	}
	var rows []row
	db.Session(&gorm.Session{}).Select("sync_uuid, stock_tracked, available").Scan(&rows)
	out := c.TracksStock()
	sort.SliceStable(rows, func(i, j int) bool {
		if out {
			ai := !rows[i].StockTracked || rows[i].Available > 0
			aj := !rows[j].StockTracked || rows[j].Available > 0
			if ai != aj {
				return ai
			}
		}
		return pos[rows[i].SyncUUID] < pos[rows[j].SyncUUID]
	})
	from := (q.Page - 1) * q.PerPage
	if from > len(rows) {
		from = len(rows)
	}
	to := from + q.PerPage
	if to > len(rows) {
		to = len(rows)
	}
	page := make([]string, 0, to-from)
	for _, r := range rows[from:to] {
		page = append(page, r.SyncUUID)
	}
	if len(page) == 0 {
		return res
	}
	var ps []models.Product
	models.DB().Where("tenant_id = ? AND sync_uuid IN ?", c.T.ID, page).Find(&ps)
	by := make(map[string]*models.Product, len(ps))
	for i := range ps {
		by[ps[i].SyncUUID] = &ps[i]
	}
	for _, id := range page {
		if p := by[id]; p != nil {
			res.Items = append(res.Items, c.view(p))
		}
	}
	return res
}

// escapeLike usa "!" como escape (ESCAPE '!'): la diagonal invertida no escapa en
// SQLite y en MySQL hay que duplicarla dentro de la literal; "!" vale igual en ambos.
func escapeLike(s string) string {
	r := strings.NewReplacer(`!`, `!!`, `%`, `!%`, `_`, `!_`)
	return r.Replace(s)
}

// Shelf: una vitrina para las secciones del inicio.
//
//	featured     — con imagen y existencia, rotación diaria estable
//	best_sellers — más vendidos en la tienda (cae a featured si aún no hay pedidos)
//	offers       — con oferta vigente del POS
//	new          — recién llegados al catálogo
//	department   — de un departamento (deptUUID)
func (c *Catalog) Shelf(source, deptUUID string, limit int) []ProductView {
	c.load()
	if limit <= 0 || limit > 48 {
		limit = 12
	}
	db := c.base()
	if deptUUID != "" {
		db = db.Where("department_uuid = ?", deptUUID)
	}
	if c.TracksStock() {
		db = db.Where("(stock_tracked = ? OR available > 0)", false)
	}
	day := time.Now().In(c.Loc).YearDay()
	rotate := gorm.Expr("(id * ?) % 1009", 37+day)
	switch source {
	case "offers":
		ids := c.offerProductUUIDs()
		if len(ids) == 0 {
			return nil
		}
		db = db.Where("sync_uuid IN ?", ids).Order("has_image DESC").Order(rotate)
	case "new":
		db = db.Order("created_at DESC").Order("has_image DESC")
	case "best_sellers":
		db = db.Order("sold_units DESC").Order("has_image DESC").Order(rotate)
	default:
		db = db.Order("has_image DESC").Order(rotate)
	}
	var rows []models.Product
	db.Limit(limit).Find(&rows)
	out := make([]ProductView, 0, len(rows))
	for i := range rows {
		out = append(out, c.view(&rows[i]))
	}
	return out
}

// ProductBySlug: la ficha. Devuelve también productos no publicados como nil.
// GalleryImage — una foto en sus tres tamaños.
type GalleryImage struct {
	Sm, Md, Lg string
	LgW, LgH   int // medidas de la versión grande (para og:image)
}

func (c *Catalog) ProductBySlug(slug string) *ProductView {
	var p models.Product
	if err := c.baseAnyStock().Where("slug = ?", slug).First(&p).Error; err != nil {
		return nil
	}
	v := c.view(&p)
	var imgs []models.ProductImage
	models.DB().Where("tenant_id = ? AND product_uuid = ?", c.T.ID, p.SyncUUID).Order("position, id").Find(&imgs)
	for _, im := range imgs {
		rel := func(size string) string {
			return "/media/" + media.ProductImageRel(c.T.UUID, p.SyncUUID, im.Version, size)
		}
		g := GalleryImage{Sm: rel("sm"), Md: rel("md"), Lg: rel("lg"), LgW: im.Width, LgH: im.Height}
		if g.LgW > 1200 && g.LgH > 0 { // la "lg" se reduce a 1200 de ancho
			g.LgH, g.LgW = g.LgH*1200/g.LgW, 1200
		}
		v.Gallery = append(v.Gallery, g)
	}
	if v.ShowRating {
		var rs []models.Review
		models.DB().Where("tenant_id = ? AND product_uuid = ? AND status = ?", c.T.ID, p.SyncUUID, models.ReviewPublished).
			Order("COALESCE(published_at, created_at) DESC").Limit(20).Find(&rs)
		for _, r := range rs {
			at := r.CreatedAt
			if r.PublishedAt != nil {
				at = *r.PublishedAt
			}
			v.Reviews = append(v.Reviews, ReviewView{Author: r.AuthorName, Body: r.Body, Rating: r.Rating, RatingPct: r.Rating * 20,
				Date: at.In(c.Loc).Format("02/01/2006"), DateISO: at.In(c.Loc).Format("2006-01-02")})
		}
	}
	return &v
}

// ProductsByUUID: para el carrito y el checkout (precio y existencia vigentes).
func (c *Catalog) ProductsByUUID(uuids []string) map[string]ProductView {
	out := map[string]ProductView{}
	if len(uuids) == 0 {
		return out
	}
	var rows []models.Product
	c.baseAnyStock().Where("sync_uuid IN ?", uuids).Find(&rows)
	for i := range rows {
		out[rows[i].SyncUUID] = c.view(&rows[i])
	}
	return out
}

// Suggest: autocompletado del buscador (nombre + departamento).
func (c *Catalog) Suggest(q string, limit int) []ProductView {
	terms := textutil.SearchTerms(q)
	if len(terms) == 0 {
		return nil
	}
	return c.Search(Query{Terms: terms, Raw: q, PerPage: limit, Page: 1}).Items
}

// AllPublishedSlugs: para el sitemap.
func (c *Catalog) AllPublished(limit int) []ProductView {
	var rows []models.Product
	c.base().Order("id").Limit(limit).Find(&rows)
	out := make([]ProductView, 0, len(rows))
	for i := range rows {
		out = append(out, c.view(&rows[i]))
	}
	return out
}

// ---- Ofertas vigentes ----

func (c *Catalog) offerProductUUIDs() []string {
	c.load()
	out := make([]string, 0, len(c.offers))
	for id := range c.offers {
		out = append(out, id)
	}
	return out
}

// loadOffers: ofertas tipo 0 vigentes AHORA en la zona del negocio, sólo los niveles
// sin cantidad mínima (min_qty ≤ 1): la escalera por volumen se resuelve al cobrar en
// el POS, la tienda no la promete.
func (c *Catalog) loadOffers() map[string]activeDiscount {
	out := map[string]activeDiscount{}
	var offers []models.Offer
	models.DB().Where("tenant_id = ? AND deleted = ? AND offer_type = 0", c.T.ID, false).Find(&offers)
	if len(offers) == 0 {
		return out
	}
	now := time.Now().In(c.Loc)
	active := map[string]models.Offer{}
	for _, o := range offers {
		if OfferActiveAt(o, now) {
			active[o.SyncUUID] = o
		}
	}
	if len(active) == 0 {
		return out
	}
	ids := make([]string, 0, len(active))
	for id := range active {
		ids = append(ids, id)
	}
	var ds []models.OfferProductDiscount
	models.DB().Where("tenant_id = ? AND offer_uuid IN ? AND min_qty <= 1", c.T.ID, ids).Find(&ds)
	for _, d := range ds {
		o := active[d.OfferUUID]
		cand := activeDiscount{OfferName: o.Name, Type: d.DiscountType, Value: d.DiscountValue, Color: o.Color, EndDate: o.EndDate}
		// Si dos ofertas tocan el mismo producto, gana la de mayor descuento
		// porcentual aproximado (el POS elige el menor precio).
		if prev, ok := out[d.ProductUUID]; !ok || approxStrength(cand) > approxStrength(prev) {
			out[d.ProductUUID] = cand
		}
	}
	return out
}

func approxStrength(d activeDiscount) float64 {
	if d.Type == 0 {
		return float64(d.Value)
	}
	return 1 // sin precio base no se compara; cualquier porcentaje explícito gana
}

// OfferActiveAt replica Offer.IsActive del POS: rango de fechas (inclusive), rango
// de horas y días de la semana (Lu=1 … Do=64; 0 = todos).
func OfferActiveAt(o models.Offer, now time.Time) bool {
	today := now.Format("2006-01-02")
	if o.StartDate != "" && today < o.StartDate {
		return false
	}
	if o.EndDate != "" && today > o.EndDate {
		return false
	}
	if o.ActiveDays != 0 {
		bit := uint(1) << ((uint(now.Weekday()) + 6) % 7)
		if o.ActiveDays&bit == 0 {
			return false
		}
	}
	hm := now.Format("15:04")
	if o.StartHour != "" && o.EndHour != "" && o.StartHour != o.EndHour {
		if o.StartHour < o.EndHour {
			if hm < o.StartHour || hm > o.EndHour {
				return false
			}
		} else if hm < o.StartHour && hm > o.EndHour { // cruza la medianoche
			return false
		}
	}
	return true
}

// QtyLabel: "3 pza" / "1.5 kg".
func QtyLabel(milli int64, bulk bool, unit string) string {
	return fmt.Sprintf("%s %s", money.FormatQty(milli, bulk), unit)
}
