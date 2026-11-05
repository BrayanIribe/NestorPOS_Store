package admin

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gorilla/mux"

	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/secrets"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/textutil"
)

// Configuración de la tienda (gestor › Tienda y › Pagos). Reemplaza al editor del
// prototipo para todo lo que no es apariencia: contacto, entrega, pagos, páginas
// y SEO. Cada pestaña valida SÓLO lo suyo y guarda con updateConfig (publicada y
// borrador): no hay borrador separado, los cambios se ven al guardar.

func clipS(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func digitsN(s string, n int) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// pesosToCents — «150», «150.50», «$1,200» → centavos. ok=false si no es número.
func pesosToCents(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, true
	}
	v, ok := parseMx(s, 2)
	if !ok {
		return 0, false
	}
	return v / 10_000, true // ×1e6 → centavos
}

func centsText(c int64) string {
	if c == 0 {
		return ""
	}
	return fmt.Sprintf("%d.%02d", c/100, c%100)
}

func on(f url.Values, k string) bool { return f.Get(k) == "1" }

func setOn(v url.Values, k string, b bool) {
	if b {
		v.Set(k, "1")
	}
}

// renderTienda arma la pestaña con los valores actuales (o los que el comercio
// mandó, si hubo error).
func (h *Handler) renderTienda(w http.ResponseWriter, v *view, tpl string) {
	cfg := storecfg.ForTenant(v.Tenant, false)
	v.Data["cfg"] = cfg
	if len(v.Form) == 0 {
		f := v.Form
		switch tpl {
		case "general":
			f.Set("nombre", cfg.Brand.Name)
			f.Set("telefono", cfg.Contact.Phone)
			f.Set("correo", cfg.Contact.Email)
			f.Set("direccion", cfg.Contact.Address)
			f.Set("horario", cfg.Contact.Hours)
			f.Set("mapa", cfg.Contact.MapURL)
			f.Set("whatsapp", cfg.Contact.WhatsApp)
			setOn(f, "wa_flotante", cfg.Contact.FloatingWhatsApp)
			f.Set("facebook", cfg.Social.Facebook)
			f.Set("instagram", cfg.Social.Instagram)
			f.Set("tiktok", cfg.Social.TikTok)
			f.Set("youtube", cfg.Social.YouTube)
			setOn(f, "anuncio", cfg.Announcement.Enabled)
			f.Set("mensajes", strings.Join(cfg.Announcement.Messages, "\n"))
			f.Set("leyenda", cfg.Footer.Legal)
			setOn(f, "ocultar_agotados", cfg.Catalog.HideOutOfStock)
		case "entrega":
			setOn(f, "recoger", cfg.Checkout.Pickup)
			setOn(f, "domicilio", cfg.Checkout.Delivery)
			f.Set("tarifa", centsText(cfg.Checkout.DeliveryFeeCents))
			f.Set("gratis", centsText(cfg.Checkout.FreeDeliveryOverCents))
			f.Set("minimo", centsText(cfg.Checkout.MinOrderCents))
			f.Set("cps", strings.Join(cfg.Checkout.DeliveryZips, ", "))
			f.Set("nota_envio", cfg.Checkout.DeliveryNote)
			f.Set("nota_confirmacion", cfg.Checkout.ConfirmationNote)
			setOn(f, "factura", cfg.Checkout.AllowInvoiceRequest)
		case "pagos":
			p := cfg.Checkout.Payments
			setOn(f, "efectivo_recoger", p.CashOnPickup)
			setOn(f, "efectivo_entrega", p.CashOnDelivery)
			setOn(f, "tarjeta_entrega", p.CardOnDelivery)
			setOn(f, "whatsapp", p.WhatsApp)
			setOn(f, "transferencia", p.Transfer.Enabled)
			f.Set("banco", p.Transfer.Bank)
			f.Set("titular", p.Transfer.Holder)
			f.Set("clabe", p.Transfer.CLABE)
			f.Set("nota_transferencia", p.Transfer.Note)
			setOn(f, "mp", p.MercadoPago.Enabled)
			setOn(f, "mp_pruebas", p.MercadoPago.Sandbox)
			f.Set("mp_publica", p.MercadoPago.PublicKey)
		case "avisos":
			n := cfg.Notify
			f.Set("correo_comercio", n.MerchantEmail)
			f.Set("tel_comercio", n.MerchantPhone)
			setOn(f, "sms_nuevo", n.SmsNew)
			setOn(f, "sms_recibido", n.SmsReceived)
			setOn(f, "sms_listo", n.SmsReady)
			setOn(f, "sms_entregado", n.SmsDelivered)
			setOn(f, "sms_cancelado", n.SmsCancelled)
		case "seo":
			f.Set("titulo", cfg.SEO.Title)
			f.Set("descripcion", cfg.SEO.Description)
			f.Set("ga4", cfg.SEO.GA4)
			f.Set("pixel", cfg.SEO.MetaPixel)
		}
	}
	if tpl == "entrega" {
		var locs []models.StockLocation
		models.DB().Where("tenant_id = ?", v.Tenant.ID).Order("is_local DESC, name").Find(&locs)
		v.Data["ubicaciones"] = locs
	}
	if tpl == "avisos" {
		if h.SMSBalance != nil {
			if n, err := h.SMSBalance(); err == nil {
				v.Data["saldo"] = n
			} else {
				v.Data["saldoError"] = err.Error()
			}
		}
		var ns []models.Notification
		models.DB().Where("tenant_id = ?", v.Tenant.ID).Order("id DESC").Limit(25).Find(&ns)
		v.Data["avisos"] = ns
	}
	if tpl == "pagos" {
		v.Data["mpToken"] = secrets.Has(v.Tenant.ID, secrets.MercadoPagoToken)
	}
	render(w, map[string]*template.Template{"general": tTiendaGeneral, "entrega": tTiendaEntrega, "pagos": tTiendaPagos, "paginas": tTiendaPaginas, "seo": tTiendaSEO, "avisos": tTiendaAvisos}[tpl], v)
}

func (h *Handler) tiendaGet(tpl, title, sec string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := h.base(r, title, sec)
		if tpl == "paginas" {
			h.renderPaginas(w, r, v)
			return
		}
		if tpl == "entrega" {
			cfg := storecfg.ForTenant(v.Tenant, false)
			if i, err := strconv.Atoi(r.URL.Query().Get("point")); err == nil && i >= 0 && i < len(cfg.Pickup) {
				v.Data["punto"], v.Data["puntoSel"] = i, &cfg.Pickup[i]
			}
		}
		h.renderTienda(w, v, tpl)
	}
}

// ── General: nombre, logo, contacto, redes, franja de anuncios ───────────────

func (h *Handler) tiendaGeneralPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Tienda", SecTienda)
	f := r.PostForm
	if r.MultipartForm != nil {
		f = url.Values(r.MultipartForm.Value)
	}
	fail := func(msg string) { v.Error, v.Form = msg, f; h.renderTienda(w, v, "general") }
	links := map[string]string{}
	for _, k := range []string{"mapa", "facebook", "instagram", "tiktok", "youtube"} {
		u, ok := linkOK(f.Get(k))
		if !ok || strings.HasPrefix(u, "/") {
			fail("Revisa las ligas: deben ser direcciones completas (https://…).")
			return
		}
		links[k] = u
	}
	mail := clipS(f.Get("correo"), 120)
	if mail != "" && (!strings.Contains(mail, "@") || strings.ContainsAny(mail, " <>")) {
		fail("Correo de contacto inválido.")
		return
	}
	wa := digitsN(f.Get("whatsapp"), 15)
	if wa != "" && len(wa) < 10 {
		fail("WhatsApp: escribe el número a 10 dígitos.")
		return
	}
	var msgs []string
	for _, m := range strings.Split(f.Get("mensajes"), "\n") {
		if m = clipS(m, 140); m != "" && len(msgs) < 6 {
			msgs = append(msgs, m)
		}
	}
	logo, msg := h.saveLogo(v.Tenant, r)
	if msg != "" {
		fail(msg)
		return
	}
	icons, msg := h.saveIcons(v.Tenant, r)
	if msg != "" {
		fail(msg)
		return
	}
	err := updateConfig(models.DB(), v.Tenant, func(c *storecfg.Config) {
		c.Brand.Name = clipS(f.Get("nombre"), 80)
		if logo != "" {
			c.Brand.LogoURL = logo
		}
		if on(f, "quitar_logo") {
			c.Brand.LogoURL = ""
		}
		if icons != nil {
			c.Brand.Icon512, c.Brand.Icon192, c.Brand.Icon180, c.Brand.Icon32 = icons[512], icons[192], icons[180], icons[32]
		}
		if on(f, "quitar_icono") {
			c.Brand.Icon512, c.Brand.Icon192, c.Brand.Icon180, c.Brand.Icon32 = "", "", "", ""
		}
		c.Contact.Phone, c.Contact.Email = clipS(f.Get("telefono"), 30), mail
		c.Contact.Address, c.Contact.Hours = clipS(f.Get("direccion"), 240), clipS(f.Get("horario"), 160)
		c.Contact.MapURL, c.Contact.WhatsApp, c.Contact.FloatingWhatsApp = links["mapa"], wa, on(f, "wa_flotante") && wa != ""
		c.Catalog.HideOutOfStock = on(f, "ocultar_agotados")
		c.Social.Facebook, c.Social.Instagram, c.Social.TikTok, c.Social.YouTube = links["facebook"], links["instagram"], links["tiktok"], links["youtube"]
		c.Announcement.Enabled, c.Announcement.Messages = on(f, "anuncio") && len(msgs) > 0, msgs
		c.Footer.Legal = clipS(f.Get("leyenda"), 200)
	})
	h.afterTienda(w, r, v, err, "/admin/store", func(msg string) { fail(msg) })
}

func (h *Handler) saveLogo(t *models.Tenant, r *http.Request) (string, string) {
	data, _, err := readUpload(r, "logo")
	if err != nil {
		return "", "No se pudo leer el logo."
	}
	if data == nil {
		return "", ""
	}
	if len(data) > media.MaxUploadBytes {
		return "", "El logo pesa más de 12 MB."
	}
	rel, wd, ht, err := h.Media.SaveAsset(t.UUID, "logo", data, 640)
	if err != nil {
		return "", err.Error()
	}
	models.DB().Create(&models.Asset{TenantID: t.ID, Kind: "logo", Path: rel, ContentHash: media.Hash(data), Width: wd, Height: ht, Bytes: int64(len(data))})
	return "/media/" + rel, ""
}

// saveIcons guarda el ícono (ya cuadrado: lo recorta el editor) en los tamaños
// del favicon, del ícono de app y del de iPhone.
func (h *Handler) saveIcons(t *models.Tenant, r *http.Request) (map[int]string, string) {
	data, _, err := readUpload(r, "icono")
	if err != nil {
		return nil, "No se pudo leer el ícono."
	}
	if data == nil {
		return nil, ""
	}
	if len(data) > media.MaxUploadBytes {
		return nil, "El ícono pesa más de 12 MB."
	}
	out := map[int]string{}
	for _, size := range []int{512, 192, 180, 32} {
		rel, wd, ht, err := h.Media.SaveAsset(t.UUID, fmt.Sprintf("icon%d", size), data, size)
		if err != nil {
			return nil, err.Error()
		}
		if size == 512 && (wd != ht || wd < 180) {
			return nil, "El ícono debe ser cuadrado y de al menos 180 px (usa el editor para recortarlo)."
		}
		models.DB().Create(&models.Asset{TenantID: t.ID, Kind: "icon", Path: rel, ContentHash: media.Hash(data), Width: wd, Height: ht, Bytes: int64(len(data))})
		out[size] = "/media/" + rel
	}
	return out, ""
}

func (h *Handler) afterTienda(w http.ResponseWriter, r *http.Request, v *view, err error, back string, fail func(string)) {
	if err != nil {
		fail("No se pudo guardar: " + err.Error())
		return
	}
	h.touch(v.Tenant.ID)
	redirect(w, r, back+"?notice=saved")
}

// ── Entrega: recoger en tienda, envío a domicilio, mínimos ───────────────────

func (h *Handler) tiendaEntregaPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Entrega", SecTienda)
	f := r.PostForm
	fail := func(msg string) { v.Error, v.Form = msg, f; h.renderTienda(w, v, "entrega") }
	t := v.Tenant
	switch f.Get("accion") {
	case "punto", "quitar_punto":
		h.puntoPost(w, r, v, f, fail)
		return
	}
	fee, ok1 := pesosToCents(f.Get("tarifa"))
	free, ok2 := pesosToCents(f.Get("gratis"))
	min, ok3 := pesosToCents(f.Get("minimo"))
	if !ok1 || !ok2 || !ok3 {
		fail("Montos inválidos: escribe pesos con hasta 2 decimales (ej. 49.90).")
		return
	}
	var zips []string
	for _, z := range strings.FieldsFunc(f.Get("cps"), func(c rune) bool { return c == ',' || c == ' ' || c == '\n' || c == '\r' }) {
		if d := digitsN(z, 5); len(d) == 5 && len(zips) < 500 {
			zips = append(zips, d)
		} else if strings.TrimSpace(z) != "" {
			fail(fmt.Sprintf("Código postal inválido: «%s» (deben ser 5 dígitos).", strings.TrimSpace(z)))
			return
		}
	}
	if !on(f, "recoger") && !on(f, "domicilio") {
		fail("Activa al menos una forma de entrega.")
		return
	}
	err := updateConfig(models.DB(), t, func(c *storecfg.Config) {
		c.Checkout.Pickup, c.Checkout.Delivery = on(f, "recoger"), on(f, "domicilio")
		c.Checkout.DeliveryFeeCents, c.Checkout.FreeDeliveryOverCents, c.Checkout.MinOrderCents = fee, free, min
		c.Checkout.DeliveryZips = zips
		c.Checkout.DeliveryNote, c.Checkout.ConfirmationNote = clipS(f.Get("nota_envio"), 300), clipS(f.Get("nota_confirmacion"), 300)
		c.Checkout.AllowInvoiceRequest = on(f, "factura")
	})
	h.afterTienda(w, r, v, err, "/admin/store/delivery", fail)
}

// puntoPost — alta, cambio o baja de un punto de recogida.
func (h *Handler) puntoPost(w http.ResponseWriter, r *http.Request, v *view, f url.Values, fail func(string)) {
	t := v.Tenant
	idx, _ := strconv.Atoi(f.Get("i"))
	cfg := storecfg.ForTenant(t, false)
	editing := f.Get("i") != ""
	if editing && (idx < 0 || idx >= len(cfg.Pickup)) {
		fail("Ese punto de recogida ya no existe.")
		return
	}
	if f.Get("accion") == "quitar_punto" {
		if cfg.Checkout.Pickup && len(cfg.Pickup) == 1 {
			fail("Es el único punto de recogida: desactiva «Recoger en tienda» antes de quitarlo.")
			return
		}
		err := updateConfig(models.DB(), t, func(c *storecfg.Config) {
			if idx < len(c.Pickup) {
				c.Pickup = append(c.Pickup[:idx], c.Pickup[idx+1:]...)
			}
		})
		h.afterTienda(w, r, v, err, "/admin/store/delivery", fail)
		return
	}
	p := storecfg.PickupPoint{Name: clipS(f.Get("p_nombre"), 80), Address: clipS(f.Get("p_direccion"), 240),
		Hours: clipS(f.Get("p_horario"), 160), Enabled: true}
	if p.Name == "" {
		fail("El punto de recogida necesita un nombre.")
		return
	}
	mapURL, ok := linkOK(f.Get("p_mapa"))
	if !ok || strings.HasPrefix(mapURL, "/") {
		fail("La liga del mapa debe ser completa (https://…).")
		return
	}
	p.MapURL = mapURL
	p.Key = clipS(f.Get("p_ubicacion"), 64)
	if p.Key == "" {
		p.Key = textutil.Slugify(p.Name, 40)
	}
	if !editing && len(cfg.Pickup) >= 30 {
		fail("Hasta 30 puntos de recogida.")
		return
	}
	err := updateConfig(models.DB(), t, func(c *storecfg.Config) {
		if editing && idx < len(c.Pickup) {
			c.Pickup[idx] = p
			return
		}
		c.Pickup = append(c.Pickup, p)
	})
	h.afterTienda(w, r, v, err, "/admin/store/delivery", fail)
}

// ── Pagos ────────────────────────────────────────────────────────────────────

func (h *Handler) pagosPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Pagos", SecPagos)
	f := r.PostForm
	fail := func(msg string) { v.Error, v.Form = msg, f; h.renderTienda(w, v, "pagos") }
	t := v.Tenant
	clabe := digitsN(f.Get("clabe"), 18)
	if on(f, "transferencia") && (len(clabe) != 18 || clipS(f.Get("banco"), 60) == "" || clipS(f.Get("titular"), 120) == "") {
		fail("Para transferencia escribe banco, titular y la CLABE de 18 dígitos.")
		return
	}
	token := strings.TrimSpace(f.Get("mp_token"))
	if token != "" && (len(token) < 20 || len(token) > 200 || strings.ContainsAny(token, " \t")) {
		fail("El access token de Mercado Pago no parece válido.")
		return
	}
	hasToken := secrets.Has(t.ID, secrets.MercadoPagoToken) || token != ""
	if on(f, "quitar_mp_token") {
		hasToken = false
	}
	if on(f, "mp") && (!hasToken || clipS(f.Get("mp_publica"), 120) == "") {
		fail("Para cobrar con Mercado Pago escribe la llave pública y el access token de tu cuenta.")
		return
	}
	anyOn := false
	for _, k := range []string{"efectivo_recoger", "efectivo_entrega", "tarjeta_entrega", "whatsapp", "transferencia", "mp"} {
		anyOn = anyOn || on(f, k)
	}
	if !anyOn {
		fail("Activa al menos una forma de pago.")
		return
	}
	if on(f, "quitar_mp_token") {
		if err := secrets.Set(t.ID, secrets.MercadoPagoToken, ""); err != nil {
			fail("No se pudo quitar el token: " + err.Error())
			return
		}
	} else if token != "" {
		if err := secrets.Set(t.ID, secrets.MercadoPagoToken, token); err != nil {
			fail("No se pudo guardar el token: " + err.Error())
			return
		}
	}
	err := updateConfig(models.DB(), t, func(c *storecfg.Config) {
		p := &c.Checkout.Payments
		p.CashOnPickup, p.CashOnDelivery, p.CardOnDelivery, p.WhatsApp = on(f, "efectivo_recoger"), on(f, "efectivo_entrega"), on(f, "tarjeta_entrega"), on(f, "whatsapp")
		p.Transfer = storecfg.Transfer{Enabled: on(f, "transferencia"), Bank: clipS(f.Get("banco"), 60), Holder: clipS(f.Get("titular"), 120),
			CLABE: clabe, Note: clipS(f.Get("nota_transferencia"), 200)}
		p.MercadoPago.Enabled, p.MercadoPago.Sandbox = on(f, "mp") && hasToken, on(f, "mp_pruebas")
		p.MercadoPago.PublicKey, p.MercadoPago.HasAccessToken = clipS(f.Get("mp_publica"), 120), hasToken
	})
	h.afterTienda(w, r, v, err, "/admin/payments", fail)
}

// ── Avisos de pedidos (correo y SMS por nfact) ───────────────────────────────

func (h *Handler) avisosPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Avisos", SecTienda)
	f := r.PostForm
	fail := func(msg string) { v.Error, v.Form = msg, f; h.renderTienda(w, v, "avisos") }
	mail := clipS(f.Get("correo_comercio"), 120)
	if mail != "" && (!strings.Contains(mail, "@") || strings.ContainsAny(mail, " <>,;")) {
		fail("Correo inválido.")
		return
	}
	tel := digitsN(f.Get("tel_comercio"), 13)
	if tel != "" && len(tel) < 10 {
		fail("Teléfono a 10 dígitos.")
		return
	}
	if on(f, "sms_nuevo") && tel == "" {
		fail("Para el SMS de pedido nuevo escribe el teléfono que lo recibe.")
		return
	}
	err := updateConfig(models.DB(), v.Tenant, func(c *storecfg.Config) {
		c.Notify = storecfg.Notify{MerchantEmail: mail, MerchantPhone: tel, SmsNew: on(f, "sms_nuevo"), SmsReceived: on(f, "sms_recibido"),
			SmsReady: on(f, "sms_listo"), SmsDelivered: on(f, "sms_entregado"), SmsCancelled: on(f, "sms_cancelado")}
	})
	h.afterTienda(w, r, v, err, "/admin/store/notifications", fail)
}

// ── SEO y analítica ──────────────────────────────────────────────────────────

func (h *Handler) tiendaSEOPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "SEO", SecTienda)
	f := r.PostForm
	if r.MultipartForm != nil {
		f = url.Values(r.MultipartForm.Value)
	}
	fail := func(msg string) { v.Error, v.Form = msg, f; h.renderTienda(w, v, "seo") }
	ga, px := clipS(f.Get("ga4"), 20), digitsN(f.Get("pixel"), 20)
	if ga != "" && !strings.HasPrefix(strings.ToUpper(ga), "G-") {
		fail("El ID de Google Analytics empieza con «G-».")
		return
	}
	img, msg := h.saveSlideImage(v.Tenant, r, "imagen_compartir")
	if msg != "" {
		fail(msg)
		return
	}
	err := updateConfig(models.DB(), v.Tenant, func(c *storecfg.Config) {
		c.SEO.Title, c.SEO.Description = clipS(f.Get("titulo"), 70), clipS(f.Get("descripcion"), 170)
		c.SEO.GA4, c.SEO.MetaPixel = strings.ToUpper(ga), px
		if img != "" {
			c.SEO.ShareImage = img
		}
		if on(f, "quitar_imagen") {
			c.SEO.ShareImage = ""
		}
	})
	h.afterTienda(w, r, v, err, "/admin/store/seo", fail)
}

// ── Páginas (aviso de privacidad, términos, preguntas frecuentes…) ──────────

func (h *Handler) renderPaginas(w http.ResponseWriter, r *http.Request, v *view) {
	cfg := storecfg.ForTenant(v.Tenant, false)
	v.Data["paginas"] = cfg.Pages
	if s := r.URL.Query().Get("edit"); s != "" && len(v.Form) == 0 {
		if i, err := strconv.Atoi(s); err == nil && i >= 0 && i < len(cfg.Pages) {
			p := cfg.Pages[i]
			v.Data["editando"] = i
			v.Form.Set("i", s)
			v.Form.Set("titulo", p.Title)
			v.Form.Set("contenido", p.Body)
			setOn(v.Form, "pie", p.InFooter)
		}
	} else if v.Form.Get("i") != "" {
		v.Data["editando"], _ = strconv.Atoi(v.Form.Get("i"))
	}
	render(w, tTiendaPaginas, v)
}

func (h *Handler) paginasPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Páginas", SecTienda)
	f := r.PostForm
	fail := func(msg string) { v.Error, v.Form = msg, f; h.renderPaginas(w, r, v) }
	cfg := storecfg.ForTenant(v.Tenant, false)
	idx, _ := strconv.Atoi(f.Get("i"))
	editing := f.Get("i") != ""
	if editing && (idx < 0 || idx >= len(cfg.Pages)) {
		fail("Esa página ya no existe.")
		return
	}
	if f.Get("accion") == "quitar" {
		err := updateConfig(models.DB(), v.Tenant, func(c *storecfg.Config) {
			if idx < len(c.Pages) {
				c.Pages = append(c.Pages[:idx], c.Pages[idx+1:]...)
			}
		})
		h.afterTienda(w, r, v, err, "/admin/store/pages", fail)
		return
	}
	title, body := clipS(f.Get("titulo"), 100), strings.TrimSpace(f.Get("contenido"))
	if title == "" {
		fail("La página necesita un título.")
		return
	}
	if utf8.RuneCountInString(body) > 20000 {
		fail("El contenido es demasiado largo (hasta 20,000 caracteres).")
		return
	}
	if !editing && len(cfg.Pages) >= 15 {
		fail("Hasta 15 páginas.")
		return
	}
	err := updateConfig(models.DB(), v.Tenant, func(c *storecfg.Config) {
		p := storecfg.Page{Title: title, Body: body, InFooter: on(f, "pie")}
		if editing && idx < len(c.Pages) {
			p.Slug = c.Pages[idx].Slug // la dirección de una página publicada no cambia
			c.Pages[idx] = p
			return
		}
		base := textutil.Slugify(title, 60)
		if base == "" {
			base = "pagina"
		}
		p.Slug = base
		for n := 2; c.PageBySlug(p.Slug) != nil; n++ {
			p.Slug = fmt.Sprintf("%s-%d", base, n)
		}
		c.Pages = append(c.Pages, p)
	})
	h.afterTienda(w, r, v, err, "/admin/store/pages", fail)
}

// routesTienda — rutas de Tienda y Pagos.
func (h *Handler) routesTienda(a *mux.Router) {
	a.HandleFunc("/store", h.need(SecTienda, h.tiendaGet("general", "Tienda", SecTienda))).Methods("GET")
	a.HandleFunc("/store", h.need(SecTienda, h.tiendaGeneralPost)).Methods("POST")
	a.HandleFunc("/store/delivery", h.need(SecTienda, h.tiendaGet("entrega", "Entrega", SecTienda))).Methods("GET")
	a.HandleFunc("/store/delivery", h.need(SecTienda, h.tiendaEntregaPost)).Methods("POST")
	a.HandleFunc("/store/pages", h.need(SecTienda, h.tiendaGet("paginas", "Páginas", SecTienda))).Methods("GET")
	a.HandleFunc("/store/pages", h.need(SecTienda, h.paginasPost)).Methods("POST")
	a.HandleFunc("/store/notifications", h.need(SecTienda, h.tiendaGet("avisos", "Avisos", SecTienda))).Methods("GET")
	a.HandleFunc("/store/notifications", h.need(SecTienda, h.avisosPost)).Methods("POST")
	a.HandleFunc("/store/seo", h.need(SecTienda, h.tiendaGet("seo", "SEO", SecTienda))).Methods("GET")
	a.HandleFunc("/store/seo", h.need(SecTienda, h.tiendaSEOPost)).Methods("POST")
	a.HandleFunc("/payments", h.need(SecPagos, h.tiendaGet("pagos", "Pagos", SecPagos))).Methods("GET")
	a.HandleFunc("/payments", h.need(SecPagos, h.pagosPost)).Methods("POST")
}
