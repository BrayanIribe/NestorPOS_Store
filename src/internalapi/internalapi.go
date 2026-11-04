// Package internalapi: el plano de control. Lo llama Fact (nfact), nunca el público.
//
// Flujo de alta (configurar desde npos → nfact):
//
//	POS  ──POST /api/v1/nestor/store/provision {key}──▶  Fact (valida licencia y add-on)
//	Fact ──POST /internal/v1/tenants──────────────────▶  Tienda (crea tenant + api key)
//	Fact ◀── {slug, store_url, ingest_url, branch_api_key}
//	POS  ◀── lo mismo → crea SOLO el sistema conectado (push, categorías preset)
//
// Autenticación: Authorization: Bearer <STORE_INTERNAL_SECRET> + lista blanca de IPs
// opcional (STORE_INTERNAL_ALLOW_IPS = la IP de Fact).
package internalapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"nestorpos_store/src/config"
	"nestorpos_store/src/editor"
	"nestorpos_store/src/httpx"
	"nestorpos_store/src/ingest"
	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/textutil"
	"nestorpos_store/src/theme"
)

type API struct {
	Cfg        *config.Config
	Themes     *theme.Registry
	Invalidate func()
}

func (a *API) Routes(r *mux.Router) {
	s := r.PathPrefix("/internal/v1").Subrouter()
	s.HandleFunc("/tenants", a.auth(a.Provision)).Methods("POST")
	s.HandleFunc("/tenants/{uuid}", a.auth(a.Get)).Methods("GET")
	s.HandleFunc("/tenants/{uuid}/license", a.auth(a.License)).Methods("PUT")
	s.HandleFunc("/tenants/{uuid}/editor-session", a.auth(a.EditorSession)).Methods("POST")
	s.HandleFunc("/tenants/{uuid}/rotate-key", a.auth(a.RotateKey)).Methods("POST")
	s.HandleFunc("/tenants/{uuid}/slug", a.auth(a.Slug)).Methods("PUT")
	s.HandleFunc("/tenants/{uuid}/domain", a.auth(a.Domain)).Methods("PUT")
	s.HandleFunc("/stats", a.auth(a.Stats)).Methods("GET")
	// Consulta de Caddy (on_demand_tls → ask): ¿emito certificado para este dominio?
	// Sin bearer (Caddy no lo manda) pero sólo responde sí/no.
	s.HandleFunc("/tls/allow", a.TLSAllow).Methods("GET")
}

func (a *API) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.Cfg.InternalSecret == "" {
			httpx.Error(w, http.StatusServiceUnavailable, "disabled", "API interna deshabilitada (falta STORE_INTERNAL_SECRET)")
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(a.Cfg.InternalSecret)) != 1 {
			httpx.Error(w, http.StatusUnauthorized, "unauthorized", "secreto interno inválido")
			return
		}
		if len(a.Cfg.InternalAllowIPs) > 0 && !httpx.IPAllowed(strings.Join(a.Cfg.InternalAllowIPs, ","), httpx.ClientIP(r)) {
			httpx.Error(w, http.StatusForbidden, "ip_not_allowed", "IP no autorizada")
			return
		}
		next(w, r)
	}
}

type provisionReq struct {
	CustomerID   uint   `json:"customer_id"`
	LicenseID    uint   `json:"license_id"`
	BusinessName string `json:"business_name"`
	Slug         string `json:"slug"`
	UIPreset     string `json:"ui_preset"` // nc_ui_presets de Fact → plantilla sugerida
	Theme        string `json:"theme"`
}

type tenantOut struct {
	UUID          string     `json:"tenant_uuid"`
	Slug          string     `json:"slug"`
	Name          string     `json:"name"`
	Status        string     `json:"status"`
	StoreURL      string     `json:"store_url"`
	IngestURL     string     `json:"ingest_url"`
	BranchAPIKey  string     `json:"branch_api_key,omitempty"`
	KeyHint       string     `json:"branch_api_key_hint"`
	Theme         string     `json:"theme"`
	AlreadyExists bool       `json:"already_exists,omitempty"`
	ConfigVersion int        `json:"config_version"`
	LastSnapshot  *time.Time `json:"last_snapshot_at"`
	LastInbox     *time.Time `json:"last_inbox_at"`
	ScaleSuspect  bool       `json:"scale_suspect"`
	// Lo que el POS debe registrar en /settings/connected-systems. Va armado aquí para
	// que el POS no tenga que conocer las reglas (push, is_master=false, categorías).
	ConnectedSystem map[string]any `json:"connected_system"`
}

// storeSyncCategories: lo que la tienda necesita del POS y NADA más. Todo lo demás
// apagado explícitamente (ausente = encendido en el POS). `stocks` viene apagada por
// omisión en el POS y aquí se enciende; `users` nunca (lleva hashes de contraseña).
var storeSyncCategories = map[string]bool{
	"products": true, "product_taxonomy": true, "price_books": true, "stocks": true, "offers": true,
	"business_branding": true, "business_general": true, "business_fiscal": false,
	"customers": false, "suppliers": false, "mixmatch": false, "assemblies": false, "product_price_replacements": false,
	"tablajeria": false, "production": false, "users": false, "pos_cat_movimientos": false,
	"settings_general": false, "settings_pos_permissions": false, "settings_pos_behavior": false,
	"settings_cloud": false, "settings_loyalty": false, "settings_email_login": false,
	"product_additional_codes": false, "label_templates": false, "user_profiles": false, "chat": false, "workflows": false,
}

func (a *API) out(t *models.Tenant, key string) tenantOut {
	cfg := storecfg.ForTenant(t, false)
	o := tenantOut{UUID: t.UUID, Slug: t.Slug, Name: t.Name, Status: t.Status, StoreURL: storeURL(a.Cfg, t),
		IngestURL: a.Cfg.IngestBaseURL, BranchAPIKey: key, KeyHint: t.BranchKeyHint, Theme: cfg.Theme,
		ConfigVersion: t.ConfigVersion, LastSnapshot: t.LastSnapshotAt, LastInbox: t.LastInboxAt, ScaleSuspect: t.ScaleSuspect}
	o.ConnectedSystem = map[string]any{
		"name": "Tienda en línea", "ip_address": a.Cfg.IngestBaseURL, "sync_mode": "push", "is_enabled": true,
		"sync_categories": storeSyncCategories,
	}
	if key != "" {
		o.ConnectedSystem["api_key"] = key
	}
	return o
}

func storeURL(c *config.Config, t *models.Tenant) string {
	if t.CustomDomain != nil && *t.CustomDomain != "" {
		return "https://" + *t.CustomDomain
	}
	return c.StoreURL(t.Slug)
}

func newKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Provision es idempotente por (customer_id, license_id): repetirlo devuelve la misma
// tienda SIN la llave (sólo se entrega una vez; si el POS la perdió, rotate-key).
func (a *API) Provision(w http.ResponseWriter, r *http.Request) {
	var req provisionReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil || req.CustomerID == 0 {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "customer_id requerido")
		return
	}
	db := models.DB()
	var existing models.Tenant
	if db.Where("customer_id = ? AND license_id = ?", req.CustomerID, req.LicenseID).First(&existing).Error == nil {
		o := a.out(&existing, "")
		o.AlreadyExists = true
		httpx.WriteJSON(w, http.StatusOK, o)
		return
	}
	name := strings.TrimSpace(req.BusinessName)
	if name == "" {
		name = "Mi tienda"
	}
	slug := strings.ToLower(strings.TrimSpace(req.Slug))
	if slug != "" && !textutil.ValidStoreSlug(slug) {
		httpx.Error(w, http.StatusBadRequest, "invalid_slug", "slug inválido (3–40, minúsculas, números y guiones)")
		return
	}
	if slug == "" {
		slug = suggestSlug(name)
	} else if taken(slug) {
		httpx.Error(w, http.StatusConflict, "slug_taken", "ese nombre de tienda ya está ocupado")
		return
	}
	themeID := req.Theme
	if a.Themes.Get(themeID).ID != themeID {
		themeID = a.Themes.ForPreset(req.UIPreset)
	}
	key := newKey()
	t := models.Tenant{UUID: uuid.NewString(), Slug: slug, Name: name, CustomerID: req.CustomerID, LicenseID: req.LicenseID,
		Status: models.TenantActive, BranchKeyHash: models.HashBranchKey(key), BranchKeyHint: key[len(key)-4:]}
	cfg := storecfg.FallbackForTenant(&t, themeID)
	t.ConfigPublished = cfg.JSON()
	t.ConfigDraft = t.ConfigPublished
	t.ConfigVersion = 1
	now := time.Now().UTC()
	t.PublishedAt = &now
	if err := db.Create(&t).Error; err != nil {
		httpx.Error(w, http.StatusConflict, "conflict", "no se pudo crear la tienda: "+err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, a.out(&t, key))
}

func suggestSlug(name string) string {
	base := textutil.Slugify(name, 36)
	if len(base) < 3 {
		base = "tienda-" + base
	}
	if !textutil.ValidStoreSlug(base) {
		base = "tienda-" + base
	}
	slug := base
	for i := 2; taken(slug) && i < 60; i++ {
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return slug
}

func taken(slug string) bool {
	var n int64
	models.DB().Model(&models.Tenant{}).Where("slug = ?", slug).Count(&n)
	return n > 0
}

func (a *API) tenant(w http.ResponseWriter, r *http.Request) *models.Tenant {
	t, err := models.FindTenantByUUID(mux.Vars(r)["uuid"])
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "tienda inexistente")
		return nil
	}
	return t
}

func (a *API) Get(w http.ResponseWriter, r *http.Request) {
	if t := a.tenant(w, r); t != nil {
		httpx.WriteJSON(w, http.StatusOK, a.out(t, ""))
	}
}

// License: Fact apaga o prende la tienda (add-on vencido, licencia revocada). La
// tienda suspendida muestra un aviso y su canal de sucursal contesta "reintentable":
// el POS guarda la cola y la entrega al reactivarse, sin perder nada.
func (a *API) License(w http.ResponseWriter, r *http.Request) {
	t := a.tenant(w, r)
	if t == nil {
		return
	}
	var body struct {
		Active bool   `json:"active"`
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body)
	status := models.TenantSuspended
	if body.Active {
		status = models.TenantActive
	}
	models.DB().Model(t).Updates(map[string]any{"status": status, "status_reason": body.Reason})
	a.Invalidate()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "status": status})
}

func (a *API) EditorSession(w http.ResponseWriter, r *http.Request) {
	t := a.tenant(w, r)
	if t == nil {
		return
	}
	var body struct {
		CreatedBy string `json:"created_by"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body)
	tok, exp, err := editor.MintLink(t.ID, body.CreatedBy)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "error", "no se pudo crear la sesión")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "url": storeURL(a.Cfg, t) + "/_editor?t=" + tok, "expires_at": exp})
}

func (a *API) RotateKey(w http.ResponseWriter, r *http.Request) {
	t := a.tenant(w, r)
	if t == nil {
		return
	}
	key := newKey()
	models.DB().Model(t).Updates(map[string]any{"branch_key_hash": models.HashBranchKey(key), "branch_key_hint": key[len(key)-4:]})
	t.BranchKeyHint = key[len(key)-4:]
	httpx.WriteJSON(w, http.StatusOK, a.out(t, key))
}

// Slug: el reclamo es sincrónico (el comercio está viendo la pantalla), igual que el
// slug de la agenda. La unicidad la decide el índice único.
func (a *API) Slug(w http.ResponseWriter, r *http.Request) {
	t := a.tenant(w, r)
	if t == nil {
		return
	}
	var body struct {
		Slug string `json:"slug"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body)
	slug := strings.ToLower(strings.TrimSpace(body.Slug))
	if !textutil.ValidStoreSlug(slug) {
		httpx.Error(w, http.StatusBadRequest, "invalid_slug", "usa de 3 a 40 letras minúsculas, números y guiones")
		return
	}
	if slug != t.Slug && taken(slug) {
		httpx.Error(w, http.StatusConflict, "slug_taken", "ese nombre ya está ocupado")
		return
	}
	if err := models.DB().Model(t).Update("slug", slug).Error; err != nil {
		httpx.Error(w, http.StatusConflict, "slug_taken", "ese nombre ya está ocupado")
		return
	}
	t.Slug = slug
	a.Invalidate()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "slug": slug, "store_url": storeURL(a.Cfg, t)})
}

// Domain registra un dominio propio (tienda.minegocio.mx). El comercio crea un CNAME
// hacia el borde de tiendas; el certificado lo emite Caddy bajo demanda (ver TLSAllow).
func (a *API) Domain(w http.ResponseWriter, r *http.Request) {
	t := a.tenant(w, r)
	if t == nil {
		return
	}
	var body struct {
		Domain string `json:"domain"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body)
	d := strings.ToLower(strings.TrimSpace(body.Domain))
	if d == "" {
		models.DB().Model(t).Update("custom_domain", nil)
		a.Invalidate()
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if strings.HasSuffix(d, "."+a.Cfg.BaseDomain) || !strings.Contains(d, ".") || strings.ContainsAny(d, "/: ") {
		httpx.Error(w, http.StatusBadRequest, "invalid_domain", "dominio inválido")
		return
	}
	if err := models.DB().Model(t).Update("custom_domain", d).Error; err != nil {
		httpx.Error(w, http.StatusConflict, "domain_taken", "ese dominio ya pertenece a otra tienda")
		return
	}
	a.Invalidate()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "domain": d, "cname_target": "tiendas." + a.Cfg.BaseDomain})
}

func (a *API) TLSAllow(w http.ResponseWriter, r *http.Request) {
	d := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	ok := false
	if strings.HasSuffix(d, "."+a.Cfg.BaseDomain) {
		_, err := models.FindTenantBySlug(strings.TrimSuffix(d, "."+a.Cfg.BaseDomain))
		ok = err == nil
	} else if d != "" {
		_, err := models.FindTenantByDomain(d)
		ok = err == nil
	}
	if !ok {
		http.Error(w, "no", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (a *API) Stats(w http.ResponseWriter, r *http.Request) {
	db := models.DB()
	var tenants, products, orders, pending int64
	db.Model(&models.Tenant{}).Count(&tenants)
	db.Model(&models.Product{}).Where("deleted = ?", false).Count(&products)
	db.Model(&models.Order{}).Count(&orders)
	db.Model(&models.InboxMessage{}).Where("status = ?", models.InboxPending).Count(&pending)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tenants": tenants, "products": products, "orders": orders,
		"inbox_pending": pending, "unknown_kinds_seen": ingest.UnknownKindsSeen()})
}
