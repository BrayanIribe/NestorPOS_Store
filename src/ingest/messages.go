package ingest

import (
	"encoding/json"
	"log"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/models"
)

// unknownKinds cuenta los kinds que la tienda no reconoce (se acusan ok:true y se
// descartan, nunca 4xx). Se expone en /internal/v1/stats para detectar un POS que
// empezó a mandar algo nuevo.
var unknownKinds atomic.Int64

func UnknownKindsSeen() int64 { return unknownKinds.Load() }

// isDeferredKind: lo pesado (decodificar y reescalar imágenes) siempre se deja al
// worker para contestar al POS en milisegundos.
func isDeferredKind(kind string) bool {
	return kind == KindProductImageBatch || kind == KindProductImage
}

// knownKind: lo que la tienda entiende. El resto se ignora con ok:true.
func knownKind(kind string) bool {
	switch kind {
	case KindCatalogBatch, KindCatalogEvent, KindProductImageBatch, KindProductImage, KindBusinessInfo, KindOfferFull:
		return true
	}
	return false
}

// applyMessage aplica UN mensaje de la cola dentro de una transacción.
func (a *Applier) applyMessage(t *models.Tenant, m *models.InboxMessage) error {
	return models.DB().Transaction(func(tx *gorm.DB) error {
		switch m.Kind {
		case KindCatalogBatch:
			var p OutboxBatchPayload
			if err := json.Unmarshal([]byte(m.Payload), &p); err != nil {
				return permanent("payload inválido: %v", err)
			}
			return a.applyBatch(tx, t, p.Entity, p.Op, p.Items)
		case KindCatalogEvent:
			var e WsCatalogEventPayload
			if err := json.Unmarshal([]byte(m.Payload), &e); err != nil {
				return permanent("payload inválido: %v", err)
			}
			ref := ""
			var probe struct {
				SyncUUID string `json:"sync_uuid"`
			}
			_ = json.Unmarshal(e.Data, &probe)
			ref = probe.SyncUUID
			return a.applyBatch(tx, t, e.Entity, e.Op, []OutboxBatchItem{{Ref: ref, Data: e.Data}})
		case KindProductImageBatch:
			var p OutboxBatchPayload
			if err := json.Unmarshal([]byte(m.Payload), &p); err != nil {
				return permanent("payload inválido: %v", err)
			}
			for _, it := range p.Items {
				var img WsProductImagePayload
				if err := json.Unmarshal(it.Data, &img); err != nil {
					return permanent("imagen inválida: %v", err)
				}
				if img.ProductSyncUUID == "" {
					img.ProductSyncUUID = it.Ref
				}
				if p.Op == "delete" {
					img.Deleted = true
				}
				if err := a.applyImage(tx, t, img); err != nil {
					return err
				}
			}
			return nil
		case KindProductImage:
			var img WsProductImagePayload
			if err := json.Unmarshal([]byte(m.Payload), &img); err != nil {
				return permanent("imagen inválida: %v", err)
			}
			return a.applyImage(tx, t, img)
		case KindBusinessInfo:
			var p BranchSyncPayload
			if err := json.Unmarshal([]byte(m.Payload), &p); err != nil {
				return permanent("payload inválido: %v", err)
			}
			return a.applyBusiness(tx, t, &p)
		case KindOfferFull:
			var o SyncOffer
			if err := json.Unmarshal([]byte(m.Payload), &o); err != nil {
				return permanent("oferta inválida: %v", err)
			}
			_, _, err := a.upsertOffers(tx, t.ID, []SyncOffer{o})
			return err
		}
		return nil
	})
}

// applyBatch: lote de una sola entidad y una sola operación (así agrupa el POS).
func (a *Applier) applyBatch(tx *gorm.DB, t *models.Tenant, entity, op string, items []OutboxBatchItem) error {
	if op == "delete" {
		uuids := make([]string, 0, len(items))
		for _, it := range items {
			ref := it.Ref
			if ref == "" && len(it.Data) > 0 {
				var probe struct {
					SyncUUID        string `json:"sync_uuid"`
					ProductSyncUUID string `json:"product_sync_uuid"`
				}
				_ = json.Unmarshal(it.Data, &probe)
				ref = probe.SyncUUID
				if ref == "" {
					ref = probe.ProductSyncUUID
				}
			}
			if ref != "" {
				uuids = append(uuids, ref)
			}
		}
		switch entity {
		case "product":
			return softDelete(tx, "products", t.ID, uuids)
		case "section", "family", "subfamily":
			if len(uuids) == 0 {
				return nil
			}
			return tx.Model(&models.PosClass{}).Where("tenant_id = ? AND kind = ? AND sync_uuid IN ?", t.ID, entity, uuids).
				Updates(map[string]any{"deleted": true, "updated_at": time.Now().UTC()}).Error
		case "offer":
			return softDelete(tx, "offers", t.ID, uuids)
		case "product_image":
			for _, u := range uuids {
				if err := a.applyImage(tx, t, WsProductImagePayload{ProductSyncUUID: u, Deleted: true}); err != nil {
					return err
				}
			}
		}
		return nil
	}

	switch entity {
	case "product":
		list := make([]SyncProduct, 0, len(items))
		for _, it := range items {
			var p SyncProduct
			if err := json.Unmarshal(it.Data, &p); err != nil {
				return permanent("producto inválido (%s): %v", it.Ref, err)
			}
			list = append(list, p)
		}
		_, _, err := a.upsertProducts(tx, pricingFor(t), list, nil)
		if err == nil {
			models.BumpContentRev(tx, t.ID)
		}
		return err
	case "section":
		list := make([]SyncProductSection, 0, len(items))
		for _, it := range items {
			var s SyncProductSection
			if err := json.Unmarshal(it.Data, &s); err != nil {
				return permanent("departamento inválido (%s): %v", it.Ref, err)
			}
			list = append(list, s)
		}
		_, _, err := a.upsertSections(tx, t.ID, list)
		return err
	case "family", "subfamily":
		list := make([]SyncProductFamily, 0, len(items))
		for _, it := range items {
			var s SyncProductFamily
			if err := json.Unmarshal(it.Data, &s); err != nil {
				return permanent("familia inválida (%s): %v", it.Ref, err)
			}
			list = append(list, s)
		}
		table := "families"
		if entity == "subfamily" {
			table = "subfamilies"
		}
		_, _, err := a.upsertFamilies(tx, t.ID, table, list)
		return err
	case "offer":
		list := make([]SyncOffer, 0, len(items))
		for _, it := range items {
			var o SyncOffer
			if err := json.Unmarshal(it.Data, &o); err != nil {
				return permanent("oferta inválida (%s): %v", it.Ref, err)
			}
			list = append(list, o)
		}
		_, _, err := a.upsertOffers(tx, t.ID, list)
		return err
	case "product_image":
		for _, it := range items {
			var img WsProductImagePayload
			if err := json.Unmarshal(it.Data, &img); err != nil {
				return permanent("imagen inválida: %v", err)
			}
			if img.ProductSyncUUID == "" {
				img.ProductSyncUUID = it.Ref
			}
			if err := a.applyImage(tx, t, img); err != nil {
				return err
			}
		}
		return nil
	default:
		// customer, supplier, setting, price_book, pos_cat_movimiento…: no son de la
		// tienda. Se acusan como aplicados.
		if entity != "" {
			log.Printf("[ingest] tenant %s: entidad %q ignorada", t.Slug, entity)
		}
		return nil
	}
}
