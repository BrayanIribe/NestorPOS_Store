package admin

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"
	"gorm.io/gorm"

	"nestorpos_store/src/models"
	"nestorpos_store/src/textutil"
)

// Importación del catálogo desde CSV o Excel.
//
//   - Un renglón cuyo SKU (o código de barras) ya existe ACTUALIZA ese producto;
//     si no existe, lo da de ALTA. Una celda vacía no cambia nada.
//   - Producto de Nestor POS: sólo se toman marca y descripción (lo mismo que en
//     la ficha); precio, existencia y lo demás lo manda la caja.
//   - Departamento y familia van por NOMBRE; si no existen se crean.
//   - Primero una vista previa (altas, cambios, errores) sin tocar nada; al
//     aplicar se vuelve a evaluar todo en una sola transacción, con las mismas
//     validaciones que la ficha (readProduct + saveManual).

const (
	maxImportBytes = 5 << 20
	maxImportRows  = 5000
	importTTL      = 30 * time.Minute
)

type importCol struct{ Key, Header, Help, Example1, Example2 string }

var importCols = []importCol{
	{"sku", "SKU", "Tu clave interna. Con ella se reconoce el producto al volver a importar.", "TAZ-001", "CAF-500"},
	{"barcode", "Código de barras", "EAN/UPC. También sirve para reconocer el producto si no hay SKU.", "7501234567890", ""},
	{"nombre", "Nombre", "Obligatorio en las altas (hasta 255 caracteres).", "Taza de cerámica 350 ml", "Café de grano Veracruz"},
	{"descripcion", "Descripción", "Descripción larga para la ficha del producto.", "Apta para microondas.", "Tueste medio."},
	{"marca", "Marca", "Hasta 120 caracteres.", "Casa Bonita", "Finca Alta"},
	{"departamento", "Departamento", "Por nombre. Si no existe, se crea.", "Cocina", "Abarrotes"},
	{"familia", "Familia", "Por nombre, dentro del departamento. Si no existe, se crea.", "Tazas", "Café"},
	{"precio", "Precio", "Obligatorio en las altas. Hasta 2 decimales, sin signo de pesos.", "89.90", "245.00"},
	{"iva", "IVA %", "Porcentaje: 16, 8 o 0. En altas, 16 si va vacío.", "16", "0"},
	{"ieps", "IEPS %", "Porcentaje. En altas, 0 si va vacío.", "0", "0"},
	{"incluye", "Precio incluye impuestos", "Sí o No. En altas, Sí si va vacío.", "Sí", "Sí"},
	{"unidad", "Unidad", "Pieza, Kilogramo, Gramo, Litro, Metro, Caja o Paquete (o su clave SAT). En altas, Pieza. Kilos, gramos, litros y metros se toman a granel si no viene la columna «A granel».", "Pieza", "Kilogramo"},
	{"granel", "A granel", "Sí o No. A granel admite decimales en cantidad y existencia.", "No", "Sí"},
	{"controla", "Controla existencia", "Sí o No. Sin control, el producto nunca se agota.", "Sí", "Sí"},
	{"existencia", "Existencia", "Número. Escribirla activa el control de existencia.", "24", "12.5"},
	{"publicado", "Publicado", "Sí o No: si se ve en la tienda. En altas, Sí si va vacío.", "Sí", "Sí"},
	{"destacado", "Destacado", "Sí o No: aparece primero en la portada.", "No", "Sí"},
}

var boolCols = map[string]bool{"incluye": true, "granel": true, "controla": true, "publicado": true, "destacado": true}

// importAliases — encabezado normalizado (sin acentos, espacios ni signos) → columna.
var importAliases = func() map[string]string {
	m := map[string]string{}
	for _, c := range importCols {
		m[headerKey(c.Header)] = c.Key
		m[headerKey(c.Key)] = c.Key
	}
	for k, v := range map[string]string{
		"codigo": "sku", "clave": "sku", "codigointerno": "sku", "codigoalterno": "sku",
		"codigobarras": "barcode", "ean": "barcode", "upc": "barcode", "codigodebarra": "barcode",
		"producto": "nombre", "descripcionlarga": "descripcion", "depto": "departamento",
		"preciodeventa": "precio", "precioventa": "precio", "incluyeimpuestos": "incluye", "conimpuestos": "incluye",
		"unidaddemedida": "unidad", "esgranel": "granel", "stock": "existencia", "inventario": "existencia",
		"controlaexistencias": "controla", "controlainventario": "controla", "visible": "publicado",
	} {
		m[k] = v
	}
	return m
}()

func headerKey(s string) string {
	var b strings.Builder
	for _, r := range textutil.Fold(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var unitAliases = func() map[string]string {
	m := map[string]string{}
	for _, u := range units {
		m[headerKey(u.Code)] = u.Code
		m[headerKey(u.Label)] = u.Code
	}
	for k, v := range map[string]string{"pz": "H87", "pza": "H87", "pzas": "H87", "piezas": "H87", "kg": "KGM",
		"kilo": "KGM", "kilos": "KGM", "kilogramos": "KGM", "g": "GRM", "gr": "GRM", "gramos": "GRM", "l": "LTR",
		"lt": "LTR", "litros": "LTR", "m": "MTR", "mt": "MTR", "metros": "MTR", "cajas": "XBX", "paquetes": "XPK", "paq": "XPK"} {
		m[k] = v
	}
	return m
}()

func parseBool(s string) (val, ok bool) {
	switch headerKey(s) {
	case "si", "s", "1", "x", "true", "verdadero", "yes":
		return true, true
	case "no", "n", "0", "false", "falso":
		return false, true
	}
	return false, false
}

// ── Lectura del archivo ──────────────────────────────────────────────────────

type importRow struct {
	Line  int
	Cells map[string]string
}

type importFile struct {
	Name    string
	Rows    []importRow
	Unknown []string // encabezados que no se reconocen (se ignoran)
}

func readImportFile(name string, data []byte) (*importFile, error) {
	var table [][]string
	ext := strings.ToLower(filepath.Ext(name))
	if ext == ".xlsx" || bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, fmt.Errorf("no se pudo abrir el Excel (¿es .xlsx?)")
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("el Excel no tiene hojas")
		}
		if table, err = f.GetRows(sheets[0]); err != nil {
			return nil, fmt.Errorf("no se pudo leer la primera hoja: %v", err)
		}
	} else if ext == ".xls" {
		return nil, fmt.Errorf("el formato .xls (Excel 97) no se admite: guárdalo como .xlsx o .csv")
	} else {
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		if !utf8.Valid(data) { // CSV de Excel en Windows: ANSI (Windows-1252)
			if d, err := charmap.Windows1252.NewDecoder().Bytes(data); err == nil {
				data = d
			}
		}
		first, _, _ := bytes.Cut(data, []byte("\n"))
		rd := csv.NewReader(bytes.NewReader(data))
		if bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
			rd.Comma = ';'
		} else if bytes.Count(first, []byte("\t")) > bytes.Count(first, []byte(",")) {
			rd.Comma = '\t'
		}
		rd.FieldsPerRecord, rd.LazyQuotes = -1, true
		for {
			rec, err := rd.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("el CSV tiene un error de formato: %v", err)
			}
			table = append(table, rec)
		}
	}

	out := &importFile{Name: name}
	head := -1
	for i, row := range table {
		if strings.TrimSpace(strings.Join(row, "")) != "" {
			head = i
			break
		}
	}
	if head < 0 {
		return nil, fmt.Errorf("el archivo está vacío")
	}
	cols := make([]string, len(table[head]))
	known := 0
	for i, hd := range table[head] {
		if k, ok := importAliases[headerKey(hd)]; ok {
			cols[i] = k
			known++
		} else if strings.TrimSpace(hd) != "" {
			out.Unknown = append(out.Unknown, strings.TrimSpace(hd))
		}
	}
	has := map[string]bool{}
	for _, c := range cols {
		has[c] = true
	}
	if known == 0 || (!has["sku"] && !has["barcode"] && !has["nombre"]) {
		return nil, fmt.Errorf("no reconozco los encabezados: la primera fila debe traer los nombres de columna (descarga la plantilla)")
	}
	for i := head + 1; i < len(table); i++ {
		cells := map[string]string{}
		for j, v := range table[i] {
			if j < len(cols) && cols[j] != "" {
				if v = strings.TrimSpace(v); v != "" {
					cells[cols[j]] = v
				}
			}
		}
		if len(cells) == 0 {
			continue
		}
		out.Rows = append(out.Rows, importRow{Line: i + 1, Cells: cells})
		if len(out.Rows) > maxImportRows {
			return nil, fmt.Errorf("el archivo trae más de %d productos: divídelo en partes", maxImportRows)
		}
	}
	if len(out.Rows) == 0 {
		return nil, fmt.Errorf("el archivo no trae productos (sólo encabezados)")
	}
	return out, nil
}

// ── Evaluación (vista previa y aplicación usan el MISMO código) ──────────────

const (
	actAlta   = "alta"
	actCambio = "cambio"
	actWeb    = "web" // producto de npos: marca/descripción
	actIgual  = "igual"
	actError  = "error"
)

type planRow struct {
	Line      int
	Action    string
	Code      string
	Name      string
	ProductID uint
	Msgs      []string
}

type importResult struct {
	Rows                                  []planRow
	Altas, Cambios, Web, Iguales, Errores int
	NewDepts, NewFams                     []string
}

type importer struct {
	tx       *gorm.DB
	tenantID uint
	apply    bool
	depts    map[string]string // nombre normalizado → sync_uuid ("" = se creará)
	deptName map[string]string
	fams     map[string]string // dept_uuid|nombre → sync_uuid
	seen     map[string]int    // código → renglón
	res      *importResult
}

func runImport(db *gorm.DB, tenantID uint, rows []importRow, apply bool) *importResult {
	im := &importer{tx: db, tenantID: tenantID, apply: apply, depts: map[string]string{}, deptName: map[string]string{},
		fams: map[string]string{}, seen: map[string]int{}, res: &importResult{}}
	var ds []models.Department
	db.Where("tenant_id = ? AND deleted = ?", tenantID, false).Find(&ds)
	for _, d := range ds {
		im.depts[headerKey(d.Name)] = d.SyncUUID
	}
	var fs []models.Family
	db.Where("tenant_id = ? AND deleted = ?", tenantID, false).Find(&fs)
	for _, f := range fs {
		im.fams[f.DepartmentUUID+"|"+headerKey(f.Name)] = f.SyncUUID
	}
	for _, r := range rows {
		pr := im.row(r)
		switch pr.Action {
		case actAlta:
			im.res.Altas++
		case actCambio:
			im.res.Cambios++
		case actWeb:
			im.res.Web++
		case actIgual:
			im.res.Iguales++
		case actError:
			im.res.Errores++
		}
		im.res.Rows = append(im.res.Rows, pr)
	}
	// Errores primero, luego altas y cambios: lo que pide atención arriba.
	order := map[string]int{actError: 0, actAlta: 1, actCambio: 2, actWeb: 3, actIgual: 4}
	sort.SliceStable(im.res.Rows, func(i, j int) bool { return order[im.res.Rows[i].Action] < order[im.res.Rows[j].Action] })
	return im.res
}

// dept — sync_uuid del departamento por nombre; lo crea (o lo anota) si no existe.
func (im *importer) dept(name string) (string, error) {
	k := headerKey(name)
	if u, ok := im.depts[k]; ok && (u != "" || !im.apply) {
		return u, nil
	}
	if _, ok := im.depts[k]; !ok {
		im.res.NewDepts = append(im.res.NewDepts, name)
	}
	if !im.apply {
		im.depts[k] = ""
		return "", nil
	}
	u := newUUID()
	if err := im.tx.Create(&models.Department{TenantID: im.tenantID, SyncUUID: u, Name: name,
		Slug: uniqueDeptSlug(im.tx, im.tenantID, name, u)}).Error; err != nil {
		return "", err
	}
	im.depts[k] = u
	return u, nil
}

func (im *importer) family(deptUUID, deptLabel, name string) (string, error) {
	k := deptUUID + "|" + headerKey(name)
	if deptUUID == "" { // el departamento todavía no existe (vista previa)
		k = "nuevo:" + headerKey(deptLabel) + "|" + headerKey(name)
	}
	if u, ok := im.fams[k]; ok && (u != "" || !im.apply) {
		return u, nil
	}
	if _, ok := im.fams[k]; !ok {
		im.res.NewFams = append(im.res.NewFams, deptLabel+" › "+name)
	}
	if !im.apply {
		im.fams[k] = ""
		return "", nil
	}
	u := newUUID()
	if err := im.tx.Create(&models.Family{TenantID: im.tenantID, SyncUUID: u, Name: name, DepartmentUUID: deptUUID}).Error; err != nil {
		return "", err
	}
	im.fams[k] = u
	return u, nil
}

func (im *importer) find(col, code string) *models.Product {
	var p models.Product
	if im.tx.Where("tenant_id = ? AND deleted = ? AND "+col+" = ?", im.tenantID, false, code).Order("id").First(&p).Error != nil {
		return nil
	}
	return &p
}

func (im *importer) row(r importRow) (pr planRow) {
	c := r.Cells
	pr = planRow{Line: r.Line, Name: c["nombre"], Code: firstNonEmpty(c["sku"], c["barcode"])}
	fail := func(msg string) planRow {
		pr.Action = actError
		pr.Msgs = append(pr.Msgs, msg)
		return pr
	}
	for _, k := range []string{"sku", "barcode"} {
		if v := c[k]; v != "" {
			if prev, dup := im.seen[k+":"+v]; dup {
				return fail(fmt.Sprintf("El código %s se repite (renglón %d).", v, prev))
			}
			im.seen[k+":"+v] = r.Line
		}
	}
	var p *models.Product
	if c["sku"] != "" {
		p = im.find("altern_code", c["sku"])
	}
	if p == nil && c["barcode"] != "" {
		p = im.find("barcode", c["barcode"])
	}
	if p != nil {
		pr.ProductID = p.ID
		if pr.Name == "" {
			pr.Name = p.Name
		}
	}

	// ── Producto de la caja: sólo lo de la web ──
	if p != nil && p.Source == "npos" {
		upd := map[string]any{}
		if v, ok := c["marca"]; ok && v != p.Brand {
			if utf8.RuneCountInString(v) > 120 {
				return fail("La marca admite hasta 120 caracteres.")
			}
			upd["brand"] = v
		}
		if v, ok := c["descripcion"]; ok && v != p.Description {
			if utf8.RuneCountInString(v) > 20000 {
				return fail("La descripción es demasiado larga.")
			}
			upd["description"] = v
		}
		for k := range c {
			if k != "marca" && k != "descripcion" && k != "sku" && k != "barcode" && k != "nombre" {
				pr.Msgs = append(pr.Msgs, "Viene de Nestor POS: sólo se toman marca y descripción; lo demás se cambia en la caja.")
				break
			}
		}
		if len(upd) == 0 {
			pr.Action = actIgual
			return pr
		}
		pr.Action = actWeb
		if im.apply {
			if err := im.tx.Model(&models.Product{}).Where("id = ?", p.ID).Updates(upd).Error; err != nil {
				return fail("No se pudo guardar: " + err.Error())
			}
		}
		return pr
	}

	// ── Producto del gestor: alta o cambio con las validaciones de la ficha ──
	var f url.Values
	if p != nil {
		f = productForm(p)
	} else {
		if c["nombre"] == "" {
			return fail("Para dar de alta un producto falta el nombre.")
		}
		if c["precio"] == "" {
			return fail("Para dar de alta un producto falta el precio.")
		}
		f = url.Values{"iva": {"16"}, "ieps": {"0"}, "unidad": {"H87"}, "incluye": {"1"}, "publicado": {"1"}}
	}
	before := f.Encode()
	for _, k := range []string{"sku", "barcode", "nombre", "descripcion", "marca", "precio", "iva", "ieps", "existencia"} {
		if v, ok := c[k]; ok {
			f.Set(k, v)
		}
	}
	for k := range boolCols {
		if v, ok := c[k]; ok {
			b, valid := parseBool(v)
			if !valid {
				return fail(fmt.Sprintf("«%s» debe ser Sí o No (trae «%s»).", colHeader(k), v))
			}
			if b {
				f.Set(k, "1")
			} else {
				f.Del(k)
			}
		}
	}
	if _, ok := c["existencia"]; ok {
		if _, explicit := c["controla"]; !explicit {
			f.Set("controla", "1") // escribir la existencia activa el control
		}
	}
	if v, ok := c["unidad"]; ok {
		code, valid := unitAliases[headerKey(v)]
		if !valid {
			return fail(fmt.Sprintf("Unidad «%s» no reconocida (Pieza, Kilogramo, Gramo, Litro, Metro, Caja o Paquete).", v))
		}
		f.Set("unidad", code)
		// Kilos, gramos, litros o metros sin la columna «A granel»: se vende a granel.
		if _, explicit := c["granel"]; !explicit && (code == "KGM" || code == "GRM" || code == "LTR" || code == "MTR") {
			f.Set("granel", "1")
		}
	}
	// Departamento › familia por nombre.
	deptLabel := ""
	if v, ok := c["departamento"]; ok {
		if utf8.RuneCountInString(v) > 160 {
			return fail("El nombre del departamento admite hasta 160 caracteres.")
		}
		u, err := im.dept(v)
		if err != nil {
			return fail("No se pudo crear el departamento: " + err.Error())
		}
		f.Set("departamento", u)
		deptLabel = v
		if u == "" {
			f.Set("departamento", "nuevo:"+headerKey(v)) // marca para comparar; se limpia abajo
		}
		if _, fam := c["familia"]; !fam && p != nil && p.DepartmentUUID != u {
			f.Set("familia", "") // cambió de departamento: la familia anterior ya no aplica
		}
	}
	if v, ok := c["familia"]; ok {
		if utf8.RuneCountInString(v) > 160 {
			return fail("El nombre de la familia admite hasta 160 caracteres.")
		}
		dep := f.Get("departamento")
		if dep == "" {
			return fail("Para usar una familia indica también el departamento.")
		}
		if deptLabel == "" {
			for _, d := range loadDeptsTx(im.tx, im.tenantID) {
				if d.SyncUUID == dep {
					deptLabel = d.Name
				}
			}
		}
		depUUID := dep
		if strings.HasPrefix(dep, "nuevo:") {
			depUUID = ""
		}
		u, err := im.family(depUUID, deptLabel, v)
		if err != nil {
			return fail("No se pudo crear la familia: " + err.Error())
		}
		f.Set("familia", u)
		if u == "" {
			f.Set("familia", "nuevo:"+headerKey(v))
		}
	}
	if p != nil && f.Encode() == before {
		pr.Action = actIgual
		return pr
	}
	// En la vista previa, lo que se va a crear todavía no tiene uuid: se valida sin él.
	for _, k := range []string{"departamento", "familia"} {
		if strings.HasPrefix(f.Get(k), "nuevo:") {
			f.Set(k, "")
		}
	}
	in, msg := readProduct(im.tx, f, im.tenantID)
	if msg != "" {
		return fail(msg)
	}
	if p == nil {
		pr.Action = actAlta
	} else {
		pr.Action = actCambio
	}
	if im.apply {
		saved, err := saveManual(im.tx, im.tenantID, p, in)
		if err != nil {
			return fail("No se pudo guardar: " + err.Error())
		}
		pr.ProductID = saved.ID
	}
	return pr
}

func colHeader(key string) string {
	for _, c := range importCols {
		if c.Key == key {
			return c.Header
		}
	}
	return key
}

func loadDeptsTx(db *gorm.DB, tenantID uint) []models.Department {
	var ds []models.Department
	db.Where("tenant_id = ? AND deleted = ?", tenantID, false).Find(&ds)
	return ds
}

// ── Archivos en espera de aplicarse (por usuario, en memoria) ────────────────

type pendingImport struct {
	UserID   uint
	TenantID uint
	File     *importFile
	Result   *importResult // después de aplicar
	Expires  time.Time
}

var pending = struct {
	sync.Mutex
	m map[string]*pendingImport
}{m: map[string]*pendingImport{}}

func putPending(p *pendingImport) string {
	pending.Lock()
	defer pending.Unlock()
	now := time.Now()
	for k, v := range pending.m {
		if now.After(v.Expires) {
			delete(pending.m, k)
		}
	}
	tok := randToken(18)
	p.Expires = now.Add(importTTL)
	pending.m[tok] = p
	return tok
}

func getPending(tok string, userID uint) *pendingImport {
	pending.Lock()
	defer pending.Unlock()
	p := pending.m[tok]
	if p == nil || p.UserID != userID || time.Now().After(p.Expires) {
		return nil
	}
	return p
}

// ── Pantallas ────────────────────────────────────────────────────────────────

const previewRows = 300

func (h *Handler) importar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Importar", SecCatalogo)
	v.Data["cols"] = importCols
	if tok := r.URL.Query().Get("done"); tok != "" {
		if p := getPending(tok, v.User.ID); p != nil && p.Result != nil {
			v.Data["hecho"] = p.Result
			v.Data["archivo"] = p.File.Name
			v.Data["filas"] = limitRows(p.Result.Rows, true)
		}
	}
	render(w, tImportar, v)
}

// limitRows — en la vista previa sólo los primeros renglones (con los errores
// primero); tras aplicar, sólo lo que no quedó.
func limitRows(rows []planRow, onlyErrors bool) []planRow {
	out := make([]planRow, 0, previewRows)
	for _, r := range rows {
		if onlyErrors && r.Action != actError {
			continue
		}
		if len(out) == previewRows {
			break
		}
		out = append(out, r)
	}
	return out
}

func (h *Handler) importarSubir(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Importar", SecCatalogo)
	v.Data["cols"] = importCols
	fail := func(msg string) {
		v.Error = msg
		render(w, tImportar, v)
	}
	if r.MultipartForm == nil || len(r.MultipartForm.File["archivo"]) == 0 {
		fail("Elige un archivo .csv o .xlsx.")
		return
	}
	fh := r.MultipartForm.File["archivo"][0]
	if fh.Size > maxImportBytes {
		fail("El archivo pesa más de 5 MB: divídelo en partes.")
		return
	}
	fr, err := fh.Open()
	if err != nil {
		fail("No se pudo leer el archivo.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(fr, maxImportBytes+1))
	fr.Close()
	if err != nil {
		fail("No se pudo leer el archivo.")
		return
	}
	file, err := readImportFile(fh.Filename, data)
	if err != nil {
		fail("No se pudo importar: " + err.Error() + ".")
		return
	}
	res := runImport(models.DB(), v.Tenant.ID, file.Rows, false)
	v.Data["token"] = putPending(&pendingImport{UserID: v.User.ID, TenantID: v.Tenant.ID, File: file})
	v.Data["plan"] = res
	v.Data["archivo"] = file.Name
	v.Data["desconocidas"] = file.Unknown
	v.Data["filas"] = limitRows(res.Rows, false)
	v.Data["recorte"] = len(res.Rows) > previewRows
	render(w, tImportar, v)
}

func (h *Handler) importarAplicar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Importar", SecCatalogo)
	tok := r.PostFormValue("token")
	p := getPending(tok, v.User.ID)
	if p == nil || p.TenantID != v.Tenant.ID || p.Result != nil {
		v.Data["cols"] = importCols
		v.Error = "La vista previa venció o ya se aplicó. Sube el archivo de nuevo."
		render(w, tImportar, v)
		return
	}
	var res *importResult
	err := models.DB().Transaction(func(tx *gorm.DB) error {
		res = runImport(tx, v.Tenant.ID, p.File.Rows, true)
		return recount(tx, v.Tenant.ID)
	})
	if err != nil {
		v.Data["cols"] = importCols
		v.Error = "No se pudo aplicar: " + err.Error()
		render(w, tImportar, v)
		return
	}
	pending.Lock()
	p.Result = res
	pending.Unlock()
	h.touch(v.Tenant.ID)
	redirect(w, r, "/admin/catalog/import?done="+url.QueryEscape(tok))
}

// ── Plantilla y exportación ──────────────────────────────────────────────────

func yesNo(b bool) string {
	if b {
		return "Sí"
	}
	return "No"
}

func (h *Handler) exportRows(tenantID uint) [][]string {
	db := models.DB()
	names := map[string]string{}
	var ds []models.Department
	db.Where("tenant_id = ?", tenantID).Find(&ds)
	for _, d := range ds {
		names[d.SyncUUID] = d.Name
	}
	var fs []models.Family
	db.Where("tenant_id = ?", tenantID).Find(&fs)
	for _, f := range fs {
		names[f.SyncUUID] = f.Name
	}
	var ps []models.Product
	db.Where("tenant_id = ? AND deleted = ?", tenantID, false).Order("name").Find(&ps)
	out := make([][]string, 0, len(ps))
	for _, p := range ps {
		f := productForm(&p)
		unit := p.UnitCode
		for _, u := range units {
			if u.Code == p.UnitCode {
				unit = u.Label
			}
		}
		out = append(out, []string{p.AlternCode, p.Barcode, p.Name, p.Description, p.Brand, names[p.DepartmentUUID],
			names[p.FamilyUUID], fmtMx(p.Price0, 2), rateText(p.MxIva), rateText(p.MxIeps), yesNo(p.PricesIncludeTaxes),
			unit, yesNo(p.IsBulk), yesNo(p.StockTracked), f.Get("existencia"), yesNo(!p.IsHidden), yesNo(p.Featured)})
	}
	return out
}

// descargar — /catalogo/importar/{plantilla|catalogo}.{csv|xlsx}
func (h *Handler) importarDescargar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Importar", SecCatalogo)
	name := filepath.Base(r.URL.Path)
	kind, ext, _ := strings.Cut(name, ".")
	header := make([]string, len(importCols))
	for i, c := range importCols {
		header[i] = c.Header
	}
	var rows [][]string
	switch kind {
	case "template":
		ex1, ex2 := make([]string, len(importCols)), make([]string, len(importCols))
		for i, c := range importCols {
			ex1[i], ex2[i] = c.Example1, c.Example2
		}
		rows = [][]string{ex1, ex2}
	case "catalog":
		rows = h.exportRows(v.Tenant.ID)
	default:
		http.NotFound(w, r)
		return
	}
	file := map[string]string{"template": "plantilla", "catalog": "catalogo"}[kind] + "-" + time.Now().Format("2006-01-02") + "." + ext
	switch ext {
	case "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
		_, _ = w.Write([]byte("\xef\xbb\xbf")) // BOM: Excel lo abre con acentos
		cw := csv.NewWriter(w)
		_ = cw.Write(header)
		_ = cw.WriteAll(rows)
	case "xlsx":
		x := excelize.NewFile()
		defer x.Close()
		sh := "Productos"
		_ = x.SetSheetName("Sheet1", sh)
		bold, _ := x.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"#EEF0FF"}, Pattern: 1}})
		text, _ := x.NewStyle(&excelize.Style{NumFmt: 49}) // texto: los códigos no se vuelven 7.5E+12
		_ = x.SetColStyle(sh, "A:B", text)
		for i, hd := range header {
			cell, _ := excelize.CoordinatesToCellName(i+1, 1)
			_ = x.SetCellStr(sh, cell, hd)
		}
		_ = x.SetRowStyle(sh, 1, 1, bold)
		for ri, row := range rows {
			for ci, val := range row {
				cell, _ := excelize.CoordinatesToCellName(ci+1, ri+2)
				_ = x.SetCellStr(sh, cell, val)
			}
		}
		_ = x.SetColWidth(sh, "A", "Q", 16)
		_ = x.SetColWidth(sh, "C", "D", 34)
		_ = x.SetPanes(sh, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
		help := "Instrucciones"
		_, _ = x.NewSheet(help)
		_ = x.SetCellStr(help, "A1", "Columna")
		_ = x.SetCellStr(help, "B1", "Qué va")
		_ = x.SetRowStyle(help, 1, 1, bold)
		for i, c := range importCols {
			_ = x.SetCellStr(help, fmt.Sprintf("A%d", i+2), c.Header)
			_ = x.SetCellStr(help, fmt.Sprintf("B%d", i+2), c.Help)
		}
		n := len(importCols) + 3
		_ = x.SetCellStr(help, fmt.Sprintf("A%d", n), "Reglas")
		_ = x.SetCellStr(help, fmt.Sprintf("B%d", n), "Si el SKU (o el código de barras) ya existe, se actualiza ese producto; si no, se da de alta. Una celda vacía no cambia nada. De los productos de Nestor POS sólo se toman marca y descripción.")
		_ = x.SetColWidth(help, "A", "A", 26)
		_ = x.SetColWidth(help, "B", "B", 110)
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
		_ = x.Write(w)
	default:
		http.NotFound(w, r)
	}
}
