package editor

import (
	"testing"

	"nestorpos_store/src/storecfg"
)

func types(items []storecfg.HeaderItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Type)
	}
	return out
}

// El encabezado personalizado nunca pierde los obligatorios, no repite los únicos,
// descarta ligas peligrosas y colores inválidos.
func TestSanitizeHeader(t *testing.T) {
	h := storecfg.Header{Custom: true, Bg: "#ffeeaa", Fg: "red;}", Left: []storecfg.HeaderItem{
		{ID: "a", Type: "offers"}, {ID: "b", Type: "link", Label: "Malo", URL: "javascript:alert(1)"},
		{ID: "c", Type: "link", Label: "Mayoreo", URL: "/catalogo"}, {ID: "c", Type: "link", Label: "Otra", URL: "https://x.mx"},
	}, Center: []storecfg.HeaderItem{{ID: "s", Type: "search"}, {ID: "s2", Type: "search"}, {ID: "z", Type: "nope"}}}
	sanitizeHeader(&h)
	if h.Bg != "#ffeeaa" || h.Fg != "" {
		t.Fatalf("colores: %q %q", h.Bg, h.Fg)
	}
	all := append(append(types(h.Left), types(h.Center)...), types(h.Right)...)
	count := map[string]int{}
	for _, x := range all {
		count[x]++
	}
	for _, req := range []string{"logo", "departments", "search", "cart"} {
		if count[req] != 1 {
			t.Fatalf("obligatorio %s aparece %d veces: %v", req, count[req], all)
		}
	}
	if count["link"] != 2 || count["nope"] != 0 {
		t.Fatalf("ligas/tipos: %v", all)
	}
	if h.Left[0].Type != "logo" {
		t.Fatalf("el logo repuesto va primero: %v", types(h.Left))
	}
	ids := map[string]bool{}
	for _, l := range [][]storecfg.HeaderItem{h.Left, h.Center, h.Right} {
		for _, it := range l {
			if ids[it.ID] {
				t.Fatalf("id repetido %q", it.ID)
			}
			ids[it.ID] = true
		}
	}
	// Sin personalizar no se guardan huecos (se derivan de Nav).
	h2 := storecfg.Header{Left: []storecfg.HeaderItem{{ID: "x", Type: "logo"}}}
	sanitizeHeader(&h2)
	if h2.Left != nil {
		t.Fatal("sin Custom los huecos se descartan")
	}
}

func TestSanitizeFooterAndFloating(t *testing.T) {
	f := storecfg.Footer{Custom: true, Bg: "#000000", Link: "nope", Blocks: []storecfg.FooterBlock{
		{ID: "a", Type: "brand"}, {ID: "b", Type: "brand"}, {ID: "c", Type: "links", Title: "Ayuda", Links: []storecfg.Link{{Label: "x", URL: "javascript:1"}, {Label: "FAQ", URL: "/pagina/faq"}}},
		{ID: "d", Type: "text", Text: "hola", Links: []storecfg.Link{{Label: "z", URL: "/z"}}}, {ID: "e", Type: "raro"},
	}}
	sanitizeFooter(&f)
	if len(f.Blocks) != 3 || f.Link != "" || f.Bg != "#000000" {
		t.Fatalf("pie: %+v", f)
	}
	if len(f.Blocks[1].Links) != 1 || f.Blocks[2].Links != nil {
		t.Fatalf("ligas: %+v", f.Blocks)
	}
	fl := storecfg.Floating{Custom: true, Buttons: []storecfg.FloatButton{
		{ID: "a", Type: "whatsapp", Value: "(81) 1234-5678", Side: "arriba"}, {ID: "a", Type: "email", Value: "sin-arroba"},
		{ID: "c", Type: "link", Value: "javascript:alert(1)", Message: "x"}, {ID: "d", Type: "top"},
	}}
	sanitizeFloating(&fl)
	if len(fl.Buttons) != 3 || fl.Buttons[0].Value != "8112345678" || fl.Buttons[0].Side != "right" {
		t.Fatalf("botones: %+v", fl.Buttons)
	}
	if fl.Buttons[1].ID == "a" || fl.Buttons[1].Value != "" || fl.Buttons[2].Value != "" || fl.Buttons[2].Message != "" {
		t.Fatalf("saneo: %+v", fl.Buttons)
	}
}

func TestSanitizePageLayout(t *testing.T) {
	l := storecfg.Layout{Product: storecfg.ProductLayout{Blocks: []storecfg.ProductBlock{
		{ID: "a", Type: "related", Limit: 99, Text: "x"}, {ID: "b", Type: "related"}, {ID: "c", Type: "text", Text: "hola", Limit: 3}, {ID: "d", Type: "raro"},
	}}, Listing: storecfg.ListingLayout{Columns: 7}}
	sanitizePageLayout(&l)
	b := l.Product.Blocks
	if len(b) != 2 || b[0].Limit != 0 || b[0].Text != "" || b[1].Limit != 0 || b[1].Text != "hola" {
		t.Fatalf("bloques: %+v", b)
	}
	if l.Listing.Columns != 0 {
		t.Fatalf("columnas: %d", l.Listing.Columns)
	}
}
