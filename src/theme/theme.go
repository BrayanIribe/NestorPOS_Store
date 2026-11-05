// Package theme: plantillas de la tienda.
//
// Una plantilla = theme.json (tokens de diseño + variantes de encabezado/tarjeta/pie
// + el inicio por omisión) + theme.css + overrides.html opcional. Todas comparten la
// misma biblioteca de secciones y páginas (templates/), así que una sección nueva
// aparece en las cuatro plantillas a la vez. El comercio nunca toca código: sólo
// ajustes (JSON) que el editor valida.
package theme

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"math"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"nestorpos_store/src/storecfg"
)

type Tokens struct {
	Primary  string `json:"primary"`
	Accent   string `json:"accent"`
	Bg       string `json:"bg"`
	Surface  string `json:"surface"`
	Text     string `json:"text"`
	Muted    string `json:"muted"`
	Border   string `json:"border"`
	HeaderBg string `json:"header_bg"`
	HeaderFg string `json:"header_fg"`
	NavBg    string `json:"nav_bg"`
	NavFg    string `json:"nav_fg"`
	BarBg    string `json:"bar_bg"` // franja de anuncios (vacío = color del texto)
	BarFg    string `json:"bar_fg"`
	Font     string `json:"font"`
	Radius   string `json:"radius"` // round | soft | square
}

type Theme struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	BestFor     []string           `json:"best_for"`
	Presets     []string           `json:"presets"` // nc_ui_presets de Fact que la sugieren
	Header      string             `json:"header"`  // mega | centered | compact | simple
	Card        string             `json:"card"`    // dense | elegant | quick | list
	Footer      string             `json:"footer"`  // columns | minimal
	Tokens      Tokens             `json:"tokens"`
	Home        []storecfg.Section `json:"home"`
	Preview     string             `json:"preview"`
	tmpl        *template.Template
}

type Registry struct {
	themes map[string]*Theme
	order  []string
}

// Load lee todas las plantillas del FS embebido y compila un juego de templates por
// plantilla: base compartida + overrides de la plantilla. Un error aquí es de
// compilación del binario, no del comercio: se aborta el arranque.
func Load(fsys fs.FS) (*Registry, error) {
	r := &Registry{themes: map[string]*Theme{}}
	base := template.New("base").Funcs(Funcs())
	base, err := base.ParseFS(fsys, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("templates base: %w", err)
	}
	dirs, err := fs.ReadDir(fsys, "themes")
	if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		raw, err := fs.ReadFile(fsys, path.Join("themes", d.Name(), "theme.json"))
		if err != nil {
			return nil, fmt.Errorf("plantilla %s: %w", d.Name(), err)
		}
		var t Theme
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, fmt.Errorf("plantilla %s: theme.json: %w", d.Name(), err)
		}
		t.ID = d.Name()
		clone, err := base.Clone()
		if err != nil {
			return nil, err
		}
		if ov, err := fs.ReadFile(fsys, path.Join("themes", d.Name(), "overrides.html")); err == nil {
			if _, err := clone.New("overrides").Parse(string(ov)); err != nil {
				return nil, fmt.Errorf("plantilla %s: overrides.html: %w", d.Name(), err)
			}
		}
		t.tmpl = clone
		for i := range t.Home {
			if t.Home[i].ID == "" {
				t.Home[i].ID = fmt.Sprintf("%s-%d", t.Home[i].Type, i+1)
			}
			if t.Home[i].Settings == nil {
				t.Home[i].Settings = map[string]any{}
			}
		}
		r.themes[t.ID] = &t
		r.order = append(r.order, t.ID)
	}
	if len(r.themes) == 0 {
		return nil, fmt.Errorf("no hay plantillas en themes/")
	}
	rank := map[string]int{"mercado": 1, "fresco": 2, "boutique": 3, "esencial": 4}
	sort.Slice(r.order, func(i, j int) bool { return rank[r.order[i]] < rank[r.order[j]] })
	return r, nil
}

// Get devuelve la plantilla o la de omisión.
func (r *Registry) Get(id string) *Theme {
	if t, ok := r.themes[id]; ok {
		return t
	}
	if t, ok := r.themes[storecfg.DefaultTheme]; ok {
		return t
	}
	return r.themes[r.order[0]]
}

func (r *Registry) List() []*Theme {
	out := make([]*Theme, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.themes[id])
	}
	return out
}

// ForPreset sugiere plantilla para un perfil de UI de Fact (nc_ui_presets:
// generico, abarrotes, carniceria, restaurante, farmacia, ferreteria, clinica,
// boutique). Es la razón de que el asistente llegue con la plantilla correcta ya
// elegida.
func (r *Registry) ForPreset(preset string) string {
	preset = strings.ToLower(strings.TrimSpace(preset))
	for _, id := range r.order {
		for _, p := range r.themes[id].Presets {
			if p == preset {
				return id
			}
		}
	}
	return storecfg.DefaultTheme
}

func (t *Theme) Render(w io.Writer, page string, data any) error {
	return t.tmpl.ExecuteTemplate(w, page, data)
}

// ---- Tokens efectivos ----

type Font struct {
	Label   string `json:"label"`
	Body    string `json:"body"`
	Heading string `json:"heading"`
	Google  string `json:"-"`
	Display bool   `json:"-"` // sólo para títulos de banners; no sirve para leer una tienda entera
}

// Fonts: pares tipográficos curados. El comercio elige uno; nunca escribe una
// familia a mano (así no hay fuentes rotas ni CSS inyectado).
var Fonts = map[string]Font{
	"titillium": {Label: "Titillium Web", Body: "'Titillium Web', system-ui, sans-serif", Heading: "'Titillium Web', system-ui, sans-serif", Google: "family=Titillium+Web:wght@400;600;700"},
	"inter":     {Label: "Inter", Body: "Inter, system-ui, sans-serif", Heading: "Inter, system-ui, sans-serif", Google: "family=Inter:wght@400;500;600;700"},
	"playfair":  {Label: "Playfair Display + Inter", Body: "Inter, system-ui, sans-serif", Heading: "'Playfair Display', Georgia, serif", Google: "family=Inter:wght@400;500;600&family=Playfair+Display:wght@500;600;700"},
	"nunito":    {Label: "Nunito", Body: "Nunito, system-ui, sans-serif", Heading: "Nunito, system-ui, sans-serif", Google: "family=Nunito:wght@400;600;700;800"},
	"dmsans":    {Label: "DM Sans", Body: "'DM Sans', system-ui, sans-serif", Heading: "'DM Sans', system-ui, sans-serif", Google: "family=DM+Sans:wght@400;500;700"},
	"poppins":   {Label: "Poppins", Body: "Poppins, system-ui, sans-serif", Heading: "Poppins, system-ui, sans-serif", Google: "family=Poppins:wght@400;500;600;700"},
	"lato":      {Label: "Lato", Body: "Lato, system-ui, sans-serif", Heading: "Lato, system-ui, sans-serif", Google: "family=Lato:wght@400;700;900"},
	"roboto":    {Label: "Roboto", Body: "Roboto, system-ui, sans-serif", Heading: "Roboto, system-ui, sans-serif", Google: "family=Roboto:wght@400;500;700"},
	"opensans":  {Label: "Open Sans", Body: "'Open Sans', system-ui, sans-serif", Heading: "'Open Sans', system-ui, sans-serif", Google: "family=Open+Sans:wght@400;600;700"},
	"rubik":     {Label: "Rubik", Body: "Rubik, system-ui, sans-serif", Heading: "Rubik, system-ui, sans-serif", Google: "family=Rubik:wght@400;500;600;700"},
	"worksans":  {Label: "Work Sans", Body: "'Work Sans', system-ui, sans-serif", Heading: "'Work Sans', system-ui, sans-serif", Google: "family=Work+Sans:wght@400;500;600;700"},
	"manrope":   {Label: "Manrope", Body: "Manrope, system-ui, sans-serif", Heading: "Manrope, system-ui, sans-serif", Google: "family=Manrope:wght@400;500;600;700;800"},
	"quicksand": {Label: "Quicksand", Body: "Quicksand, system-ui, sans-serif", Heading: "Quicksand, system-ui, sans-serif", Google: "family=Quicksand:wght@400;500;600;700"},
	"lora":      {Label: "Lora + Lato", Body: "Lato, system-ui, sans-serif", Heading: "Lora, Georgia, serif", Google: "family=Lato:wght@400;700&family=Lora:wght@500;600;700"},
}

// StoreFontKeys: las que el comercio puede elegir para TODA la tienda (sin las de
// exhibición), en un orden pensado: primero las de uso general.
func StoreFontKeys() []string {
	order := []string{"inter", "titillium", "dmsans", "poppins", "nunito", "montserrat", "lato", "roboto", "opensans",
		"rubik", "worksans", "manrope", "quicksand", "baloo", "playfair", "lora"}
	out := make([]string, 0, len(order))
	seen := map[string]bool{}
	for _, k := range order {
		if f, ok := Fonts[k]; ok && !f.Display {
			out, seen[k] = append(out, k), true
		}
	}
	for _, k := range FontKeys() { // alguna nueva que no esté en la lista
		if !seen[k] && !Fonts[k].Display {
			out = append(out, k)
		}
	}
	return out
}

// IsStoreFont: clave válida para la fuente de la tienda.
func IsStoreFont(k string) bool { f, ok := Fonts[k]; return ok && !f.Display }

func FontKeys() []string {
	keys := make([]string, 0, len(Fonts))
	for k := range Fonts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var hexColor = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// ValidColor: sólo #rgb / #rrggbb. Cualquier otra cosa (incluido un `;}` que
// cerrara la regla) se descarta.
func ValidColor(c string) bool { return hexColor.MatchString(strings.TrimSpace(c)) }

// Effective combina la plantilla con la marca del comercio y, si así lo pidió, con
// los colores que manda el POS.
func Effective(t *Theme, cfg *storecfg.Config, posPrimary, posSecondary string) Tokens {
	tk := t.Tokens
	if cfg.Brand.UsePOSColors {
		if ValidColor(posPrimary) {
			tk.Primary = posPrimary
		}
		if ValidColor(posSecondary) && !isNearWhite(posSecondary) {
			tk.Accent = posSecondary
		}
	}
	if ValidColor(cfg.Brand.Primary) {
		tk.Primary = cfg.Brand.Primary
	}
	if ValidColor(cfg.Brand.Accent) {
		tk.Accent = cfg.Brand.Accent
	}
	if IsStoreFont(cfg.Brand.Font) {
		tk.Font = cfg.Brand.Font
	}
	if cfg.Brand.Radius == "round" || cfg.Brand.Radius == "soft" || cfg.Brand.Radius == "square" {
		tk.Radius = cfg.Brand.Radius
	}
	// Encabezados que siguen al color primario cuando la plantilla lo pide con "primary".
	if tk.HeaderBg == "primary" {
		tk.HeaderBg = tk.Primary
	}
	if tk.NavBg == "primary" {
		tk.NavBg = tk.Primary
	}
	// Estilo de encabezado elegido por el comercio: gana sobre la plantilla y no
	// toca los colores de marca (botones, precios y ofertas siguen igual).
	switch cfg.Brand.HeaderStyle {
	case "white":
		tk.HeaderBg, tk.HeaderFg, tk.NavBg, tk.NavFg, tk.BarBg, tk.BarFg = "#ffffff", "#1f2937", "#f4f5f7", "#374151", "#eceef1", "#4b5563"
	case "gray":
		tk.HeaderBg, tk.HeaderFg, tk.NavBg, tk.NavFg, tk.BarBg, tk.BarFg = "#f3f4f6", "#1f2937", "#ffffff", "#374151", "#e5e7eb", "#374151"
	case "primary":
		tk.HeaderBg, tk.HeaderFg, tk.NavBg, tk.NavFg = tk.Primary, "", mix(tk.Primary, "#ffffff", 0.9), tk.Primary
	}
	// Colores puestos en el editor visual: ganan sobre el estilo.
	if h := cfg.Header; ValidColor(h.Bg) {
		tk.HeaderBg, tk.NavBg = h.Bg, h.Bg
		tk.HeaderFg, tk.NavFg = "", ""
		if ValidColor(h.Fg) {
			tk.HeaderFg, tk.NavFg = h.Fg, h.Fg
		}
	} else if ValidColor(h.Fg) {
		tk.HeaderFg, tk.NavFg = h.Fg, h.Fg
	}
	if ValidColor(cfg.Header.BarBg) {
		tk.BarBg, tk.BarFg = cfg.Header.BarBg, ""
	}
	if ValidColor(cfg.Header.BarFg) {
		tk.BarFg = cfg.Header.BarFg
	}
	return tk
}

// CSSVars genera las variables :root. Todos los valores pasan por ValidColor o salen
// de tablas internas, así que el resultado es seguro como template.CSS.
func CSSVars(tk Tokens) template.CSS {
	col := func(c, def string) string {
		if ValidColor(c) {
			return c
		}
		return def
	}
	f, ok := Fonts[tk.Font]
	if !ok {
		f = Fonts["inter"]
	}
	radius := map[string][2]string{"round": {"18px", "999px"}, "soft": {"10px", "8px"}, "square": {"2px", "2px"}}[tk.Radius]
	if radius[0] == "" {
		radius = [2]string{"12px", "999px"}
	}
	primary := col(tk.Primary, "#1f3b8f")
	accent := col(tk.Accent, "#e4002b")
	headerBg := col(tk.HeaderBg, "#ffffff")
	navBg := col(tk.NavBg, "#ffffff")
	var b strings.Builder
	fmt.Fprintf(&b, ":root{--c-primary:%s;--c-primary-ink:%s;--c-primary-soft:%s;", primary, inkFor(primary), mix(primary, "#ffffff", 0.9))
	fmt.Fprintf(&b, "--c-accent:%s;--c-accent-ink:%s;", accent, inkFor(accent))
	fmt.Fprintf(&b, "--c-bg:%s;--c-surface:%s;--c-text:%s;--c-muted:%s;--c-border:%s;",
		col(tk.Bg, "#ffffff"), col(tk.Surface, "#f4f6fa"), col(tk.Text, "#1b2230"), col(tk.Muted, "#6b7280"), col(tk.Border, "#e3e7ef"))
	fmt.Fprintf(&b, "--c-header-bg:%s;--c-header-fg:%s;--c-nav-bg:%s;--c-nav-fg:%s;",
		headerBg, col(tk.HeaderFg, inkFor(headerBg)), navBg, col(tk.NavFg, inkFor(navBg)))
	barBg := col(tk.BarBg, col(tk.Text, "#1b2230"))
	fmt.Fprintf(&b, "--c-bar-bg:%s;--c-bar-fg:%s;", barBg, col(tk.BarFg, inkFor(barBg)))
	fmt.Fprintf(&b, "--font-body:%s;--font-heading:%s;--radius:%s;--radius-pill:%s;}", f.Body, f.Heading, radius[0], radius[1])
	return template.CSS(b.String()) // #nosec: valores validados arriba
}

// FontHref: URL de Google Fonts para el par elegido.
func FontHref(tk Tokens) string {
	f, ok := Fonts[tk.Font]
	if !ok {
		f = Fonts["inter"]
	}
	return "https://fonts.googleapis.com/css2?" + f.Google + "&display=swap"
}

func parseHex(c string) (r, g, b float64) {
	c = strings.TrimPrefix(strings.TrimSpace(c), "#")
	if len(c) == 3 {
		c = string([]byte{c[0], c[0], c[1], c[1], c[2], c[2]})
	}
	if len(c) != 6 {
		return 0, 0, 0
	}
	v, _ := strconv.ParseUint(c, 16, 32)
	return float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)
}

func luminance(c string) float64 {
	r, g, b := parseHex(c)
	lin := func(x float64) float64 {
		x /= 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// inkFor: texto blanco u oscuro según el contraste con el fondo (WCAG).
func inkFor(bg string) string {
	l := luminance(bg)
	if (1.05)/(l+0.05) >= (l+0.05)/(0.0144+0.05) {
		return "#ffffff"
	}
	return "#111827"
}

func isNearWhite(c string) bool { return luminance(c) > 0.85 }

func mix(a, b string, t float64) string {
	ar, ag, ab := parseHex(a)
	br, bg, bb := parseHex(b)
	return fmt.Sprintf("#%02x%02x%02x", int(ar+(br-ar)*t), int(ag+(bg-ag)*t), int(ab+(bb-ab)*t))
}

// InkFor: texto legible (blanco u oscuro) sobre ese fondo.
func InkFor(bg string) string { return inkFor(bg) }
