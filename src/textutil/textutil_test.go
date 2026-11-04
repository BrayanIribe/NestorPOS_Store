package textutil

import (
	"strings"
	"testing"
)

func TestFoldAndSlug(t *testing.T) {
	if got := Fold("Cómputo e IMPRESIÓN"); got != "computo e impresion" {
		t.Fatalf("Fold: %q", got)
	}
	if got := Slugify("Papel Bond Carta 500 h. (75 g)", 0); got != "papel-bond-carta-500-h-75-g" {
		t.Fatalf("Slugify: %q", got)
	}
}

func TestValidStoreSlug(t *testing.T) {
	for _, ok := range []string{"papeleria-estrella", "abc", "tienda-2"} {
		if !ValidStoreSlug(ok) {
			t.Errorf("%q debería ser válido", ok)
		}
	}
	// "ingest" y "www" chocan con subdominios propios del servicio.
	for _, bad := range []string{"ab", "Papeleria", "con espacio", "-x-", "ingest", "www", "a--b"} {
		if ValidStoreSlug(bad) {
			t.Errorf("%q no debería ser válido", bad)
		}
	}
}

// El texto del comercio nunca debe poder inyectar HTML ni ligas javascript:.
func TestMiniMarkdownIsSafe(t *testing.T) {
	out := string(MiniMarkdown(`<script>alert(1)</script> **hola** [x](javascript:alert(1)) [ok](https://nestor.mx)`))
	if strings.Contains(out, "<script>") {
		t.Fatalf("escapó mal: %s", out)
	}
	if strings.Contains(out, `href="javascript:`) {
		t.Fatalf("permitió javascript: %s", out)
	}
	if !strings.Contains(out, "<strong>hola</strong>") || !strings.Contains(out, `href="https://nestor.mx"`) {
		t.Fatalf("perdió el formato: %s", out)
	}
	list := string(MiniMarkdown("Intro\n\n- uno\n- dos"))
	if !strings.Contains(list, "<ul><li>uno</li><li>dos</li></ul>") {
		t.Fatalf("lista: %s", list)
	}
}

func TestSearchTerms(t *testing.T) {
	got := SearchTerms("  ¿Cuadérno PROFESIONAL? ")
	if len(got) != 2 || got[0] != "cuaderno" || got[1] != "profesional" {
		t.Fatalf("%v", got)
	}
}
