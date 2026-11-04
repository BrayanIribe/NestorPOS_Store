package ingest

import (
	"testing"
	"time"

	"nestorpos_store/src/storecfg"
)

func TestReconcileAds(t *testing.T) {
	have := map[string]bool{"h1": true, "h2": true}
	media := func(hash, ext string) (string, bool) { return "/media/x/ads/" + hash + "." + ext, have[hash] }
	ends := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	c := &storecfg.Config{}
	c.Banners.Hero = []storecfg.Image{{Kind: "image", URL: "/m/propia.jpg", Title: "Propia"}}

	// Altas: entran en el orden de la caja, después de la propia.
	ads := []adItem{
		{ID: 2, Name: "Piñatas", SortOrder: 2, IsEnabled: true, MediaType: "image", Extension: "jpg", ContentHash: "h2"},
		{ID: 1, Name: "Video", SortOrder: 1, IsEnabled: true, MediaType: "video", Extension: "mp4", ContentHash: "h1", EndsAt: &ends},
		{ID: 3, Name: "Sin archivo", SortOrder: 3, IsEnabled: false, MediaType: "image", Extension: "jpeg", ContentHash: "h3"},
	}
	if !reconcileAds(c, ads, media) {
		t.Fatal("debía cambiar")
	}
	hs := c.Banners.Hero
	if len(hs) != 4 || hs[0].Title != "Propia" || hs[1].SourceID != 1 || hs[2].SourceID != 2 || hs[3].SourceID != 3 {
		t.Fatalf("orden: %+v", hs)
	}
	if hs[1].Kind != "video" || hs[1].VideoURL == "" || !hs[1].Sound || hs[1].EndsAt != "2026-12-31T23:59:00Z" {
		t.Fatalf("video: %+v", hs[1])
	}
	if hs[3].HasMedia() || !hs[3].SourceOff || hs[3].LiveAt(time.Now()) {
		t.Fatalf("pendiente y en pausa: %+v", hs[3])
	}
	if reconcileAds(c, ads, media) {
		t.Fatal("misma lista: sin cambios")
	}

	// El comercio pone lo de la web, encuadra la imagen y mueve la propia al final.
	c.Banners.Hero[2].Title, c.Banners.Hero[2].Link, c.Banners.Hero[2].Crop = "Ven por tu piñata", "/d/pinatas", "0,0,1,#ffffff"
	c.Banners.Hero[2].URL = "/media/recorte.jpg"
	c.Banners.Hero = append(c.Banners.Hero[1:], c.Banners.Hero[0])

	// La caja cambia el orden, quita el video y cambia el archivo del 3.
	have["h4"] = true
	ads = []adItem{
		{ID: 3, Name: "Ya con archivo", SortOrder: 1, IsEnabled: true, MediaType: "image", Extension: "jpg", ContentHash: "h4"},
		{ID: 2, Name: "Piñatas", SortOrder: 5, IsEnabled: true, MediaType: "image", Extension: "jpg", ContentHash: "h2"},
	}
	reconcileAds(c, ads, media)
	hs = c.Banners.Hero
	if len(hs) != 3 || hs[0].SourceID != 3 || hs[1].SourceID != 2 || hs[2].Title != "Propia" {
		t.Fatalf("orden tras cambios: %+v", hs)
	}
	if hs[1].Title != "Ven por tu piñata" || hs[1].Link != "/d/pinatas" || hs[1].URL != "/media/recorte.jpg" || hs[1].Crop == "" {
		t.Fatalf("lo de la web se pierde: %+v", hs[1])
	}
	if hs[0].URL != "/media/x/ads/h4.jpg" || hs[0].Crop != "" || hs[0].SourceOff {
		t.Fatalf("archivo nuevo: %+v", hs[0])
	}

	// El comercio quita el 2 de la tienda: la caja lo sigue mandando y no regresa.
	c.Banners.Hero = append(c.Banners.Hero[:1], c.Banners.Hero[2:]...)
	c.Banners.RemovedPOS = []storecfg.RemovedAd{{ID: 2, Name: "Piñatas"}}
	reconcileAds(c, ads, media)
	for _, b := range c.Banners.Hero {
		if b.SourceID == 2 {
			t.Fatalf("un anuncio quitado regresó: %+v", c.Banners.Hero)
		}
	}
	if len(c.Banners.RemovedPOS) != 1 {
		t.Fatalf("se perdió el quitado: %+v", c.Banners.RemovedPOS)
	}
	// npos lo borra: ya no hay nada que recordar.
	reconcileAds(c, ads[:1], media)
	if len(c.Banners.RemovedPOS) != 0 {
		t.Fatalf("el quitado debía olvidarse: %+v", c.Banners.RemovedPOS)
	}
	// Restaurado (fuera de la lista) y de vuelta en la caja: regresa al final.
	reconcileAds(c, ads, media)
	if last := c.Banners.Hero[len(c.Banners.Hero)-1]; last.SourceID != 2 || last.Title != "" {
		t.Fatalf("restaurado: %+v", c.Banners.Hero)
	}
}
