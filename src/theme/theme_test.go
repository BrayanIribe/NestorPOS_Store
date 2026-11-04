package theme

import (
	"strings"
	"testing"

	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/web"
)

func TestThemesLoadAndRender(t *testing.T) {
	r, err := Load(web.FS)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.List()) != 4 {
		t.Fatalf("se esperaban 4 plantillas, hay %d", len(r.List()))
	}
	for _, th := range r.List() {
		if len(th.Home) == 0 {
			t.Errorf("%s: sin inicio por omisión", th.ID)
		}
		for _, s := range th.Home {
			if SectionTypeByID(s.Type) == nil {
				t.Errorf("%s: sección desconocida %q", th.ID, s.Type)
			}
		}
	}
	// Los perfiles de UI de Fact sugieren plantilla.
	cases := map[string]string{"abarrotes": "fresco", "carniceria": "fresco", "boutique": "boutique", "restaurante": "esencial", "farmacia": "mercado", "": "mercado"}
	for preset, want := range cases {
		if got := r.ForPreset(preset); got != want {
			t.Errorf("ForPreset(%q) = %s, want %s", preset, got, want)
		}
	}
}

// Un color que el comercio captura no debe poder cerrar la regla CSS.
func TestCSSVarsRejectInjection(t *testing.T) {
	th := &Theme{Tokens: Tokens{Primary: "#14409a", Accent: "#e3002b", Font: "inter", Radius: "round"}}
	cfg := storecfg.Defaults("mercado", "X", "", "", "")
	cfg.Brand.Primary = "red;}body{display:none"
	cfg.Brand.Accent = "#00ff00"
	css := string(CSSVars(Effective(th, cfg, "", "")))
	if strings.Contains(css, "display:none") {
		t.Fatalf("inyección de CSS: %s", css)
	}
	if !strings.Contains(css, "--c-primary:#14409a") || !strings.Contains(css, "--c-accent:#00ff00") {
		t.Fatalf("tokens: %s", css)
	}
}

func TestInkContrast(t *testing.T) {
	if inkFor("#14409a") != "#ffffff" {
		t.Error("azul oscuro debe llevar texto blanco")
	}
	if inkFor("#ffd400") == "#ffffff" {
		t.Error("amarillo debe llevar texto oscuro")
	}
}

func TestSafeURL(t *testing.T) {
	for in, want := range map[string]string{
		"javascript:alert(1)": "#", "//evil.com": "#", "/d/escolar": "/d/escolar",
		"https://wa.me/52": "https://wa.me/52", "tel:8112345678": "tel:8112345678",
	} {
		if got := string(SafeURL(in)); got != want {
			t.Errorf("SafeURL(%q) = %q, want %q", in, got, want)
		}
	}
	if got := string(WhatsAppLink("81 1234 5678", "hola")); got != "https://wa.me/528112345678?text=hola" {
		t.Errorf("WhatsAppLink: %s", got)
	}
}
