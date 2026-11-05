package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"nestorpos_store/src/editor"
	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/theme"
)

// Editor visual (docs/EDITOR_VISUAL.md). La tienda real en un iframe
// (?_preview=1&_edit=1) y un panel para acomodar la portada y el encabezado. Todo
// se escribe en el BORRADOR; «Publicar» lo copia a lo que ve el público y guarda
// una versión (las últimas 20). Un candado por tienda evita que dos personas se
// pisen: escribe sólo quien lo tiene (latido cada 20 s; sin latido 60 s, se libera).

var tEditor = template.Must(template.New("").Funcs(funcs).ParseFS(files, "templates/editor.html"))

func (h *Handler) routesEditor(a *mux.Router) {
	a.HandleFunc("/editor", h.need(SecApariencia, h.editorPage)).Methods("GET")
	a.HandleFunc("/editor/api/state", h.need(SecApariencia, h.edState)).Methods("GET")
	a.HandleFunc("/editor/api/lock", h.need(SecApariencia, h.edLock)).Methods("POST")
	a.HandleFunc("/editor/api/unlock", h.need(SecApariencia, h.edUnlock)).Methods("POST")
	a.HandleFunc("/editor/api/draft", h.need(SecApariencia, h.edDraft)).Methods("POST")
	a.HandleFunc("/editor/api/publish", h.need(SecApariencia, h.edPublish)).Methods("POST")
	a.HandleFunc("/editor/api/discard", h.need(SecApariencia, h.edDiscard)).Methods("POST")
	a.HandleFunc("/editor/api/restore", h.need(SecApariencia, h.edRestore)).Methods("POST")
	a.HandleFunc("/editor/api/preview-link", h.need(SecApariencia, h.edVista)).Methods("POST")
	a.HandleFunc("/editor/api/upload", h.need(SecApariencia, h.edUpload)).Methods("POST")
}

func (h *Handler) editorPage(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Editor visual", SecApariencia)
	if v.Tenant == nil {
		http.NotFound(w, r)
		return
	}
	// Sesión del editor para la vista previa: el iframe es la tienda (mismo
	// origen) y sólo con ella pinta el borrador.
	if err := editor.OpenCookie(w, v.Tenant.ID, firstNonEmpty(v.User.Name, v.User.Email), secureRequest(r)); err != nil {
		http.Error(w, "No se pudo abrir el editor", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("X-Frame-Options", "DENY")
	if err := tEditor.ExecuteTemplate(w, "editor", v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ---- utilidades ----

func edJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func edErr(w http.ResponseWriter, status int, msg string) {
	edJSON(w, status, map[string]any{"ok": false, "error": msg})
}

type edBody struct {
	Tab      string             `json:"tab"`
	Take     bool               `json:"take"`
	ID       uint               `json:"id"`
	Home     []storecfg.Section `json:"home"`
	Header   *storecfg.Header   `json:"header"`
	Footer   *edFooter          `json:"footer"`
	Floating *storecfg.Floating `json:"floating"`
	Layout   *edPages           `json:"layout"`
}

// edPages: ficha, catálogo y checkout, más las dos notas del checkout que ya
// existían (Checkout.DeliveryNote / ConfirmationNote).
type edPages struct {
	storecfg.Layout
	DeliveryNote     string `json:"delivery_note"`
	ConfirmationNote string `json:"confirmation_note"`
}

// edFooter: lo del pie que toca el editor (las columnas viejas se derivan).
type edFooter struct {
	Custom       bool                   `json:"custom"`
	Blocks       []storecfg.FooterBlock `json:"blocks"`
	Bg           string                 `json:"bg"`
	Fg           string                 `json:"fg"`
	Link         string                 `json:"link"`
	ShowPayments bool                   `json:"show_payments"`
	Legal        string                 `json:"legal"`
}

// edLayout: todo lo que acomoda el editor, tal como se pinta.
func (h *Handler) edLayout(cfg *storecfg.Config) map[string]any {
	home, header := h.layoutOf(cfg)
	f := cfg.Footer
	fl := cfg.EffectiveFloating()
	if fl == nil {
		fl = []storecfg.FloatButton{}
	}
	return map[string]any{
		"home": home, "header": header,
		"footer":   edFooter{Custom: f.Custom, Blocks: nonNilBlocks(cfg.EffectiveFooter()), Bg: f.Bg, Fg: f.Fg, Link: f.Link, ShowPayments: f.ShowPayments, Legal: f.Legal},
		"floating": map[string]any{"custom": cfg.Floating.Custom, "buttons": fl}, // buttons siempre lista
		"layout":   edPages{Layout: withBlocks(cfg.Layout), DeliveryNote: cfg.Checkout.DeliveryNote, ConfirmationNote: cfg.Checkout.ConfirmationNote},
		"slots":    cfg.Header.Custom || (h.Themes != nil && h.Themes.Get(cfg.Theme).Header == "mega"),
	}
}

func readEdBody(r *http.Request) (edBody, error) {
	var b edBody
	err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&b)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	b.Tab = clipS(b.Tab, 40)
	return b, err
}

func (h *Handler) edOwner(r *http.Request, tab string) (owner, name string) {
	cur := FromContext(r.Context())
	if cur == nil {
		return "", ""
	}
	return fmt.Sprintf("%d:%s", cur.Session.ID, tab), firstNonEmpty(cur.User.Name, cur.User.Email)
}

func edUserID(r *http.Request) uint {
	if cur := FromContext(r.Context()); cur != nil {
		return cur.User.ID
	}
	return 0
}

type lockInfo struct {
	Mine   bool      `json:"mine"`
	Self   bool      `json:"self,omitempty"` // lo tiene el mismo usuario en otra pestaña o equipo
	Holder string    `json:"holder,omitempty"`
	Since  time.Time `json:"since,omitempty"`
}

// takeLock toma (o renueva) el candado. Sin take, falla si otro lo tiene vigente.
func takeLock(tenantID, userID uint, owner, name string, take bool) (lockInfo, error) {
	var out lockInfo
	err := models.DB().Transaction(func(tx *gorm.DB) error {
		var l models.EditorLock
		err := tx.Where("tenant_id = ?", tenantID).First(&l).Error
		now := time.Now().UTC()
		live := err == nil && now.Sub(l.HeartbeatAt) < models.EditorLockTTL
		if live && l.Owner != owner && !take {
			out = lockInfo{Mine: false, Holder: l.UserName, Since: l.HeartbeatAt, Self: l.UserID == userID}
			return nil
		}
		out = lockInfo{Mine: true}
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&models.EditorLock{TenantID: tenantID, UserID: userID, Owner: owner, UserName: name, HeartbeatAt: now}).Error
	})
	return out, err
}

// mustHoldLock: las escrituras sólo con el candado (y lo renuevan).
func (h *Handler) mustHoldLock(w http.ResponseWriter, r *http.Request, t *models.Tenant, tab string) bool {
	owner, name := h.edOwner(r, tab)
	if owner == "" || tab == "" {
		edErr(w, http.StatusForbidden, "sesión inválida")
		return false
	}
	li, err := takeLock(t.ID, edUserID(r), owner, name, false)
	if err != nil {
		edErr(w, http.StatusInternalServerError, "no se pudo verificar el candado")
		return false
	}
	if !li.Mine {
		msg := "Ahora lo está editando " + li.Holder + "."
		if li.Self {
			msg = "Abriste el editor en otra pestaña o equipo; ahí se está guardando."
		}
		edJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": msg, "lock": li})
		return false
	}
	return true
}

// layoutOf: portada y encabezado tal como se pintan (la portada de la plantilla
// si el comercio nunca la tocó).
func (h *Handler) layoutOf(cfg *storecfg.Config) (home []storecfg.Section, header storecfg.Header) {
	home = cfg.Home
	if len(home) == 0 && h.Themes != nil {
		for _, s := range h.Themes.Get(cfg.Theme).Home {
			cp := s
			cp.Settings = map[string]any{}
			for k, v := range s.Settings {
				cp.Settings[k] = v
			}
			home = append(home, cp)
		}
	}
	if home == nil {
		home = []storecfg.Section{}
	}
	return home, cfg.EffectiveHeader()
}

func (h *Handler) edVersions(tenantID uint) []map[string]any {
	var vs []models.ConfigVersion
	models.DB().Select("id, version, published_by, created_at").Where("tenant_id = ?", tenantID).Order("id DESC").Limit(models.ConfigVersionsKept).Find(&vs)
	out := []map[string]any{}
	for _, v := range vs {
		out = append(out, map[string]any{"id": v.ID, "version": v.Version, "by": v.PublishedBy, "at": v.CreatedAt.In(h.loc()).Format("02/01/2006 15:04")})
	}
	return out
}

// ---- API ----

func (h *Handler) edState(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "", SecApariencia)
	t := v.Tenant
	var fresh models.Tenant
	if models.DB().First(&fresh, t.ID).Error == nil {
		t = &fresh
	}
	draft := storecfg.ForTenant(t, true)
	thID, thName, thHeader := draft.Theme, draft.Theme, ""
	if h.Themes != nil {
		th := h.Themes.Get(draft.Theme)
		thID, thName, thHeader = th.ID, th.Name, th.Header
	}
	var depts []models.Department
	models.DB().Where("tenant_id = ? AND deleted = ?", t.ID, false).Order("name").Find(&depts)
	ds := []map[string]string{}
	for _, d := range depts {
		ds = append(ds, map[string]string{"uuid": d.SyncUUID, "name": d.Name})
	}
	types := []map[string]any{}
	for _, it := range storecfg.HeaderItemTypes {
		types = append(types, map[string]any{"type": it.Type, "name": it.Name, "icon": it.Icon, "required": it.Required, "single": it.Single})
	}
	icons := map[string]template.HTML{}
	for _, k := range []string{"home", "grid", "search", "cart", "user", "tag", "map-pin", "file-text", "whatsapp", "arrow-right",
		"star", "bag", "percent", "check", "info", "utensils", "plus", "trash", "chevron-down", "x", "menu", "laptop", "phone"} {
		icons[k] = theme.Icon(k)
	}
	for _, st := range theme.SectionTypes {
		icons[st.Icon] = theme.Icon(st.Icon)
	}
	var l models.EditorLock
	lock := lockInfo{}
	if models.DB().Where("tenant_id = ?", t.ID).First(&l).Error == nil && time.Since(l.HeartbeatAt) < models.EditorLockTTL {
		owner, _ := h.edOwner(r, clipS(r.URL.Query().Get("tab"), 40))
		lock = lockInfo{Mine: l.Owner == owner, Holder: l.UserName, Since: l.HeartbeatAt, Self: l.UserID == edUserID(r)}
	}
	hasUnpub := strings.TrimSpace(t.ConfigDraft) != "" && t.ConfigDraft != t.ConfigPublished
	ftypes := []map[string]any{}
	for _, x := range storecfg.FooterBlockTypes {
		ftypes = append(ftypes, map[string]any{"type": x.Type, "name": x.Name, "icon": x.Icon, "title": x.Title, "single": x.Type != "links" && x.Type != "text"})
	}
	fltypes := []map[string]any{}
	for _, x := range storecfg.FloatTypes {
		fltypes = append(fltypes, map[string]any{"type": x.Type, "name": x.Name, "icon": x.Icon, "label": x.Label, "color": x.Color})
		icons[x.Icon] = theme.Icon(x.Icon)
	}
	for _, x := range storecfg.FooterBlockTypes {
		icons[x.Icon] = theme.Icon(x.Icon)
	}
	c := draft.Contact
	out := h.edLayout(draft)
	for k, val := range map[string]any{
		"ok": true, "store_url": v.StoreURL, "store_name": firstNonEmpty(draft.Brand.Name, t.Name, t.POSName),
		"theme":   map[string]any{"id": thID, "name": thName, "header": thHeader, "slots": out["slots"]},
		"version": t.ConfigVersion, "has_unpublished": hasUnpub,
		"section_types": theme.SectionTypes, "header_types": types, "footer_types": ftypes, "float_types": fltypes,
		"float_max": storecfg.FloatingMax, "paths": samplePaths(t),
		"product_types": productTypes(), "departments": ds, "icons": icons,
		"contact": map[string]string{"whatsapp": c.WhatsApp, "phone": c.Phone, "email": c.Email, "map_url": c.MapURL,
			"facebook": draft.Social.Facebook, "instagram": draft.Social.Instagram},
		"lock": lock, "versions": h.edVersions(t.ID), "user": firstNonEmpty(v.User.Name, v.User.Email),
	} {
		out[k] = val
	}
	edJSON(w, http.StatusOK, out)
}

func (h *Handler) edLock(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "", SecApariencia)
	b, err := readEdBody(r)
	if err != nil || b.Tab == "" {
		edErr(w, http.StatusBadRequest, "petición ilegible")
		return
	}
	owner, name := h.edOwner(r, b.Tab)
	li, err := takeLock(v.Tenant.ID, edUserID(r), owner, name, b.Take)
	if err != nil {
		edErr(w, http.StatusInternalServerError, "no se pudo tomar el editor")
		return
	}
	edJSON(w, http.StatusOK, map[string]any{"ok": true, "lock": li})
}

func (h *Handler) edUnlock(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "", SecApariencia)
	b, _ := readEdBody(r)
	owner, _ := h.edOwner(r, b.Tab)
	models.DB().Where("tenant_id = ? AND owner = ?", v.Tenant.ID, owner).Delete(&models.EditorLock{})
	edJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// edDraft guarda la portada y/o el encabezado en el borrador. Sólo esas dos
// partes: lo demás del borrador (y lo que se cambie en otras pantallas del
// gestor) no se toca.
func (h *Handler) edDraft(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "", SecApariencia)
	b, err := readEdBody(r)
	if err != nil {
		edErr(w, http.StatusBadRequest, "petición ilegible")
		return
	}
	if !h.mustHoldLock(w, r, v.Tenant, b.Tab) {
		return
	}
	var t models.Tenant
	if err := models.DB().First(&t, v.Tenant.ID).Error; err != nil {
		edErr(w, http.StatusInternalServerError, "tienda no encontrada")
		return
	}
	draft := storecfg.ForTenant(&t, true)
	if b.Home != nil {
		draft.Home = b.Home
	}
	if b.Header != nil {
		draft.Header = *b.Header
	}
	if f := b.Footer; f != nil {
		draft.Footer.Custom, draft.Footer.Blocks, draft.Footer.Bg, draft.Footer.Fg, draft.Footer.Link = f.Custom, f.Blocks, f.Bg, f.Fg, f.Link
		draft.Footer.ShowPayments, draft.Footer.Legal = f.ShowPayments, f.Legal
	}
	if b.Floating != nil {
		draft.Floating = *b.Floating
	}
	if b.Layout != nil {
		draft.Layout = b.Layout.Layout
		draft.Checkout.DeliveryNote = clipS(b.Layout.DeliveryNote, 300)
		draft.Checkout.ConfirmationNote = clipS(b.Layout.ConfirmationNote, 300)
	}
	editor.SanitizeLayout(draft)
	if err := models.DB().Model(&models.Tenant{}).Where("id = ?", t.ID).Update("config_draft", draft.JSON()).Error; err != nil {
		edErr(w, http.StatusInternalServerError, "no se pudo guardar")
		return
	}
	if h.Invalidate != nil {
		h.Invalidate()
	}
	out := h.edLayout(draft)
	out["ok"], out["has_unpublished"] = true, true
	edJSON(w, http.StatusOK, out)
}

func (h *Handler) edPublish(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "", SecApariencia)
	b, _ := readEdBody(r)
	if !h.mustHoldLock(w, r, v.Tenant, b.Tab) {
		return
	}
	who := firstNonEmpty(v.User.Name, v.User.Email)
	var ver int
	err := models.DB().Transaction(func(tx *gorm.DB) error {
		var t models.Tenant
		if err := tx.First(&t, v.Tenant.ID).Error; err != nil {
			return err
		}
		raw := t.ConfigDraft
		if strings.TrimSpace(raw) == "" {
			raw = t.ConfigPublished
		}
		ver = t.ConfigVersion + 1
		if err := tx.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
			"config_published": raw, "config_draft": raw, "config_version": ver, "published_at": time.Now().UTC(),
		}).Error; err != nil {
			return err
		}
		if err := tx.Create(&models.ConfigVersion{TenantID: t.ID, Version: ver, Config: raw, PublishedBy: who}).Error; err != nil {
			return err
		}
		var keep []uint
		tx.Model(&models.ConfigVersion{}).Where("tenant_id = ?", t.ID).Order("id DESC").Limit(models.ConfigVersionsKept).Pluck("id", &keep)
		if len(keep) > 0 {
			return tx.Where("tenant_id = ? AND id NOT IN ?", t.ID, keep).Delete(&models.ConfigVersion{}).Error
		}
		return nil
	})
	if err != nil {
		edErr(w, http.StatusInternalServerError, "no se pudo publicar")
		return
	}
	h.touch(v.Tenant.ID)
	edJSON(w, http.StatusOK, map[string]any{"ok": true, "version": ver, "versions": h.edVersions(v.Tenant.ID)})
}

func (h *Handler) edDiscard(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "", SecApariencia)
	b, _ := readEdBody(r)
	if !h.mustHoldLock(w, r, v.Tenant, b.Tab) {
		return
	}
	models.DB().Exec("UPDATE tenants SET config_draft = config_published WHERE id = ?", v.Tenant.ID)
	if h.Invalidate != nil {
		h.Invalidate()
	}
	edJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// edRestore: una versión publicada vuelve al BORRADOR (se revisa y se publica).
func (h *Handler) edRestore(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "", SecApariencia)
	b, err := readEdBody(r)
	if err != nil {
		edErr(w, http.StatusBadRequest, "petición ilegible")
		return
	}
	if !h.mustHoldLock(w, r, v.Tenant, b.Tab) {
		return
	}
	var cv models.ConfigVersion
	if models.DB().Where("id = ? AND tenant_id = ?", b.ID, v.Tenant.ID).First(&cv).Error != nil {
		edErr(w, http.StatusNotFound, "esa versión ya no existe")
		return
	}
	models.DB().Model(&models.Tenant{}).Where("id = ?", v.Tenant.ID).Update("config_draft", cv.Config)
	if h.Invalidate != nil {
		h.Invalidate()
	}
	edJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) edVista(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "", SecApariencia)
	tok, exp, err := editor.MintVista(v.Tenant.ID, firstNonEmpty(v.User.Name, v.User.Email))
	if err != nil {
		edErr(w, http.StatusInternalServerError, "no se pudo crear la liga")
		return
	}
	base := strings.TrimRight(v.StoreURL, "/")
	edJSON(w, http.StatusOK, map[string]any{"ok": true, "url": base + "/?_share=" + tok, "expires": exp.In(h.loc()).Format("02/01/2006 15:04")})
}

func nonNilBlocks(b []storecfg.FooterBlock) []storecfg.FooterBlock {
	if b == nil {
		return []storecfg.FooterBlock{}
	}
	return b
}

// withBlocks: la ficha con sus bloques efectivos (para que el editor los liste).
func withBlocks(l storecfg.Layout) storecfg.Layout {
	l.Product.Blocks = l.Product.EffectiveBlocks()
	return l
}

// samplePaths: a qué páginas va el selector del editor (un producto con foto).
func samplePaths(t *models.Tenant) map[string]string {
	out := map[string]string{"home": "/", "listing": "/catalog", "checkout": "/checkout"}
	var p models.Product
	if models.DB().Where("tenant_id = ? AND deleted = ? AND is_hidden = ? AND price_cents > 0", t.ID, false, false).
		Order("has_image DESC, id").First(&p).Error == nil && p.Slug != "" {
		out["product"] = "/p/" + p.Slug
	}
	return out
}

func productTypes() []map[string]any {
	out := []map[string]any{}
	for _, x := range storecfg.ProductBlockTypes {
		out = append(out, map[string]any{"type": x.Type, "name": x.Name, "icon": x.Icon, "title": x.Title})
	}
	return out
}

// edUpload: imagen de una sección (ya recortada en el navegador con imged.js).
func (h *Handler) edUpload(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "", SecApariencia)
	if h.Media == nil || r.MultipartForm == nil {
		edErr(w, http.StatusBadRequest, "falta la imagen")
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		edErr(w, http.StatusBadRequest, "falta la imagen")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 12<<20))
	if err != nil || len(data) == 0 {
		edErr(w, http.StatusBadRequest, "no se pudo leer la imagen")
		return
	}
	rel, wd, ht, err := h.Media.SaveAsset(v.Tenant.UUID, "section", data, 1600)
	if err != nil {
		edErr(w, http.StatusBadRequest, err.Error())
		return
	}
	models.DB().Create(&models.Asset{TenantID: v.Tenant.ID, Kind: "section", Path: rel, ContentHash: media.Hash(data), Width: wd, Height: ht, Bytes: int64(len(data))})
	edJSON(w, http.StatusOK, map[string]any{"ok": true, "url": "/media/" + rel})
}
