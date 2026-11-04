# NestorPOS_Store

Tiendas en línea multi-tenant para los comercios de Nestor POS. El comercio la activa
y la personaliza **desde su POS (npos)**; Fact (**nfact**) autoriza, factura el add-on y
emite las ligas del editor; el catálogo, las fotos y las existencias llegan **solos**
del POS por el canal de sucursal que ya existe.

> Investigación completa (por qué así, alternativas, fases, riesgos):
> [`docs/INVESTIGACION.md`](docs/INVESTIGACION.md).
> Contratos que faltan del lado POS y Fact: [`docs/CONTRATOS.md`](docs/CONTRATOS.md).
> Cómo funciona y cómo se instala, con capturas:
> [`../GUIA_TIENDA_EN_LINEA.md`](../GUIA_TIENDA_EN_LINEA.md).

## Estado

Prototipo funcional, verificado de punta a punta en local (oct-2026):

- 4 plantillas (Mercado, Fresco, Boutique, Esencial) sobre una sola biblioteca de 12
  secciones; storefront SSR (Go `html/template`), móvil primero, SEO (JSON-LD Product /
  Breadcrumb / Store, sitemap, robots, canonical, Open Graph).
- Editor visual con vista previa en vivo del borrador, publicar/descartar, subida de
  imágenes, y cambio de plantilla que conserva el contenido.
- Ingesta por el contrato de sucursal v1 (ping, cola, snapshot, imagen multipart),
  con idempotencia, huella por fila, foto completa de existencias y ofertas tipo 0.
- Carrito (cookie firmada), checkout con recoger/enviar, pagos fuera de línea
  (transferencia, al recoger, contra entrega, WhatsApp) y Mercado Pago Checkout Pro.
- API para que el POS jale pedidos y les cambie el estado; API interna para Fact.
- `possim` (simulador de POS + Fact) con **25 pruebas de aceptación del contrato**: 25/25.

No está en producción ni conectado a un POS real: los cambios necesarios en
NestorPOS_Backend, NestorPOS_Frontend, NestorPOS_Fact y NestorPOS_CFDI están descritos
en `docs/CONTRATOS.md`, no implementados.

## Arranque en local

```bash
cp .env.example .env
go run ./src                    # :8640, SQLite en data/, imágenes en data/media
go run ./src/cmd/possim         # (otra terminal) da de alta 5 tiendas demo y corre las pruebas
```

Abrir en Chrome (resuelve `*.localhost` a 127.0.0.1 sin tocar `/etc/hosts`):

| Tienda | Plantilla | URL |
|---|---|---|
| Papelería La Estrella | Mercado | http://papeleria-estrella.localhost:8640 |
| Dulcería La Golosa | Fresco | http://dulceria-golosa.localhost:8640 |
| Aurora Boutique | Boutique | http://boutique-aurora.localhost:8640 |
| Café La Esquina | Esencial | http://cafe-esquina.localhost:8640 |
| Ferretería El Tornillo (sin personalizar) | Mercado | http://ferreteria-el-tornillo.localhost:8640 |

Editor: `possim` imprime una liga de un solo uso por tienda, o
`go run ./src -editor-link papeleria-estrella`.

Pruebas: `go test ./src/...` (dinero, markdown seguro, plantillas, ofertas, ingesta).

## Arquitectura

```
          npos (on-premise, detrás de NAT)                       nfact (Fact)
 ┌──────────────────────────────────────────┐          ┌──────────────────────────────┐
 │ /settings/tienda-en-linea  (asistente)    │──key──▶ │ /api/v1/nestor/store/*        │
 │ sistema conectado "Tienda en línea" (push)│         │  licencia + add-on, slug,     │
 │ worker de pedidos (jala cada 30 s)        │         │  liga del editor, suspensión  │
 └───────┬──────────────────────┬────────────┘         └──────────────┬───────────────┘
         │ catálogo/fotos/stock │ pedidos (pull)                       │ /internal/v1 (Bearer)
         │ /api/v1/branch/*     │ /api/v1/branch/store/orders          ▼
         ▼                      ▼                      ┌──────────────────────────────┐
 ┌─────────────────────────────────────────────────────▶ NestorPOS_Store (este repo)  │
 │ ingesta (cola + snapshot) · catálogo · plantillas · editor · carrito · pedidos   │
 └──────────────────────────────────────────────▲─────────────────────────────────────┘
                                                 │ https://<slug>.tienda.nestor-pos.mx
                                            compradores (CDN)
```

- **Plano de datos POS → tienda directo**: el POS empuja como a cualquier sucursal
  (`sync_mode=push`); la tienda nunca llama al POS. Los pedidos los **jala** el POS.
- **Plano de control vía Fact**: el POS sólo habla con Fact para activar, reclamar el
  slug y pedir la liga del editor; Fact es quien sabe si la licencia paga el add-on.
- Fact **no** queda en la ruta de los compradores: una caída de nfact no tumba tiendas.

## Estructura

```
src/
  main.go               arranque (+ -editor-link)
  config/               entorno (.env)
  models/               GORM (SQLite en dev, MySQL en prod): tenants, catálogo, inbox, pedidos, editor
  money/                ÚNICO lugar de conversiones de dinero (escala del POS, IVA/IEPS, ofertas)
  ingest/               contrato de sucursal: ping, inbox (cola), receive-sync, product-image, pedidos para el POS
  catalog/              consultas públicas: publicado, búsqueda, facetas, vitrinas, ofertas vigentes
  storecfg/             documento de configuración de la tienda (contenido ≠ plantilla)
  theme/                registro de plantillas, tokens → CSS, íconos, funciones, esquema de secciones
  storefront/           páginas, carrito (cookie firmada), checkout, pedido, SEO
  payments/             métodos fuera de línea + pasarela Mercado Pago (Checkout Pro)
  editor/               editor visual: sesiones de un solo uso, borrador/publicar, imágenes
  internalapi/          API para Fact: alta, licencia, liga del editor, slug, dominio, TLS
  servers/              router, cabeceras de seguridad, /media con CSP sandbox
  web/                  embebido: templates/, themes/<id>/theme.json, static/ (CSS, JS, editor)
  cmd/possim/           simulador de POS + Fact y pruebas de aceptación
docs/                   investigación y contratos
```

## Plantillas y secciones

- Una plantilla es `src/web/themes/<id>/theme.json` (tokens, variantes de encabezado
  /tarjeta/pie, inicio por omisión, perfiles de UI de Fact que la sugieren) +
  `src/web/static/themes/<id>.css`.
- Las secciones son comunes: `src/theme/sections.go` (esquema → formulario del editor),
  `src/storefront/sections.go` (datos) y `src/web/templates/sections.html` (HTML).
- El **contenido** (banners, textos, contacto, pagos) vive en la configuración de la
  tienda, no en la plantilla: cambiar de plantilla no pierde nada.

Agregar una sección = una entrada en `SectionTypes`, un `case` en `HomeSections` y un
`{{define "sec:…"}}`. Aparece en las cuatro plantillas y en el editor.

## Producción (propuesta)

- MySQL (`STORE_DB_DRIVER=mysql`), binario detrás de **Caddy**: certificado comodín
  `*.tienda.nestor-pos.mx` (DNS-01) y dominios propios con `on_demand_tls` preguntando
  a `/internal/v1/tls/allow`.
- `STORE_PUBLIC_SCHEME=https` y `STORE_PUBLIC_PORT=` **presente y vacío** (si se omite vale
  `:8640` y las ligas salen con puerto); `STORE_TRUST_PROXY=1`,
  `STORE_INTERNAL_ALLOW_IPS=<IP de Fact>`, secretos reales.
- Imágenes: hoy disco (`STORE_MEDIA_DIR`); siguiente paso, almacenamiento de objetos + CDN.
- Páginas con `Cache-Control: public, s-maxage=60, stale-while-revalidate=600` cuando
  el visitante no tiene carrito: un CDN absorbe el tráfico de catálogo.

## Relación con proyectos anteriores

`DEPRECATED_PROJECTS/NestorPOS_Store` (Vue 3) y `NestorPOS_StoreApi` (Go) fueron el
primer intento (jul-2026). De ahí se conserva la interfaz de pasarelas y Checkout Pro;
la ingesta ahora es el contrato de sucursal (`INTEGRACION_TIENDA_SISTEMA_CONECTADO.md`)
y el storefront pasó a SSR en Go por SEO y operación (un binario, sin Node en producción).
