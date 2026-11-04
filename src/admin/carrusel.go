package admin

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/theme"
)

// Carrusel de la portada (Apariencia › Carrusel). Cada diapositiva es una imagen
// (con versión opcional para celular), un video (MP4/WebM que se sube aquí y se
// reproduce en silencio y en ciclo) o un banner de texto sobre el color de la
// marca. Vive en cfg.Banners.Hero; los ajustes del carrusel (tiempo, alto,
// ancho) en la sección "hero" del inicio.

const (
	maxSlides     = 8
	maxVideoBytes = 40 << 20
)

// reCrop — «x,y,w,#rrggbb»: posición y ancho relativos al cuadro, y el relleno.
var reCrop = regexp.MustCompile(`^-?[0-9.]{1,12},-?[0-9.]{1,12},[0-9.]{1,12},#[0-9a-fA-F]{6}$`)

var slideFocus = []struct{ Key, Label string }{{"", "Centro"}, {"top", "Arriba"}, {"bottom", "Abajo"}, {"left", "Izquierda"}, {"right", "Derecha"}}

var slideKinds = []struct{ Key, Label string }{{"image", "Imagen"}, {"video", "Video"}, {"text", "Banner de texto"}}

type slideRow struct {
	storecfg.Image
	I        int
	KindName string
	State    string // vigente | pausada | programada | vencida | pendiente
	When     string // vigencia legible
}

// countLocal — diapositivas del comercio (las de la caja no cuentan para el tope).
func countLocal(hs []storecfg.Image) int {
	n := 0
	for _, b := range hs {
		if !b.FromPOS() {
			n++
		}
	}
	return n
}

const dtLocal = "2006-01-02T15:04" // <input type="datetime-local">

func (h *Handler) fmtLocal(rfc string) string {
	if t, err := time.Parse(time.RFC3339, rfc); err == nil {
		return t.In(h.loc()).Format(dtLocal)
	}
	return ""
}

func (h *Handler) vigencia(b storecfg.Image) string {
	f := func(rfc string) string {
		if t, err := time.Parse(time.RFC3339, rfc); err == nil {
			return t.In(h.loc()).Format("02/01/2006 15:04")
		}
		return ""
	}
	a, z := f(b.StartsAt), f(b.EndsAt)
	switch {
	case a != "" && z != "":
		return "del " + a + " al " + z
	case a != "":
		return "desde el " + a
	case z != "":
		return "hasta el " + z
	}
	return ""
}

func kindOf(b storecfg.Image) string {
	if b.Kind == "" {
		return "image"
	}
	return b.Kind
}

// heroSection devuelve (creándola si hace falta) la sección del carrusel del
// inicio. Si el comercio nunca personalizó el inicio, se copia el de la plantilla
// para poder guardar ajustes sin perder las demás secciones.
func (h *Handler) heroSection(c *storecfg.Config) *storecfg.Section {
	if len(c.Home) == 0 && h.Themes != nil {
		for _, s := range h.Themes.Get(c.Theme).Home {
			cp := s
			cp.Settings = map[string]any{}
			for k, v := range s.Settings {
				cp.Settings[k] = v
			}
			c.Home = append(c.Home, cp)
		}
	}
	for i := range c.Home {
		if c.Home[i].Type == "hero" {
			if c.Home[i].Settings == nil {
				c.Home[i].Settings = map[string]any{}
			}
			return &c.Home[i]
		}
	}
	c.Home = append([]storecfg.Section{{ID: "hero-1", Type: "hero", Enabled: true, Settings: map[string]any{}}}, c.Home...)
	return &c.Home[0]
}

func setting(s *storecfg.Section, key, def string) string {
	if v, ok := s.Settings[key]; ok {
		return fmt.Sprint(v)
	}
	return def
}

func (h *Handler) carrusel(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Carrusel", SecApariencia)
	h.renderCarrusel(w, r, v)
}

var iconLabels = map[string]string{"bag": "Bolsa", "gift": "Regalo", "star": "Estrella", "tag": "Etiqueta", "percent": "Porcentaje",
	"candy": "Dulce", "cookie": "Galleta", "heart": "Corazón", "truck": "Camión", "sparkles": "Destellos", "cup": "Taza", "apple": "Manzana"}

type iconChoice struct{ Key, Label string }

func iconChoices() []iconChoice {
	out := make([]iconChoice, 0, len(theme.SlideIcons))
	for _, k := range theme.SlideIcons {
		out = append(out, iconChoice{Key: k, Label: firstNonEmpty(iconLabels[k], k)})
	}
	return out
}

type fontChoice struct{ Key, Label, Href, Family string }

func fontChoices() []fontChoice {
	out := []fontChoice{}
	for _, k := range theme.FontKeys() {
		f := theme.Fonts[k]
		out = append(out, fontChoice{Key: k, Label: f.Label, Href: "https://fonts.googleapis.com/css2?" + f.Google + "&display=swap", Family: f.Heading})
	}
	return out
}

func oneOf(v string, ok ...string) string {
	for _, o := range ok {
		if v == o {
			return v
		}
	}
	return ok[0]
}

// readSlideStyle valida el diseño de un banner de texto (prev = el que tenía).
func (h *Handler) readSlideStyle(r *http.Request, f url.Values, prev *storecfg.SlideStyle, t *models.Tenant) (*storecfg.SlideStyle, string) {
	col := func(k string) string {
		if c := strings.ToLower(strings.TrimSpace(f.Get(k))); theme.ValidColor(c) {
			return c
		}
		return ""
	}
	num := func(k string, lo, hi int) int {
		n, _ := strconv.Atoi(f.Get(k))
		if n < lo {
			n = lo
		}
		if n > hi {
			n = hi
		}
		return n
	}
	st := &storecfg.SlideStyle{
		Bg: oneOf(f.Get("st_bg"), "", "color", "gradient", "image"), Color1: col("st_color1"), Color2: col("st_color2"),
		Angle: num("st_angulo", 0, 360), Overlay: num("st_oscurecer", 0, 80), Text: col("st_texto"),
		BtnBg: col("st_btn_bg"), BtnFg: col("st_btn_fg"), Size: oneOf(f.Get("st_tamano"), "m", "s", "l", "xl"),
		Align: oneOf(f.Get("st_alinear"), "left", "center", "right"), VAlign: oneOf(f.Get("st_vertical"), "middle", "top", "bottom"),
		Eyebrow: strings.TrimSpace(f.Get("st_superior")),
	}
	if utf8.RuneCountInString(st.Eyebrow) > 60 {
		return nil, "El texto superior admite hasta 60 caracteres."
	}
	if _, ok := theme.Fonts[f.Get("st_fuente")]; ok {
		st.Font = f.Get("st_fuente")
	}
	if ic := f.Get("st_icono"); ic == "none" {
		st.Icon = "none"
	} else {
		for _, k := range theme.SlideIcons {
			if k == ic {
				st.Icon = ic
			}
		}
	}
	if prev != nil {
		st.Image = prev.Image
	}
	if st.Bg == "image" {
		img, msg := h.saveSlideImage(t, r, "st_imagen")
		if msg != "" {
			return nil, msg
		}
		if img != "" {
			st.Image = img
		}
		if st.Image == "" {
			return nil, "Sube la imagen de fondo del banner."
		}
	}
	if (st.Bg == "color" && st.Color1 == "") || (st.Bg == "gradient" && (st.Color1 == "" || st.Color2 == "")) {
		return nil, "Elige los colores del fondo."
	}
	return st, ""
}

// carruselAjustes — pestaña aparte con los ajustes de todo el carrusel.
func (h *Handler) carruselAjustes(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Ajustes del carrusel", SecApariencia)
	h.renderCarrusel(w, r, v)
}

func (h *Handler) renderCarrusel(w http.ResponseWriter, r *http.Request, v *view) {
	cfg := storecfg.ForTenant(v.Tenant, false)
	rows := make([]slideRow, 0, len(cfg.Banners.Hero))
	for i, b := range cfg.Banners.Hero {
		k := kindOf(b)
		name := ""
		for _, sk := range slideKinds {
			if sk.Key == k {
				name = sk.Label
			}
		}
		rows = append(rows, slideRow{Image: b, I: i, KindName: name, State: b.SlideState(time.Now()), When: h.vigencia(b)})
	}
	hero := h.heroSection(cfg)
	v.Data["slides"], v.Data["tipos"], v.Data["max"] = rows, slideKinds, maxSlides
	v.Data["quitados"] = cfg.Banners.RemovedPOS
	v.Data["focos"] = slideFocus
	// Colores reales de la tienda para la vista previa del texto (botón = secundario).
	if h.Themes != nil {
		tk := theme.Effective(h.Themes.Get(cfg.Theme), cfg, v.Tenant.BrandPrimary, v.Tenant.BrandSecondary)
		v.Data["accent"] = tk.Primary // los botones van en el color primario
	}
	// Proporción real del cuadro según el alto elegido (store.css: .hero--sm/md/lg .slide).
	alto := setting(hero, "height", "md")
	v.Data["ratio"] = map[string]string{"sm": "16 / 5", "md": "16 / 6", "lg": "16 / 7"}[alto]
	v.Data["alto"] = alto // clase ratio-<alto> (html/template no deja pasar el valor en style)
	v.Data["medida"] = map[string]string{"sm": "2400 × 750", "md": "2400 × 900", "lg": "2400 × 1050"}[alto]
	if len(v.Form) == 0 {
		v.Form.Set("autoplay", setting(hero, "autoplay", "6"))
		v.Form.Set("alto", setting(hero, "height", "md"))
		v.Form.Set("ancho", setting(hero, "layout", "full"))
	}
	// Edición de una diapositiva (?editar=N).
	if s := r.URL.Query().Get("editar"); s != "" {
		if i, err := strconv.Atoi(s); err == nil && i >= 0 && i < len(cfg.Banners.Hero) {
			b := cfg.Banners.Hero[i]
			v.Data["editando"] = slideRow{Image: b, I: i, KindName: kindOf(b), State: b.SlideState(time.Now()), When: h.vigencia(b)}
			if v.Form.Get("tipo") == "" {
				for k, val := range map[string]string{"tipo": kindOf(b), "titulo": b.Title, "subtitulo": b.Subtitle, "boton": b.CTA, "liga": b.Link, "alt": b.Alt,
					"ajuste": b.Fit, "enfoque": b.Focus, "relleno": b.Bg, "desde": h.fmtLocal(b.StartsAt), "hasta": h.fmtLocal(b.EndsAt)} {
					v.Form.Set(k, val)
				}
				if b.Duration > 0 {
					v.Form.Set("duracion", strconv.Itoa(b.Duration))
				}
				if !b.Off {
					v.Form.Set("activa", "1")
				}
				if b.Sound {
					v.Form.Set("sonido", "1")
				}
				if st := b.Style; st != nil {
					for k, val := range map[string]string{"st_bg": st.Bg, "st_color1": st.Color1, "st_color2": st.Color2,
						"st_angulo": strconv.Itoa(st.Angle), "st_oscurecer": strconv.Itoa(st.Overlay), "st_texto": st.Text,
						"st_btn_bg": st.BtnBg, "st_btn_fg": st.BtnFg, "st_fuente": st.Font, "st_tamano": st.Size,
						"st_alinear": st.Align, "st_vertical": st.VAlign, "st_superior": st.Eyebrow, "st_icono": st.Icon, "st_imagen_url": st.Image} {
						v.Form.Set(k, val)
					}
				}
			}
		}
	}
	if v.Form.Get("tipo") == "" {
		v.Form.Set("tipo", "image")
		v.Form.Set("activa", "1")
	}
	if v.Form.Get("relleno") == "" {
		v.Form.Set("relleno", "#ffffff")
	}
	for k, val := range map[string]string{"st_color1": "#1f2937", "st_color2": "#7c3aed", "st_texto": "#ffffff",
		"st_btn_bg": "#ffffff", "st_btn_fg": "#111827", "st_angulo": "120", "st_oscurecer": "35"} {
		if v.Form.Get(k) == "" {
			v.Form.Set(k, val)
		}
	}
	v.Data["fuentes"], v.Data["iconos"] = fontChoices(), iconChoices()
	v.Data["fuentesUsadas"] = theme.SlideFontHrefs(cfg, "")
	if v.Title == "Ajustes del carrusel" {
		render(w, tCarruselAjust, v)
		return
	}
	render(w, tCarrusel, v)
}

// linkOK — liga interna (/…) o http(s), mailto y tel.
func linkOK(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return s, len(s) <= 300
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto", "tel":
		return s, len(s) <= 500
	case "":
		if strings.Contains(s, ".") {
			return "https://" + s, true
		}
	}
	return "", false
}

func readUpload(r *http.Request, field string) ([]byte, *multipart.FileHeader, error) {
	if r.MultipartForm == nil || len(r.MultipartForm.File[field]) == 0 {
		return nil, nil, nil
	}
	fh := r.MultipartForm.File[field][0]
	if fh.Size == 0 {
		return nil, nil, nil
	}
	f, err := fh.Open()
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxVideoBytes+1))
	return data, fh, err
}

// videoExt reconoce MP4 (caja ftyp) y WebM (cabecera EBML) por su contenido.
func videoExt(data []byte) string {
	switch {
	case len(data) > 12 && string(data[4:8]) == "ftyp":
		return "mp4"
	case len(data) > 4 && bytes.Equal(data[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "webm"
	}
	return ""
}

func (h *Handler) saveSlideImage(t *models.Tenant, r *http.Request, field string) (string, string) {
	data, _, err := readUpload(r, field)
	if err != nil {
		return "", "No se pudo leer la imagen."
	}
	if data == nil {
		return "", ""
	}
	if len(data) > media.MaxUploadBytes {
		return "", "La imagen pesa más de 12 MB."
	}
	maxW := 2400
	switch field {
	case "imagen_movil":
		maxW = 1200
	case "imagen_original":
		maxW = 3200
	}
	rel, wd, ht, err := h.Media.SaveAsset(t.UUID, "banner", data, maxW)
	if err != nil {
		return "", err.Error()
	}
	models.DB().Create(&models.Asset{TenantID: t.ID, Kind: "banner", Path: rel, ContentHash: media.Hash(data), Width: wd, Height: ht, Bytes: int64(len(data))})
	return "/media/" + rel, ""
}

func (h *Handler) carruselPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Carrusel", SecApariencia)
	t := v.Tenant
	f := r.PostForm
	if r.MultipartForm != nil {
		f = url.Values(r.MultipartForm.Value)
	}
	back := "/admin/apariencia/carrusel"
	if f.Get("accion") == "ajustes" {
		v.Title, back = "Ajustes del carrusel", back+"/ajustes"
	}
	fail := func(msg string) {
		v.Error, v.Form = msg, f
		h.renderCarrusel(w, r, v)
	}
	cfg := storecfg.ForTenant(t, false)
	slides := cfg.Banners.Hero
	idx, _ := strconv.Atoi(f.Get("i"))
	inRange := idx >= 0 && idx < len(slides)

	var apply func(c *storecfg.Config)
	switch acc := f.Get("accion"); acc {
	case "ajustes":
		ap, err := strconv.Atoi(f.Get("autoplay"))
		alto, ancho := f.Get("alto"), f.Get("ancho")
		if err != nil || ap < 0 || ap > 30 || (alto != "sm" && alto != "md" && alto != "lg") || (ancho != "full" && ancho != "boxed") {
			fail("Ajustes inválidos: segundos de 0 a 30, alto y ancho de la lista.")
			return
		}
		apply = func(c *storecfg.Config) {
			s := h.heroSection(c)
			s.Enabled = true
			s.Settings["autoplay"], s.Settings["height"], s.Settings["layout"] = ap, alto, ancho
		}
	case "restaurar": // vuelve a mostrarse en la siguiente sincronización
		id, _ := strconv.Atoi(f.Get("src"))
		apply = func(c *storecfg.Config) {
			keep := c.Banners.RemovedPOS[:0]
			for _, r := range c.Banners.RemovedPOS {
				if r.ID != uint(id) {
					keep = append(keep, r)
				}
			}
			c.Banners.RemovedPOS = keep
		}
	case "orden": // arrastrar y soltar: «orden» = índices actuales en el orden nuevo
		parts := strings.Split(f.Get("orden"), ",")
		if len(parts) != len(slides) {
			fail("El carrusel cambió mientras lo ordenabas: recarga la página.")
			return
		}
		perm := make([]int, len(parts))
		seen := map[int]bool{}
		for k, p := range parts {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil || n < 0 || n >= len(slides) || seen[n] {
				fail("Orden inválido.")
				return
			}
			seen[n], perm[k] = true, n
		}
		apply = func(c *storecfg.Config) {
			if len(c.Banners.Hero) != len(perm) {
				return
			}
			out := make([]storecfg.Image, len(perm))
			for k, n := range perm {
				out[k] = c.Banners.Hero[n]
			}
			c.Banners.Hero = out
		}
	case "subir", "bajar", "quitar":
		if !inRange {
			fail("Esa diapositiva ya no existe.")
			return
		}
		if acc == "quitar" && slides[idx].FromPOS() {
			// Por su id de la caja (una sincronización pudo moverlo de lugar).
			src := slides[idx].SourceID
			if s := f.Get("src"); s != "" && s != strconv.Itoa(int(src)) {
				fail("El carrusel cambió mientras lo editabas: recarga la página.")
				return
			}
			apply = func(c *storecfg.Config) {
				hs := c.Banners.Hero[:0]
				for _, b := range c.Banners.Hero {
					if b.FromPOS() && b.SourceID == src {
						c.Banners.RemovedPOS = append(c.Banners.RemovedPOS, storecfg.RemovedAd{ID: src, Name: firstNonEmpty(b.Name, b.Title)})
						continue
					}
					hs = append(hs, b)
				}
				c.Banners.Hero = hs
			}
			break
		}
		apply = func(c *storecfg.Config) {
			hs := c.Banners.Hero
			if idx >= len(hs) {
				return
			}
			switch acc {
			case "subir":
				if idx > 0 {
					hs[idx-1], hs[idx] = hs[idx], hs[idx-1]
				}
			case "bajar":
				if idx < len(hs)-1 {
					hs[idx+1], hs[idx] = hs[idx], hs[idx+1]
				}
			case "quitar":
				c.Banners.Hero = append(hs[:idx], hs[idx+1:]...)
			}
		}
	case "guardar":
		editing := f.Get("i") != ""
		if editing && !inRange {
			fail("Esa diapositiva ya no existe.")
			return
		}
		if !editing && countLocal(slides) >= maxSlides {
			fail(fmt.Sprintf("El carrusel admite hasta %d diapositivas.", maxSlides))
			return
		}
		var b storecfg.Image
		if editing {
			b = slides[idx]
		}
		pos := b.FromPOS() // de la caja: sólo lo de la web
		if !pos {
			b.Kind = f.Get("tipo")
		}
		if b.Kind != "image" && b.Kind != "video" && b.Kind != "text" {
			fail("Elige el tipo de diapositiva.")
			return
		}
		// Cuándo se muestra. En los de la caja, vigencia/duración/audio los manda npos;
		// aquí sólo la pausa EN LA TIENDA.
		b.Off = f.Get("activa") != "1"
		if !pos {
			var starts, ends time.Time
			var err error
			b.StartsAt, b.EndsAt = "", ""
			if d := strings.TrimSpace(f.Get("desde")); d != "" {
				if starts, err = time.ParseInLocation(dtLocal, d, h.loc()); err != nil {
					fail("Fecha «desde» inválida.")
					return
				}
				b.StartsAt = starts.UTC().Format(time.RFC3339)
			}
			if d := strings.TrimSpace(f.Get("hasta")); d != "" {
				if ends, err = time.ParseInLocation(dtLocal, d, h.loc()); err != nil {
					fail("Fecha «hasta» inválida.")
					return
				}
				b.EndsAt = ends.UTC().Format(time.RFC3339)
			}
			if b.StartsAt != "" && b.EndsAt != "" && !ends.After(starts) {
				fail("La vigencia termina antes de empezar.")
				return
			}
			b.Duration = 0
			if d := strings.TrimSpace(f.Get("duracion")); d != "" {
				n, err := strconv.Atoi(d)
				if err != nil || n < 0 || n > 300 {
					fail("Duración: de 0 a 300 segundos.")
					return
				}
				b.Duration = n
			}
			b.Sound = b.Kind == "video" && f.Get("sonido") == "1"
		}
		b.Title, b.Subtitle, b.CTA, b.Alt = strings.TrimSpace(f.Get("titulo")), strings.TrimSpace(f.Get("subtitulo")),
			strings.TrimSpace(f.Get("boton")), strings.TrimSpace(f.Get("alt"))
		if utf8.RuneCountInString(b.Title) > 90 || utf8.RuneCountInString(b.Subtitle) > 160 || utf8.RuneCountInString(b.CTA) > 30 || utf8.RuneCountInString(b.Alt) > 160 {
			fail("Textos demasiado largos: título 90, subtítulo 160, botón 30 caracteres.")
			return
		}
		link, ok := linkOK(f.Get("liga"))
		if !ok {
			fail("La liga debe ser una dirección de tu tienda (/catalogo, /d/…) o completa (https://…).")
			return
		}
		b.Link = link
		b.Fit, b.Focus, b.Bg = f.Get("ajuste"), f.Get("enfoque"), strings.ToLower(strings.TrimSpace(f.Get("relleno")))
		if b.Fit != "" && b.Fit != "contain" {
			fail("Ajuste inválido.")
			return
		}
		okFocus := false
		for _, x := range slideFocus {
			okFocus = okFocus || x.Key == b.Focus
		}
		if !okFocus {
			fail("Enfoque inválido.")
			return
		}
		if b.Fit != "contain" {
			b.Bg = ""
		} else if !theme.ValidColor(b.Bg) {
			b.Bg = "#ffffff"
		}
		// Archivos: los que no se suben se conservan (al editar). De la caja sólo se
		// acepta el encuadre de su imagen; su archivo, su video y su versión de
		// celular no se cambian aquí.
		var img, msg string
		if !pos || b.Kind == "image" {
			img, msg = h.saveSlideImage(t, r, "imagen")
		}
		if msg != "" {
			fail(msg)
			return
		}
		if img != "" {
			b.URL = img
			// Con el editor, la imagen ya viene recortada al cuadro exacto: se guarda
			// también la original y su posición para volver a ajustarla.
			orig, msg := h.saveSlideImage(t, r, "imagen_original")
			if msg != "" {
				fail(msg)
				return
			}
			crop := strings.TrimSpace(f.Get("recorte"))
			if orig != "" && reCrop.MatchString(crop) {
				b.OrigURL, b.Crop, b.Fit, b.Focus, b.Bg = orig, crop, "", "", ""
			} else if f.Get("recorte_conservar") == "1" && reCrop.MatchString(crop) && b.OrigURL != "" {
				b.Crop, b.Fit, b.Focus, b.Bg = crop, "", "", "" // re-ajuste de la misma original
			} else {
				b.OrigURL, b.Crop = "", ""
			}
		}
		if !pos {
			mob, msg := h.saveSlideImage(t, r, "imagen_movil")
			if msg != "" {
				fail(msg)
				return
			}
			if mob != "" {
				b.MobileURL = mob
			}
			if f.Get("quitar_movil") == "1" {
				b.MobileURL = ""
			}
		}
		if b.Kind == "video" && !pos {
			data, _, err := readUpload(r, "video")
			if err != nil {
				fail("No se pudo leer el video.")
				return
			}
			if data != nil {
				if len(data) > maxVideoBytes {
					fail("El video pesa más de 40 MB: recórtalo o bájale la calidad.")
					return
				}
				ext := videoExt(data)
				if ext == "" {
					fail("El video debe ser MP4 o WebM.")
					return
				}
				rel := fmt.Sprintf("%s/a/video-%s.%s", t.UUID, media.Hash(data)[:16], ext)
				if err := h.Media.WriteRaw(rel, data); err != nil {
					fail("No se pudo guardar el video: " + err.Error())
					return
				}
				models.DB().Create(&models.Asset{TenantID: t.ID, Kind: "video", Path: rel, ContentHash: media.Hash(data), Bytes: int64(len(data))})
				b.VideoURL = "/media/" + rel
			}
		}
		// Diseño del banner de texto.
		if b.Kind == "text" && !pos {
			st, msg := h.readSlideStyle(r, f, b.Style, t)
			if msg != "" {
				fail(msg)
				return
			}
			b.Style = st
		} else if !pos {
			b.Style = nil
		}
		switch {
		case pos:
			// el archivo lo manda la caja (puede estar por llegar)
		case b.Kind == "image":
			b.VideoURL = ""
			if b.URL == "" {
				fail("Sube la imagen de la diapositiva.")
				return
			}
		case b.Kind == "video":
			b.MobileURL = ""
			if b.VideoURL == "" {
				fail("Sube el video (MP4 o WebM).")
				return
			}
		case b.Kind == "text":
			b.URL, b.MobileURL, b.VideoURL = "", "", ""
			if b.Title == "" {
				fail("Un banner de texto necesita al menos el título.")
				return
			}
		}
		apply = func(c *storecfg.Config) {
			if pos {
				// Por su id de la caja (una sincronización pudo moverla) y sólo lo de la
				// web: lo demás pudo cambiar en la caja mientras se editaba.
				for i := range c.Banners.Hero {
					cur := &c.Banners.Hero[i]
					if cur.FromPOS() && cur.SourceID == b.SourceID {
						cur.Title, cur.Subtitle, cur.CTA, cur.Link, cur.Alt, cur.Off = b.Title, b.Subtitle, b.CTA, b.Link, b.Alt, b.Off
						if cur.SourceHash == b.SourceHash && img != "" {
							cur.URL, cur.OrigURL, cur.Crop = b.URL, b.OrigURL, b.Crop
						}
					}
				}
				return
			}
			if editing {
				if idx < len(c.Banners.Hero) {
					c.Banners.Hero[idx] = b
				}
				return
			}
			c.Banners.Hero = append(c.Banners.Hero, b)
			s := h.heroSection(c) // que el carrusel se vea aunque el inicio no lo tuviera
			s.Enabled = true
		}
	default:
		fail("Acción desconocida.")
		return
	}
	if err := updateConfig(models.DB(), t, apply); err != nil {
		fail("No se pudo guardar: " + err.Error())
		return
	}
	h.touch(t.ID)
	redirect(w, r, back+"?aviso=guardado")
}
