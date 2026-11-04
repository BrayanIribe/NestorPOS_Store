package admin

import (
	"net/http"
	"strings"

	"nestorpos_store/src/models"
)

// Conectores — Nestor POS (npos) alimenta el catálogo de la tienda por su canal
// de sucursal: en npos se da de alta un «sistema conectado» con la dirección de
// esta tienda y la llave que se genera aquí. La llave se muestra UNA vez; aquí
// sólo se guarda su SHA-256.

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (h *Handler) conectores(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Conectores", SecConectores)
	h.renderConectores(w, r, v, "")
}

func (h *Handler) renderConectores(w http.ResponseWriter, r *http.Request, v *view, nuevaLlave string) {
	t := v.Tenant
	db := models.DB()
	var npos, publicados, pend, fallidos int64
	db.Model(&models.Product{}).Where("tenant_id = ? AND source = ? AND deleted = ?", t.ID, "npos", false).Count(&npos)
	db.Model(&models.Product{}).Where("tenant_id = ? AND source = ? AND deleted = ? AND is_hidden = ?", t.ID, "npos", false, false).Count(&publicados)
	db.Model(&models.InboxMessage{}).Where("tenant_id = ? AND status = ?", t.ID, models.InboxPending).Count(&pend)
	db.Model(&models.InboxMessage{}).Where("tenant_id = ? AND status = ?", t.ID, models.InboxFailed).Count(&fallidos)
	v.Data["conectado"] = t.BranchKeyHash != ""
	v.Data["pista"] = t.BranchKeyHint
	v.Data["llave"] = nuevaLlave
	v.Data["url"] = requestOrigin(r)
	v.Data["npos"], v.Data["publicados"], v.Data["pendientes"], v.Data["fallidos"] = npos, publicados, pend, fallidos
	render(w, tConectores, v)
}

func (h *Handler) conectoresPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Conectores", SecConectores)
	t := v.Tenant
	switch r.PostFormValue("accion") {
	case "generar":
		key := "nsk_" + randToken(24)
		models.DB().Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
			"branch_key_hash": models.HashBranchKey(key), "branch_key_hint": key[len(key)-4:]})
		v.Tenant = models.InstanceTenant()
		v.Aviso = "Llave nueva generada. Cópiala ahora: no se vuelve a mostrar. La anterior dejó de funcionar."
		h.renderConectores(w, r, v, key)
		return
	case "desconectar":
		models.DB().Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{"branch_key_hash": "", "branch_key_hint": ""})
		redirect(w, r, "/admin/conectores?aviso=guardado")
		return
	}
	redirect(w, r, "/admin/conectores")
}
