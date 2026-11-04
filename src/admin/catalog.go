package admin

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"gorm.io/gorm"

	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
	"nestorpos_store/src/textutil"
)

// Catálogo del gestor: departamentos › familias, productos y su galería.
//
// Los productos capturados aquí son Source = "manual" con un sync_uuid propio
// ("m-…"). Los que traiga el conector de npos (Source = "npos") comparten el
// mismo modelo; de ellos el comercio sólo cambia lo de la web: publicar,
// destacar, fotos, descripción y marca.
//
// Importes, cantidades y tasas en la escala del POS (×1 000 000).

const (
	maxPhotoBytes   = 8 << 20
	maxPhotos       = 12
	productsPerPage = 50
)

// Unidades (claves SAT) que entiende el sitio (catalog.unitLabel).
var units = []struct{ Code, Label string }{
	{"H87", "Pieza"}, {"KGM", "Kilogramo"}, {"GRM", "Gramo"}, {"LTR", "Litro"},
	{"MTR", "Metro"}, {"XBX", "Caja"}, {"XPK", "Paquete"},
}

func validUnit(c string) bool {
	for _, u := range units {
		if u.Code == c {
			return true
		}
	}
	return false
}

func newUUID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "m-" + hex.EncodeToString(b)
}

func isManualUUID(u string) bool { return strings.HasPrefix(u, "m-") }

func productSlug(name, uuid string) string {
	sum := sha1.Sum([]byte(uuid))
	base := textutil.Slugify(name, 90)
	if base == "" {
		base = "producto"
	}
	return base + "-" + hex.EncodeToString(sum[:])[:8]
}

func uniqueDeptSlug(tx *gorm.DB, tenantID uint, name, uuid string) string {
	base := textutil.Slugify(name, 80)
	if base == "" {
		base = "departamento"
	}
	slug := base
	for i := 2; i < 500; i++ {
		var n int64
		tx.Model(&models.Department{}).Where("tenant_id = ? AND slug = ? AND sync_uuid <> ?", tenantID, slug, uuid).Count(&n)
		if n == 0 {
			return slug
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return base + "-" + uuid
}

// parseMx — "1,234.50" → 1 234 500 000 (×1e6), sin pasar por flotantes. maxDec
// limita los decimales aceptados. ok=false si no es un número.
func parseMx(s string, maxDec int) (int64, bool) {
	s = strings.NewReplacer(",", "", "$", "", " ", "").Replace(strings.TrimSpace(s))
	if s == "" {
		return 0, false
	}
	ent, dec, _ := strings.Cut(s, ".")
	if ent == "" {
		ent = "0"
	}
	if len(dec) > maxDec || strings.ContainsAny(ent+dec, "-+eE") {
		return 0, false
	}
	n, err := strconv.ParseInt(ent, 10, 64)
	if err != nil || n > 9_000_000_000 {
		return 0, false
	}
	d := 0
	if dec != "" {
		dd, err := strconv.Atoi((dec + "000000")[:6])
		if err != nil {
			return 0, false
		}
		d = dd
	}
	return n*money.ScaleMicro + int64(d), true
}

// fmtMx — 1 234 500 000 → "1234.50" (dec decimales), para rellenar formularios.
func fmtMx(v int64, dec int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	ent, frac := v/money.ScaleMicro, v%money.ScaleMicro
	s := strconv.FormatInt(ent, 10)
	if dec > 0 {
		f := fmt.Sprintf("%06d", frac)[:dec]
		if strings.Trim(f, "0") == "" && dec > 2 {
			f = ""
		}
		if f != "" {
			s += "." + f
		}
	}
	if neg {
		s = "-" + s
	}
	return s
}

// rateText — 160000 → "16".
func rateText(v int64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", float64(v)/10000), "0"), ".")
}

// recount actualiza el número de productos visibles por departamento (el sitio
// oculta los departamentos vacíos).
func recount(tx *gorm.DB, tenantID uint) error {
	return tx.Exec(`UPDATE departments SET product_count = (
		SELECT COUNT(*) FROM products p WHERE p.tenant_id = departments.tenant_id
		AND p.department_uuid = departments.sync_uuid AND p.deleted = ? AND p.is_hidden = ? AND p.price_cents > 0)
		WHERE tenant_id = ?`, false, false, tenantID).Error
}

// ensureStockLocation — el sitio respeta existencias sólo si hay al menos una
// ubicación; se crea la primera vez que un producto controla existencia.
func ensureStockLocation(tx *gorm.DB, tenantID uint) error {
	var n int64
	tx.Model(&models.StockLocation{}).Where("tenant_id = ? AND `key` = ?", tenantID, "local").Count(&n)
	if n > 0 {
		return nil
	}
	now := time.Now().UTC()
	return tx.Create(&models.StockLocation{TenantID: tenantID, Key: "local", Name: "Tienda", Label: "Tienda",
		IsLocal: true, SyncedAt: &now}).Error
}

// sinTope — existencia de un producto que no la controla: nunca se agota.
const sinTope = int64(1_000_000_000) * money.ScaleMicro

// ── Vista del catálogo ───────────────────────────────────────────────────────

type deptRow struct {
	models.Department
	Families []models.Family
	Manual   bool
}

func loadDepts(tenantID uint) []deptRow {
	db := models.DB()
	var ds []models.Department
	db.Where("tenant_id = ? AND deleted = ?", tenantID, false).Order("name").Find(&ds)
	var fs []models.Family
	db.Where("tenant_id = ? AND deleted = ?", tenantID, false).Order("name").Find(&fs)
	byDept := map[string][]models.Family{}
	for _, f := range fs {
		byDept[f.DepartmentUUID] = append(byDept[f.DepartmentUUID], f)
	}
	out := make([]deptRow, 0, len(ds))
	for _, d := range ds {
		out = append(out, deptRow{Department: d, Families: byDept[d.SyncUUID], Manual: isManualUUID(d.SyncUUID)})
	}
	return out
}

// productRow — un renglón de la lista.
type productRow struct {
	models.Product
	DeptName   string
	FamilyName string
	PriceText  string
	StockText  string
	Thumb      string
}

func (h *Handler) catalogo(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Catálogo", SecCatalogo)
	t := v.Tenant
	db := models.DB()
	qs := r.URL.Query()
	q := db.Model(&models.Product{}).Where("tenant_id = ? AND deleted = ?", t.ID, false)
	if s := strings.TrimSpace(qs.Get("q")); s != "" {
		q = q.Where("search_text LIKE ?", "%"+textutil.Fold(s)+"%")
	}
	if d := qs.Get("dep"); d != "" {
		q = q.Where("department_uuid = ?", d)
	}
	switch qs.Get("estado") {
	case "publicados":
		q = q.Where("is_hidden = ?", false)
	case "ocultos":
		q = q.Where("is_hidden = ?", true)
	case "sin_foto":
		q = q.Where("has_image = ?", false)
	case "agotados":
		q = q.Where("stock_tracked = ? AND available <= 0", true)
	}
	if o := qs.Get("origen"); o == "manual" || o == "npos" {
		q = q.Where("source = ?", o)
	}
	var total int64
	q.Count(&total)
	page, _ := strconv.Atoi(qs.Get("p"))
	if page < 1 {
		page = 1
	}
	var ps []models.Product
	q.Order("featured DESC, name").Offset((page - 1) * productsPerPage).Limit(productsPerPage).Find(&ps)

	depts := loadDepts(t.ID)
	dn, fn := map[string]string{}, map[string]string{}
	for _, d := range depts {
		dn[d.SyncUUID] = d.Name
		for _, f := range d.Families {
			fn[f.SyncUUID] = f.Name
		}
	}
	rows := make([]productRow, 0, len(ps))
	for _, p := range ps {
		row := productRow{Product: p, DeptName: dn[p.DepartmentUUID], FamilyName: fn[p.FamilyUUID],
			PriceText: money.Format(p.PriceCents)}
		if p.StockTracked {
			row.StockText = money.FormatQty(p.Available/1000, p.IsBulk)
		}
		if p.HasImage {
			row.Thumb = "/media/" + media.ProductImageRel(t.UUID, p.SyncUUID, p.ImageVersion, "sm")
		}
		rows = append(rows, row)
	}
	v.Data["productos"], v.Data["total"], v.Data["deps"] = rows, total, depts
	v.Data["pagina"], v.Data["paginas"] = page, int((total+productsPerPage-1)/productsPerPage)
	v.Data["filtro"] = qs
	render(w, tCatalogo, v)
}

// ── Producto: alta y edición ─────────────────────────────────────────────────

func (h *Handler) productoNuevo(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Nuevo producto", SecCatalogo)
	v.Form = url.Values{"iva": {"16"}, "ieps": {"0"}, "unidad": {"H87"}, "incluye": {"1"}, "publicado": {"1"}}
	h.renderProducto(w, v, nil)
}

func (h *Handler) loadProduct(r *http.Request, tenantID uint) (*models.Product, error) {
	id, _ := strconv.Atoi(mux.Vars(r)["id"])
	var p models.Product
	err := models.DB().Where("id = ? AND tenant_id = ? AND deleted = ?", id, tenantID, false).First(&p).Error
	return &p, err
}

func (h *Handler) productoEditar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Producto", SecCatalogo)
	p, err := h.loadProduct(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	v.Title = p.Name
	v.Form = productForm(p)
	h.renderProducto(w, v, p)
}

func productForm(p *models.Product) url.Values {
	f := url.Values{}
	f.Set("nombre", p.Name)
	f.Set("sku", p.AlternCode)
	f.Set("barcode", p.Barcode)
	f.Set("marca", p.Brand)
	f.Set("departamento", p.DepartmentUUID)
	f.Set("familia", p.FamilyUUID)
	f.Set("descripcion", p.Description)
	f.Set("unidad", p.UnitCode)
	f.Set("precio", fmtMx(p.Price0, 2))
	f.Set("iva", rateText(p.MxIva))
	f.Set("ieps", rateText(p.MxIeps))
	f.Set("existencia", fmtMx(p.Available, 3))
	for k, b := range map[string]bool{"granel": p.IsBulk, "incluye": p.PricesIncludeTaxes, "controla": p.StockTracked,
		"publicado": !p.IsHidden, "destacado": p.Featured} {
		if b {
			f.Set(k, "1")
		}
	}
	if !p.StockTracked {
		f.Set("existencia", "")
	}
	return f
}

func (h *Handler) renderProducto(w http.ResponseWriter, v *view, p *models.Product) {
	v.Data["producto"] = p
	v.Data["deps"] = loadDepts(v.Tenant.ID)
	v.Data["unidades"] = units
	if p != nil {
		var imgs []models.ProductImage
		models.DB().Where("tenant_id = ? AND product_uuid = ?", v.Tenant.ID, p.SyncUUID).Order("position, id").Find(&imgs)
		type foto struct {
			ID  uint
			URL string
		}
		fs := make([]foto, 0, len(imgs))
		for _, im := range imgs {
			fs = append(fs, foto{im.ID, "/media/" + media.ProductImageRel(v.Tenant.UUID, p.SyncUUID, im.Version, "sm")})
		}
		v.Data["fotos"] = fs
		v.Data["npos"] = p.Source == "npos"
		v.Data["precioPublico"] = money.Format(p.PriceCents)
		if h.PublicURL != nil {
			v.Data["urlPublica"] = strings.TrimRight(h.PublicURL(v.Tenant), "/") + "/p/" + p.Slug
		}
	}
	render(w, tProducto, v)
}

type productInput struct {
	name, sku, barcode, brand, dept, family, desc, unit string
	bulk, includes, tracked, published, featured        bool
	price, iva, ieps, stock                             int64
}

// readProduct valida el formulario. Devuelve un mensaje para el usuario.
func readProduct(r *http.Request, tenantID uint) (*productInput, string) {
	f := r.PostForm
	in := &productInput{
		name: strings.TrimSpace(f.Get("nombre")), sku: strings.TrimSpace(f.Get("sku")),
		barcode: strings.TrimSpace(f.Get("barcode")), brand: strings.TrimSpace(f.Get("marca")),
		dept: f.Get("departamento"), family: f.Get("familia"), desc: strings.TrimSpace(f.Get("descripcion")),
		unit: f.Get("unidad"), bulk: f.Get("granel") == "1", includes: f.Get("incluye") == "1",
		tracked: f.Get("controla") == "1", published: f.Get("publicado") == "1", featured: f.Get("destacado") == "1",
	}
	switch {
	case in.name == "" || utf8.RuneCountInString(in.name) > 255:
		return nil, "El nombre es obligatorio (hasta 255 caracteres)."
	case len(in.sku) > 64 || len(in.barcode) > 64:
		return nil, "SKU y código de barras: hasta 64 caracteres."
	case utf8.RuneCountInString(in.brand) > 120:
		return nil, "La marca admite hasta 120 caracteres."
	case utf8.RuneCountInString(in.desc) > 20000:
		return nil, "La descripción es demasiado larga."
	case !validUnit(in.unit):
		return nil, "Unidad inválida."
	}
	var ok bool
	if in.price, ok = parseMx(f.Get("precio"), 2); !ok || in.price <= 0 {
		return nil, "Escribe un precio mayor a cero (hasta 2 decimales)."
	}
	if in.iva, ok = parseRate(f.Get("iva")); !ok {
		return nil, "IVA: un porcentaje de 0 a 100."
	}
	if in.ieps, ok = parseRate(f.Get("ieps")); !ok {
		return nil, "IEPS: un porcentaje de 0 a 100."
	}
	if in.tracked {
		dec := 0
		if in.bulk {
			dec = 3
		}
		if in.stock, ok = parseMx(f.Get("existencia"), dec); !ok {
			if in.bulk {
				return nil, "Existencia: un número (hasta 3 decimales)."
			}
			return nil, "Existencia: un número entero."
		}
	}
	db := models.DB()
	if in.dept != "" {
		var n int64
		db.Model(&models.Department{}).Where("tenant_id = ? AND sync_uuid = ? AND deleted = ?", tenantID, in.dept, false).Count(&n)
		if n == 0 {
			return nil, "Departamento inválido."
		}
	}
	if in.family != "" {
		var fam models.Family
		if db.Where("tenant_id = ? AND sync_uuid = ? AND deleted = ?", tenantID, in.family, false).First(&fam).Error != nil {
			return nil, "Familia inválida."
		}
		if fam.DepartmentUUID != "" && fam.DepartmentUUID != in.dept {
			return nil, "La familia elegida no pertenece a ese departamento."
		}
	}
	return in, ""
}

func parseRate(s string) (int64, bool) {
	s = strings.TrimSuffix(strings.TrimSpace(s), "%")
	if s == "" {
		return 0, true
	}
	v, ok := parseMx(s, 4)
	if !ok || v > 100*money.ScaleMicro {
		return 0, false
	}
	return v / 100, true // 16 % → 16 000 000 / 100 = 160 000
}

func (h *Handler) productoGuardar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Producto", SecCatalogo)
	t := v.Tenant
	var p *models.Product
	if mux.Vars(r)["id"] != "" {
		var err error
		if p, err = h.loadProduct(r, t.ID); err != nil {
			http.NotFound(w, r)
			return
		}
	}
	// Producto de npos: sólo lo de la web.
	if p != nil && p.Source == "npos" {
		brand := strings.TrimSpace(r.PostFormValue("marca"))
		desc := strings.TrimSpace(r.PostFormValue("descripcion"))
		if utf8.RuneCountInString(brand) > 120 || utf8.RuneCountInString(desc) > 20000 {
			v.Error, v.Form = "Marca o descripción demasiado largas.", r.PostForm
			h.renderProducto(w, v, p)
			return
		}
		err := models.DB().Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&models.Product{}).Where("id = ?", p.ID).Updates(map[string]any{
				"brand": brand, "description": desc, "is_hidden": r.PostFormValue("publicado") != "1",
				"featured": r.PostFormValue("destacado") == "1"}).Error; err != nil {
				return err
			}
			return recount(tx, t.ID)
		})
		h.afterSave(w, r, v, p, err)
		return
	}
	in, msg := readProduct(r, t.ID)
	if msg != "" {
		v.Error, v.Form = msg, r.PostForm
		h.renderProducto(w, v, p)
		return
	}
	available := sinTope
	stockJSON := ""
	if in.tracked {
		available = in.stock
		b, _ := json.Marshal(map[string]int64{"local": in.stock})
		stockJSON = string(b)
	}
	vals := map[string]any{
		"name": in.name, "description": in.desc, "barcode": in.barcode, "altern_code": in.sku, "brand": in.brand,
		"department_uuid": in.dept, "family_uuid": in.family, "mx_iva": in.iva, "mx_ieps": in.ieps,
		"prices_include_taxes": in.includes, "price0": in.price, "price1": 0, "price2": 0, "price3": 0, "price4": 0,
		"price_cents": money.UnitPriceCents(in.price, money.ScaleMicro, in.iva, in.ieps, in.includes),
		"is_bulk":     in.bulk, "is_hidden": !in.published, "featured": in.featured, "unit_code": in.unit,
		"stock_tracked": in.tracked, "stock_json": stockJSON, "stock_total": available, "available": available,
		"search_text": textutil.Fold(strings.Join([]string{in.name, in.sku, in.barcode, in.brand}, " ")),
		"updated_at":  time.Now().UTC(),
	}
	err := models.DB().Transaction(func(tx *gorm.DB) error {
		if p == nil {
			uuid := newUUID()
			p = &models.Product{TenantID: t.ID, SyncUUID: uuid, Slug: productSlug(in.name, uuid), Source: "manual"}
			if err := tx.Create(p).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&models.Product{}).Where("id = ?", p.ID).Updates(vals).Error; err != nil {
			return err
		}
		if in.tracked {
			if err := ensureStockLocation(tx, t.ID); err != nil {
				return err
			}
		}
		return recount(tx, t.ID)
	})
	h.afterSave(w, r, v, p, err)
}

func (h *Handler) afterSave(w http.ResponseWriter, r *http.Request, v *view, p *models.Product, err error) {
	if err != nil {
		v.Error, v.Form = "No se pudo guardar: "+err.Error(), r.PostForm
		h.renderProducto(w, v, p)
		return
	}
	h.touch(v.Tenant.ID)
	redirect(w, r, fmt.Sprintf("/admin/catalogo/%d?aviso=guardado", p.ID))
}

// touch — el sitio ve el cambio ya (cachés por versión de contenido).
func (h *Handler) touch(tenantID uint) {
	models.BumpContentRev(models.DB(), tenantID)
	if h.Invalidate != nil {
		h.Invalidate()
	}
}

// productoArchivar — sólo productos manuales (los de npos se dan de baja en la caja).
func (h *Handler) productoArchivar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Producto", SecCatalogo)
	p, err := h.loadProduct(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if p.Source == "npos" {
		v.Error, v.Form = "Este producto viene de Nestor POS: dalo de baja en la caja.", productForm(p)
		h.renderProducto(w, v, p)
		return
	}
	_ = models.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Product{}).Where("id = ?", p.ID).Updates(map[string]any{"deleted": true, "is_hidden": true}).Error; err != nil {
			return err
		}
		return recount(tx, v.Tenant.ID)
	})
	h.touch(v.Tenant.ID)
	redirect(w, r, "/admin/catalogo?aviso=archivado")
}

// productoPublicar — interruptor rápido desde la lista.
func (h *Handler) productoPublicar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Catálogo", SecCatalogo)
	p, err := h.loadProduct(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = models.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Product{}).Where("id = ?", p.ID).Update("is_hidden", !p.IsHidden).Error; err != nil {
			return err
		}
		return recount(tx, v.Tenant.ID)
	})
	h.touch(v.Tenant.ID)
	back := r.PostFormValue("volver")
	if !strings.HasPrefix(back, "/admin/catalogo") {
		back = "/admin/catalogo"
	}
	redirect(w, r, back)
}

// ── Fotos ────────────────────────────────────────────────────────────────────

// syncMain — la foto de menor posición es la principal del producto.
func syncMain(tx *gorm.DB, tenantID uint, uuid string) error {
	var first models.ProductImage
	err := tx.Where("tenant_id = ? AND product_uuid = ?", tenantID, uuid).Order("position, id").First(&first).Error
	upd := map[string]any{"has_image": false, "image_version": 0}
	if err == nil {
		upd = map[string]any{"has_image": true, "image_version": first.Version}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return tx.Model(&models.Product{}).Where("tenant_id = ? AND sync_uuid = ?", tenantID, uuid).Updates(upd).Error
}

func (h *Handler) fotosSubir(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Producto", SecCatalogo)
	p, err := h.loadProduct(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	fail := func(msg string) {
		v.Error, v.Form = msg, productForm(p)
		h.renderProducto(w, v, p)
	}
	files := r.MultipartForm.File["fotos"]
	if len(files) == 0 {
		fail("Elige al menos una foto.")
		return
	}
	db := models.DB()
	var count int64
	db.Model(&models.ProductImage{}).Where("tenant_id = ? AND product_uuid = ?", v.Tenant.ID, p.SyncUUID).Count(&count)
	if int(count)+len(files) > maxPhotos {
		fail(fmt.Sprintf("Un producto admite hasta %d fotos.", maxPhotos))
		return
	}
	var maxPos int
	db.Model(&models.ProductImage{}).Where("tenant_id = ? AND product_uuid = ?", v.Tenant.ID, p.SyncUUID).
		Select("COALESCE(MAX(position), -1)").Scan(&maxPos)
	var problems []string
	for _, fh := range files {
		if fh.Size > maxPhotoBytes {
			problems = append(problems, fh.Filename+": pesa más de 8 MB")
			continue
		}
		f, err := fh.Open()
		if err != nil {
			problems = append(problems, fh.Filename+": no se pudo leer")
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(f, maxPhotoBytes+1))
		f.Close()
		hash := media.Hash(data)
		var dup int64
		db.Model(&models.ProductImage{}).Where("tenant_id = ? AND product_uuid = ? AND content_hash = ?", v.Tenant.ID, p.SyncUUID, hash).Count(&dup)
		if dup > 0 {
			continue // la misma foto ya está
		}
		version := time.Now().UnixNano() / 1000
		w2, h2, err := h.Media.SaveProductImage(v.Tenant.UUID, p.SyncUUID, version, data)
		if err != nil {
			problems = append(problems, fh.Filename+": no es una imagen válida (JPEG, PNG, WebP o GIF)")
			continue
		}
		maxPos++
		db.Create(&models.ProductImage{TenantID: v.Tenant.ID, ProductUUID: p.SyncUUID, Ext: "jpg", ContentHash: hash,
			Width: w2, Height: h2, Version: version, Position: maxPos})
	}
	_ = syncMain(db, v.Tenant.ID, p.SyncUUID)
	h.touch(v.Tenant.ID)
	if len(problems) > 0 {
		p, _ = h.loadProduct(r, v.Tenant.ID)
		fail("Algunas fotos no se subieron: " + strings.Join(problems, "; ") + ".")
		return
	}
	redirect(w, r, fmt.Sprintf("/admin/catalogo/%d?aviso=fotos#fotos", p.ID))
}

func (h *Handler) fotoAccion(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Producto", SecCatalogo)
	p, err := h.loadProduct(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	db := models.DB()
	var imgs []models.ProductImage
	db.Where("tenant_id = ? AND product_uuid = ?", v.Tenant.ID, p.SyncUUID).Order("position, id").Find(&imgs)
	fid, _ := strconv.Atoi(mux.Vars(r)["foto"])
	idx := -1
	for i, im := range imgs {
		if int(im.ID) == fid {
			idx = i
		}
	}
	if idx < 0 {
		http.NotFound(w, r)
		return
	}
	switch r.PostFormValue("accion") {
	case "quitar":
		im := imgs[idx]
		db.Delete(&im)
		h.Media.DeleteProductImage(v.Tenant.UUID, p.SyncUUID, im.Version)
		imgs = append(imgs[:idx], imgs[idx+1:]...)
	case "principal":
		im := imgs[idx]
		imgs = append([]models.ProductImage{im}, append(imgs[:idx:idx], imgs[idx+1:]...)...)
	case "antes":
		if idx > 0 {
			imgs[idx-1], imgs[idx] = imgs[idx], imgs[idx-1]
		}
	case "despues":
		if idx < len(imgs)-1 {
			imgs[idx+1], imgs[idx] = imgs[idx], imgs[idx+1]
		}
	}
	_ = db.Transaction(func(tx *gorm.DB) error {
		for i, im := range imgs {
			if err := tx.Model(&models.ProductImage{}).Where("id = ?", im.ID).Update("position", i).Error; err != nil {
				return err
			}
		}
		return syncMain(tx, v.Tenant.ID, p.SyncUUID)
	})
	h.touch(v.Tenant.ID)
	redirect(w, r, fmt.Sprintf("/admin/catalogo/%d#fotos", p.ID))
}

// ── Departamentos y familias ─────────────────────────────────────────────────

func (h *Handler) departamentos(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Departamentos", SecCatalogo)
	v.Data["deps"] = loadDepts(v.Tenant.ID)
	render(w, tDepartamentos, v)
}

func (h *Handler) departamentosPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Departamentos", SecCatalogo)
	t := v.Tenant
	db := models.DB()
	name := strings.TrimSpace(r.PostFormValue("nombre"))
	fail := func(msg string) {
		v.Error = msg
		v.Data["deps"] = loadDepts(t.ID)
		render(w, tDepartamentos, v)
	}
	uuid := r.PostFormValue("uuid")
	switch r.PostFormValue("accion") {
	case "crear_dep":
		if name == "" || utf8.RuneCountInString(name) > 160 {
			fail("El nombre es obligatorio (hasta 160 caracteres).")
			return
		}
		u := newUUID()
		if err := db.Create(&models.Department{TenantID: t.ID, SyncUUID: u, Name: name, Slug: uniqueDeptSlug(db, t.ID, name, u)}).Error; err != nil {
			fail("No se pudo crear: " + err.Error())
			return
		}
	case "crear_fam":
		if name == "" || utf8.RuneCountInString(name) > 160 {
			fail("El nombre de la familia es obligatorio.")
			return
		}
		var n int64
		db.Model(&models.Department{}).Where("tenant_id = ? AND sync_uuid = ? AND deleted = ?", t.ID, uuid, false).Count(&n)
		if n == 0 {
			fail("Departamento inválido.")
			return
		}
		db.Create(&models.Family{TenantID: t.ID, SyncUUID: newUUID(), Name: name, DepartmentUUID: uuid})
	case "renombrar_dep", "renombrar_fam":
		if !isManualUUID(uuid) {
			fail("Viene de Nestor POS: se renombra en la caja.")
			return
		}
		if name == "" || utf8.RuneCountInString(name) > 160 {
			fail("El nombre es obligatorio.")
			return
		}
		if r.PostFormValue("accion") == "renombrar_dep" {
			db.Model(&models.Department{}).Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).
				Updates(map[string]any{"name": name, "slug": uniqueDeptSlug(db, t.ID, name, uuid)})
		} else {
			db.Model(&models.Family{}).Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).Update("name", name)
		}
	case "visible_dep":
		db.Model(&models.Department{}).Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).
			Update("is_disabled", r.PostFormValue("visible") != "1")
	case "quitar_dep":
		if !isManualUUID(uuid) {
			fail("Viene de Nestor POS: se da de baja en la caja.")
			return
		}
		var n int64
		db.Model(&models.Product{}).Where("tenant_id = ? AND department_uuid = ? AND deleted = ?", t.ID, uuid, false).Count(&n)
		if n > 0 {
			fail(fmt.Sprintf("El departamento tiene %d producto(s): muévelos a otro antes de quitarlo.", n))
			return
		}
		db.Model(&models.Department{}).Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).Update("deleted", true)
		db.Model(&models.Family{}).Where("tenant_id = ? AND department_uuid = ?", t.ID, uuid).Update("deleted", true)
	case "quitar_fam":
		if !isManualUUID(uuid) {
			fail("Viene de Nestor POS: se da de baja en la caja.")
			return
		}
		db.Model(&models.Product{}).Where("tenant_id = ? AND family_uuid = ?", t.ID, uuid).Update("family_uuid", "")
		db.Model(&models.Family{}).Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).Update("deleted", true)
	default:
		fail("Acción desconocida.")
		return
	}
	h.touch(t.ID)
	redirect(w, r, "/admin/catalogo/departamentos?aviso=guardado")
}
