package editor

import (
	"encoding/json"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"nestorpos_store/src/config"
	"nestorpos_store/src/ingest"
	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/secrets"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/theme"
	"nestorpos_store/src/web"
)

// TenantResolver: cómo encuentra el editor la tienda del request (por host).
type TenantResolver interface {
	ForRequest(r *http.Request) *models.Tenant
	Invalidate()
}

type Editor struct {
	Cfg      *config.Config
	Themes   *theme.Registry
	Resolver TenantResolver
	Media    *media.Store
	Static   fs.FS
}

func (e *Editor) Routes(r *mux.Router) {
	r.HandleFunc("/_editor", e.Page).Methods("GET")
	api := r.PathPrefix("/_editor/api").Subrouter()
	api.HandleFunc("/state", e.auth(e.State, false)).Methods("GET")
	api.HandleFunc("/draft", e.auth(e.SaveDraft, true)).Methods("PUT")
	api.HandleFunc("/publish", e.auth(e.Publish, true)).Methods("POST")
	api.HandleFunc("/discard", e.auth(e.Discard, true)).Methods("POST")
	api.HandleFunc("/assets", e.auth(e.Upload, true)).Methods("POST")
	api.HandleFunc("/mercadopago", e.auth(e.SaveMercadoPago, true)).Methods("PUT")
	api.HandleFunc("/logout", e.auth(e.Logout, true)).Methods("POST")
}

type handler func(w http.ResponseWriter, r *http.Request, t *models.Tenant)

// auth exige sesión del editor. Las escrituras además exigen el encabezado
// X-Editor: un formulario de otro sitio no puede ponerlo sin preflight CORS (que
// aquí no existe), y la cookie es SameSite=Strict: doble cerrojo contra CSRF.
func (e *Editor) auth(h handler, write bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := e.Resolver.ForRequest(r)
		if t == nil || !Check(r, t) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "sesión vencida: vuelve a abrir el editor desde Nestor POS"})
			return
		}
		if write && r.Header.Get("X-Editor") != "1" {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "falta X-Editor"})
			return
		}
		h(w, r, t)
	}
}

var expiredTmpl = template.Must(template.New("x").Parse(`<!doctype html><html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Editor de tienda</title><style>body{font-family:system-ui,sans-serif;background:#f4f6fa;color:#1b2230;display:grid;place-items:center;min-height:100vh;margin:0}main{max-width:440px;background:#fff;border-radius:16px;padding:32px;box-shadow:0 20px 50px -30px rgba(0,0,0,.35)}h1{font-size:20px;margin:0 0 8px}p{color:#5b6475;line-height:1.55;margin:0}</style></head><body><main><h1>{{.Title}}</h1><p>{{.Body}}</p></main></body></html>`))

// Page canjea la liga (?t=) y sirve la aplicación del editor.
func (e *Editor) Page(w http.ResponseWriter, r *http.Request) {
	t := e.Resolver.ForRequest(r)
	if t == nil {
		http.NotFound(w, r)
		return
	}
	if tok := r.URL.Query().Get("t"); tok != "" {
		cookieTok, err := exchange(t.ID, tok)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			_ = expiredTmpl.Execute(w, map[string]string{"Title": "Esta liga ya no es válida", "Body": "Las ligas del editor sirven una sola vez y vencen a los 15 minutos. Vuelve a abrir «Personalizar tienda» desde Nestor POS."})
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: cookieTok, Path: "/", HttpOnly: true,
			SameSite: http.SameSiteStrictMode, Secure: e.Cfg.PublicScheme == "https", MaxAge: int(sessionTTL.Seconds())})
		http.Redirect(w, r, "/_editor", http.StatusSeeOther)
		return
	}
	if !Check(r, t) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = expiredTmpl.Execute(w, map[string]string{"Title": "Abre el editor desde Nestor POS", "Body": "Por seguridad, el editor de tu tienda se abre desde Nestor POS (Configuración › Tienda en línea › Personalizar). La sesión dura 12 horas."})
		return
	}
	b, err := fs.ReadFile(e.Static, "static/editor/editor.html")
	if err != nil {
		http.Error(w, "editor no disponible", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(strings.ReplaceAll(string(b), "?v=3", "?v="+web.Version())))
}

// ---- Estado ----

type deptState struct {
	UUID     string `json:"uuid"`
	Name     string `json:"name"`
	Count    int    `json:"count"`
	Icon     string `json:"icon"`
	Disabled bool   `json:"disabled"`
}

func (e *Editor) State(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	db := models.DB()
	draft := storecfg.ForTenant(t, true)
	draft.Checkout.Payments.MercadoPago.HasAccessToken = secrets.Has(t.ID, secrets.MercadoPagoToken)

	var depts []models.Department
	db.Where("tenant_id = ? AND deleted = ?", t.ID, false).Order("name").Find(&depts)
	ds := make([]deptState, 0, len(depts))
	for _, d := range depts {
		ds = append(ds, deptState{UUID: d.SyncUUID, Name: d.Name, Count: d.ProductCount, Icon: iconFor(d.Name), Disabled: d.IsDisabled})
	}
	var locs []models.StockLocation
	db.Where("tenant_id = ?", t.ID).Order("is_local DESC, label").Find(&locs)

	type st struct {
		Products, WithImage, InStock, OrdersNew int64
	}
	var s st
	db.Model(&models.Product{}).Where("tenant_id = ? AND deleted = ? AND is_hidden = ? AND price_cents > 0", t.ID, false, false).Count(&s.Products)
	db.Model(&models.Product{}).Where("tenant_id = ? AND deleted = ? AND has_image = ?", t.ID, false, true).Count(&s.WithImage)
	db.Model(&models.Product{}).Where("tenant_id = ? AND deleted = ? AND available > 0", t.ID, false).Count(&s.InStock)
	db.Model(&models.Order{}).Where("tenant_id = ? AND status = ?", t.ID, models.OrderNew).Count(&s.OrdersNew)

	themes := []map[string]any{}
	for _, th := range e.Themes.List() {
		themes = append(themes, map[string]any{"id": th.ID, "name": th.Name, "description": th.Description, "best_for": th.BestFor,
			"preview": th.Preview, "tokens": th.Tokens, "header": th.Header, "card": th.Card, "home": th.Home})
	}
	fonts := []map[string]string{}
	for _, k := range theme.FontKeys() {
		fonts = append(fonts, map[string]string{"key": k, "label": theme.Fonts[k].Label})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"tenant": map[string]any{"name": t.Name, "slug": t.Slug, "url": storeURL(e.Cfg, t), "pos_name": t.POSName,
			"logo": t.LogoPath, "brand_primary": t.BrandPrimary, "brand_secondary": t.BrandSecondary, "status": t.Status,
			"last_snapshot_at": t.LastSnapshotAt, "scale_suspect": t.ScaleSuspect},
		"draft":             draft,
		"published_version": t.ConfigVersion,
		"has_unpublished":   strings.TrimSpace(t.ConfigDraft) != "" && t.ConfigDraft != t.ConfigPublished,
		"themes":            themes,
		"section_types":     theme.SectionTypes,
		"fonts":             fonts,
		"icons":             theme.IconNames(),
		"departments":       ds,
		"stock_locations":   locs,
		"stats":             s,
		"invoice_portal":    e.Cfg.InvoicePortalBase,
	})
}

func storeURL(c *config.Config, t *models.Tenant) string {
	if t.CustomDomain != nil && *t.CustomDomain != "" {
		return "https://" + *t.CustomDomain
	}
	return c.StoreURL(t.Slug)
}

// ---- Borrador y publicación ----

func (e *Editor) SaveDraft(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	var cfg storecfg.Config
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "configuración ilegible"})
		return
	}
	sanitize(&cfg, e.Themes)
	raw := cfg.JSON()
	if err := models.DB().Model(&models.Tenant{}).Where("id = ?", t.ID).Update("config_draft", raw).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "no se pudo guardar"})
		return
	}
	e.Resolver.Invalidate()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "saved_at": time.Now().UTC(), "draft": cfg})
}

func (e *Editor) Publish(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	before := storecfg.ForTenant(t, false)
	raw := t.ConfigDraft
	if strings.TrimSpace(raw) == "" {
		raw = storecfg.ForTenant(t, true).JSON()
	}
	now := time.Now().UTC()
	db := models.DB()
	if err := db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
		"config_published": raw, "config_draft": raw, "config_version": t.ConfigVersion + 1, "published_at": now,
	}).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "no se pudo publicar"})
		return
	}
	var fresh models.Tenant
	db.First(&fresh, t.ID)
	after := storecfg.ForTenant(&fresh, false)
	// El nivel de precio y las ubicaciones surtibles cambian datos precalculados del
	// catálogo; la huella por fila no se entera, así que se recalcula aquí.
	if before.Catalog.PriceLevel != after.Catalog.PriceLevel {
		if err := ingest.RecomputePrices(&fresh); err != nil {
			log.Printf("[editor] %s: recalcular precios: %v", t.Slug, err)
		}
	}
	if strings.Join(before.Catalog.StockKeys, ",") != strings.Join(after.Catalog.StockKeys, ",") {
		if err := ingest.RecomputeAvailable(&fresh); err != nil {
			log.Printf("[editor] %s: recalcular disponible: %v", t.Slug, err)
		}
	}
	models.BumpContentRev(db, t.ID)
	e.Resolver.Invalidate()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": fresh.ConfigVersion, "published_at": now})
}

func (e *Editor) Discard(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	models.DB().Model(&models.Tenant{}).Where("id = ?", t.ID).Update("config_draft", t.ConfigPublished)
	e.Resolver.Invalidate()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- Imágenes ----

var assetWidths = map[string]int{"banner": 2000, "side": 1200, "promo": 1400, "brand": 480, "logo": 640, "department": 640, "share": 1200}

func (e *Editor) Upload(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxUploadBytes+1<<20)
	if err := r.ParseMultipartForm(media.MaxUploadBytes); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "la imagen pesa más de 12 MB"})
		return
	}
	kind := r.FormValue("kind")
	maxW, ok := assetWidths[kind]
	if !ok {
		kind, maxW = "banner", 2000
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "falta el archivo"})
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "no se pudo leer"})
		return
	}
	rel, wd, ht, err := e.Media.SaveAsset(t.UUID, kind, data, maxW)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	models.DB().Create(&models.Asset{TenantID: t.ID, Kind: kind, Path: rel, ContentHash: media.Hash(data), Width: wd, Height: ht, Bytes: int64(len(data))})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": "/media/" + rel, "width": wd, "height": ht})
}

// SaveMercadoPago guarda el access token cifrado (vacío = borrarlo).
func (e *Editor) SaveMercadoPago(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	var body struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "ilegible"})
		return
	}
	tok := strings.TrimSpace(body.AccessToken)
	if tok != "" && !strings.HasPrefix(tok, "APP_USR-") && !strings.HasPrefix(tok, "TEST-") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "el access token de Mercado Pago empieza con APP_USR- o TEST-"})
		return
	}
	if err := secrets.Set(t.ID, secrets.MercadoPagoToken, tok); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "no se pudo guardar"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "has_access_token": tok != ""})
}

func (e *Editor) Logout(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	if c, err := r.Cookie(cookieName); err == nil {
		models.DB().Where("token_hash = ?", hashToken(c.Value)).Delete(&models.EditorSession{})
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
