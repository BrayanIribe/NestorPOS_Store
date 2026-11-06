package ingest

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"nestorpos_store/src/httpx"
	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
)

const (
	// El POS manda lotes de hasta 3 MiB; se aceptan 8 (un 413 de nginx o de aquí cae
	// en "otro 4xx" = rechazo definitivo en el POS).
	maxInboxBody = 8 << 20
	// Un snapshot de 11 mil productos pesa ~10.6 MB.
	maxSnapshotBody = 160 << 20
	// El POS acepta imágenes de hasta 20 MB.
	maxImageBody = 24 << 20
	// Presupuesto para aplicar en línea; el POS corta a los 60 s.
	inlineBudget = 2500 * time.Millisecond
)

// Handlers del canal de sucursal. HostTenant resuelve la tienda por el host del
// request (nil si el host no es de una tienda, p. ej. ingest.<dominio>).
type Handlers struct {
	Applier    *Applier
	Worker     *Worker
	HostTenant func(host string) *models.Tenant
	Invalidate func() // olvida la caché del sitio tras cambiar la configuración
}

type tenantHandler func(w http.ResponseWriter, r *http.Request, t *models.Tenant)

// Auth valida X-Branch-Key. Ojo con el POS: 401/403 son REINTENTABLES (la cola se
// acumula en silencio), así que el mensaje del cuerpo es lo único que va a leer un
// humano en /settings/connected-systems: tiene que ser explícito.
func (h *Handlers) Auth(next tenantHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := models.FindTenantByBranchKey(r.Header.Get("X-Branch-Key"))
		if err != nil {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized",
				"message": "api key inválida para esta tienda (revisa la clave del sistema conectado «Tienda en línea»)"})
			return
		}
		// Una instancia sirve UNA tienda: la llave sólo vale si es de ella.
		if it := models.InstanceTenant(); it == nil || it.ID != t.ID {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized",
				"message": "la api key no corresponde a esta tienda"})
			return
		}
		if !httpx.IPAllowed(t.AllowedIPs, httpx.ClientIP(r)) {
			httpx.WriteJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "ip_not_allowed",
				"message": "la IP " + httpx.ClientIP(r) + " no está autorizada para esta tienda"})
			return
		}
		next(w, r, t)
	}
}

// Ping: `is_master` DEBE ser false. Con true el POS la trata como matriz par y su
// worker la salta: queda en verde y nunca recibe un snapshot.
func (h *Handlers) Ping(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "is_master": false, "kind": "store", "name": t.Name})
}

func (h *Handlers) Inbox(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	if !t.IsActive() {
		// Rechazo GLOBAL reintentable: 200 + ok:false sin results. El POS conserva la
		// cola y la entrega cuando la tienda se reactiva.
		httpx.WriteJSON(w, http.StatusOK, SyncInboxAck{Ok: false, Retryable: true, Error: "tienda suspendida: " + t.StatusReason})
		return
	}
	var batch SyncEnvelopeBatch
	if err := json.NewDecoder(io.LimitReader(r.Body, maxInboxBody)).Decode(&batch); err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, SyncInboxAck{Ok: false, Error: "lote ilegible: " + err.Error()})
		return
	}
	db := models.DB()
	results := make([]SyncInboxResult, len(batch.Messages))
	type pending struct {
		idx int
		row *models.InboxMessage
	}
	var toApply []pending

	// 1) Persistir. El índice único decide la idempotencia.
	for i, m := range batch.Messages {
		results[i] = SyncInboxResult{MessageUUID: m.MessageUUID}
		if strings.TrimSpace(m.MessageUUID) == "" {
			results[i].Error = "message_uuid vacío"
			continue
		}
		status := models.InboxPending
		if !knownKind(m.Kind) {
			status = models.InboxIgnored
			unknownKinds.Add(1)
			log.Printf("[ingest] tenant %s: kind desconocido %q (se acusa ok y se descarta)", t.Slug, m.Kind)
		}
		row := &models.InboxMessage{TenantID: t.ID, MessageUUID: m.MessageUUID, Kind: m.Kind, Entity: m.Entity,
			Label: truncate(m.Label, 160), Payload: string(m.Payload), Status: status}
		// Sin logger: el choque con el índice único ES la idempotencia (un reenvío del POS
		// tras un timeout), no un error; registrarlo llenaría el log de falsos positivos.
		err := db.Session(&gorm.Session{Logger: logger.Discard}).Create(row).Error
		if models.IsUniqueViolation(err) {
			var prev models.InboxMessage
			if db.Where("tenant_id = ? AND message_uuid = ?", t.ID, m.MessageUUID).First(&prev).Error == nil && prev.Status == models.InboxFailed {
				// Reintento manual desde el POS de un mensaje que falló: se reprocesa
				// (contestar duplicate lo daría por bueno sin aplicarlo nunca).
				prev.Payload, prev.Status, prev.Error, prev.NextAttemptAt = string(m.Payload), models.InboxPending, "", nil
				if db.Save(&prev).Error == nil {
					toApply = append(toApply, pending{i, &prev})
					continue
				}
			}
			results[i].Ok, results[i].Duplicate = true, true
			continue
		}
		if err != nil {
			results[i].Retryable, results[i].Error = true, "no se pudo persistir el mensaje"
			continue
		}
		if status == models.InboxIgnored {
			results[i].Ok = true
			continue
		}
		toApply = append(toApply, pending{i, row})
	}

	// 2) Aplicar en orden mientras alcance el presupuesto. En cuanto un mensaje queda
	// pendiente, TODOS los siguientes se contestan queued: aplicarlos fuera de orden
	// sólo produce referencias rotas (familia antes que producto).
	deadline := time.Now().Add(inlineBudget)
	deferRest := false
	applied := false
	for _, p := range toApply {
		res := &results[p.idx]
		if deferRest || isDeferredKind(p.row.Kind) || time.Now().After(deadline) {
			deferRest = true
			res.Ok, res.Queued = true, true
			continue
		}
		err := h.applyAndMark(t, p.row)
		switch {
		case err == nil:
			res.Ok = true
			applied = true
		case isPermanent(err):
			res.Error = err.Error()
		default:
			deferRest = true
			res.Ok, res.Queued = true, true
		}
	}
	now := time.Now().UTC()
	db.Model(&models.Tenant{}).Where("id = ?", t.ID).Update("last_inbox_at", now)
	if applied {
		RecountDepartments(t.ID)
	}
	if h.Worker != nil {
		h.Worker.Kick()
	}
	httpx.WriteJSON(w, http.StatusOK, SyncInboxAck{Ok: true, Results: results})
}

// applyAndMark aplica bajo el candado del tenant y deja el estado en la bandeja.
func (h *Handlers) applyAndMark(t *models.Tenant, row *models.InboxMessage) error {
	unlock := lockTenant(t.ID)
	err := h.Applier.applyMessage(t, row)
	unlock()
	markResult(row, err)
	return err
}

func markResult(row *models.InboxMessage, err error) {
	db := models.DB()
	now := time.Now().UTC()
	row.Attempts++
	switch {
	case err == nil:
		row.Status, row.Error, row.AppliedAt, row.NextAttemptAt = models.InboxApplied, "", &now, nil
		// El payload aplicado ya no se necesita; se vacía para que la bandeja no crezca
		// con megabytes de imágenes base64.
		row.Payload = ""
	case isPermanent(err):
		row.Status, row.Error = models.InboxFailed, truncate(err.Error(), 500)
	default:
		backoff := time.Duration(min(row.Attempts*row.Attempts, 300)) * time.Second
		next := now.Add(backoff)
		row.Status, row.Error, row.NextAttemptAt = models.InboxPending, truncate(err.Error(), 500), &next
	}
	db.Save(row)
}

func (h *Handlers) ReceiveSync(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	if !t.IsActive() {
		httpx.WriteJSON(w, http.StatusForbidden, map[string]any{"error": "sync_disabled", "message": "tienda suspendida"})
		return
	}
	var p BranchSyncPayload
	if err := json.NewDecoder(io.LimitReader(r.Body, maxSnapshotBody)).Decode(&p); err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, SyncResponse{Ok: false, Error: "snapshot ilegible: " + err.Error(), ConflictsBarcode: []string{}})
		return
	}
	start := time.Now()
	resp, err := h.Applier.ApplySnapshot(t, &p)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, SyncResponse{Ok: false, Error: err.Error(), ConflictsBarcode: []string{}})
		return
	}
	log.Printf("[ingest] tenant %s: snapshot aplicado en %s (%d productos)", t.Slug, time.Since(start).Round(time.Millisecond), len(p.Products))
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// ProductImage: canal multipart individual que todavía usan builds del POS en campo.
func (h *Handlers) ProductImage(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBody)
	if err := r.ParseMultipartForm(maxImageBody); err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "multipart inválido: " + err.Error()})
		return
	}
	img := WsProductImagePayload{
		ProductSyncUUID: strings.TrimSpace(r.FormValue("product_sync_uuid")),
		Extension:       r.FormValue("extension"),
		Deleted:         r.FormValue("deleted") == "true",
	}
	if img.ProductSyncUUID == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "product_sync_uuid requerido"})
		return
	}
	unlock := lockTenant(t.ID)
	defer unlock()
	tx := models.DB()
	if img.Deleted {
		if err := h.Applier.applyImage(tx, t, img); err != nil {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	f, _, err := r.FormFile("image")
	if err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "falta el archivo image"})
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil || len(data) == 0 {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "imagen vacía"})
		return
	}
	var cur models.ProductImage
	found := tx.Where("tenant_id = ? AND product_uuid = ? AND from_source = ?", t.ID, img.ProductSyncUUID, true).First(&cur).Error == nil
	if err := h.Applier.saveImageBytes(tx, t, img.ProductSyncUUID, img.Extension, data, &cur, found); err != nil {
		status := http.StatusOK
		if isPermanent(err) {
			status = http.StatusBadRequest
		}
		httpx.WriteJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	RecountDepartments(t.ID)
	models.BumpContentRev(tx, t.ID)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// SectionImage: foto de un departamento del POS (product_section_images). La
// manda la precarga de nfact; se guarda como imagen del departamento (el gestor
// puede reemplazarla en Catálogo › Departamentos).
func (h *Handlers) SectionImage(w http.ResponseWriter, r *http.Request, t *models.Tenant) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBody)
	if err := r.ParseMultipartForm(maxImageBody); err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "multipart inválido: " + err.Error()})
		return
	}
	uuid := strings.TrimSpace(r.FormValue("section_sync_uuid"))
	f, _, err := r.FormFile("image")
	if uuid == "" || err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "section_sync_uuid e image requeridos"})
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil || len(data) == 0 || h.Applier.Media == nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "imagen vacía"})
		return
	}
	rel, wd, ht, err := h.Applier.Media.SaveAsset(t.UUID, "department", data, 640)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	db := models.DB()
	db.Create(&models.Asset{TenantID: t.ID, Kind: "department", Path: rel, ContentHash: media.Hash(data), Width: wd, Height: ht, Bytes: int64(len(data))})
	// La foto vive en la fila del departamento si ya es departamento, y queda
	// lista si esa clase llega a serlo después (por sync_uuid).
	db.Model(&models.Department{}).Where("tenant_id = ? AND sync_uuid = ?", t.ID, uuid).Update("image_url", "/media/"+rel)
	models.BumpContentRev(db, t.ID)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "url": "/media/" + rel})
}
