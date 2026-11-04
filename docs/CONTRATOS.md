# Contratos de integración — Tienda en línea

Qué falta construir en cada repo para que un comercio active y configure su tienda
**desde npos → nfact**, y los formatos exactos de cada llamada. El lado de
`NestorPOS_Store` ya está implementado y probado (`go run ./src/cmd/possim`, 25/25).

Referencias de archivos verificadas contra el código el 30-oct-2026.

---

## 0. Mapa de cambios

| Repo | Cambio | Tamaño |
|---|---|---|
| **NestorPOS_Fact** | Bandera `IsStoreEnabled` (add-on) · tabla `nc_store_tenants` · 4 endpoints `/api/v1/nestor/store/*` · avisar suspensión a la tienda | M |
| **NestorPOS_Backend** | Flag de módulo · alta automática del sistema conectado · permitir push a `kind=store` sin ser matriz · worker de pedidos · 4 mejoras de payload | M-L |
| **NestorPOS_Frontend** | Página `/settings/tienda-en-linea` (asistente + estado + "Personalizar") · vista "Pedidos en línea" con aviso | M |
| **NestorPOS_CFDI** | Switch del add-on en `ClienteModulos.vue` · tarjeta en `/negocio/tienda` (o borrar las rutas muertas de julio) | S |

---

## 1. NestorPOS_Fact (nfact) — plano de control

### 1.1 Bandera del add-on

Patrón de `nestor-addon-module-gating` (los 5 toques + el que se olvida):

| Archivo | Cambio |
|---|---|
| `src/models/db.customer.license.go` | `IsStoreEnabled bool gorm:"default:0"` |
| `src/structs/demether.structs.go` (`PingModules`, ~263) | mismo campo, **sin** `omitempty` |
| `src/controllers/license.controller.go` (`pingModulesFromLicense`, ~1042) | poblarlo |
| `src/controllers/nc_license_admin.controller.go` (`NcSetLicenseModules`, ~385) | `setIfPresent("is_store_enabled", &l.IsStoreEnabled)` **y** avisar a la tienda (1.4) |
| `src/controllers/nc_customers.controller.go` (`licenseDTO` ~464 / `toLicenseDTO` ~621) | **el que se olvida**: sin esto el switch vuelve apagado al recargar. `nc_license_dto_test.go` lo cacha |

### 1.2 Tabla

```sql
CREATE TABLE nc_store_tenants (
  id BIGINT PRIMARY KEY AUTO_INCREMENT,
  customer_id BIGINT NOT NULL, license_id BIGINT NOT NULL,
  tenant_uuid CHAR(36) NOT NULL UNIQUE, slug VARCHAR(40) NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'active',
  created_at DATETIME, updated_at DATETIME,
  UNIQUE KEY ux_store_license (customer_id, license_id)
);
```

### 1.3 Endpoints para el POS

Autenticación igual que agenda y buzón: `key` (licencia firmada RSA-PSS) en el cuerpo,
resuelta con `resolveLicenseFromKey` (`src/controllers/supplier_inbox.controller.go:17`).
Todos devuelven `402` si `!IsStoreEnabled || IsRevoked()`.

**`POST /api/v1/nestor/store/provision`** — activa la tienda.

```json
// POS → Fact (theme: la plantilla elegida en el asistente; vacía = la del giro)
{ "key": "…", "slug": "papeleria-estrella", "business_name": "Papelería La Estrella", "theme": "mercado" }
```

Fact llama `POST {STORE_INTERNAL_BASE}/internal/v1/tenants` con
`{customer_id, license_id, business_name, slug, theme, ui_preset: customers.ui_preset_key}`
(si `theme` no llega o no existe, el perfil de UI elige la plantilla inicial:
abarrotes→Fresco, boutique→Boutique, restaurante→Esencial, el resto→Mercado), guarda
`nc_store_tenants` y regresa al POS:

```json
{
  "ok": true,
  "tenant_uuid": "3bd0ee72-…", "slug": "papeleria-estrella",
  "store_url": "https://papeleria-estrella.tienda.nestor-pos.mx",
  "branch_api_key": "64 hex — sólo viaja esta vez",
  "connected_system": {
    "name": "Tienda en línea", "ip_address": "https://ingest.tienda.nestor-pos.mx",
    "sync_mode": "push", "is_enabled": true, "api_key": "…",
    "sync_categories": { "products": true, "product_taxonomy": true, "price_books": true,
      "stocks": true, "offers": true, "business_branding": true, "business_general": true,
      "business_fiscal": false, "customers": false, "users": false, "…": false }
  }
}
```

Repetirlo es idempotente (devuelve `already_exists:true` **sin** llave). Si el POS
perdió la llave: `POST /internal/v1/tenants/{uuid}/rotate-key`.

**`POST /api/v1/nestor/store/editor-session`** `{key, created_by}` → `{url, expires_at}`.
Liga de un solo uso (15 min) que abre el editor; el POS la abre en una pestaña nueva.

**`POST /api/v1/nestor/store/slug`** `{key, slug}` → `{slug, store_url}` · `400`
inválido · `409` ocupado. Sincrónico, como `ClaimAgendaSlug`.

**`GET /api/v1/nestor/store/status`** `?key=` → lo que devuelve
`GET /internal/v1/tenants/{uuid}` (versión publicada, último snapshot, sospecha de escala).

Variables nuevas en Fact: `STORE_INTERNAL_BASE`, `STORE_INTERNAL_SECRET` (y la IP de Fact
en `STORE_INTERNAL_ALLOW_IPS` de la tienda).

### 1.4 Suspensión

Al apagar el add-on o revocar la licencia:
`PUT /internal/v1/tenants/{uuid}/license {"active": false, "reason": "…"}`.
La tienda muestra "temporalmente no disponible" y su canal contesta **reintentable**:
el POS conserva la cola y entrega todo al reactivarse.

### 1.5 Panel `/negocio/tienda`

En CFDI quedaron rutas de julio (`/negocio/tienda/{catalogo,pedidos,pasarelas,ajustes}`,
`useStoreApi.js`) que apuntan al StoreApi deprecado y no están en el menú. Reemplazarlas
por una tarjeta de estado + botón "Abrir editor" (mismo `editor-session`, con el JWT del
panel) o borrarlas.

---

## 2. NestorPOS_Backend (npos)

### 2.1 Módulo

`sync/demether.structs.go` `PingModules.IsStoreEnabled` +
`models/db.business.go` `IsModuleAvailable("store")` (fail-closed, 402 en los handlers).

### 2.2 Activación sin pasos manuales

`POST /store/activate {slug}` (sesión de admin, matriz):

1. Llama a Fact `provision` con el helper `callCloud`
   (`controllers/rappi.settings.controller.go:37`, inyecta la `key`).
2. **Crea el sistema conectado por código** con lo que regresa Fact. Hoy la creación está
   en línea en `connected.system.controller.go` `Save` (246-265): extraer
   `models.CreateConnectedSystem(...)` y usar `SetSyncCategories` + `branch.InvalidateSyncContext()`.
3. Dispara de inmediato `branch.BuildSyncPayload` + `branch.PushPayload` **y** el push
   completo de imágenes (`pushProductImages`, 624-675): **el snapshot de 5 min no lleva
   imágenes**; sin esto la tienda arranca sin fotos.
4. Guarda `STORE_TENANT_UUID`, `STORE_URL`, `STORE_CONNECTED_SYSTEM_ID` en settings y
   agrégalos a `settingNeverSyncKeys` (`models/sync.categories.go`): no deben viajar a
   las sucursales.

### 2.3 El bloqueante: push sin ser matriz

Hoy el push sólo corre si `Business.IsMaster && Business.SyncEnabled`
(`branch/outbox.enqueue.go:252`, `branch/branch.worker.go:39`). Un comercio de una sola
caja **no es matriz** y la tienda no recibiría nada. Propuesta: columna
`ConnectedSystem.Kind` (`branch` | `store`) y la condición
`(IsMaster && SyncEnabled) || system.Kind == "store"` en los dos lugares. Prender
`IsMaster` en la activación tiene efectos laterales (bloqueos de settings de matriz) — no
recomendado.

Además: la página `/settings/connected-systems` está oculta salvo plan "max" con
`is_sync_enabled` (`settings.routes.js:145`); el estado de la tienda debe vivir en su
propia página.

### 2.4 Pedidos (el POS jala)

Worker cada 30 s, sólo si hay tienda activa (patrón de `agenda.worker.go`):

```http
GET {ip_address}/api/v1/branch/store/orders?limit=50
X-Branch-Key: <api_key>
```

```json
{ "ok": true, "orders": [ {
  "uuid": "…", "number": "W-000001", "status": "new", "created_at": "…",
  "payment_method": "transfer", "payment_status": "offline", "payment_ref": "",
  "delivery_method": "delivery", "pickup_location_key": "", "pickup_location_name": "",
  "customer_name": "María López", "customer_phone": "8112345678", "customer_email": "",
  "addr_street": "Av. Constitución 300", "addr_colony": "Centro", "addr_zip": "64000",
  "addr_city": "Monterrey", "addr_references": "", "notes": "",
  "invoice_requested": false, "invoice_rfc": "",
  "subtotal_cents": 29804, "shipping_cents": 6900, "total_cents": 36704,
  "items": [ { "product_sync_uuid": "…", "name": "…", "barcode": "750…",
    "qty_milli": 1000, "unit_price_cents": 7904, "line_total_cents": 7904,
    "mx_iva": 160000, "mx_ieps": 0, "is_bulk": false } ] } ] }
```

- Importar idempotente por `uuid`; luego `POST /api/v1/branch/store/orders/ack {"order_uuids": [...]}`.
- Los renglones vienen por **`product_sync_uuid`** y con el precio **ya cobrado** (en
  centavos, impuestos incluidos, calculado con la misma regla que
  `structs/pos.controller.structs.go`: IVA e IEPS independientes sobre la base).
- Estado de vuelta: `POST /api/v1/branch/store/orders/status`
  `{"order_uuid", "status": "preparing|ready|shipped|delivered|cancelled", "note", "ticket_sync_uuid", "ticket_folio"}`.
  Con `ticket_sync_uuid` la página del pedido muestra **"Facturar esta compra"** →
  `facturacion.nestor-pos.mx/{sync_uuid}` (el portal ya resuelve por `sync_uuid`).
- Pedidos con Mercado Pago no aparecen hasta que el pago se acredita.

### 2.5 Mejoras de payload (chicas y de alto valor)

| # | Cambio | Por qué |
|---|---|---|
| a | `monetary_scale` en `BranchSyncPayload` y `SyncEnvelopeBatch` (= `numbers.Scale`) | Desde `migrate.v2` (9-jun-2026) los precios viajan **×1 000 000**, pero el §8.4 del documento de integración dice ×1000: un consumidor que lo siga publica precios **1000× arriba**. Los tickets ya mandan la escala; el canal de sucursal no |
| b | No mandar productos `IsPending` a destinos `store` | Los borradores de ProductShot (precio 0) hoy viajan en el snapshot (`branch.payload.builder.go:193`) |
| c | Imagen del departamento en `SyncProductSection` | Existe en el POS (`db.fs.product.section.image.go`) pero no se replica; la tienda hoy usa ícono automático |
| d | `kind` `product_ranking` (top 200 por unidades, 30 días) | Alimenta "Más vendidos" desde el día uno; la consulta ya existe (`dashboard-top-products`) |
| e | `is_store_visible` en producto y departamento | Elegibilidad desde el POS (la curación fina sigue en la tienda) |
| f | `BuildStockCatalog` debe filtrar `Depot.IsDisabled` | Hoy no lo filtra (`branch/stock.catalog.go:122`) |
| g | `product_costs/prices/images` faltan en `SyncCategoryDefaults` | Los switches no se guardan; y el **costo viaja siempre**: para destinos `store`, mandarlo en cero |
| h | Galería: tipo/orden de imagen en `WsProductImagePayload` | Hoy cada imagen tipada pisa a la anterior en el destino |

---

## 3. NestorPOS_Frontend

- Entrada "Tienda en línea" en `components/settings/settings.routes.js`
  (`SETTINGS_SIDEBAR_ROUTES`), ruta en `router/index.js`, gate por módulo
  (`middleware/store.middleware.js`, patrón de `agenda.middleware.js`), anclas de Spotlight
  en `settings.fields.js`.
- `settings.store.view.vue`:
  - **Sin activar**: asistente de 3 pasos (plantilla sugerida por giro → nombre y
    dirección web → confirmar). Al terminar: `POST /store/activate`.
  - **Activa**: liga a la tienda, botón **Personalizar** (abre la liga del editor), salud
    de la sincronización (último snapshot, cola pendiente del sistema conectado),
    pedidos nuevos.
- Vista "Pedidos en línea" con aviso sonoro/toast al llegar uno, y acciones
  Preparar → Listo → Entregado (convierte a venta).

---

## 4. NestorPOS_Store — API interna (ya implementada)

`Authorization: Bearer <STORE_INTERNAL_SECRET>`.

| Método y ruta | Uso |
|---|---|
| `POST /internal/v1/tenants` | Alta (idempotente por cliente+licencia) |
| `GET /internal/v1/tenants/{uuid}` | Estado |
| `PUT /internal/v1/tenants/{uuid}/license` | `{active, reason}` — suspender/reactivar |
| `POST /internal/v1/tenants/{uuid}/editor-session` | Liga de un solo uso al editor |
| `POST /internal/v1/tenants/{uuid}/rotate-key` | Nueva llave del canal de sucursal |
| `PUT /internal/v1/tenants/{uuid}/slug` | Cambiar la dirección |
| `PUT /internal/v1/tenants/{uuid}/domain` | Dominio propio (CNAME → borde) |
| `GET /internal/v1/tls/allow?domain=` | Para `on_demand_tls` de Caddy (sin bearer, sólo sí/no) |
| `GET /internal/v1/stats` | Tiendas, productos, pedidos, cola, `kinds` desconocidos |

Canal de sucursal (lo llama el POS): los 4 endpoints del contrato v1 más
`/api/v1/branch/store/orders`, `/orders/ack` y `/orders/status`.
