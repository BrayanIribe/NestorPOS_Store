// Package ingest implementa el lado SUCURSAL del canal de sincronización de
// NestorPOS: la tienda se registra en el POS como un sistema conectado en modo
// `push` y recibe el catálogo por los mismos cuatro endpoints que una sucursal.
//
// Contrato: /Users/rijndael/Documents/TEC/INTEGRACION_TIENDA_SISTEMA_CONECTADO.md
// (versión 1, agosto 2026). Las formas de abajo son espejo de
// NestorPOS_Backend/src/branch/{branch.structs.go,sync.envelope.go,ws.protocol.go,
// stock.catalog.go} y src/models/db.sync.outbox.go. Sólo se declaran los campos que
// la tienda usa; json.Unmarshal ignora el resto, así que un POS más nuevo con campos
// extra no rompe nada.
package ingest

import (
	"encoding/json"
	"time"
)

// ---- Sobre de la cola (POST /api/v1/branch/sync/inbox) ----

type SyncEnvelopeBatch struct {
	OriginName string                `json:"origin_name"`
	Messages   []SyncEnvelopeMessage `json:"messages"`
	// MonetaryScale NO existe hoy en el POS. Se lee por si se agrega (recomendado en
	// la investigación): con él la escala deja de adivinarse.
	MonetaryScale int64 `json:"monetary_scale,omitempty"`
}

type SyncEnvelopeMessage struct {
	MessageUUID string          `json:"message_uuid"`
	Kind        string          `json:"kind"`
	Entity      string          `json:"entity,omitempty"`
	EntityRef   string          `json:"entity_ref,omitempty"`
	Label       string          `json:"label,omitempty"`
	Payload     json.RawMessage `json:"payload"`
}

// SyncInboxResult: un resultado por mensaje recibido. Un mensaje ausente del ack
// el POS lo considera no procesado y lo reintenta para siempre.
type SyncInboxResult struct {
	MessageUUID string `json:"message_uuid"`
	Ok          bool   `json:"ok"`
	Duplicate   bool   `json:"duplicate,omitempty"`
	Queued      bool   `json:"queued,omitempty"`
	Retryable   bool   `json:"retryable,omitempty"`
	Error       string `json:"error,omitempty"`
}

type SyncInboxAck struct {
	Ok        bool              `json:"ok"`
	Results   []SyncInboxResult `json:"results,omitempty"`
	Error     string            `json:"error,omitempty"`
	Retryable bool              `json:"retryable,omitempty"`
}

// Kinds de models/db.sync.outbox.go.
const (
	KindCatalogBatch      = "catalog_batch"
	KindCatalogEvent      = "catalog_event"
	KindProductImageBatch = "product_image_batch"
	KindProductImage      = "product_image"
	KindBusinessInfo      = "business_info"
	KindOfferFull         = "offer_full"
)

type OutboxBatchItem struct {
	Ref  string          `json:"ref"`
	Data json.RawMessage `json:"data"`
}

type OutboxBatchPayload struct {
	Entity string            `json:"entity"`
	Op     string            `json:"op"` // upsert | delete
	Items  []OutboxBatchItem `json:"items"`
}

type WsCatalogEventPayload struct {
	Entity string          `json:"entity"`
	Op     string          `json:"op"`
	Data   json.RawMessage `json:"data"`
}

type WsProductImagePayload struct {
	ProductSyncUUID string `json:"product_sync_uuid"`
	Extension       string `json:"extension"`
	BlobB64         string `json:"blob_b64,omitempty"`
	Deleted         bool   `json:"deleted,omitempty"`
	KeepLocal       bool   `json:"keep_local,omitempty"`
}

// ---- Snapshot (POST /api/v1/branch/receive-sync) ----

type BranchSyncPayload struct {
	SentAt     time.Time `json:"sent_at"`
	MasterName string    `json:"master_name"`

	BrandingPrimaryColor   string        `json:"branding_primary_color"`
	BrandingSecondaryColor string        `json:"branding_secondary_color"`
	Logo                   string        `json:"logo"`
	Business               *SyncBusiness `json:"business,omitempty"`

	ProductFamilies    []SyncProductFamily    `json:"product_families"`
	ProductSubfamilies []SyncProductSubfamily `json:"product_subfamilies"`
	ProductSections    []SyncProductSection   `json:"product_sections"`
	Products           []SyncProduct          `json:"products"`
	Offers             []SyncOffer            `json:"offers"`

	StockLocations   []SyncStockLocation `json:"stock_locations,omitempty"`
	StockItems       []SyncProductStock  `json:"stock_items,omitempty"`
	StockGeneratedAt *time.Time          `json:"stock_generated_at,omitempty"`

	MonetaryScale int64 `json:"monetary_scale,omitempty"` // ver SyncEnvelopeBatch.MonetaryScale

	// SalesRanking: piezas vendidas por producto (sólo conteos, sin tickets ni
	// clientes). Lo manda la precarga de nfact desde el respaldo del POS para la
	// vitrina «Más vendidos». Sube sold_units, nunca lo baja.
	SalesRanking []SyncSalesRank `json:"sales_ranking,omitempty"`
}

type SyncSalesRank struct {
	ProductSyncUUID string `json:"product_sync_uuid"`
	Units           int64  `json:"units"`
}

type SyncBusiness struct {
	General *SyncBusinessGeneral `json:"general,omitempty"`
	// Fiscal se ignora a propósito: RFC/CSD no tienen nada que hacer en una tienda.
}

type SyncBusinessGeneral struct {
	Name         string `json:"name"`
	BusinessLine string `json:"business_line"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	AddrStreet   string `json:"addr_street"`
	AddrColony   string `json:"addr_colony"`
	AddrZipCode  string `json:"addr_zip_code"`
	AddrNumber   string `json:"addr_number"`
	AddrLocality string `json:"addr_locality"`
	AddrCity     string `json:"addr_city"`
	AddrState    string `json:"addr_state"`
	AddrCountry  string `json:"addr_country"`
}

type SyncProductFamily struct {
	SyncUUID   string `json:"sync_uuid"`
	Name       string `json:"name"`
	IsDisabled bool   `json:"is_disabled"`
	Deleted    bool   `json:"deleted"`
}

type SyncProductSubfamily = SyncProductFamily

type SyncProductSection struct {
	SyncUUID    string `json:"sync_uuid"`
	Name        string `json:"name"`
	Description string `json:"description"`
	IsDisabled  bool   `json:"is_disabled"`
	ShowInPos   bool   `json:"show_in_pos"` // visible en el POS táctil — NO es "visible en la tienda"
	Deleted     bool   `json:"deleted"`
}

// SyncProduct: sin cost/cost_info a propósito (no se leen, no se guardan).
type SyncProduct struct {
	SyncUUID            string `json:"sync_uuid"`
	FamilySyncUUID      string `json:"family_sync_uuid"`
	SubfamilySyncUUID   string `json:"subfamily_sync_uuid"`
	SectionSyncUUID     string `json:"section_sync_uuid"`
	Name                string `json:"name"`
	Description         string `json:"description"`
	Type                uint   `json:"type"`
	MxIva               int64  `json:"mx_iva"`
	MxIeps              int64  `json:"mx_ieps"`
	Barcode             string `json:"barcode"`
	AlternCode          string `json:"altern_code"`
	SupplierCode        string `json:"supplier_code"`
	MxUnidadMedida      string `json:"mx_unidad_medida"`
	Price0              int64  `json:"price_0"`
	Price1              int64  `json:"price_1"`
	Price2              int64  `json:"price_2"`
	Price3              int64  `json:"price_3"`
	Price4              int64  `json:"price_4"`
	PriceQty1           int64  `json:"price_qty_1"`
	PriceQty2           int64  `json:"price_qty_2"`
	PriceQty3           int64  `json:"price_qty_3"`
	IsBulk              bool   `json:"is_bulk"`
	IsHidden            bool   `json:"is_hidden"`
	PricesIncludesTaxes bool   `json:"prices_includes_taxes"`
	Deleted             bool   `json:"deleted"`
}

type SyncOffer struct {
	SyncUUID         string                     `json:"sync_uuid"`
	Name             string                     `json:"name"`
	StartDate        string                     `json:"start_date"`
	EndDate          string                     `json:"end_date"`
	StartHour        string                     `json:"start_hour"`
	EndHour          string                     `json:"end_hour"`
	ActiveDays       uint                       `json:"active_days"`
	OfferType        uint                       `json:"offer_type"`
	Color            string                     `json:"color"`
	Deleted          bool                       `json:"deleted"`
	HasDetail        bool                       `json:"has_detail"`
	ProductDiscounts []SyncOfferProductDiscount `json:"product_discounts,omitempty"`
}

type SyncOfferProductDiscount struct {
	SyncUUID        string `json:"sync_uuid"`
	ProductSyncUUID string `json:"product_sync_uuid"`
	DiscountType    uint   `json:"discount_type"`
	DiscountValue   int64  `json:"discount_value"`
	MinQty          int64  `json:"min_qty"`
	ApplicationMode uint   `json:"application_mode"`
}

type SyncStockLocation struct {
	Key               string     `json:"key"`
	Name              string     `json:"name"`
	SystemName        string     `json:"system_name,omitempty"`
	Label             string     `json:"label"`
	DepotID           uint       `json:"depot_id"`
	ConnectedSystemID uint       `json:"connected_system_id,omitempty"`
	IsLocal           bool       `json:"is_local"`
	SyncedAt          *time.Time `json:"synced_at,omitempty"`
	Stale             bool       `json:"stale,omitempty"`
}

type SyncProductStock struct {
	ProductSyncUUID string           `json:"product_sync_uuid"`
	Values          map[string]int64 `json:"values"`
	Total           int64            `json:"total"`
}

// SyncCatalogStat: por catálogo, en la respuesta del snapshot. `Unchanged` es la
// métrica que dice si la tienda reescribe el catálogo entero cada 5 minutos.
type SyncCatalogStat struct {
	Catalog   string `json:"catalog"`
	Total     int    `json:"total"`
	Synced    int    `json:"synced"`
	Unchanged int    `json:"unchanged"`
	Errors    int    `json:"errors"`
}

type SyncResponse struct {
	Ok               bool              `json:"ok"`
	ConflictsBarcode []string          `json:"conflicts_barcode"`
	Stats            []SyncCatalogStat `json:"stats"`
	Error            string            `json:"error,omitempty"`
}
