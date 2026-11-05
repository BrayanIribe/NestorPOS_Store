# Editor visual de la tienda (arrastrar y soltar)

- Proyecto: Nestor Store (nstore)
- Fecha: 4 de noviembre de 2026
- Estado: dudas contestadas el 4-nov-2026 (sección 8). **Entregas 1, 2 y 3 hechas** el 4-nov-2026: `/admin/editor` (admin/editor.go, static/admin/editor-visual.*, static/editor/bridge.*, storefront/layout.go)
- Pedido original: «un editor de arrastrar y soltar, fácil de editar, que se vea la página completa, la tienda como tal (WYSIWYG): reacomodar la tienda, arrastrar los botones del navbar, agregar botones flotantes como WhatsApp, modificar el footer, colores de cada uno, etc.»

## 1. Resumen

Sí es posible y buena parte de la base ya existe. La propuesta es un **editor dentro del gestor** (`/admin/editor`) que muestra la tienda real a pantalla completa, con un panel lateral y una capa encima de la vista previa para **seleccionar, arrastrar y soltar**. Todo se edita sobre un **borrador**: el público no ve nada hasta pulsar **Publicar**.

La idea clave es que el comercio acomoda **bloques en lugares fijos** (encabezado, portada, pie, botones flotantes), no píxeles sueltos. Así la tienda siempre se ve bien en celular, no se rompe al cambiar de plantilla y no hace falta saber de diseño. Es el mismo modelo que usan Shopify, Tiendanube o Wix Studio en su modo de secciones.

Se hará en **4 entregas** (sección 6); cada una se puede usar sola. La primera ya da el «ver la tienda completa y reacomodarla», incluido el encabezado.

## 2. Lo que ya tenemos

| Pieza | Dónde está | Sirve para |
|---|---|---|
| Borrador y publicado por separado | `tenants.config_draft` / `config_published` | Editar sin que el público vea cambios a medias |
| Vista previa del borrador | `?_preview=1` en la tienda (con sesión del editor) | Pintar la tienda real con el borrador |
| Portada armada por secciones | `Config.Home []Section` + `theme.SectionTypes` (carrusel, categorías, productos, pestañas, texto, WhatsApp, recoger en tienda…) | Reordenar, agregar y quitar bloques de la portada |
| Esquema de ajustes por sección | `theme.SectionTypes[].Fields` | Generar los formularios del panel sin programar cada uno |
| Editor anterior | `/_editor` (`src/editor/`, `static/editor/editor.js`) | Panel + iframe + guardado automático + publicar. **Hoy no se abre desde ningún lado** (el enlace lo generaba Nestor POS y ya nadie lo llama) |
| Editor de imágenes | `static/admin/imged.js` | Recortar y alinear imágenes al reemplazarlas |
| Botón flotante de WhatsApp | `Contact.FloatingWhatsApp` | Ya existe, pero es uno solo y sin ajustes |
| Encabezado, pie y colores | `Nav`, `Footer`, `Brand` | Hoy son listas y casillas fijas en el gestor |

Lo que **falta**: que el encabezado y el pie sean listas de bloques reacomodables (hoy el orden está escrito en la plantilla), una capa de selección encima de la vista previa, colores por zona y botones flotantes configurables.

## 3. Cómo se vería

```
+-----------------------------------------------------------------------------+
| Editor - LAB TIENDA   [Escritorio | Celular]   Deshacer  Rehacer  Publicar  |
+----------------+------------------------------------------------------------+
| Estructura     |  +- Encabezado -----------------------------------------+  |
|  Encabezado    |  | [logo] [Departamentos] [Ofertas] [buscador] [carrito]|  |
|   - Logo       |  +------------------------------------------------------+  |
|   - Deptos     |  +- Carrusel ---------------------------- seleccionado -+  |
|   - Ofertas    |  | ::  arrastrar   ajustes   ocultar   quitar           |  |
|   - Buscador   |  |                                                      |  |
|  Portada       |  +------------------------------------------------------+  |
|   - Carrusel   |  +- Categorias -----------------------------------------+  |
|   - Categorias |  +------------------------------------------------------+  |
|  Pie           |               + Agregar bloque aqui                        |
|  Flotantes     |  +- Pie de pagina --------------------------------------+  |
|                |  +------------------------------------------------------+  |
| Ajustes del    |                                       ( WhatsApp )         |
| bloque         |                                                            |
+----------------+------------------------------------------------------------+
```

- **A la izquierda**, la estructura de la página como árbol (también se arrastra ahí: es más preciso y funciona con teclado). Abajo, los ajustes del bloque elegido: textos, colores, imágenes, mostrar en celular o no.
- **A la derecha**, la tienda real. Al pasar el mouse se marca el bloque; al pulsarlo se selecciona y aparece su barra (arrastrar, ajustes, ocultar, quitar). Entre bloques aparece «+ Agregar bloque aquí».
- **Arriba**: escritorio o celular, deshacer y rehacer, estado del guardado («Guardado hace 3 s») y **Publicar**.
- Los textos sencillos (títulos, botones) se pueden escribir **directo sobre la vista previa**.

## 4. Qué se podrá editar, por zona

### 4.1 Encabezado
- Franja de anuncios: mensajes, colores y si rota.
- Fila principal con **tres huecos** (izquierda, centro, derecha). Ahí se arrastran los bloques: logo, Departamentos, Ofertas, buscador, Sucursales, Facturación, ligas propias, botón de WhatsApp, cuenta y carrito.
- Colores del encabezado (fondo y texto) y del menú de Departamentos.
- En celular se mantiene un acomodo fijo (menú, logo, carrito y el buscador abajo): sólo se elige qué entra en el menú lateral.

### 4.2 Portada
- Reordenar, agregar, duplicar, ocultar y quitar secciones (las 10 que ya existen).
- Ajustes de cada sección (los del esquema actual) y, nuevo, **color de fondo y de texto por sección** y **mostrar sólo en escritorio, sólo en celular o en ambos**.
- Secciones nuevas sugeridas: imagen con texto, banner doble, separador o espacio, preguntas frecuentes y video.

### 4.3 Pie de página
- Columnas que se agregan, reordenan y renombran; las ligas se arrastran **entre columnas**.
- Bloques del pie: logo, contacto, redes sociales, formas de pago, páginas (aviso de privacidad, etc.) y texto libre.
- Colores del pie (fondo, texto y ligas) y la leyenda legal.

### 4.4 Botones flotantes
- Lista de botones: WhatsApp, Llamar, Correo, Ubicación (mapa), Subir al inicio y Liga propia.
- Por botón: ícono, texto (o sólo ícono), color, lado (izquierda o derecha), en qué páginas aparece (todas, sólo portada o sin el checkout) y si se ve en celular, en escritorio o en ambos.
- Mensaje inicial de WhatsApp editable, con el nombre del producto cuando se abre desde su ficha.

### 4.5 Colores
- Una **paleta de la tienda** (primario, secundario, fondo, superficie y texto) que todos los bloques usan por omisión.
- En cada bloque se puede elegir un color de la paleta o uno libre. Si la combinación de fondo y texto no se lee bien, el editor **avisa** (contraste WCAG AA) y propone el color de texto correcto.

## 5. Cómo funciona por dentro

1. **Un solo modelo de datos.** Encabezado, portada, pie y flotantes pasan a ser listas de bloques en el `Config` (`Header.Slots`, `Home`, `Footer.Blocks`, `Floating`), cada uno con `id`, `type`, `settings` y `style`. Las plantillas pintan esas listas en vez de un orden fijo. Las tiendas actuales se **migran solas**: su configuración de hoy se traduce al mismo acomodo que ya tienen, así que nada cambia hasta que alguien lo mueva.
2. **La vista previa es la tienda real** en un iframe con `?_preview=1&_edit=1`. En ese modo, y sólo con sesión del editor, la tienda agrega marcas `data-block="<id>"` y carga un pequeño script puente (`edit-bridge.js`) que dibuja los contornos y avisa al editor por `postMessage` qué se pulsó o arrastró. El público nunca recibe ese script.
3. **Arrastrar y soltar** con SortableJS (licencia MIT, unos 45 KB). Va **copiado en el repo**, no desde un CDN, por la regla de seguridad `script-src 'self'`. Funciona con mouse, con touch (iPad) y con teclado desde el árbol.
4. **Cada cambio se guarda en el borrador** (como el editor anterior). Después de guardar, sólo se vuelve a pintar el bloque que cambió, para que se sienta inmediato. Deshacer y rehacer guardan la historia en la sesión.
5. **Publicar** copia el borrador a lo publicado y guarda una **versión** (fecha y quién), para poder regresar a una anterior.
6. **Validación en el servidor**: tipos de bloque cerrados, colores sólo `#RRGGBB`, ligas sólo http(s) o rutas propias, textos con tope. Es lo mismo que hace hoy `editor/sanitize.go`, extendido.
7. **Permisos**: una sección nueva del gestor, «Editor visual», para superadministrador y administrador.

## 6. Plan por entregas (ajustado con las respuestas)

| Entrega | Contenido | Qué puede hacer el comercio al terminarla |
|---|---|---|
| 1 | Editor en el gestor + portada + encabezado | Ver la tienda completa (escritorio o celular, también desde iPad con el dedo), reacomodar, agregar, ocultar y quitar secciones de la portada; arrastrar los elementos del encabezado entre sus huecos y cambiar sus colores; Publicar con historial de 20 versiones, liga de vista previa de 7 días y bloqueo si otra persona está editando |
| 2 | Pie + botones flotantes + colores por bloque | Columnas y ligas del pie arrastrables; hasta 3 botones flotantes; fondo y texto por sección con aviso de contraste |
| 3 | Ficha de producto, catálogo y checkout | Acomodar los bloques de esas páginas (galería, precio, descripción, reseñas, relacionados; filtros y columnas del catálogo; textos y avisos del checkout, sin tocar el flujo de pago) |
| 4 | Secciones nuevas y edición directa | Imagen con texto, banner doble, preguntas frecuentes, video, separador; escribir títulos sobre la vista previa; reemplazar imágenes con el editor de recorte; deshacer y rehacer |

Las pantallas actuales del gestor (Apariencia, Tienda) **se quedan**: el editor es otra forma de llegar a los mismos datos, no los duplica.

## 7. Riesgos y cómo se cuidan

- **Que el comercio rompa la tienda.** Se mitiga con bloques en huecos fijos (sin posiciones libres), el aviso de contraste, la vista de celular siempre a un clic y el historial para regresar.
- **Cambiar de plantilla.** Los bloques son los mismos en todas las plantillas: cambia el estilo, no el acomodo.
- **Rendimiento.** El público no carga nada nuevo; el script puente y SortableJS sólo se cargan en el editor.
- **Dos personas editando a la vez.** Se bloquea al segundo (decisión 10).

## 8. Decisiones (contestadas el 4 de noviembre de 2026)

| # | Duda | Decisión |
|---|---|---|
| 1 | Desde dónde se abre | Sólo desde el gestor (`/admin/editor`); se retira el enlace viejo de Nestor POS |
| 2 | Libertad de acomodo | Bloques en lugares fijos |
| 3 | Borrador y liga de vista previa | Nada se ve hasta Publicar; sí hay liga temporal de vista previa (vence en 7 días, sólo lectura) |
| 4 | Páginas | Todas: portada, encabezado, pie, flotantes, ficha de producto, catálogo y checkout (repartidas en las entregas 1 a 3) |
| 5 | Celular | Mostrar u ocultar por bloque (escritorio, celular o ambos); mismo orden |
| 6 | Obligatorios del encabezado | Carrito, buscador, Departamentos y logo: se mueven, no se quitan |
| 7 | Botones flotantes | WhatsApp, Llamar, Correo, Ubicación, Subir, Liga propia, Messenger e Instagram; máximo 3 a la vez |
| 8 | Colores | Paleta de la tienda más color libre, con aviso de contraste |
| 9 | Secciones nuevas | Imagen con texto, banner doble, preguntas frecuentes, video y separador |
| 10 | Edición simultánea | Se bloquea al segundo («Lo está editando…»), con opción de tomar el control |
| 11 | Historial | Últimas 20 versiones publicadas |
| 12 | Editor anterior | Se reutiliza su lógica (borrador, guardado y esquema) con la cara del gestor |
| 13 | Tablet | Sí: arrastrar con el dedo se prueba desde la entrega 1 |
| 14 | Por dónde empezar | Portada y encabezado juntos en la entrega 1 |
| — | Cambio de plantilla | El acomodo se conserva; sólo cambia el estilo |
