# Editor visual de la tienda (arrastrar y soltar)

- Proyecto: Nestor Store (nstore)
- Fecha: 4 de noviembre de 2026
- Estado: propuesta para revisión, nada implementado todavía
- Pedido original: «un editor de arrastrar y soltar, fácil de editar, que se vea la página completa, la tienda como tal (WYSIWYG): reacomodar la tienda, arrastrar los botones del navbar, agregar botones flotantes como WhatsApp, modificar el footer, colores de cada uno, etc.»

## 1. Resumen

Sí es posible y buena parte de la base ya existe. La propuesta es un **editor dentro del gestor** (`/admin/editor`) que muestra la tienda real a pantalla completa, con un panel lateral y una capa encima de la vista previa para **seleccionar, arrastrar y soltar**. Todo se edita sobre un **borrador**: el público no ve nada hasta pulsar **Publicar**.

La idea clave es que el comercio acomoda **bloques en lugares fijos** (encabezado, portada, pie, botones flotantes), no píxeles sueltos. Así la tienda siempre se ve bien en celular, no se rompe al cambiar de plantilla y no hace falta saber de diseño. Es el mismo modelo que usan Shopify, Tiendanube o Wix Studio en su modo de secciones.

Propongo hacerlo en **5 fases**, cada una se puede usar sola. La fase 1 ya da el «ver la tienda completa y reacomodarla».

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

## 6. Plan por fases

| Fase | Entrega | Qué puede hacer el comercio al terminarla |
|---|---|---|
| 1 | Editor en el gestor + portada | Ver la tienda completa (escritorio o celular), seleccionar secciones de la portada, arrastrarlas, agregar, ocultar y quitar, editar sus ajustes y publicar. Reutiliza el editor anterior y lo conecta al gestor |
| 2 | Encabezado por bloques | Arrastrar Departamentos, Ofertas, buscador, Sucursales, ligas, cuenta y carrito entre los huecos; colores del encabezado y de la franja de anuncios |
| 3 | Pie por bloques | Columnas y ligas arrastrables, bloques de contacto, redes y pagos, colores del pie |
| 4 | Botones flotantes + colores por bloque | Varios botones flotantes configurables; fondo y texto por sección con aviso de contraste |
| 5 | Edición directa e historial | Escribir títulos sobre la vista previa, reemplazar imágenes con el editor de recorte, deshacer y rehacer, versiones publicadas con «regresar a esta» |

Las pantallas actuales del gestor (Apariencia, Tienda) **se quedan**: el editor es otra forma de llegar a los mismos datos, no los duplica.

## 7. Riesgos y cómo se cuidan

- **Que el comercio rompa la tienda.** Se mitiga con bloques en huecos fijos (sin posiciones libres), el aviso de contraste, la vista de celular siempre a un clic y el historial para regresar.
- **Cambiar de plantilla.** Los bloques son los mismos en todas las plantillas: cambia el estilo, no el acomodo.
- **Rendimiento.** El público no carga nada nuevo; el script puente y SortableJS sólo se cargan en el editor.
- **Dos personas editando a la vez.** Ver la duda 10.

## 8. Dudas abiertas

1. **¿Quién lo usa y desde dónde?** ¿Sólo desde el gestor (`/admin/editor`) o también desde Nestor POS, como el editor anterior? Propongo sólo el gestor y retirar el enlace viejo.
2. **Libertad de acomodo.** Propongo bloques en huecos fijos (recomendado). ¿O prefieres posición libre, tipo lienzo, aun con el riesgo de que en celular se descuadre?
3. **Borrador y Publicar.** ¿Te parece bien que nada se vea hasta Publicar? ¿Quieres además una **liga de vista previa** para mandarle al dueño antes de publicar?
4. **Páginas que entran.** ¿La primera versión cubre portada, encabezado, pie y flotantes, y deja para después la ficha de producto, el catálogo y el checkout? ¿Alguna de ésas la necesitas desde el inicio?
5. **Celular.** ¿Basta con «mostrar sólo en escritorio, sólo en celular o en ambos» por bloque, o quieres que el orden en celular se pueda acomodar aparte?
6. **Elementos obligatorios.** ¿Puede el comercio quitar el buscador, el carrito o «Departamentos» del encabezado? Propongo que el carrito y el buscador no se puedan quitar, sólo mover.
7. **Botones flotantes.** ¿Qué botones quieres en la lista (WhatsApp, Llamar, Correo, Ubicación, Subir, Liga propia)? ¿Hace falta otro, por ejemplo Messenger o Instagram? ¿Cuántos a la vez como máximo (propongo 3)?
8. **Colores libres.** ¿Color libre en cada bloque, o sólo la paleta de la tienda para que todo combine? Propongo paleta más libre, con aviso de contraste.
9. **Secciones nuevas.** De las sugeridas (imagen con texto, banner doble, separador, preguntas frecuentes, video), ¿cuáles sí y cuáles no? ¿Falta alguna que pidan tus clientes?
10. **Edición simultánea.** Si dos usuarios del gestor abren el editor a la vez, ¿bloqueamos al segundo («Lo está editando Juan») o gana el último que guarda?
11. **Historial.** ¿Cuántas versiones publicadas guardamos para regresar? Propongo las últimas 20.
12. **Editor anterior.** ¿Lo reutilizo como base (más rápido) o prefieres empezar uno nuevo en el gestor con el estilo del gestor? Propongo reutilizar su lógica (borrador, guardado y esquema) con la cara del gestor.
13. **Tablet.** ¿Los comercios editarían desde iPad o tablet? Si sí, la fase 1 se prueba también con touch.
14. **Por dónde empezar.** ¿Arrancamos por la fase 1 (portada) o prefieres empezar por el encabezado (fase 2), que fue lo primero que mencionaste?
