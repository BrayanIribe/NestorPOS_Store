package admin

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"gorm.io/gorm"

	"nestorpos_store/src/catalog"
	"nestorpos_store/src/models"
	"nestorpos_store/src/money"
)

// Ofertas con vigencia — el mismo motor que las ofertas que manda la caja
// (models.Offer + OfferProductDiscount, catalog.OfferActiveAt). Las del gestor
// llevan sync_uuid «m-…»; las de npos se ven pero se editan en la caja.
//
// Una oferta del gestor tiene UN descuento (tipo y valor) que aplica a todos sus
// productos: porcentaje, monto menos por unidad o precio fijo (×1e6, en los mismos
// términos que el precio del producto: con o sin impuestos según el producto).

var dayNames = []struct {
	Bit   uint
	Label string
}{{1, "Lu"}, {2, "Ma"}, {4, "Mi"}, {8, "Ju"}, {16, "Vi"}, {32, "Sá"}, {64, "Do"}}

var reHour = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

type offerRow struct {
	models.Offer
	Productos int64
	Estado    string // vigente | programada | vencida | inactiva
	Manual    bool
	Descuento string
	Horario   string // vacío = todo el día
}

// horario — «07:00–23:59»; nada si es el día completo. La caja a veces manda segundos.
func horario(ini, fin string) string {
	cut := func(h string) string {
		if len(h) > 5 {
			return h[:5]
		}
		return h
	}
	ini, fin = cut(ini), cut(fin)
	if ini == "" || (ini == "00:00" && fin == "23:59") {
		return ""
	}
	return ini + "–" + fin
}

func offerEstado(o models.Offer, now time.Time) string {
	today := now.Format("2006-01-02")
	switch {
	case o.EndDate != "" && today > o.EndDate:
		return "vencida"
	case o.StartDate != "" && today < o.StartDate:
		return "programada"
	case catalog.OfferActiveAt(o, now):
		return "vigente"
	}
	return "inactiva" // en fechas, fuera de su horario o día
}

func discountText(t uint, v int64) string {
	switch t {
	case 0:
		return fmt.Sprintf("%d %% menos", v)
	case 1:
		return money.Format(v/10_000) + " menos"
	case 2:
		return "a " + money.Format(v/10_000)
	case 3:
		return fmt.Sprintf("precio de lista %d", v+1)
	}
	return ""
}

func (h *Handler) loc() *time.Location {
	if l, err := time.LoadLocation("America/Mexico_City"); err == nil {
		return l
	}
	return time.Local
}

func (h *Handler) ofertas(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Ofertas", SecCatalogo)
	db := models.DB()
	var os []models.Offer
	db.Where("tenant_id = ? AND deleted = ? AND offer_type = 0", v.Tenant.ID, false).Order("end_date DESC, name").Find(&os)
	now := time.Now().In(h.loc())
	rows := make([]offerRow, 0, len(os))
	for _, o := range os {
		row := offerRow{Offer: o, Estado: offerEstado(o, now), Manual: isManualUUID(o.SyncUUID), Horario: horario(o.StartHour, o.EndHour)}
		db.Model(&models.OfferProductDiscount{}).Where("tenant_id = ? AND offer_uuid = ?", v.Tenant.ID, o.SyncUUID).Count(&row.Productos)
		if row.Manual {
			row.Descuento = discountText(o.DiscountType, o.DiscountValue)
		} else {
			var d models.OfferProductDiscount
			if db.Where("tenant_id = ? AND offer_uuid = ?", v.Tenant.ID, o.SyncUUID).First(&d).Error == nil {
				row.Descuento = discountText(d.DiscountType, d.DiscountValue)
			}
		}
		rows = append(rows, row)
	}
	v.Data["ofertas"] = rows
	render(w, tOfertas, v)
}

func (h *Handler) loadOffer(r *http.Request, tenantID uint) (*models.Offer, error) {
	id, _ := strconv.Atoi(mux.Vars(r)["id"])
	var o models.Offer
	err := models.DB().Where("id = ? AND tenant_id = ? AND deleted = ?", id, tenantID, false).First(&o).Error
	return &o, err
}

func (h *Handler) ofertaNueva(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Nueva oferta", SecCatalogo)
	today := time.Now().In(h.loc())
	v.Form.Set("inicio", today.Format("2006-01-02"))
	v.Form.Set("fin", today.AddDate(0, 0, 14).Format("2006-01-02"))
	v.Form.Set("tipo", "0")
	v.Form.Set("color", "#e11d48")
	h.renderOferta(w, v, nil)
}

func (h *Handler) ofertaVer(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Oferta", SecCatalogo)
	o, err := h.loadOffer(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	v.Title = o.Name
	v.Form = offerForm(o)
	h.renderOferta(w, v, o)
}

func offerForm(o *models.Offer) map[string][]string {
	f := map[string][]string{
		"nombre": {o.Name}, "inicio": {o.StartDate}, "fin": {o.EndDate}, "hora_ini": {o.StartHour},
		"hora_fin": {o.EndHour}, "color": {o.Color}, "tipo": {strconv.Itoa(int(o.DiscountType))},
	}
	if o.DiscountType == 0 {
		f["valor"] = []string{strconv.FormatInt(o.DiscountValue, 10)}
	} else {
		f["valor"] = []string{fmtMx(o.DiscountValue, 2)}
	}
	for _, d := range dayNames {
		if o.ActiveDays == 0 || o.ActiveDays&d.Bit != 0 {
			f["dia"] = append(f["dia"], strconv.Itoa(int(d.Bit)))
		}
	}
	return f
}

type offerProduct struct {
	ID       uint
	DiscID   uint
	Name     string
	Code     string
	Price    string
	OfferPri string
}

func (h *Handler) renderOferta(w http.ResponseWriter, v *view, o *models.Offer) {
	v.Data["oferta"] = o
	v.Data["dias"] = dayNames
	v.Data["deps"] = loadDepts(v.Tenant.ID)
	sel := map[string]bool{}
	for _, d := range v.Form["dia"] {
		sel[d] = true
	}
	v.Data["diasSel"] = sel
	if o != nil {
		v.Data["manual"] = isManualUUID(o.SyncUUID)
		v.Data["estado"] = offerEstado(*o, time.Now().In(h.loc()))
		db := models.DB()
		var ds []models.OfferProductDiscount
		db.Where("tenant_id = ? AND offer_uuid = ?", v.Tenant.ID, o.SyncUUID).Find(&ds)
		uuids := make([]string, 0, len(ds))
		for _, d := range ds {
			uuids = append(uuids, d.ProductUUID)
		}
		byUUID := map[string]models.Product{}
		if len(uuids) > 0 {
			var ps []models.Product
			db.Where("tenant_id = ? AND sync_uuid IN ?", v.Tenant.ID, uuids).Find(&ps)
			for _, p := range ps {
				byUUID[p.SyncUUID] = p
			}
		}
		out := make([]offerProduct, 0, len(ds))
		for _, d := range ds {
			p, ok := byUUID[d.ProductUUID]
			if !ok {
				continue
			}
			list := [5]int64{p.Price0, p.Price1, p.Price2, p.Price3, p.Price4}
			raw := money.RawForLevel(list, 0)
			disc := money.OfferRaw(raw, money.ScaleMicro, d.DiscountType, d.DiscountValue, list)
			out = append(out, offerProduct{ID: p.ID, DiscID: d.ID, Name: p.Name, Code: firstNonEmpty(p.AlternCode, p.Barcode),
				Price:    money.Format(money.UnitPriceCents(raw, money.ScaleMicro, p.MxIva, p.MxIeps, p.PricesIncludeTaxes)),
				OfferPri: money.Format(money.UnitPriceCents(disc, money.ScaleMicro, p.MxIva, p.MxIeps, p.PricesIncludeTaxes))})
		}
		v.Data["productos"] = out
	}
	render(w, tOferta, v)
}

func firstNonEmpty(vals ...string) string {
	for _, s := range vals {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// readOffer valida el encabezado de la oferta.
func readOffer(r *http.Request) (o models.Offer, msg string) {
	f := r.PostForm
	o.Name = strings.TrimSpace(f.Get("nombre"))
	o.StartDate, o.EndDate = f.Get("inicio"), f.Get("fin")
	o.StartHour, o.EndHour = strings.TrimSpace(f.Get("hora_ini")), strings.TrimSpace(f.Get("hora_fin"))
	o.Color = strings.TrimSpace(f.Get("color"))
	if o.Name == "" || utf8.RuneCountInString(o.Name) > 160 {
		return o, "El nombre es obligatorio (hasta 160 caracteres)."
	}
	for _, d := range []string{o.StartDate, o.EndDate} {
		if _, err := time.Parse("2006-01-02", d); err != nil {
			return o, "Indica la fecha de inicio y la de fin."
		}
	}
	if o.EndDate < o.StartDate {
		return o, "La fecha de fin no puede ser antes del inicio."
	}
	if (o.StartHour == "") != (o.EndHour == "") || (o.StartHour != "" && (!reHour.MatchString(o.StartHour) || !reHour.MatchString(o.EndHour))) {
		return o, "Horario: indica inicio y fin en formato HH:MM, o déjalos vacíos para todo el día."
	}
	if !regexp.MustCompile(`^#[0-9a-fA-F]{6}$`).MatchString(o.Color) {
		o.Color = "#e11d48"
	}
	var days uint
	for _, s := range f["dia"] {
		n, _ := strconv.Atoi(s)
		days |= uint(n) & 127
	}
	if days == 0 {
		return o, "Elige al menos un día de la semana."
	}
	if days == 127 {
		days = 0 // todos
	}
	o.ActiveDays = days
	t, _ := strconv.Atoi(f.Get("tipo"))
	o.DiscountType = uint(t)
	switch o.DiscountType {
	case 0:
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(f.Get("valor")), "%"))
		if err != nil || n < 1 || n > 99 {
			return o, "El porcentaje va de 1 a 99."
		}
		o.DiscountValue = int64(n)
	case 1, 2:
		v, ok := parseMx(f.Get("valor"), 2)
		if !ok || v <= 0 {
			return o, "Escribe un monto mayor a cero (hasta 2 decimales)."
		}
		o.DiscountValue = v
	default:
		return o, "Tipo de descuento inválido."
	}
	return o, ""
}

func (h *Handler) ofertaGuardar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Oferta", SecCatalogo)
	t := v.Tenant
	db := models.DB()
	var cur *models.Offer
	if mux.Vars(r)["id"] != "" {
		var err error
		if cur, err = h.loadOffer(r, t.ID); err != nil {
			http.NotFound(w, r)
			return
		}
		if !isManualUUID(cur.SyncUUID) {
			v.Error, v.Form = "Esta oferta viene de Nestor POS: se cambia en la caja.", offerForm(cur)
			h.renderOferta(w, v, cur)
			return
		}
	}
	fail := func(msg string) {
		v.Error, v.Form = msg, r.PostForm
		h.renderOferta(w, v, cur)
	}
	accion := r.PostFormValue("accion")
	switch accion {
	case "", "guardar":
		in, msg := readOffer(r)
		if msg != "" {
			fail(msg)
			return
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if cur == nil {
				cur = &models.Offer{TenantID: t.ID, SyncUUID: newUUID()}
				if err := tx.Create(cur).Error; err != nil {
					return err
				}
			}
			if err := tx.Model(&models.Offer{}).Where("id = ?", cur.ID).Updates(map[string]any{
				"name": in.Name, "start_date": in.StartDate, "end_date": in.EndDate, "start_hour": in.StartHour,
				"end_hour": in.EndHour, "active_days": in.ActiveDays, "offer_type": 0, "color": in.Color,
				"discount_type": in.DiscountType, "discount_value": in.DiscountValue, "updated_at": time.Now().UTC(),
			}).Error; err != nil {
				return err
			}
			// El descuento es de la oferta: todos sus productos lo comparten.
			return tx.Model(&models.OfferProductDiscount{}).Where("tenant_id = ? AND offer_uuid = ?", t.ID, cur.SyncUUID).
				Updates(map[string]any{"discount_type": in.DiscountType, "discount_value": in.DiscountValue}).Error
		})
		if err != nil {
			fail("No se pudo guardar: " + err.Error())
			return
		}
	case "agregar_codigos", "agregar_dep":
		if cur == nil {
			fail("Guarda la oferta antes de agregar productos.")
			return
		}
		var ps []models.Product
		q := db.Where("tenant_id = ? AND deleted = ?", t.ID, false)
		if accion == "agregar_dep" {
			dep := r.PostFormValue("departamento")
			if dep == "" {
				fail("Elige un departamento.")
				return
			}
			q.Where("department_uuid = ?", dep).Find(&ps)
		} else {
			var codes []string
			for _, line := range strings.FieldsFunc(r.PostFormValue("codigos"), func(c rune) bool { return c == '\n' || c == ',' || c == '\r' }) {
				if c := strings.TrimSpace(line); c != "" {
					codes = append(codes, c)
				}
			}
			if len(codes) == 0 || len(codes) > 500 {
				fail("Escribe entre 1 y 500 códigos (SKU o código de barras), uno por renglón.")
				return
			}
			q.Where("(altern_code IN ? OR barcode IN ?)", codes, codes).Find(&ps)
			if len(ps) == 0 {
				fail("Ningún producto coincide con esos códigos.")
				return
			}
		}
		_ = db.Transaction(func(tx *gorm.DB) error {
			for _, p := range ps {
				var n int64
				tx.Model(&models.OfferProductDiscount{}).Where("tenant_id = ? AND offer_uuid = ? AND product_uuid = ?", t.ID, cur.SyncUUID, p.SyncUUID).Count(&n)
				if n > 0 {
					continue
				}
				if err := tx.Create(&models.OfferProductDiscount{TenantID: t.ID, OfferUUID: cur.SyncUUID, ProductUUID: p.SyncUUID,
					DiscountType: cur.DiscountType, DiscountValue: cur.DiscountValue, MinQty: 0}).Error; err != nil {
					return err
				}
			}
			return nil
		})
	case "quitar_prod":
		if cur == nil {
			fail("Acción desconocida.")
			return
		}
		id, _ := strconv.Atoi(r.PostFormValue("disc"))
		db.Where("id = ? AND tenant_id = ? AND offer_uuid = ?", id, t.ID, cur.SyncUUID).Delete(&models.OfferProductDiscount{})
	case "borrar":
		if cur != nil {
			db.Model(&models.Offer{}).Where("id = ?", cur.ID).Update("deleted", true)
			db.Where("tenant_id = ? AND offer_uuid = ?", t.ID, cur.SyncUUID).Delete(&models.OfferProductDiscount{})
			h.touch(t.ID)
			redirect(w, r, "/admin/catalogo/ofertas?aviso=guardado")
			return
		}
	default:
		fail("Acción desconocida.")
		return
	}
	h.touch(t.ID)
	redirect(w, r, fmt.Sprintf("/admin/catalogo/ofertas/%d?aviso=guardado", cur.ID))
}
