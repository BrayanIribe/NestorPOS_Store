package admin

import (
	"net/http"
	"strings"

	"nestorpos_store/src/ingest"
	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
)

// Cómo se acomoda el catálogo de npos en la tienda (ver models/posclass.go).
type classOpt struct {
	Key, Label, Help string
	Count            int64
	Samples          string
}

var classLabels = map[string]string{models.PosSection: "Departamentos", models.PosFamily: "Familias", models.PosSubfamily: "Subfamilias"}

func (h *Handler) classOptions(tenantID uint) []classOpt {
	out := []classOpt{}
	for _, k := range []string{models.PosSection, models.PosFamily, models.PosSubfamily} {
		o := classOpt{Key: k, Label: classLabels[k] + " de Nestor POS"}
		models.DB().Model(&models.PosClass{}).Where("tenant_id = ? AND kind = ? AND deleted = ?", tenantID, k, false).Count(&o.Count)
		var names []string
		models.DB().Model(&models.PosClass{}).Where("tenant_id = ? AND kind = ? AND deleted = ?", tenantID, k, false).
			Order("name").Limit(3).Pluck("name", &names)
		o.Samples = strings.Join(names, ", ")
		out = append(out, o)
	}
	return out
}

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
	cfg := storecfg.ForTenant(t, false)
	dept := cfg.Catalog.DeptSource
	if !models.ValidPosKind(dept) {
		dept = models.PosSection
	}
	if _, ok := v.Data["depto"]; !ok {
		v.Data["depto"], v.Data["marca"] = dept, cfg.Catalog.BrandSource
	}
	_ = models.EnsurePosClasses(models.DB(), t.ID) // tiendas conectadas antes de las clasificaciones crudas
	v.Data["clases"] = h.classOptions(t.ID)
	v.Data["filtro"] = classLabels[models.FacetKindFor(dept)]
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
	case "clasificar":
		h.conectoresClasificar(w, r, v)
		return
	case "desconectar":
		models.DB().Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{"branch_key_hash": "", "branch_key_hint": ""})
		redirect(w, r, "/admin/connectors?notice=saved")
		return
	}
	redirect(w, r, "/admin/connectors")
}

// conectoresClasificar guarda qué clasificación de npos es el departamento y cuál
// la marca, y reacomoda el catálogo en ese momento con lo que ya llegó. Cambiar el
// departamento reinicia el orden, las imágenes y los ocultos de los departamentos
// (son de los departamentos anteriores): se pide confirmar.
func (h *Handler) conectoresClasificar(w http.ResponseWriter, r *http.Request, v *view) {
	t := v.Tenant
	dept, brand := r.PostFormValue("depto"), r.PostFormValue("marca")
	if !models.ValidPosKind(dept) {
		dept = models.PosSection
	}
	if brand != "" && !models.ValidPosKind(brand) {
		brand = ""
	}
	cfg := storecfg.ForTenant(t, false)
	cur := cfg.Catalog.DeptSource
	if !models.ValidPosKind(cur) {
		cur = models.PosSection
	}
	changed := dept != cur
	custom := len(cfg.Catalog.DepartmentOrder) > 0 || len(cfg.Catalog.DepartmentImages) > 0 || len(cfg.Catalog.ExcludedDepartments) > 0
	if changed && custom && r.PostFormValue("confirmar") != "1" {
		v.Data["depto"], v.Data["marca"], v.Data["confirmar"] = dept, brand, true
		h.renderConectores(w, r, v, "")
		return
	}
	err := updateConfig(models.DB(), t, func(c *storecfg.Config) {
		c.Catalog.DeptSource, c.Catalog.BrandSource = dept, brand
		if dept == models.PosSection {
			c.Catalog.DeptSource = "" // el de siempre
		}
		if changed {
			c.Catalog.DepartmentOrder, c.Catalog.DepartmentImages, c.Catalog.ExcludedDepartments = nil, nil, nil
		}
	})
	if err != nil {
		v.Error = "No se pudo guardar: " + err.Error()
		h.renderConectores(w, r, v, "")
		return
	}
	ingest.RecountDepartments(t.ID) // reacomoda departamentos, categorías y marca ya
	h.touch(t.ID)
	redirect(w, r, "/admin/connectors?notice=saved")
}
