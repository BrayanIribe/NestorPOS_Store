# Tienda en línea para comercios Nestor POS

- **Investigación y propuesta:** 30 de octubre de 2026
- **Referencia:** tony.com.mx · **Prototipo:** `NestorPOS_Store` · **Contratos:** [`CONTRATOS.md`](CONTRATOS.md)
- **Cómo funciona y cómo se instala, con capturas:** [`GUIA_TIENDA_EN_LINEA.md`](../../GUIA_TIENDA_EN_LINEA.md)

---

## 0. Resumen

**Qué:** una tienda en línea que cualquier comercio Nestor activa desde su POS en
minutos, con su catálogo, precios, ofertas, existencias, fotos y logo **ya cargados**
(los colores del POS, a un interruptor de distancia), cuatro plantillas a elegir, y
pedidos que entran al POS para cobrarse, surtirse y facturarse como cualquier venta.

**Cómo, en un párrafo:** la tienda es un servicio nuevo en la nube que se registra
en el POS como una **sucursal más** (el canal de sincronización matriz→sucursal ya
existe, ya lleva catálogo, imágenes y existencias, y ya tiene cola, reintentos y
bitácora). **Fact** queda como plano de control —licencia del add-on, alta, dirección
web, ligas al editor— pero **fuera de la ruta de los compradores**. El editor visual
vive en la tienda (no en el POS), así que evoluciona sin actualizar instalaciones
on-premise. Los pedidos los **jala** el POS (vive detrás de NAT; la nube no puede
llamarle).

**Qué ya existe:** el prototipo `NestorPOS_Store` funciona de punta a punta en local:
4 plantillas, editor con vista previa en vivo, carrito, checkout, pedidos, pagos fuera
de línea y Mercado Pago, SEO, y la ingesta del contrato de sucursal con **25/25 pruebas
de aceptación** contra un simulador de POS + Fact.

**Tres hallazgos que hay que atender antes de producción:**

1. **Escala de precios (riesgo de 1000×).** Desde `migrate.v2` (9-jun-2026) el POS
   guarda y **sincroniza** precios y existencias ×1 000 000. El documento de integración
   de agosto todavía dice ×1000. Verificado en código (`numbers.Scale`) y en datos
   reales (`price0 = 42000000` → $42.00). El snapshot no trae la escala: hay que
   agregar `monetary_scale` (cambio de una línea en el POS).
2. **El push sólo corre en una matriz.** `IsMaster && SyncEnabled` es condición para
   empujar; un comercio de una sola caja no es matriz y su tienda no recibiría nada.
   Propuesta: `ConnectedSystem.Kind = "store"` que se salte esa condición.
3. **Las imágenes no viajan en el snapshot.** Sólo por eventos y por el push manual
   completo; al activar la tienda hay que disparar ese push o arranca sin fotos.

**Siguiente paso recomendado:** fase 1 (≈ 5-7 semanas, 2 personas) para un piloto con
uno o dos comercios reales. Detalle en §11.

---

## 1. Qué hace bien tony.com.mx

Capturas tomadas con Chrome headless el 30-oct-2026 (escritorio 1440×900 y móvil
390×844), más inspección de la página renderizada.

### 1.1 Plataforma

| Dato | Valor observado |
|---|---|
| Plataforma | **VTEX IO** Store Framework (`x-vtex-router-version: 9.23.2`, `render@8`), React SSR |
| Entrega | CloudFront; `Cache-Control: public, max-age=610, s-maxage=60, stale-while-revalidate=1200` |
| Tipografía / colores | Titillium Web · azul `#134197` · rojo `#F8002E` |
| Catálogo | 9 departamentos → categorías → subcategorías; *Escolar* = 1 812 productos, 18 por página |
| SEO de ficha | `title`, `description`, `canonical`, Open Graph y JSON-LD **Product + BreadcrumbList + FAQPage** |
| Sucursales | Localizador con mapa: 138 tiendas |

VTEX funciona para Tony porque tiene un equipo que mantiene bloques JSON, integra
pasarelas y produce banners cada semana. Nuestros comercios no tienen ese equipo: el
reto no es igualar el sitio, es que **sin ese equipo** la tienda salga casi igual de
completa.

### 1.2 Anatomía y cómo la resolvemos sin trabajo del comercio

| Patrón en Tony | Para qué sirve | En NestorPOS_Store |
|---|---|---|
| Barra de anuncios ("3 MSI…") | Promesa principal arriba de todo | Sección con mensajes rotativos; viene prellenada |
| Encabezado de marca + "Sucursales · Mayoreo · Facturación" | Confianza y atajos | Plantilla **Mercado**; *Facturación* apunta al **portal de autofacturación de Nestor**, que ya existe |
| "Departamentos" con mega-menú + buscador grande | Catálogo grande navegable | Departamentos del POS con ícono automático; buscador con autocompletado y **código exacto primero** |
| Héroe dividido (principal + 2 laterales) | Campañas | Sección *Banner principal*, acomodo "Dividido"; si no hay banners, héroe de texto con los colores de la marca |
| "Nuestras categorías" con íconos | Entrada visual | Íconos asignados por palabra clave del nombre del departamento (o imagen subida) |
| Vitrinas "Los más buscados" / "Nuestro TOP" por pestañas | Merchandising | Vitrinas automáticas: destacados, ofertas del POS, novedades, más vendidos, por departamento |
| Tarjeta: código, nombre, antes/ahora, "-24 %", cantidad + "Comprar" | Venta rápida | Tarjeta "densa"; precio y descuento salen de las **ofertas del POS** |
| Ficha: migas, código, EAN, cantidad, entrega estimada, métodos de pago | Conversión | Ficha con migas, código/EAN, existencia, beneficios (recoger, envío, factura, WhatsApp) |
| Texto SEO + preguntas frecuentes en la ficha | Tráfico orgánico | JSON-LD Product/Breadcrumb/Store automático (FAQ, fase 2) |
| Marcas, beneficios, franja de eslogan, pie con 4 columnas | Confianza | Secciones equivalentes; el pie se arma con los datos del negocio |
| WhatsApp y "cotiza por llamada" flotantes | Venta asistida | Botón flotante y **pedido por WhatsApp** como forma de pago |
| Carrito → datos → pago (3 pasos) | Checkout | Carrito + una página de checkout (entrega, datos, pago) |

### 1.3 Lo que **no** copiamos

Marca, imágenes y textos de Tony: nada se tomó de su sitio salvo el **patrón** de
acomodo. Tampoco su modelo operativo (banners semanales, equipo de contenido): las
plantillas deben verse bien con cero contenido propio.

---

## 2. Principios de diseño ("lo más sencillo")

1. **Cero captura doble.** Catálogo, departamentos, precios por nivel, impuestos,
   ofertas, existencias, fotos, logo, nombre, teléfono y dirección ya están en el
   POS. Todo llega solo. Los colores del POS también llegan, pero por omisión manda la
   paleta de la plantilla; el editor los aplica con el interruptor «Usar los colores de
   mi POS».
2. **Contenido ≠ plantilla.** Banners, textos, contacto y pagos son del comercio y se
   conservan al cambiar de plantilla. La plantilla sólo acomoda.
3. **Valores por omisión que ya se ven terminados.** Héroe de texto sin banners, íconos
   automáticos, vitrinas que se llenan solas, políticas prellenadas con el nombre del
   negocio, plantilla sugerida por giro.
4. **Formas de pago sin integración el día uno.** Transferencia, pago al recoger,
   contra entrega y pedido por WhatsApp. Mercado Pago cuando el comercio quiera.
5. **El editor vive en la nube.** Se abre desde el POS con una liga de un solo uso.
   Mejorarlo no requiere actualizar cientos de instalaciones.
6. **El POS sigue siendo el cerebro.** El pedido se cobra, surte y factura en el POS;
   la tienda no lleva inventario ni contabilidad propios.

---

## 3. La experiencia del comercio

1. **Configuración › Tienda en línea › Activar.** Asistente de 3 pasos: plantilla
   (ya sugerida por el giro del negocio en Fact), dirección web
   (`papeleria-estrella.tienda.nestor-pos.mx`) y confirmar.
2. El POS pide la tienda a Fact, **da de alta solo el sistema conectado** y empuja el
   catálogo con fotos. En un par de minutos la tienda está publicada con sus
   productos, precios, ofertas y existencias.
3. **Personalizar** abre el editor: plantilla, marca, secciones del inicio, banners,
   departamentos visibles, lista de precios, almacenes que surten, entrega, pagos,
   páginas y SEO. Vista previa en vivo (escritorio/móvil); **Publicar** cuando quiera.
4. Llega un pedido: aviso en el POS → *Preparar* → *Listo* → se convierte en venta. El
   cliente ve el avance en la liga de su pedido y, ya entregado, **factura desde el
   portal de Nestor** con un clic.

---

## 4. Arquitectura

![Arquitectura: npos, nfact, la tienda y los compradores](img/arquitectura.png)

1. **npos → nfact** (`/api/v1/nestor/store/*`, con la `key` de la licencia): activar,
   reclamar la dirección y pedir ligas del editor.
2. **nfact → tienda** (`/internal/v1`, bearer): alta, licencia, ligas, suspensión.
3. **npos → tienda** (canal de sucursal, push): catálogo, fotos y existencias.
4. **tienda → npos** (el POS jala cada 30 s): pedidos, acuse y estado.
5. **compradores → tienda**: `<slug>.tienda.nestor-pos.mx` detrás de CDN.

### 4.1 Por qué así

- **Todo sale del POS.** Vive detrás de NAT y a veces sin red; la nube no puede
  llamarle. El catálogo se empuja y los pedidos se jalan.
- **Reusar el canal de sucursal.** Ya resuelve lo difícil: cola con reintentos y
  ventana de agrupación, snapshot de reconciliación cada 5 minutos, idempotencia,
  imágenes, existencias por ubicación y bitácora en `/settings/connected-systems`. La
  tienda sólo implementa el lado receptor (hecho).
- **Fact como plano de control, no de datos.** Fact sabe quién paga el add-on y ya
  autentica al POS con la licencia firmada. Pero nfact ya tuvo caídas por disco lleno
  y respaldos en bucle, y su alta disponibilidad está en plan: si estuviera en la ruta
  de los compradores, cada incidente de Fact tumbaría todas las tiendas.
- **Servicio separado.** Aísla el tráfico público del núcleo de licencias y CFDI y
  escala aparte (decisión que ya se había tomado en julio).

### 4.2 Alternativas evaluadas

| Opción | A favor | En contra | Veredicto |
|---|---|---|---|
| **A. Tienda dentro de Fact** | Un despliegue menos | Tráfico público en el servidor más frágil; mezcla CFDI con comercio | No |
| **B. Canal nuevo POS→Fact→Tienda** (como la agenda) | Un solo canal saliente | Reinventa cola, snapshot, imágenes y existencias que el canal de sucursal ya tiene; Fact en la ruta de datos | No para catálogo; **sí** para control |
| **C. Conector a Shopify / Tiendanube / VTEX** | Plataforma madura | Comisión y renta por comercio, doble catálogo, el pedido no vuelve solo al POS, cero diferenciación | Sólo como integración opcional futura |
| **D. WooCommerce por comercio** | Conocido | Un WordPress por cliente que actualizar y asegurar | No |
| **E. Servicio propio multi-tenant + canal de sucursal + Fact como control** | Reusa lo que ya funciona; experiencia integrada; pedido→venta→CFDI | Hay que construir y operar | **Recomendada** (prototipo hecho) |

### 4.3 Tecnología del prototipo

Go 1.26 (mismo stack que Fact: gorilla/mux, GORM, godotenv); SQLite en desarrollo,
MySQL en producción; storefront **SSR con `html/template`** (SEO sin Node en producción,
un solo binario de ~23 MB con plantillas y estáticos embebidos); JS sin dependencias
(mejora progresiva: sin JS la tienda sigue funcionando con formularios).

Se descartó repetir el SPA Vue del intento de julio: una tienda vive de que Google
indexe cada ficha, y un SPA obliga a montar SSR aparte (Node) o a perder SEO.

---

## 5. Plantillas

### 5.1 Modelo

Inspirado en Shopify OS 2.0 y en los bloques de VTEX, pero **sin código para el
comercio**:

- **Tokens:** color primario y de acento, fondo, tipografía (pares curados), esquinas.
- **Variantes:** encabezado (mega / centrado / compacto / sencillo), tarjeta de
  producto (densa / elegante / rápida / renglón) y pie.
- **Inicio por omisión:** lista ordenada de secciones con sus ajustes.
- **Secciones comunes (12):** banner principal, departamentos, vitrina, vitrina por
  pestañas, banners promocionales, marcas, beneficios, eslogan, texto, catálogo por
  departamento, llamado a WhatsApp, sucursales. Una sección nueva aparece en las cuatro
  plantillas y en el editor a la vez (el formulario se genera del esquema).

### 5.2 Las cuatro plantillas

| Plantilla | Para | Rasgos | Perfil de UI en Fact |
|---|---|---|---|
| **Mercado** | Papelería, ferretería, farmacia, departamental | Mega-menú, buscador protagonista, tarjetas densas con cantidad, héroe dividido | generico, ferreteria, farmacia |
| **Fresco** | Abarrotes, dulcería, carnicería, frutería | Departamentos como botones, "+" redondo, granel por kilo, WhatsApp a la vista | abarrotes, carniceria |
| **Boutique** | Ropa, regalos, joyería, belleza | Logo al centro, mayúsculas espaciadas, foto vertical, botones rectos | boutique |
| **Esencial** | Cafetería, restaurante, panadería, catálogo corto | Todo el catálogo en una página como menú, renglones con descripción | restaurante, clinica |

Fact ya asigna un perfil de UI por giro (`nc_ui_presets`); la plantilla inicial sale
de ahí, así que el asistente llega con la correcta ya elegida.

### 5.3 Seguridad del contenido del comercio

Colores validados (`#rgb`/`#rrggbb`) antes de llegar a CSS; textos con un markdown
mínimo que escapa todo y sólo acepta ligas http(s) o rutas propias; imágenes subidas
**re-codificadas** (nunca se sirve el archivo original) y `/media` con CSP de *sandbox*.

---

## 6. Catálogo, precios y existencias

Lo que llega del POS por el contrato de sucursal v1 y cómo lo interpreta la tienda.

| Tema | Regla aplicada | Origen |
|---|---|---|
| Identidad | `sync_uuid`; nunca ids numéricos | Contrato §8.1 |
| **Escala** | Precios y existencias **×1 000 000** (no ×1000). Se acepta `monetary_scale` si el POS lo manda; si la mediana de precios queda en centavos, la tienda se marca como sospechosa | `numbers.Scale`, `migrate.v2.go`, datos reales |
| Impuestos | `mx_iva`/`mx_ieps` = tasa ×1e6; con precio sin impuestos, **IVA e IEPS independientes sobre la base** (no en cascada) y cierre a centavos por renglón, idéntico al POS | `structs/pos.controller.structs.go` |
| Nivel de precio | El comercio elige la lista (1-5); si está en cero, se recorre hacia atrás como el POS | `pos/price.level.js` |
| Ofertas | Tipo 0 (descuento por producto) vigentes por fecha, hora y día (Lu=1…Do=64) en la zona del negocio; `%`, `$` menos, precio fijo y precio de otra lista. La escalera por volumen se resuelve al cobrar en el POS | `db.offer.go`, `offer.engine.js` |
| Elegibilidad | Borrado, oculto o sin precio = no se publica. Curación de la tienda encima (departamentos excluidos, sin foto, agotados) | Contrato §8.6 |
| Existencias | Foto completa por snapshot (ausente = 0); se suman **sólo** las ubicaciones surtibles que elige el comercio; una remota con dato viejo cuenta cero; existencias negativas no restan | Contrato §9 |
| Convergencia | Huella por fila (`unchanged`); nunca se borra por ausencia, se despublica tras 3 snapshots | Contrato §7 |
| Costo | Viaja en el payload, **no se guarda** | Contrato §8.5 |

Medido en el prototipo: snapshot de 58 productos aplicado en 23-31 ms; repetido,
`unchanged = total`.

---

## 7. Pedidos, pagos, entregas y facturación

**Flujo del pedido:** checkout → la tienda recalcula precios y existencias en el
servidor → pedido `W-000001` → el POS lo jala, lo acusa y lo avanza (preparando →
listo/en camino → entregado) → al convertirlo en venta manda el `sync_uuid` del ticket
→ el comprador ve **"Facturar esta compra"** que abre `facturacion.nestor-pos.mx/{sync_uuid}`.

**Pagos:**

| Fase | Método | Integración |
|---|---|---|
| 1 | Pago al recoger, efectivo/tarjeta contra entrega, transferencia (CLABE), pedido por WhatsApp | Ninguna |
| 1 | Mercado Pago Checkout Pro (tarjeta, OXXO, saldo) | Token del comercio, **cifrado** (AES-GCM); el webhook vuelve a consultar el pago en la API, no confía en el cuerpo |
| 2 | Mercado Pago con OAuth ("Conectar con Mercado Pago") | Sin copiar tokens; opción de comisión de plataforma |
| 3 | Getnet Santander, Openpay, Clip | La interfaz de pasarelas ya está separada |

En Fact, Mercado Pago hoy es **sólo terminal Point** (pago presencial) con el token en
claro por licencia; el cobro en línea es construcción nueva (hecha en el prototipo).

**Entregas:** recoger en tienda (cada punto ligado a una ubicación de existencias),
envío local (tarifa fija, gratis desde, códigos postales), pedido mínimo. Paquetería
(Envia.com / Skydropx) en fase 3.

---

## 8. Dominios, SEO y rendimiento

- **Dirección:** `<slug>.tienda.nestor-pos.mx` con certificado comodín (DNS-01). Dominio
  propio por CNAME y certificado **bajo demanda** (Caddy `on_demand_tls` preguntando a
  `/internal/v1/tls/allow`, que sólo dice sí a dominios registrados).
- **SEO:** HTML del servidor, `canonical`, Open Graph, sitemap y robots por tienda,
  JSON-LD **Product** (precio, existencia, GTIN), **BreadcrumbList** y **Store**; filtros
  con `noindex, follow`. Fase 2: feed de Google Merchant Center (listados gratuitos) y
  preguntas frecuentes por ficha como Tony.
- **Caché:** páginas `public, s-maxage=60, stale-while-revalidate=600` mientras el
  visitante no tiene carrito (el carrito vive en una cookie firmada, así navegar no
  escribe en la base); imágenes versionadas con caché de un año.

---

## 9. Seguridad y operación

- **Canal de sucursal:** la llave se guarda como hash y se compara en tiempo
  constante; si el request entra por el host de una tienda, la llave debe ser de esa
  tienda; lista blanca de IP opcional; errores siempre en JSON (el POS no lee HTML).
- **Editor:** ligas de un solo uso de 15 min, sesión en cookie `HttpOnly` +
  `SameSite=Strict` y encabezado obligatorio en escrituras (doble cerrojo anti-CSRF).
- **API interna:** bearer + lista blanca de IP de Fact.
- **Página:** CSP estricta (`script-src 'self'`), `frame-ancestors 'self'`, límite de
  pedidos por IP, sin costo en ninguna superficie.
- **Operación:** un binario; MySQL; contador de `kinds` desconocidos y cola pendiente en
  `/internal/v1/stats` para el tablero de Health.

---

## 10. El prototipo

```bash
cd NestorPOS_Store && cp .env.example .env
go run ./src                 # servicio en :8640
go run ./src/cmd/possim      # 5 tiendas demo + 25 pruebas del contrato
```

`possim` hace de **Fact** (alta), de **POS** (ping, snapshot, cola, imágenes) y de
**comercio** (contenido por la API del editor, publicar), y corre las pruebas de
aceptación del §11 del documento de integración más el ciclo completo de un pedido:
autenticación (3), clave de otra tienda, snapshot y `unchanged`, lote de 3 con 3
resultados, `kind` desconocido, duplicado, cambio de precio por la cola, borrado
explícito, no borrar por ausencia, foto de existencias, imagen multipart, carrito
(urlencoded y multipart), pedido, *pull* del POS, acuse, estado, transición inválida y
suspensión reintentable. **Resultado: 25/25.**

Tiendas demo: Papelería La Estrella (Mercado), Dulcería La Golosa (Fresco), Aurora
Boutique (Boutique), Café La Esquina (Esencial; sin banners ni existencias a propósito,
para enseñar los valores por omisión) y Ferretería El Tornillo (Mercado, **sin pasar por
el editor**: así se ve una tienda el minuto uno).

---

## 11. Plan por fases

| Fase | Alcance | Esfuerzo estimado |
|---|---|---|
| **0 — hecho** | Prototipo, plantillas, editor, contrato probado, documentos | — |
| **1 — piloto** | Fact: add-on + 4 endpoints + suspensión. POS: alta automática, `Kind=store`, worker y vista de pedidos, `monetary_scale`, filtrar `IsPending`. Infra: MySQL, Caddy, comodín DNS, respaldos, monitoreo en Health. Piloto con 1-2 comercios | **5-7 semanas, 2 personas** |
| **2 — producto** | OAuth de Mercado Pago, avisos por correo/WhatsApp, ranking de más vendidos, imagen de departamento, galería, feed de Google, cupones, almacenamiento de objetos + CDN | 6-8 semanas |
| **3 — escala** | Paquetería, dominios propios en volumen, búsqueda con tolerancia a errores (Meilisearch), existencia por sucursal en el checkout, mayoreo/B2B con precio por cliente | según demanda |

Piloto natural: un comercio con catálogo limpio y fotos (las papelerías y dulcerías
de la cartera encajan con Mercado y Fresco).

---

## 12. Riesgos y preguntas abiertas

**Riesgos**

- *Escala de precios:* sin `monetary_scale` en el payload, un POS sin actualizar
  publicaría precios 1000× abajo. Mitigación: exigir build mínimo + bandera de sospecha.
- *Calidad del inventario:* en datos reales hay existencias negativas; una tienda en
  modo "respetar existencias" mostraría agotados. Por eso existe el modo "vender sin
  revisar existencias" por tienda.
- *Fotos:* la mayoría de catálogos de PyME no las tiene. ProductShot (app de iPad de
  Nestor) es la respuesta; la tienda puede ocultar productos sin foto.
- *Legal:* precios con IVA incluido, aviso de privacidad y términos (vienen
  prellenados como punto de partida, **no** como asesoría legal).
- *Soporte:* nuevo canal público = nuevas consultas; hay que definir quién atiende.

**Preguntas para decidir**

1. ¿Precio del add-on (mensual) y si se cobra comisión por pedido en línea?
2. ¿Dominio base: `tienda.nestor-pos.mx` o uno propio y corto?
3. Relación con la decisión de agosto (tienda por desarrollador externo): ¿este
   prototipo sustituye ese plan o se le entrega como base?
4. ¿Qué almacén surte por omisión cuando la matriz tiene varios?
5. ¿Ofertas desde el día uno (implementadas) o apagadas hasta validar con el piloto?
6. ¿Pedidos en línea como "cuenta suspendida" del POS o como entidad nueva?

---

## Anexo: archivos clave

| Tema | Archivo |
|---|---|
| Dinero (escala, impuestos, ofertas) | `src/money/money.go` |
| Contrato de sucursal | `src/ingest/{handlers,apply,snapshot,messages,worker,orders}.go` |
| Catálogo público | `src/catalog/catalog.go` |
| Plantillas | `src/web/themes/*/theme.json`, `src/web/templates/*.html`, `src/web/static/themes/*.css` |
| Secciones (esquema / datos / HTML) | `src/theme/sections.go`, `src/storefront/sections.go`, `src/web/templates/sections.html` |
| Editor | `src/editor/*.go`, `src/web/static/editor/*` |
| API para Fact | `src/internalapi/internalapi.go` |
| Simulador y pruebas | `src/cmd/possim/` |

---

## Anexo: capturas

Tomadas con Chrome headless el 30-oct-2026 (`docs/img/`).

### tony.com.mx (referencia)

| Inicio | Vitrinas |
|---|---|
| ![](img/tony-home-1.jpg) | ![](img/tony-home-2.jpg) |
| **Mega-menú** | **Departamento** |
| ![](img/tony-megamenu.jpg) | ![](img/tony-departamento.jpg) |
| **Ficha** | **Carrito** |
| ![](img/tony-ficha.jpg) | ![](img/tony-carrito.jpg) |

### NestorPOS_Store — las cuatro plantillas

| Mercado (papelería) | Fresco (dulcería) |
|---|---|
| ![](img/papeleria-estrella-escritorio.jpg) | ![](img/dulceria-golosa-escritorio.jpg) |
| **Boutique** | **Esencial (sin banners, valores por omisión)** |
| ![](img/boutique-aurora-escritorio.jpg) | ![](img/cafe-esquina-escritorio.jpg) |

| Móvil: Mercado | Fresco | Boutique | Esencial |
|---|---|---|---|
| ![](img/papeleria-estrella-movil.jpg) | ![](img/dulceria-golosa-movil.jpg) | ![](img/boutique-aurora-movil.jpg) | ![](img/cafe-esquina-movil.jpg) |

### Flujo de compra

| Departamento con filtros | Ficha con oferta del POS |
|---|---|
| ![](img/papeleria-plp-desktop.jpg) | ![](img/papeleria-pdp-desktop.jpg) |
| **Carrito** | **Checkout** |
| ![](img/papeleria-cart-desktop.jpg) | ![](img/papeleria-checkout-desktop.jpg) |
| **Pedido confirmado (transferencia)** | **Autocompletado del buscador** |
| ![](img/papeleria-order-desktop.jpg) | ![](img/papeleria-suggest-desktop.jpg) |

### Editor visual

| Plantilla | Secciones del inicio |
|---|---|
| ![](img/editor-plantilla.jpg) | ![](img/editor-inicio.jpg) |
| **Contenido** | **Catálogo** |
| ![](img/editor-contenido.jpg) | ![](img/editor-catalogo.jpg) |
| **Entrega y pago** | **Cambio de plantilla en vivo (Mercado → Fresco, móvil)** |
| ![](img/editor-entrega.jpg) | ![](img/editor-cambio-plantilla-movil.jpg) |
