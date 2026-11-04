# NestorPOS_Store (nstore)

La **instancia** de una tienda en línea de Nestor Store: el sitio público (SSR con 4
plantillas), el carrito y el cobro. Cada tienda corre en su propio proceso y su
propia carpeta.

nstore **no se administra aquí**. La tienda, su catálogo, su apariencia, sus pedidos
y sus pasarelas viven en **nfact** (NestorPOS_Fact) y se administran desde **ncfdi**
(`/negocio/tienda`, y `/admin/tiendas` para staff). La instancia replica de nfact lo
que necesita para vender sin consultarle por cada visita: si nfact se cae, la tienda
sigue sirviendo con lo último que copió.

Plan y decisiones: [`../PLAN_TIENDA_INSTANCIAS.md`](../PLAN_TIENDA_INSTANCIAS.md).
Los documentos de `docs/` describen el prototipo de octubre (multi-tenant, datos
empujados por el POS) y quedan como antecedente.

## Cómo funciona

```
ncfdi ──▶ nfact (fuente de verdad, MySQL)
              ▲  /store-instance/v1/*  (credencial de la instancia)
              │  · tienda, bitácora de cambios por revisión, categorías,
              │    productos efectivos (fuente + curación), fotos
          nstore (esta app, SQLite propio) ──▶ compradores
```

1. **Activación (una vez, desde el navegador):** la instancia arranca sola; mientras
   no está activada, cualquier página muestra un **asistente de bienvenida**. Staff
   genera en ncfdi un código de un solo uso (Tiendas en línea › Conectar instancia),
   se escribe en el asistente y la instancia lo canjea por su credencial
   (`data/instancia.json`, 0600) y empieza a copiar **sin reiniciar**. Desatendida:
   `STORE_ACTIVATION_CODE` en el entorno.
2. **Réplica:** al arrancar sin datos hace una copia completa; luego, cada 30 s, pide
   la bitácora desde su última revisión y baja sólo lo que cambió. Las fotos se bajan
   una vez (por hash) y la instancia genera sus tamaños.
3. **Una tienda por proceso:** cualquier host que llegue (su subdominio, su dominio
   propio, `localhost`) sirve la tienda de esta instancia.

## En local

Con nfact corriendo en `localhost:8530` (la dirección que el asistente propone por omisión) y la tienda creada en `/admin/tiendas`:

```bash
cp .env.example .env
go run ./src -port 8641
```

Abrir `http://localhost:8641`: aparece el asistente; escribir el código que da ncfdi.
Después esa misma dirección (o `http://<slug>.localhost:8641`) es la tienda.
Estado de la réplica: `http://localhost:8641/api/v1/system/status`.

Pruebas: `go test ./src/...` (dinero, plantillas, markdown seguro, ofertas y la
réplica contra un nfact simulado).

## Pendiente

- Subir pedidos y pagos a nfact y bajar los cambios de estado.
- Pasarelas configuradas en nfact (hoy el token de Mercado Pago vive en la instancia).
- El editor visual está desmontado: la apariencia se edita en nfact (duda 4 del plan).
- Instalación desde el gestor on-premise de nfact (producto «store», nodo, vhost).
