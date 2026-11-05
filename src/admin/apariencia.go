package admin

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/theme"
)

// Apariencia — colores de la marca (como en npos › /settings/business: color
// primario y secundario) y el estilo del encabezado.
//
//	Primario    botones, íconos, precios y enlaces
//	Secundario  pie de página, ofertas y etiquetas
//	Encabezado  de la plantilla | blanco | gris claro | color primario

var headerStyles = []struct{ Key, Label, Help string }{
	{"", "Como la plantilla", "El que trae la plantilla elegida."},
	{"white", "Blanco", "Encabezado blanco y barra de navegación gris muy claro."},
	{"gray", "Gris claro", "Encabezado gris suave y barra de navegación blanca."},
	{"primary", "Color primario", "Encabezado del color de tu marca."},
}

type fontPick struct{ Key, Label string }

// fontPicks — tarjetas del selector de fuente con su vista previa: una sola hoja
// de Google Fonts para todas y una clase por fuente (font-family no pasa por un
// atributo style: html/template lo cambiaría por ZgotmplZ).
func fontPicks() (picks []fontPick, href string, css template.CSS) {
	var fams []string
	var b strings.Builder
	for _, k := range theme.StoreFontKeys() {
		f := theme.Fonts[k]
		picks = append(picks, fontPick{k, f.Label})
		fams = append(fams, f.Google)
		fmt.Fprintf(&b, ".fp-%s .fp__t{font-family:%s}.fp-%s .fp__b{font-family:%s}", k, f.Heading, k, f.Body)
	}
	return picks, "https://fonts.googleapis.com/css2?" + strings.Join(fams, "&") + "&display=swap", template.CSS(b.String()) // #nosec: tabla interna
}

func (h *Handler) apariencia(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Apariencia", SecApariencia)
	h.renderApariencia(w, v)
}

func (h *Handler) renderApariencia(w http.ResponseWriter, v *view) {
	t := v.Tenant
	cfg := storecfg.ForTenant(t, false)
	var th *theme.Theme
	if h.Themes != nil {
		th = h.Themes.Get(cfg.Theme)
	}
	if len(v.Form) == 0 {
		prim, sec := cfg.Brand.Primary, cfg.Brand.Accent
		if th != nil {
			tk := theme.Effective(th, cfg, t.BrandPrimary, t.BrandSecondary)
			prim, sec = tk.Primary, tk.Accent
		}
		v.Form.Set("primario", prim)
		v.Form.Set("secundario", sec)
		v.Form.Set("encabezado", cfg.Brand.HeaderStyle)
		v.Form.Set("fuente", cfg.Brand.Font)
		if cfg.Brand.UsePOSColors {
			v.Form.Set("pos", "1")
		}
	}
	v.Data["estilos"] = headerStyles
	v.Data["fuentes"], v.Data["fuentesHref"], v.Data["fuentesCSS"] = fontPicks()
	if th != nil {
		if f, ok := theme.Fonts[th.Tokens.Font]; ok {
			v.Data["fuentePlantilla"], v.Data["fuentePlantillaKey"] = f.Label, th.Tokens.Font
		}
	}
	v.Data["hayPOS"] = theme.ValidColor(t.BrandPrimary)
	v.Data["posPrimario"], v.Data["posSecundario"] = t.BrandPrimary, t.BrandSecondary
	if th != nil {
		v.Data["plantilla"] = th.Name
	}
	render(w, tApariencia, v)
}

func (h *Handler) aparienciaPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Apariencia", SecApariencia)
	t := v.Tenant
	f := r.PostForm
	acc := f.Get("accion")
	prim, sec := strings.TrimSpace(f.Get("primario")), strings.TrimSpace(f.Get("secundario"))
	style := f.Get("encabezado")
	usePOS := f.Get("pos") == "1"
	font := f.Get("fuente")
	if acc != "restablecer" {
		if !theme.ValidColor(prim) || !theme.ValidColor(sec) {
			v.Error, v.Form = "Los colores van en formato #RRGGBB.", f
			h.renderApariencia(w, v)
			return
		}
		ok := false
		for _, s := range headerStyles {
			ok = ok || s.Key == style
		}
		if !ok {
			v.Error, v.Form = "Estilo de encabezado inválido.", f
			h.renderApariencia(w, v)
			return
		}
		if font != "" && !theme.IsStoreFont(font) {
			v.Error, v.Form = "Fuente inválida.", f
			h.renderApariencia(w, v)
			return
		}
	}
	// Un color igual al de la plantilla (o al de la caja) se guarda vacío: así
	// sigue a la plantilla si después se cambia.
	base := storecfg.ForTenant(t, false)
	base.Brand.Primary, base.Brand.Accent = "", ""
	base.Brand.UsePOSColors = usePOS
	var def theme.Tokens
	if h.Themes != nil {
		def = theme.Effective(h.Themes.Get(base.Theme), base, t.BrandPrimary, t.BrandSecondary)
	}
	err := updateConfig(models.DB(), t, func(c *storecfg.Config) {
		if acc == "restablecer" {
			c.Brand.Primary, c.Brand.Accent, c.Brand.HeaderStyle, c.Brand.UsePOSColors, c.Brand.Font = "", "", "", false, ""
			return
		}
		c.Brand.UsePOSColors = usePOS
		c.Brand.Primary, c.Brand.Accent = "", ""
		if !strings.EqualFold(prim, def.Primary) {
			c.Brand.Primary = strings.ToLower(prim)
		}
		if !strings.EqualFold(sec, def.Accent) {
			c.Brand.Accent = strings.ToLower(sec)
		}
		c.Brand.HeaderStyle = style
		c.Brand.Font = font
	})
	if err != nil {
		v.Error, v.Form = "No se pudo guardar: "+err.Error(), f
		h.renderApariencia(w, v)
		return
	}
	h.touch(t.ID)
	redirect(w, r, "/admin/apariencia?aviso=guardado")
}
