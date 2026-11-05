package theme

import (
	"fmt"
	"html/template"
	"regexp"
	"strings"

	"nestorpos_store/src/storecfg"
)

// Diseño de los banners de texto del carrusel. Una sola función arma el CSS para
// la tienda y para la vista previa del gestor: lo que se ve allá es lo que sale aquí.

// Fuentes de exhibición para banners (además de las de la tienda, theme.Fonts).
func init() {
	for k, f := range map[string]Font{
		"montserrat": {Label: "Montserrat", Body: "Montserrat, system-ui, sans-serif", Heading: "Montserrat, system-ui, sans-serif", Google: "family=Montserrat:wght@400;500;700;900"},
		"bebas":      {Label: "Bebas Neue (condensada)", Body: "'Bebas Neue', Impact, sans-serif", Heading: "'Bebas Neue', Impact, sans-serif", Google: "family=Bebas+Neue", Display: true},
		"oswald":     {Label: "Oswald", Body: "Oswald, system-ui, sans-serif", Heading: "Oswald, system-ui, sans-serif", Google: "family=Oswald:wght@500;700", Display: true},
		"baloo":      {Label: "Baloo 2", Body: "'Baloo 2', system-ui, sans-serif", Heading: "'Baloo 2', system-ui, sans-serif", Google: "family=Baloo+2:wght@400;500;700;800"},
		"pacifico":   {Label: "Pacifico (manuscrita)", Body: "Pacifico, cursive", Heading: "Pacifico, cursive", Google: "family=Pacifico", Display: true},
		"lobster":    {Label: "Lobster (manuscrita)", Body: "Lobster, cursive", Heading: "Lobster, cursive", Google: "family=Lobster", Display: true},
	} {
		if _, ok := Fonts[k]; !ok {
			Fonts[k] = f
		}
	}
}

// SlideIcons — íconos decorativos que se pueden poner en un banner de texto.
var SlideIcons = []string{"bag", "gift", "star", "tag", "percent", "candy", "cookie", "heart", "truck", "sparkles", "cup", "apple"}

var reMediaURL = regexp.MustCompile(`^/media/[A-Za-z0-9_./-]+\.(?:jpg|jpeg|png|webp)$`)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// SlideCSS — el estilo en línea de un banner de texto (fondo, texto, fuente y
// colores del botón). Sólo valores validados: colores #hex, rutas /media y
// fuentes de la tabla.
func SlideCSS(b storecfg.Image) template.CSS {
	st := b.Style
	if st == nil {
		return ""
	}
	var parts []string
	c1, c2 := st.Color1, st.Color2
	switch st.Bg {
	case "color":
		if ValidColor(c1) {
			parts = append(parts, "background:"+c1)
		}
	case "gradient":
		if ValidColor(c1) && ValidColor(c2) {
			parts = append(parts, fmt.Sprintf("background:linear-gradient(%ddeg,%s,%s)", clampInt(st.Angle, 0, 360), c1, c2))
		}
	case "image":
		if reMediaURL.MatchString(st.Image) {
			o := float64(clampInt(st.Overlay, 0, 80)) / 100
			parts = append(parts, fmt.Sprintf("background:linear-gradient(rgba(0,0,0,%.2f),rgba(0,0,0,%.2f)),url('%s') center/cover no-repeat", o, o, st.Image))
		}
	}
	if ValidColor(st.Text) {
		parts = append(parts, "color:"+st.Text)
	}
	if f, ok := Fonts[st.Font]; ok {
		parts = append(parts, "--st-font:"+f.Heading)
	}
	if ValidColor(st.BtnBg) {
		parts = append(parts, "--st-btn-bg:"+st.BtnBg, "--st-btn-fg:"+firstColor(st.BtnFg, inkFor(st.BtnBg)))
	}
	return template.CSS(strings.Join(parts, ";")) // #nosec: valores validados arriba
}

func firstColor(c, def string) string {
	if ValidColor(c) {
		return c
	}
	return def
}

// SlideClass — tamaño, alineación y posición del texto.
func SlideClass(b storecfg.Image) string {
	st := b.Style
	if st == nil {
		return ""
	}
	pick := func(v string, ok []string, def string) string {
		for _, o := range ok {
			if v == o {
				return v
			}
		}
		return def
	}
	return "st-size-" + pick(st.Size, []string{"s", "m", "l", "xl"}, "m") +
		" st-al-" + pick(st.Align, []string{"left", "center", "right"}, "left") +
		" st-va-" + pick(st.VAlign, []string{"top", "middle", "bottom"}, "middle")
}

// SlideIcon — el ícono decorativo ("" = bolsa, como siempre; "none" = ninguno).
func SlideIcon(b storecfg.Image) string {
	if b.Style == nil || b.Style.Icon == "" {
		return "bag"
	}
	for _, k := range SlideIcons {
		if k == b.Style.Icon {
			return k
		}
	}
	return ""
}

// FooterExtraPages — páginas marcadas «en el pie» que ninguna columna del pie ya
// enlaza (las columnas por omisión traen las páginas de fábrica).
func FooterExtraPages(cfg *storecfg.Config) []storecfg.Page {
	linked := map[string]bool{}
	for _, col := range cfg.Footer.Columns {
		for _, l := range col.Links {
			linked[l.URL] = true
		}
	}
	var out []storecfg.Page
	for _, p := range cfg.Pages {
		if p.InFooter && !linked["/pagina/"+p.Slug] {
			out = append(out, p)
		}
	}
	return out
}

// SlideFontHrefs — hojas de Google Fonts que piden los banners de texto (sin la de
// la tienda, que ya se carga).
func SlideFontHrefs(cfg *storecfg.Config, base string) []string {
	seen := map[string]bool{}
	var out []string
	for _, b := range cfg.Banners.Hero {
		if b.Kind != "text" || b.Style == nil {
			continue
		}
		f, ok := Fonts[b.Style.Font]
		if !ok || seen[b.Style.Font] || b.Style.Font == base {
			continue
		}
		seen[b.Style.Font] = true
		out = append(out, "https://fonts.googleapis.com/css2?"+f.Google+"&display=swap")
	}
	return out
}
