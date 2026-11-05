package theme

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"strings"
	"time"

	"nestorpos_store/src/money"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/textutil"
	"nestorpos_store/src/web"
)

// Funcs: funciones disponibles en las plantillas. Lo que produce HTML/URL pasa por
// validación aquí: el comercio escribe textos y ligas en el editor y nada de eso
// debe poder salir como script.
var cssIDRe = regexp.MustCompile(`[^A-Za-z0-9_-]`)

func Funcs() template.FuncMap {
	return template.FuncMap{
		"money":            money.Format,
		"icon":             Icon,
		"slideCSS":         SlideCSS,
		"slideClass":       SlideClass,
		"slideIcon":        SlideIcon,
		"slideFonts":       SlideFontHrefs,
		"footerExtraPages": FooterExtraPages,
		"cssid":            func(s string) string { return cssIDRe.ReplaceAllString(s, "") },
		"list":             func(v ...string) []string { return v },
		"fblockName":       func(t string) string { n, _, _, _ := storecfg.FooterBlockType(t); return n },
		"txt":              storecfg.Txt,
		"pblockName":       func(t string) string { n, _, _, _ := storecfg.ProductBlockType(t); return n },
		"hitemName":        func(t string) string { n, _, _, _, _ := storecfg.HeaderItemType(t); return n },
		"sectionName": func(t string) string {
			if st := SectionTypeByID(t); st != nil {
				return st.Name
			}
			return t
		},
		"md":      textutil.MiniMarkdown,
		"excerpt": textutil.Excerpt,
		"jsonld": func(v any) template.JS {
			b, _ := json.Marshal(v) // json.Marshal escapa <, > y & dentro de strings
			return template.JS(b)   // #nosec
		},
		"setting":  setting,
		"settingS": func(s storecfg.Section, k, def string) string { return fmt.Sprint(setting(s, k, def)) },
		"settingI": settingInt,
		"settingB": func(s storecfg.Section, k string, def bool) bool {
			v, ok := setting(s, k, def).(bool)
			return ok && v || (!ok && def)
		},
		"add":       func(a, b int) int { return a + b },
		"sub":       func(a, b int) int { return a - b },
		"mul":       func(a, b int) int { return a * b },
		"seq":       seq,
		"dict":      dict,
		"safeURL":   SafeURL,
		"waLink":    WhatsAppLink,
		"telLink":   func(p string) template.URL { return template.URL("tel:" + digits(p)) }, // #nosec: sólo dígitos
		"lower":     strings.ToLower,
		"upper":     strings.ToUpper,
		"hasPrefix": strings.HasPrefix,
		"hasSuffix": strings.HasSuffix,
		"contains":  strings.Contains,
		"year":      func() int { return time.Now().Year() },
		"pageURL":   pageURL,
		"qty":       money.FormatQty,
		"len0":      func(n int) bool { return n == 0 },
		"initials":  initials,
		"join":      strings.Join,
		"pct":       func(n int) string { return fmt.Sprintf("-%d%%", n) },
		"v":         web.Version,
	}
}

func setting(s storecfg.Section, key string, def any) any {
	if s.Settings == nil {
		return def
	}
	v, ok := s.Settings[key]
	if !ok || v == nil || v == "" {
		return def
	}
	return v
}

func settingInt(s storecfg.Section, key string, def int) int {
	switch v := setting(s, key, def).(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		var n int
		if _, err := fmt.Sscan(v, &n); err == nil {
			return n
		}
	}
	return def
}

func seq(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func dict(kv ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[fmt.Sprint(kv[i])] = kv[i+1]
	}
	return m
}

// SafeURL acepta sólo http(s), rutas propias, mailto: y tel:. Una liga `javascript:`
// que el comercio pegara en un banner sale como "#".
func SafeURL(raw string) template.URL {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "#"
	}
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return template.URL(s) // #nosec
	}
	u, err := url.Parse(s)
	if err != nil {
		return "#"
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto", "tel":
		return template.URL(u.String()) // #nosec
	}
	return "#"
}

var nonDigits = regexp.MustCompile(`\D`)

func digits(s string) string { return nonDigits.ReplaceAllString(s, "") }

// WhatsAppLink arma la liga wa.me. Un número mexicano de 10 dígitos se completa con
// 52 (el formato que espera WhatsApp).
func WhatsAppLink(phone, text string) template.URL {
	d := digits(phone)
	if len(d) == 10 {
		d = "52" + d
	}
	if d == "" {
		return "#"
	}
	u := "https://wa.me/" + d
	if text != "" {
		u += "?text=" + url.QueryEscape(text)
	}
	return template.URL(u) // #nosec: dígitos + texto escapado
}

// pageURL conserva los filtros de la consulta al cambiar de página.
func pageURL(path string, rawQuery string, page int) template.URL {
	q, _ := url.ParseQuery(rawQuery)
	if page <= 1 {
		q.Del("page")
	} else {
		q.Set("page", fmt.Sprint(page))
	}
	if enc := q.Encode(); enc != "" {
		return template.URL(path + "?" + enc) // #nosec: ParseQuery/Encode escapan
	}
	return template.URL(path) // #nosec
}

func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		r := []rune(w)
		if len(r) > 0 && len(out) < 2 {
			out = append(out, r[0])
		}
	}
	return strings.ToUpper(string(out))
}
