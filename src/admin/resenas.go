package admin

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
)

// Reseñas: el comercio publica u oculta las que dejaron sus compradores (nunca
// edita ni crea) y configura cómo se piden y se muestran. Aquí también va la
// política de devoluciones que se declara a Google.

type reviewRow struct {
	models.Review
	Product, ProductURL, When string
	Order                     string
	OrderID                   uint
}

var reviewFilters = []struct{ Key, Label string }{
	{models.ReviewPending, "Por revisar"}, {models.ReviewPublished, "Publicadas"}, {models.ReviewHidden, "Ocultas"},
}

func (h *Handler) resenas(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Reseñas", SecCatalogo)
	h.renderResenas(w, r, v)
}

func (h *Handler) renderResenas(w http.ResponseWriter, r *http.Request, v *view) {
	t := v.Tenant
	db := models.DB()
	f := r.URL.Query().Get("f")
	if f == "" {
		f = models.ReviewPending
	}
	counts := map[string]int64{}
	for _, rf := range reviewFilters {
		var n int64
		db.Model(&models.Review{}).Where("tenant_id = ? AND status = ?", t.ID, rf.Key).Count(&n)
		counts[rf.Key] = n
	}
	var rs []models.Review
	db.Where("tenant_id = ? AND status = ?", t.ID, f).Order("id DESC").Limit(100).Find(&rs)
	names, slugs, orders := map[string]string{}, map[string]string{}, map[uint]string{}
	var uuids []string
	var oids []uint
	for _, rv := range rs {
		uuids, oids = append(uuids, rv.ProductUUID), append(oids, rv.OrderID)
	}
	if len(uuids) > 0 {
		var ps []models.Product
		db.Select("sync_uuid, name, slug").Where("tenant_id = ? AND sync_uuid IN ?", t.ID, uuids).Find(&ps)
		for _, p := range ps {
			names[p.SyncUUID], slugs[p.SyncUUID] = p.Name, p.Slug
		}
		var os []models.Order
		db.Select("id, number").Where("id IN ?", oids).Find(&os)
		for _, o := range os {
			orders[o.ID] = o.Number
		}
	}
	rows := make([]reviewRow, 0, len(rs))
	for _, rv := range rs {
		row := reviewRow{Review: rv, Product: names[rv.ProductUUID], When: rv.CreatedAt.In(h.loc()).Format("02/01/2006 15:04"),
			Order: orders[rv.OrderID], OrderID: rv.OrderID}
		if s := slugs[rv.ProductUUID]; s != "" && v.StoreURL != "" {
			row.ProductURL = strings.TrimRight(v.StoreURL, "/") + "/p/" + s
		}
		rows = append(rows, row)
	}
	cfg := storecfg.ForTenant(t, false)
	v.Data["resenas"], v.Data["filtros"], v.Data["conteos"], v.Data["f"] = rows, reviewFilters, counts, f
	if len(v.Form) == 0 {
		v.Form.Set("min", strconv.Itoa(cfg.Reviews.MinToShow))
		v.Form.Set("devoluciones", strconv.Itoa(cfg.SEO.ReturnDays))
		if !cfg.Reviews.Off {
			v.Form.Set("activas", "1")
		}
		if cfg.Reviews.AutoPublish {
			v.Form.Set("auto", "1")
		}
	}
	render(w, tResenas, v)
}

// updateConfig aplica un cambio a la configuración publicada y al borrador.
func updateConfig(tx *gorm.DB, t *models.Tenant, fn func(*storecfg.Config)) error {
	pub := storecfg.ForTenant(t, false)
	fn(pub)
	vals := map[string]any{"config_published": pub.JSON()}
	if strings.TrimSpace(t.ConfigDraft) != "" {
		draft := storecfg.ForTenant(t, true)
		fn(draft)
		vals["config_draft"] = draft.JSON()
	}
	return tx.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(vals).Error
}

func (h *Handler) resenasPost(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Reseñas", SecCatalogo)
	t := v.Tenant
	db := models.DB()
	who := firstNonEmpty(v.User.Name, v.User.Email)
	back := "/admin/catalogo/resenas?f=" + r.URL.Query().Get("f")
	switch acc := r.PostFormValue("accion"); acc {
	case "publicar", "ocultar":
		id, _ := strconv.Atoi(r.PostFormValue("id"))
		var rv models.Review
		if db.Where("id = ? AND tenant_id = ?", id, t.ID).First(&rv).Error != nil {
			http.NotFound(w, r)
			return
		}
		st := models.ReviewHidden
		vals := map[string]any{"moderated_by": who}
		if acc == "publicar" {
			st = models.ReviewPublished
			if rv.PublishedAt == nil {
				vals["published_at"] = time.Now().UTC()
			}
		}
		vals["status"] = st
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&models.Review{}).Where("id = ?", rv.ID).Updates(vals).Error; err != nil {
				return err
			}
			return models.RecountRating(tx, t.ID, rv.ProductUUID)
		})
		if err != nil {
			v.Error = "No se pudo guardar: " + err.Error()
			h.renderResenas(w, r, v)
			return
		}
	case "config":
		minN, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("min")))
		days, err2 := strconv.Atoi(strings.TrimSpace(r.PostFormValue("devoluciones")))
		if err != nil || minN < 1 || minN > 50 {
			v.Error, v.Form = "Mínimo de reseñas: de 1 a 50.", r.PostForm
			h.renderResenas(w, r, v)
			return
		}
		if err2 != nil || days < -1 || days > 365 {
			v.Error, v.Form = "Días de devolución: -1 (no se aceptan), 0 (no declarar) o de 1 a 365.", r.PostForm
			h.renderResenas(w, r, v)
			return
		}
		err = updateConfig(db, t, func(c *storecfg.Config) {
			c.Reviews.Off = r.PostFormValue("activas") != "1"
			c.Reviews.AutoPublish = r.PostFormValue("auto") == "1"
			c.Reviews.MinToShow = minN
			c.SEO.ReturnDays = days
		})
		if err != nil {
			v.Error = "No se pudo guardar: " + err.Error()
			h.renderResenas(w, r, v)
			return
		}
	default:
		http.Error(w, "acción desconocida", http.StatusBadRequest)
		return
	}
	h.touch(t.ID)
	redirect(w, r, fmt.Sprintf("%s&aviso=guardado", back))
}
