package ingest

import (
	"context"
	"log"
	"time"

	"nestorpos_store/src/models"
)

// Worker aplica lo que el handler dejó en cola (imágenes, lotes que no cupieron en
// el presupuesto en línea y reintentos de errores transitorios).
type Worker struct {
	Applier *Applier
	kick    chan struct{}
}

func NewWorker(a *Applier) *Worker { return &Worker{Applier: a, kick: make(chan struct{}, 1)} }

// Kick despierta al worker sin bloquear (si ya hay un aviso pendiente, basta ése).
func (w *Worker) Kick() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

func (w *Worker) Run(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-w.kick:
		}
		w.drain()
	}
}

// drain procesa en orden de llegada. Si un mensaje de una tienda queda pendiente
// (error transitorio), los siguientes de ESA tienda esperan a la próxima vuelta:
// el orden dentro de la cola es lo que mantiene las referencias resueltas.
func (w *Worker) drain() {
	db := models.DB()
	tenants := map[uint]*models.Tenant{}
	touched := map[uint]bool{}
	for round := 0; round < 50; round++ {
		var msgs []models.InboxMessage
		now := time.Now().UTC()
		if err := db.Where("status = ? AND (next_attempt_at IS NULL OR next_attempt_at <= ?)", models.InboxPending, now).
			Order("id").Limit(50).Find(&msgs).Error; err != nil || len(msgs) == 0 {
			break
		}
		blocked := map[uint]bool{}
		progress := false
		for i := range msgs {
			m := &msgs[i]
			if blocked[m.TenantID] {
				continue
			}
			t, ok := tenants[m.TenantID]
			if !ok {
				var tt models.Tenant
				if db.First(&tt, m.TenantID).Error != nil {
					markResult(m, permanent("tienda inexistente"))
					continue
				}
				t = &tt
				tenants[m.TenantID] = t
			}
			if !t.IsActive() {
				blocked[m.TenantID] = true
				continue
			}
			unlock := lockTenant(t.ID)
			err := w.Applier.applyMessage(t, m)
			unlock()
			markResult(m, err)
			if err != nil && !isPermanent(err) {
				blocked[m.TenantID] = true
				log.Printf("[ingest-worker] tenant %s: mensaje %s pendiente: %v", t.Slug, m.MessageUUID, err)
				continue
			}
			if err != nil {
				log.Printf("[ingest-worker] tenant %s: mensaje %s falló: %v", t.Slug, m.MessageUUID, err)
			}
			progress = true
			touched[m.TenantID] = true
		}
		if !progress {
			break
		}
	}
	for id := range touched {
		RecountDepartments(id)
		models.BumpContentRev(db, id)
	}
}

// PurgeApplied borra de la bandeja lo aplicado hace más de `age` (sólo se conserva
// para diagnóstico e idempotencia de reenvíos recientes).
func PurgeApplied(age time.Duration) {
	cut := time.Now().UTC().Add(-age)
	models.DB().Where("status IN ? AND created_at < ?", []string{models.InboxApplied, models.InboxIgnored}, cut).Delete(&models.InboxMessage{})
}
