package theme

import (
	"strings"
	"testing"

	"nestorpos_store/src/storecfg"
)

func TestSlideCSSValidates(t *testing.T) {
	b := storecfg.Image{Kind: "text", Style: &storecfg.SlideStyle{Bg: "gradient", Color1: "#7c0a2b", Color2: "#f97316", Angle: 999,
		Text: "#fff", Font: "bebas", BtnBg: "#facc15"}}
	css := string(SlideCSS(b))
	for _, want := range []string{"linear-gradient(360deg,#7c0a2b,#f97316)", "color:#fff", "--st-font:'Bebas Neue'", "--st-btn-bg:#facc15", "--st-btn-fg:"} {
		if !strings.Contains(css, want) {
			t.Fatalf("falta %q en %s", want, css)
		}
	}
	// Valores maliciosos o inválidos se descartan.
	bad := storecfg.Image{Kind: "text", Style: &storecfg.SlideStyle{Bg: "image", Image: "/media/x.jpg') ;}body{display:none", Overlay: 500,
		Text: "red;}body{x", Font: "comic", BtnBg: "url(x)", Color1: "expression(1)"}}
	if css := string(SlideCSS(bad)); css != "" {
		t.Fatalf("debía quedar vacío: %q", css)
	}
	img := storecfg.Image{Kind: "text", Style: &storecfg.SlideStyle{Bg: "image", Image: "/media/t/a/banner-1.jpg", Overlay: 500}}
	if css := string(SlideCSS(img)); !strings.Contains(css, "rgba(0,0,0,0.80)") || !strings.Contains(css, "url('/media/t/a/banner-1.jpg')") {
		t.Fatalf("imagen: %s", css)
	}
	if c := SlideClass(storecfg.Image{Style: &storecfg.SlideStyle{Size: "huge", Align: "center", VAlign: "x"}}); c != "st-size-m st-al-center st-va-middle" {
		t.Fatalf("clases: %s", c)
	}
	if SlideIcon(storecfg.Image{}) != "bag" || SlideIcon(storecfg.Image{Style: &storecfg.SlideStyle{Icon: "none"}}) != "" {
		t.Fatal("íconos")
	}
}
