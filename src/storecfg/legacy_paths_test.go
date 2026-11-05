package storecfg

import "testing"

// Lo guardado con rutas en español se lee ya en inglés (las viejas no existen).
func TestMigrateLegacyPaths(t *testing.T) {
	raw := `{"pages":[{"slug":"aviso-de-privacidad","title":"Aviso"},{"slug":"mi-historia","title":"Historia"}],` +
		`"nav":{"links":[{"label":"Ofertas","url":"/ofertas"},{"label":"Cat","url":"/catalogo?x=1"}]},` +
		`"footer":{"columns":[{"title":"Ayuda","links":[{"label":"FAQ","url":"/pagina/preguntas-frecuentes"},{"label":"Mía","url":"/pagina/mi-historia"}]}]},` +
		`"banners":{"hero":[{"link":"/d/dulces","url":"/media/a.jpg"}]}}`
	c := Parse(raw, Defaults("mercado", "Lab", "", "", ""))
	if c.Pages[0].Slug != "privacy" || c.Pages[1].Slug != "mi-historia" {
		t.Fatalf("slugs: %+v", c.Pages)
	}
	if c.Nav.Links[0].URL != "/offers" || c.Nav.Links[1].URL != "/catalog?x=1" {
		t.Fatalf("nav: %+v", c.Nav.Links)
	}
	l := c.Footer.Columns[0].Links
	if l[0].URL != "/page/faq" || l[1].URL != "/page/mi-historia" {
		t.Fatalf("pie: %+v", l)
	}
	if c.Banners.Hero[0].Link != "/d/dulces" {
		t.Fatalf("no debía tocar /d/: %+v", c.Banners.Hero)
	}
}
