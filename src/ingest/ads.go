package ingest

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"nestorpos_store/src/httpx"
	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
)

// Propaganda digital de Nestor POS → carrusel de la portada.
//
//	POST /api/v1/branch/sync/price-check-ads      {"ads": [...]} → {"ok", "missing": [huellas]}
//	POST /api/v1/branch/sync/price-check-ad-media multipart: content_hash, extension, file
//
// La caja manda la lista completa en cada ronda; aquí se reconcilia con las
// diapositivas Source="npos" del carrusel (altas, cambios, bajas). De cada anuncio
// la caja manda imagen/video, vigencia, duración, audio, orden y pausa; lo de la web
// (título, botón, liga, encuadre y la pausa EN LA TIENDA) es del comercio y se
// conserva. Las diapositivas propias del comercio no se tocan y conservan su lugar:
// los anuncios de la caja ocupan sus mismos lugares en el orden de la caja.

const maxAdMedia = 25 << 20

var reHash = regexp.MustCompile(`^[0-9a-f]{16,128}$`)

type adItem struct {
	ID              uint       `json:"id"`
	Name            string     `json:"name"`
	SortOrder       int        `json:"sort_order"`
	IsEnabled       bool       `json:"is_enabled"`
	StartsAt        *time.Time `json:"starts_at"`
	EndsAt          *time.Time `json:"ends_at"`
	DurationSeconds int        `json:"duration_seconds"`
	MediaType       string     `json:"media_type"`
	IsMuted         bool       `json:"is_muted"`
	Extension       string     `json:"extension"`
	ContentHash     string     `json:"content_hash"`
}

func adExt(ext, mediaType string) string {
	ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	switch ext {
	case "jpeg":
		ext = "jpg"
	case "jpg", "png", "webp", "mp4", "webm":
	default:
		if mediaType == "video" {
			ext = "mp4"
		} else {
			ext = "jpg"
		}
	}
	return ext
}

func adRel(t *models.Tenant, hash, ext string) string {
	return fmt.Sprintf("%s/ads/%s.%s", t.UUID, hash, ext)
}

func (h *Handlers) adExists(rel string) bool {
	if h.Applier == nil || h.Applier.Media == nil {
		return false
	}
	_, err := os.Stat(filepath.Join(h.Applier.Media.Dir, filepath.FromSlash(rel)))
	return err == nil
}

// updateTenantConfig aplica un cambio a la configuración publicada y al borrador.
func updateTenantConfig(t *models.Tenant, fn func(*storecfg.Config) bool) error {
	db := models.DB()
	var cur models.Tenant
	if err := db.First(&cur, t.ID).Error; err != nil {
		return err
	}
	pub := storecfg.ForTenant(&cur, false)
	if !fn(pub) {
		return nil // sin cambios
	}
	vals := map[string]any{"config_published": pub.JSON()}
	if strings.TrimSpace(cur.ConfigDraft) != "" {
		draft := storecfg.ForTenant(&cur, true)
		fn(draft)
		vals["config_draft"] = draft.JSON()
	}
	if err := db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(vals).Error; err != nil {
		return err
	}
	models.BumpContentRev(db, t.ID)
	return nil
}

func rfc(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// reconcileAds deja en el carrusel exactamente los anuncios de la caja. media
// dice la URL de un archivo si ya está en la tienda.
func reconcileAds(c *storecfg.Config, ads []adItem, media func(hash, ext string) (string, bool)) bool {
	before, _ := json.Marshal(c.Banners)
	sort.SliceStable(ads, func(i, j int) bool {
		if ads[i].SortOrder != ads[j].SortOrder {
			return ads[i].SortOrder < ads[j].SortOrder
		}
		return ads[i].ID < ads[j].ID
	})
	removed := map[uint]bool{}
	inPOS := map[uint]bool{}
	for _, a := range ads {
		inPOS[a.ID] = true
	}
	keep := c.Banners.RemovedPOS[:0]
	for _, r := range c.Banners.RemovedPOS {
		if inPOS[r.ID] { // si npos lo borró, ya no hay nada que recordar
			keep = append(keep, r)
			removed[r.ID] = true
		}
	}
	c.Banners.RemovedPOS = keep
	prev := map[uint]storecfg.Image{}
	for _, b := range c.Banners.Hero {
		if b.FromPOS() {
			prev[b.SourceID] = b
		}
	}
	fresh := make([]storecfg.Image, 0, len(ads))
	for _, a := range ads {
		if removed[a.ID] {
			continue // el comercio lo quitó de la tienda
		}
		b, had := prev[a.ID]
		if !had {
			b = storecfg.Image{Source: storecfg.SlideSourceNPOS, SourceID: a.ID}
		}
		kind := "image"
		if a.MediaType == "video" {
			kind = "video"
		}
		ext := adExt(a.Extension, a.MediaType)
		b.Kind, b.Name, b.SourceSort, b.SourceOff = kind, a.Name, a.SortOrder, !a.IsEnabled
		b.StartsAt, b.EndsAt, b.Duration = rfc(a.StartsAt), rfc(a.EndsAt), a.DurationSeconds
		b.Sound = kind == "video" && !a.IsMuted
		if b.Alt == "" {
			b.Alt = a.Name
		}
		if !had || b.SourceHash != a.ContentHash || !b.HasMedia() {
			// Archivo nuevo o cambiado: el encuadre anterior ya no aplica.
			b.SourceHash, b.Crop, b.Fit, b.Focus, b.Bg = a.ContentHash, "", "", "", ""
			b.URL, b.OrigURL, b.VideoURL, b.MobileURL = "", "", "", ""
			if u, ok := media(a.ContentHash, ext); ok {
				if kind == "video" {
					b.VideoURL = u
				} else {
					b.URL, b.OrigURL = u, u
				}
			}
		}
		fresh = append(fresh, b)
	}
	out := make([]storecfg.Image, 0, len(c.Banners.Hero)+len(fresh))
	k := 0
	for _, b := range c.Banners.Hero {
		if !b.FromPOS() {
			out = append(out, b)
			continue
		}
		if k < len(fresh) { // el lugar de un anuncio lo toma el siguiente en el orden de la caja
			out = append(out, fresh[k])
			k++
		}
	}
	out = append(out, fresh[k:]...)
	c.Banners.Hero = out
	after, _ := json.Marshal(c.Banners)
	return string(before) != string(after)
}

// PriceCheckAds — la lista completa de la caja.
func (h *Handlers) PriceCheckAds(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	var body struct {
		Ads []adItem `json:"ads"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&body); err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "json inválido"})
		return
	}
	ads := body.Ads[:0]
	for _, a := range body.Ads {
		if a.ID > 0 && reHash.MatchString(a.ContentHash) {
			ads = append(ads, a)
		}
	}
	unlock := lockTenant(t.ID)
	defer unlock()
	missing := []string{}
	seen := map[string]bool{}
	media := func(hash, ext string) (string, bool) {
		rel := adRel(t, hash, ext)
		if h.adExists(rel) {
			return "/media/" + rel, true
		}
		return "", false
	}
	for _, a := range ads {
		if _, ok := media(a.ContentHash, adExt(a.Extension, a.MediaType)); !ok && !seen[a.ContentHash] {
			missing, seen[a.ContentHash] = append(missing, a.ContentHash), true
		}
	}
	if err := updateTenantConfig(t, func(c *storecfg.Config) bool { return reconcileAds(c, ads, media) }); err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if h.Invalidate != nil {
		h.Invalidate()
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "missing": missing})
}

// PriceCheckAdMedia — el archivo de un anuncio (sólo los que la tienda pidió).
func (h *Handlers) PriceCheckAdMedia(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAdMedia+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "multipart inválido: " + err.Error()})
		return
	}
	hash := strings.ToLower(strings.TrimSpace(r.FormValue("content_hash")))
	if !reHash.MatchString(hash) {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "content_hash inválido"})
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "falta el archivo"})
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAdMedia+1))
	if err != nil || len(data) == 0 || len(data) > maxAdMedia {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "archivo vacío o de más de 25 MB"})
		return
	}
	ext := adExt(r.FormValue("extension"), "")
	if ct := http.DetectContentType(data); strings.HasPrefix(ct, "video/") || ext == "mp4" || ext == "webm" {
		if ext != "mp4" && ext != "webm" {
			ext = "mp4"
		}
	} else if !strings.HasPrefix(ct, "image/") {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "no es imagen ni video"})
		return
	}
	rel := adRel(t, hash, ext)
	if err := h.Applier.Media.WriteRaw(rel, data); err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	unlock := lockTenant(t.ID)
	defer unlock()
	url := "/media/" + rel
	err = updateTenantConfig(t, func(c *storecfg.Config) bool {
		changed := false
		for i := range c.Banners.Hero {
			b := &c.Banners.Hero[i]
			if !b.FromPOS() || b.SourceHash != hash || b.HasMedia() {
				continue
			}
			if b.Kind == "video" {
				b.VideoURL = url
			} else {
				b.URL, b.OrigURL = url, url
			}
			changed = true
		}
		return changed
	})
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if h.Invalidate != nil {
		h.Invalidate()
	}
	log.Printf("[ingest] tienda %s: archivo de propaganda %s (%d KB)", t.Slug, rel, len(data)/1024)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
