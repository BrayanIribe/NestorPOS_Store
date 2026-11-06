package ingest

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/textutil"
)

// errPermanent marca un error que nunca va a funcionar (payload inválido): el POS lo
// deja en `failed` en vez de reintentarlo para siempre.
type errPermanent struct{ msg string }

func (e errPermanent) Error() string { return e.msg }

func permanent(format string, a ...any) error { return errPermanent{fmt.Sprintf(format, a...)} }

func isPermanent(err error) bool {
	var p errPermanent
	return errors.As(err, &p)
}

// tenantLocks serializa la aplicación por tienda: el snapshot (en línea) y el worker
// de la cola no deben intercalar escrituras del mismo catálogo.
var tenantLocks sync.Map

func lockTenant(id uint) func() {
	v, _ := tenantLocks.LoadOrStore(id, &sync.Mutex{})
	m := v.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

// Applier aplica catálogos de un tenant. Media puede ser nil en pruebas.
type Applier struct {
	Media *media.Store
}

func rowHash(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type existingRow struct {
	ID      uint
	RowHash string
	Slug    string
}

// loadExisting trae id+huella de las filas del tenant (todas si uuids es nil). Una
// consulta por lote en vez de un SELECT por fila: el snapshot trae miles.
func loadExisting(tx *gorm.DB, table string, tenantID uint, uuids []string) (map[string]existingRow, error) {
	type r struct {
		ID       uint
		SyncUUID string
		RowHash  string
		Slug     string
	}
	cols := "id, sync_uuid, row_hash"
	if table == "products" || table == "departments" {
		cols += ", slug"
	}
	out := map[string]existingRow{}
	q := tx.Table(table).Select(cols).Where("tenant_id = ?", tenantID)
	if uuids != nil {
		if len(uuids) == 0 {
			return out, nil
		}
		// Trozos de 500: el tope de variables de SQLite y un IN razonable en MySQL.
		for i := 0; i < len(uuids); i += 500 {
			j := min(i+500, len(uuids))
			var rows []r
			if err := tx.Table(table).Select(cols).Where("tenant_id = ? AND sync_uuid IN ?", tenantID, uuids[i:j]).Scan(&rows).Error; err != nil {
				return nil, err
			}
			for _, x := range rows {
				out[x.SyncUUID] = existingRow{x.ID, x.RowHash, x.Slug}
			}
		}
		return out, nil
	}
	var rows []r
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, x := range rows {
		out[x.SyncUUID] = existingRow{x.ID, x.RowHash, x.Slug}
	}
	return out, nil
}

// ---- Departamentos / familias / subfamilias ----

func (a *Applier) upsertSections(tx *gorm.DB, tenantID uint, items []SyncProductSection) (synced, unchanged int, err error) {
	list := make([]posClassIn, 0, len(items))
	for _, s := range items {
		list = append(list, posClassIn{s.SyncUUID, s.Name, s.Description, s.IsDisabled, s.Deleted, rowHash(s)})
	}
	return upsertPosClasses(tx, tenantID, models.PosSection, list)
}

func uniqueDeptSlug(tx *gorm.DB, tenantID uint, base string) (string, error) {
	slug := base
	for i := 2; i < 200; i++ {
		var n int64
		if err := tx.Model(&models.Department{}).Where("tenant_id = ? AND slug = ?", tenantID, slug).Count(&n).Error; err != nil {
			return "", err
		}
		if n == 0 {
			return slug, nil
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return base + "-" + fmt.Sprint(time.Now().UnixNano()%100000), nil
}

func (a *Applier) upsertFamilies(tx *gorm.DB, tenantID uint, table string, items []SyncProductFamily) (synced, unchanged int, err error) {
	kind := models.PosFamily
	if table == "subfamilies" {
		kind = models.PosSubfamily
	}
	list := make([]posClassIn, 0, len(items))
	for _, s := range items {
		list = append(list, posClassIn{s.SyncUUID, s.Name, "", s.IsDisabled, s.Deleted, rowHash(s)})
	}
	return upsertPosClasses(tx, tenantID, kind, list)
}

type posClassIn struct {
	SyncUUID, Name, Description string
	IsDisabled, Deleted         bool
	Hash                        string
}

// upsertPosClasses guarda la clasificación CRUDA de npos (departamentos, familias
// o subfamilias). Lo que ve la tienda lo arma models.ProjectPosClasses al final
// del lote (RecountDepartments), según lo elegido en Conectores.
func upsertPosClasses(tx *gorm.DB, tenantID uint, kind string, items []posClassIn) (synced, unchanged int, err error) {
	uuids := make([]string, 0, len(items))
	for _, s := range items {
		if s.SyncUUID != "" {
			uuids = append(uuids, s.SyncUUID)
		}
	}
	var rows []models.PosClass
	if len(uuids) > 0 {
		if err = tx.Select("id, sync_uuid, row_hash").Where("tenant_id = ? AND kind = ? AND sync_uuid IN ?", tenantID, kind, uuids).Find(&rows).Error; err != nil {
			return 0, 0, err
		}
	}
	ex := map[string]models.PosClass{}
	for _, r := range rows {
		ex[r.SyncUUID] = r
	}
	for _, s := range items {
		if s.SyncUUID == "" { // sync_uuid vacío = fila no replicable: se descarta
			continue
		}
		synced++
		cur, ok := ex[s.SyncUUID]
		if ok && cur.RowHash == s.Hash {
			unchanged++
			continue
		}
		if ok {
			err = tx.Model(&models.PosClass{}).Where("id = ?", cur.ID).Updates(map[string]any{
				"name": s.Name, "description": s.Description, "is_disabled": s.IsDisabled,
				"deleted": s.Deleted, "row_hash": s.Hash, "updated_at": time.Now().UTC(),
			}).Error
		} else {
			err = tx.Create(&models.PosClass{TenantID: tenantID, Kind: kind, SyncUUID: s.SyncUUID, Name: s.Name, Description: s.Description,
				IsDisabled: s.IsDisabled, Deleted: s.Deleted, RowHash: s.Hash}).Error
		}
		if err != nil {
			return synced, unchanged, err
		}
	}
	return synced, unchanged, nil
}

// ---- Productos ----

// productHashView es lo que entra a la huella: SÓLO lo que la tienda guarda. Si un
// campo que no se usa (costo, banderas keep_local) cambiara la huella, cada cambio de
// costo en el POS reescribiría la fila sin que nada visible cambie.
func productHashView(p SyncProduct) SyncProduct { return p }

func productSlug(name, syncUUID string) string {
	sum := sha1.Sum([]byte(syncUUID))
	return textutil.Slugify(name, 90) + "-" + hex.EncodeToString(sum[:])[:8]
}

func searchText(p SyncProduct) string {
	desc := p.Description
	if len(desc) > 400 {
		desc = desc[:400]
	}
	return textutil.Fold(strings.Join([]string{p.Name, p.Barcode, p.AlternCode, p.SupplierCode, desc}, " "))
}

func productValues(p SyncProduct, h string, pc pricing) map[string]any {
	return map[string]any{
		"name": strings.TrimSpace(p.Name), "description": p.Description,
		"barcode": p.Barcode, "altern_code": p.AlternCode, "supplier_code": p.SupplierCode,
		// Crudo de npos; department_uuid/family_uuid los proyecta ProjectPosClasses.
		"pos_section_uuid": p.SectionSyncUUID, "pos_family_uuid": p.FamilySyncUUID, "pos_subfamily_uuid": p.SubfamilySyncUUID,
		"subfamily_uuid": p.SubfamilySyncUUID,
		"mx_iva":         p.MxIva, "mx_ieps": p.MxIeps, "prices_include_taxes": p.PricesIncludesTaxes,
		"price0": p.Price0, "price1": p.Price1, "price2": p.Price2, "price3": p.Price3, "price4": p.Price4,
		"price_qty1": p.PriceQty1, "price_qty2": p.PriceQty2, "price_qty3": p.PriceQty3,
		// Visibilidad en la tienda: la decide ApplyNposPublishRule; aquí sólo la
		// bandera de la caja. Origen npos: el gestor sólo edita lo de la web.
		"is_bulk": p.IsBulk, "pos_hidden": p.IsHidden, "deleted": p.Deleted, "unit_code": p.MxUnidadMedida,
		"source": "npos", "stock_tracked": true,
		"row_hash": h, "search_text": searchText(p), "missing_snapshots": 0, "updated_at": time.Now().UTC(),
		"price_cents": pc.priceCents(p),
	}
}

func (a *Applier) upsertProducts(tx *gorm.DB, pc pricing, items []SyncProduct, ex map[string]existingRow) (synced, unchanged int, err error) {
	tenantID := pc.tenantID
	if ex == nil {
		uuids := make([]string, 0, len(items))
		for _, p := range items {
			if p.SyncUUID != "" {
				uuids = append(uuids, p.SyncUUID)
			}
		}
		if ex, err = loadExisting(tx, "products", tenantID, uuids); err != nil {
			return 0, 0, err
		}
	}
	for _, p := range items {
		if p.SyncUUID == "" {
			continue
		}
		synced++
		h := rowHash(productHashView(p))
		cur, ok := ex[p.SyncUUID]
		if ok && cur.RowHash == h {
			unchanged++
			continue
		}
		vals := productValues(p, h, pc)
		if ok {
			// La descripción es de la web después del alta: el comercio la edita en el
			// gestor y la caja ya no la pisa.
			delete(vals, "description")
			err = tx.Model(&models.Product{}).Where("id = ?", cur.ID).Updates(vals).Error
		} else {
			row := models.Product{TenantID: tenantID, SyncUUID: p.SyncUUID, Slug: productSlug(p.Name, p.SyncUUID), Source: "npos", IsHidden: true}
			if err = tx.Create(&row).Error; err == nil {
				err = tx.Model(&models.Product{}).Where("id = ?", row.ID).Updates(vals).Error
			}
		}
		if err != nil {
			return synced, unchanged, err
		}
	}
	return synced, unchanged, nil
}

// softDelete: borrar = marcar. La fila se conserva (el pedido histórico la referencia
// y el slug no se reutiliza).
func softDelete(tx *gorm.DB, table string, tenantID uint, uuids []string) error {
	if len(uuids) == 0 {
		return nil
	}
	return tx.Table(table).Where("tenant_id = ? AND sync_uuid IN ?", tenantID, uuids).
		Updates(map[string]any{"deleted": true, "row_hash": "", "updated_at": time.Now().UTC()}).Error
}

// ---- Ofertas ----

func (a *Applier) upsertOffers(tx *gorm.DB, tenantID uint, items []SyncOffer) (synced, unchanged int, err error) {
	uuids := make([]string, 0, len(items))
	for _, o := range items {
		if o.SyncUUID != "" {
			uuids = append(uuids, o.SyncUUID)
		}
	}
	ex, err := loadExisting(tx, "offers", tenantID, uuids)
	if err != nil {
		return 0, 0, err
	}
	for _, o := range items {
		if o.SyncUUID == "" {
			continue
		}
		synced++
		h := rowHash(o)
		cur, ok := ex[o.SyncUUID]
		if ok && cur.RowHash == h {
			unchanged++
			continue
		}
		vals := map[string]any{"name": o.Name, "start_date": o.StartDate, "end_date": o.EndDate, "start_hour": o.StartHour,
			"end_hour": o.EndHour, "active_days": o.ActiveDays, "offer_type": o.OfferType, "color": o.Color,
			"deleted": o.Deleted, "row_hash": h, "updated_at": time.Now().UTC()}
		if ok {
			err = tx.Model(&models.Offer{}).Where("id = ?", cur.ID).Updates(vals).Error
		} else {
			row := models.Offer{TenantID: tenantID, SyncUUID: o.SyncUUID}
			if err = tx.Create(&row).Error; err == nil {
				err = tx.Model(&models.Offer{}).Where("id = ?", row.ID).Updates(vals).Error
			}
		}
		if err != nil {
			return synced, unchanged, err
		}
		// El evento en vivo de una oferta trae SÓLO el encabezado (HasDetail=false):
		// tocar el detalle ahí lo borraría. El detalle llega con el snapshot.
		if o.HasDetail {
			if err = tx.Where("tenant_id = ? AND offer_uuid = ?", tenantID, o.SyncUUID).Delete(&models.OfferProductDiscount{}).Error; err != nil {
				return synced, unchanged, err
			}
			for _, d := range o.ProductDiscounts {
				if d.ProductSyncUUID == "" {
					continue
				}
				if err = tx.Create(&models.OfferProductDiscount{TenantID: tenantID, OfferUUID: o.SyncUUID, ProductUUID: d.ProductSyncUUID,
					DiscountType: d.DiscountType, DiscountValue: d.DiscountValue, MinQty: d.MinQty, ApplicationMode: d.ApplicationMode}).Error; err != nil {
					return synced, unchanged, err
				}
			}
		}
	}
	return synced, unchanged, nil
}

// ---- Imágenes ----

// applyImage guarda o borra la imagen de un producto. Idempotente por hash: el push
// manual completo del POS reenvía TODAS las imágenes y no deben reprocesarse.
func (a *Applier) applyImage(tx *gorm.DB, t *models.Tenant, img WsProductImagePayload) error {
	if img.ProductSyncUUID == "" {
		return nil
	}
	var cur models.ProductImage
	found := tx.Where("tenant_id = ? AND product_uuid = ? AND from_source = ?", t.ID, img.ProductSyncUUID, true).First(&cur).Error == nil

	if img.Deleted {
		if !found {
			return nil
		}
		if a.Media != nil {
			a.Media.DeleteProductImage(t.UUID, img.ProductSyncUUID, cur.Version)
		}
		if err := tx.Delete(&cur).Error; err != nil {
			return err
		}
		return models.SyncMainImage(tx, t.ID, img.ProductSyncUUID)
	}
	if img.KeepLocal && found {
		return nil
	}
	raw := img.BlobB64
	if i := strings.Index(raw, "base64,"); i >= 0 { // por si llega como data URL
		raw = raw[i+7:]
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(data) == 0 {
		return permanent("imagen base64 inválida para %s", img.ProductSyncUUID)
	}
	return a.saveImageBytes(tx, t, img.ProductSyncUUID, img.Extension, data, &cur, found)
}

func (a *Applier) saveImageBytes(tx *gorm.DB, t *models.Tenant, productUUID, ext string, data []byte, cur *models.ProductImage, found bool) error {
	hash := media.Hash(data)
	if found && cur.ContentHash == hash {
		return nil
	}
	version := time.Now().UnixMilli()
	var w, h int
	if a.Media != nil {
		var err error
		if w, h, err = a.Media.SaveProductImage(t.UUID, productUUID, version, data); err != nil {
			return permanent("%v", err)
		}
	}
	// La foto de la caja es UNA de la galería (FromSource). Nueva: va primero,
	// antes de las que subió el comercio; reemplazada: conserva su lugar.
	old := cur.Version
	row := models.ProductImage{TenantID: t.ID, ProductUUID: productUUID, Ext: strings.ToLower(ext), ContentHash: hash,
		Width: w, Height: h, Version: version, FromSource: true}
	var err error
	if found {
		row.ID, row.Position = cur.ID, cur.Position
		err = tx.Save(&row).Error
	} else {
		var minPos int
		tx.Model(&models.ProductImage{}).Where("tenant_id = ? AND product_uuid = ?", t.ID, productUUID).
			Select("COALESCE(MIN(position), 1)").Scan(&minPos)
		row.Position = minPos - 1
		err = tx.Create(&row).Error
	}
	if err != nil {
		return err
	}
	if found && a.Media != nil && old != version {
		a.Media.DeleteProductImage(t.UUID, productUUID, old)
	}
	if err := models.SyncMainImage(tx, t.ID, productUUID); err != nil {
		return err
	}
	return models.ApplyNposPublishRule(tx, t.ID)
}

// ---- Negocio / marca ----

func (a *Applier) applyBusiness(tx *gorm.DB, t *models.Tenant, p *BranchSyncPayload) error {
	vals := map[string]any{}
	if p.MasterName != "" {
		vals["pos_name"] = p.MasterName
	}
	if p.BrandingPrimaryColor != "" {
		vals["brand_primary"] = p.BrandingPrimaryColor
	}
	if p.BrandingSecondaryColor != "" {
		vals["brand_secondary"] = p.BrandingSecondaryColor
	}
	if p.Business != nil && p.Business.General != nil {
		b, _ := json.Marshal(p.Business.General)
		vals["business_json"] = string(b)
		if p.Business.General.Name != "" {
			vals["pos_name"] = p.Business.General.Name
		}
	}
	if logo := strings.TrimSpace(p.Logo); logo != "" && a.Media != nil {
		if i := strings.Index(logo, "base64,"); i >= 0 {
			if data, err := base64.StdEncoding.DecodeString(logo[i+7:]); err == nil && len(data) > 0 {
				hash := media.Hash(data)[:16]
				if !strings.Contains(t.LogoPath, hash) {
					if rel, w, h, err := a.Media.SaveAsset(t.UUID, "logo-pos", data, 600); err == nil {
						vals["logo_path"] = "/media/" + rel
						vals["logo_wide"] = h > 0 && float64(w)/float64(h) >= 1.8
					} else {
						log.Printf("[ingest] tenant %s: logo del POS ilegible: %v", t.Slug, err)
					}
				}
			}
		}
	}
	if len(vals) == 0 {
		return nil
	}
	return tx.Model(&models.Tenant{}).Where("id = ?", t.ID).Updates(vals).Error
}
