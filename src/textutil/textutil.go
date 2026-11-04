// Package textutil: slugs, normalización para búsqueda y un markdown mínimo seguro.
package textutil

import (
	"html"
	"html/template"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Fold quita acentos y pasa a minúsculas: "Cómputo e Impresión" → "computo e impresion".
// La ñ se conserva como n (es lo que teclea quien busca sin acentos).
func Fold(s string) string {
	t := norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	b.Grow(len(t))
	for _, r := range t {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify arma un segmento de URL legible: "Papel Bond Carta 500 h." → "papel-bond-carta-500-h".
func Slugify(s string, max int) string {
	out := strings.Trim(nonSlug.ReplaceAllString(Fold(s), "-"), "-")
	if max > 0 && len(out) > max {
		out = strings.TrimRight(out[:max], "-")
	}
	if out == "" {
		out = "item"
	}
	return out
}

var reservedSlugs = map[string]bool{
	"www": true, "api": true, "ingest": true, "admin": true, "panel": true, "static": true,
	"media": true, "assets": true, "tienda": true, "tiendas": true, "mail": true, "soporte": true,
	"citas": true, "facturacion": true, "status": true, "app": true, "cdn": true, "editor": true,
	"nestor": true, "demo-admin": true, "pos": true, "login": true,
}

var slugRe = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// ValidStoreSlug aplica las mismas reglas que el slug de la agenda en Fact
// (nc_agenda_slug.go): 3–40, minúsculas, dígitos y guiones sueltos. Aquí el slug es
// un SUBDOMINIO, así que además se reservan los subdominios propios de Nestor.
func ValidStoreSlug(s string) bool {
	return len(s) >= 3 && len(s) <= 40 && slugRe.MatchString(s) && !reservedSlugs[s]
}

// SearchTerms parte la búsqueda del comprador en términos normalizados.
func SearchTerms(q string) []string {
	var out []string
	for _, f := range strings.Fields(Fold(q)) {
		f = strings.Trim(f, ".,;:¿?¡!\"'()[]")
		if f != "" && len(out) < 8 {
			out = append(out, f)
		}
	}
	return out
}

// Excerpt corta un texto a n runas en frontera de palabra.
func Excerpt(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:") + "…"
}

var (
	reBold   = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reItalic = regexp.MustCompile(`\*([^*]+)\*`)
	reLink   = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+|/[^)\s]*)\)`)
)

// MiniMarkdown convierte el texto del comercio (políticas, bloques de texto) a HTML
// SEGURO: primero escapa TODO y después aplica un puñado de marcas (párrafos, listas,
// **negritas**, *itálicas*, [ligas](https://…)). Las ligas sólo aceptan http(s) o
// rutas propias: un `javascript:` nunca llega al href.
func MiniMarkdown(src string) template.HTML {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	var out strings.Builder
	inList := false
	closeList := func() {
		if inList {
			out.WriteString("</ul>")
			inList = false
		}
	}
	inline := func(s string) string {
		s = html.EscapeString(s)
		s = reLink.ReplaceAllStringFunc(s, func(m string) string {
			sm := reLink.FindStringSubmatch(m)
			return `<a href="` + sm[2] + `" rel="noopener">` + sm[1] + `</a>`
		})
		s = reBold.ReplaceAllString(s, "<strong>$1</strong>")
		s = reItalic.ReplaceAllString(s, "<em>$1</em>")
		return s
	}
	for _, block := range strings.Split(src, "\n\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) == 1 && lines[0] == "" {
			continue
		}
		para := []string{}
		for _, ln := range lines {
			t := strings.TrimSpace(ln)
			switch {
			case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* "):
				if len(para) > 0 {
					out.WriteString("<p>" + strings.Join(para, "<br>") + "</p>")
					para = nil
				}
				if !inList {
					out.WriteString("<ul>")
					inList = true
				}
				out.WriteString("<li>" + inline(t[2:]) + "</li>")
			case strings.HasPrefix(t, "## "):
				closeList()
				out.WriteString("<h3>" + inline(t[3:]) + "</h3>")
			case strings.HasPrefix(t, "# "):
				closeList()
				out.WriteString("<h2>" + inline(t[2:]) + "</h2>")
			default:
				closeList()
				para = append(para, inline(t))
			}
		}
		closeList()
		if len(para) > 0 {
			out.WriteString("<p>" + strings.Join(para, "<br>") + "</p>")
		}
	}
	return template.HTML(out.String()) // #nosec: todo pasó por html.EscapeString
}
