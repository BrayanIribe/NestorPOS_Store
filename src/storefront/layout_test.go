package storefront

import (
	"strings"
	"testing"

	"nestorpos_store/src/storecfg"
)

// Botones: sin dato no se pintan, «sólo portada» respeta la página, máximo 3, y en
// la ficha el WhatsApp menciona el producto. El CSS sólo lleva colores válidos.
func TestFloatsAndLayoutCSS(t *testing.T) {
	si := &StoreInfo{Name: "Lab", Contact: storecfg.Contact{WhatsApp: "8112345678"}}
	cfg := &storecfg.Config{Floating: storecfg.Floating{Custom: true, Buttons: []storecfg.FloatButton{
		{ID: "w", Type: "whatsapp"}, {ID: "e", Type: "email"}, // sin correo: no se pinta
		{ID: "t", Type: "top", Pages: "home", Color: "#ff0000"}, {ID: "p", Type: "phone"}, {ID: "x", Type: "link", Value: "/a"},
	}}, Home: []storecfg.Section{{ID: "s1", Bg: "#111827"}, {ID: "s2", Bg: "red;}body{x"}}}
	home := floats(cfg, si, "/", "")
	if len(home) != 3 || home[0].ID != "w" || home[1].ID != "t" || home[2].ID != "p" {
		t.Fatalf("portada: %+v", home)
	}
	prod := floats(cfg, si, "/p/x", "Chocolate")
	for _, f := range prod {
		if f.ID == "t" {
			t.Fatal("«sólo portada» salió en la ficha")
		}
	}
	if !strings.Contains(string(prod[0].Href), "Chocolate") {
		t.Fatalf("WhatsApp sin producto: %s", prod[0].Href)
	}
	css := string(layoutCSS(cfg, 4, home))
	if !strings.Contains(css, ".sw-s1{background:#111827}") || strings.Contains(css, "body{x") || !strings.Contains(css, ".fl-t{background:#ff0000") {
		t.Fatalf("css: %s", css)
	}
}
