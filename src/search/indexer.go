package search

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"nestorpos_store/src/models"
)

func gormExpr(expr string, args ...any) any { return gorm.Expr(expr, args...) }

// settings del índice: qué se busca y cómo se desempata.
var indexSettings = map[string]any{
	"searchableAttributes":             []string{"name", "brand", "unordered(codes)", "department,family", "unordered(description)"},
	"customRanking":                    []string{"desc(has_image)", "desc(sold_units)"},
	"queryLanguages":                   []string{"es"},
	"indexLanguages":                   []string{"es"},
	"ignorePlurals":                    true,
	"removeStopWords":                  true,
	"disableTypoToleranceOnAttributes": []string{"codes"},
	"attributesToRetrieve":             []string{"objectID"},
}

// Run mantiene el índice al día hasta que se cancele el contexto. La instancia
// sirve una sola tienda: tenant() la devuelve fresca en cada vuelta.
func (e *Engine) Run(ctx context.Context, tenant func() *models.Tenant) {
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		if tn := tenant(); tn != nil {
			e.flushUsage(tn.ID)
			if err := e.syncOnce(ctx, tn); err != nil {
				log.Printf("[search] %v", err)
				models.DB().Model(&models.Tenant{}).Where("id = ?", tn.ID).Update("search_error", truncate(err.Error(), 250))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (e *Engine) syncOnce(ctx context.Context, t *models.Tenant) error {
	c, ok := credsFor(t)
	if !ok {
		return nil
	}
	if t.SearchFullAt == nil || time.Since(*t.SearchFullAt) > fullEvery {
		return e.full(ctx, t, c)
	}
	return e.delta(ctx, t, c)
}

type nameIndex map[string]string

func names(tenantID uint) nameIndex {
	db := models.DB()
	out := nameIndex{}
	var ds []models.Department
	db.Select("sync_uuid, name").Where("tenant_id = ?", tenantID).Find(&ds)
	for _, d := range ds {
		out[d.SyncUUID] = d.Name
	}
	var fs []models.Family
	db.Select("sync_uuid, name").Where("tenant_id = ?", tenantID).Find(&fs)
	for _, f := range fs {
		out[f.SyncUUID] = f.Name
	}
	return out
}

func indexable(p *models.Product) bool { return !p.Deleted && !p.IsHidden && p.PriceCents > 0 }

func record(p *models.Product, n nameIndex) map[string]any {
	codes := []string{}
	for _, c := range []string{p.AlternCode, p.Barcode, p.SupplierCode} {
		if c = strings.TrimSpace(c); c != "" {
			codes = append(codes, c)
		}
	}
	desc := p.Description
	if utf8.RuneCountInString(desc) > 1500 {
		desc = string([]rune(desc)[:1500])
	}
	return map[string]any{
		"objectID": p.SyncUUID, "name": p.Name, "brand": p.EffectiveBrand(), "codes": codes,
		"department": n[p.DepartmentUUID], "family": n[p.FamilyUUID], "description": desc,
		"sold_units": p.SoldUnits, "has_image": p.HasImage, "price": float64(p.PriceCents) / 100,
	}
}

func idxPath(index, rest string) string { return "/1/indexes/" + url.PathEscape(index) + rest }

type taskResp struct {
	TaskID int64 `json:"taskID"`
}

func (e *Engine) batch(ctx context.Context, c *creds, index string, reqs []map[string]any) (int64, error) {
	var out taskResp
	err := call(ctx, e.httpW, writeHosts(c.app), c, http.MethodPost, idxPath(index, "/batch"), map[string]any{"requests": reqs}, &out)
	return out.TaskID, err
}

// wait — espera a que Algolia publique la tarea (necesario antes de mover el
// índice temporal sobre el definitivo).
func (e *Engine) wait(ctx context.Context, c *creds, index string, task int64) error {
	if task == 0 {
		return nil
	}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		var st struct {
			Status string `json:"status"`
		}
		if err := call(ctx, e.httpW, writeHosts(c.app), c, http.MethodGet, idxPath(index, fmt.Sprintf("/task/%d", task)), nil, &st); err != nil {
			return err
		}
		if st.Status == "published" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("algolia tardó más de 2 min en publicar la tarea %d", task)
}

// full reconstruye el índice en uno temporal y lo mueve encima del definitivo:
// la tienda nunca busca contra un índice a medio llenar.
func (e *Engine) full(ctx context.Context, t *models.Tenant, c *creds) error {
	start := time.Now().UTC()
	tmp := c.index + "_tmp"
	var task int64
	if err := call(ctx, e.httpW, writeHosts(c.app), c, http.MethodPut, idxPath(tmp, "/settings"), indexSettings, &taskResp{}); err != nil {
		return fmt.Errorf("configurar índice: %w", err)
	}
	n := names(t.ID)
	db := models.DB()
	var lastID uint
	var total int64
	for {
		var ps []models.Product
		if err := db.Where("tenant_id = ? AND id > ? AND deleted = ? AND is_hidden = ? AND price_cents > 0", t.ID, lastID, false, false).
			Order("id").Limit(batchSize).Find(&ps).Error; err != nil {
			return err
		}
		if len(ps) == 0 {
			break
		}
		reqs := make([]map[string]any, 0, len(ps))
		for i := range ps {
			reqs = append(reqs, map[string]any{"action": "addObject", "body": record(&ps[i], n)})
		}
		tk, err := e.batch(ctx, c, tmp, reqs)
		if err != nil {
			return fmt.Errorf("indexar: %w", err)
		}
		task, total, lastID = tk, total+int64(len(ps)), ps[len(ps)-1].ID
	}
	if err := e.wait(ctx, c, tmp, task); err != nil {
		return err
	}
	var mv taskResp
	if err := call(ctx, e.httpW, writeHosts(c.app), c, http.MethodPost, idxPath(tmp, "/operation"),
		map[string]any{"operation": "move", "destination": c.index}, &mv); err != nil {
		return fmt.Errorf("publicar índice: %w", err)
	}
	if err := e.wait(ctx, c, tmp, mv.TaskID); err != nil {
		return err
	}
	log.Printf("[search] índice %s reconstruido: %d productos en %s", c.index, total, time.Since(start).Round(time.Millisecond))
	return db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
		"search_full_at": start, "search_synced_at": start, "search_records": total, "search_error": ""}).Error
}

// delta manda lo que cambió desde el último envío: lo publicable se actualiza y lo
// demás se borra del índice.
func (e *Engine) delta(ctx context.Context, t *models.Tenant, c *creds) error {
	start := time.Now().UTC()
	since := *t.SearchFullAt
	if t.SearchSyncedAt != nil {
		since = *t.SearchSyncedAt
	}
	since = since.Add(-5 * time.Second) // margen contra relojes y escrituras en vuelo
	db := models.DB()
	var ps []models.Product
	if err := db.Where("tenant_id = ? AND updated_at > ?", t.ID, since).Limit(20000).Find(&ps).Error; err != nil {
		return err
	}
	if len(ps) == 0 {
		return db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{"search_synced_at": start, "search_error": ""}).Error
	}
	n := names(t.ID)
	for i := 0; i < len(ps); i += batchSize {
		end := i + batchSize
		if end > len(ps) {
			end = len(ps)
		}
		reqs := make([]map[string]any, 0, end-i)
		for j := i; j < end; j++ {
			if indexable(&ps[j]) {
				reqs = append(reqs, map[string]any{"action": "updateObject", "body": record(&ps[j], n)})
			} else {
				reqs = append(reqs, map[string]any{"action": "deleteObject", "body": map[string]any{"objectID": ps[j].SyncUUID}})
			}
		}
		if _, err := e.batch(ctx, c, c.index, reqs); err != nil {
			return fmt.Errorf("enviar cambios: %w", err)
		}
	}
	var total int64
	db.Model(&models.Product{}).Where("tenant_id = ? AND deleted = ? AND is_hidden = ? AND price_cents > 0", t.ID, false, false).Count(&total)
	return db.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{
		"search_synced_at": start, "search_records": total, "search_error": ""}).Error
}
