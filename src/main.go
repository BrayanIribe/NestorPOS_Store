// NestorPOS_Store (nstore) — la instancia de UNA tienda en línea de Nestor Store.
//
// Sirve el sitio público (SSR, plantillas), el carrito y el cobro. Todo lo que
// muestra lo replica de nfact, la fuente de verdad (TEC/PLAN_TIENDA_INSTANCIAS.md).
//
//	nstore -port 8641
//
// Sin activar, cualquier página muestra el asistente de bienvenida: se escribe el
// código de activación (ncfdi › Tiendas en línea › Conectar instancia) y la tienda
// queda conectada sin reiniciar. Desatendida: STORE_ACTIVATION_CODE en el entorno.
// -activar sigue disponible para scripts.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	// tzdata embebido: las ofertas se evalúan en la hora del negocio y sin
	// zoneinfo en el servidor time.LoadLocation caería en silencio a UTC.
	_ "time/tzdata"

	"nestorpos_store/src/admin"
	"nestorpos_store/src/catalog"
	"nestorpos_store/src/config"
	"nestorpos_store/src/editor"
	"nestorpos_store/src/httpx"
	"nestorpos_store/src/ingest"
	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/nfact"
	"nestorpos_store/src/notify"
	"nestorpos_store/src/search"
	"nestorpos_store/src/servers"
	"nestorpos_store/src/setup"
	"nestorpos_store/src/storefront"
	"nestorpos_store/src/theme"
	"nestorpos_store/src/web"
)

// build lo inyecta el build: -ldflags "-X main.build=<commit>".
var build = "dev"

func main() {
	activar := flag.String("activar", "", "canjea un código de activación (NST-XXXX-XXXX) por la credencial de esta instancia y sale")
	nfactURL := flag.String("nfact", "", "URL de nfact para -activar (p. ej. http://localhost:8530)")
	urlBase := flag.String("url-base", "", "URL donde nfact puede alcanzar esta instancia (por omisión http://127.0.0.1:<puerto>)")
	port := flag.String("port", "", "puerto HTTP (sobrescribe STORE_PORT)")
	snapshot := flag.String("snapshot", "", "copia consistente de la base a ese archivo (VACUUM INTO) y sale; sirve con la tienda corriendo")
	adopt := flag.Uint("adopt-store", 0, "tras restaurar una base de OTRA tienda: la única tienda de la base pasa a ser la tienda N de nfact (con la llave STORE_BRANCH_KEY) y sale")
	flag.Parse()
	nfact.Version = build

	if *port != "" {
		os.Setenv("STORE_PORT", *port)
		if _, set := os.LookupEnv("STORE_PUBLIC_PORT"); !set {
			os.Setenv("STORE_PUBLIC_PORT", ":"+*port)
		}
	}
	cfg := config.Get()
	httpx.SetTrustProxy(cfg.TrustProxy)
	models.DB()

	// Respaldo nocturno (lo corre nfact por SSH): la base queda en un archivo
	// aparte, compacto y sin WAL, mientras la tienda sigue atendiendo.
	if *snapshot != "" {
		_ = os.Remove(*snapshot)
		if err := models.DB().Exec("VACUUM INTO ?", *snapshot).Error; err != nil {
			log.Fatalf("no se pudo copiar la base: %v", err)
		}
		fmt.Println("ok")
		return
	}
	// Restaurar una tienda en una instalación nueva: la base trae el registro de la
	// tienda vieja; sin esto la activación lo desligaría y nacería otra tienda vacía.
	if *adopt != 0 {
		var ts []models.Tenant
		models.DB().Find(&ts)
		if len(ts) != 1 {
			log.Fatalf("la base tiene %d tiendas; sólo se adopta una base de una sola tienda", len(ts))
		}
		vals := map[string]any{"nfact_store_id": *adopt}
		if k := strings.TrimSpace(os.Getenv("STORE_BRANCH_KEY")); len(k) >= 16 {
			vals["branch_key_hash"], vals["branch_key_hint"] = models.HashBranchKey(k), k[len(k)-4:]
		}
		if err := models.DB().Model(&models.Tenant{}).Where("id = ?", ts[0].ID).Updates(vals).Error; err != nil {
			log.Fatalf("no se pudo adoptar: %v", err)
		}
		fmt.Printf("«%s» queda como la tienda %d de nfact\n", ts[0].Name, *adopt)
		return
	}

	if *activar != "" {
		if strings.TrimSpace(*nfactURL) == "" {
			log.Fatal("falta -nfact con la URL de nfact")
		}
		base := *urlBase
		if base == "" {
			base = "http://127.0.0.1:" + cfg.Port
		}
		id, st, err := nfact.Activate(*nfactURL, *activar, base)
		if err != nil {
			log.Fatalf("no se pudo activar: %v", err)
		}
		if err := id.Save(cfg.InstanceFile); err != nil {
			log.Fatalf("activada, pero no se pudo guardar %s: %v", cfg.InstanceFile, err)
		}
		// Si la carpeta traía otra tienda, deja de ser «la tienda de la instancia».
		models.DB().Model(&models.Tenant{}).Where("nfact_store_id <> ?", id.StoreID).Update("nfact_store_id", 0)
		fmt.Printf("Instancia activada para «%s» (%s).\nCredencial guardada en %s. Arranca el servicio sin -activar.\n", st.Name, st.PublicURL, cfg.InstanceFile)
		return
	}

	themes, err := theme.Load(web.FS)
	if err != nil {
		log.Fatalf("[themes] %v", err)
	}
	if err := os.MkdirAll(cfg.MediaDir, 0o755); err != nil {
		log.Fatalf("[media] %v", err)
	}
	store := media.New(cfg.MediaDir)
	resolver := storefront.NewResolver(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// La réplica arranca cuando hay identidad: al iniciar si ya estaba activada,
	// o en caliente cuando el asistente (o la activación desatendida) la obtiene.
	inst := &instance{cfg: cfg, media: store, invalidate: resolver.Invalidate, ctx: ctx}
	if id, err := nfact.LoadIdentity(cfg.InstanceFile); err == nil {
		inst.start(id)
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("[nfact] %v", err)
	} else if cfg.ActivationCode != "" {
		// Desatendida: el instalador dejó el código en el entorno.
		base := cfg.URLBase
		if base == "" {
			base = "http://127.0.0.1:" + cfg.Port
		}
		if err := inst.activate(cfg.NfactURL, cfg.ActivationCode, base); err != nil {
			log.Printf("[nfact] activación desatendida falló (%v): queda el asistente en el navegador", err)
		}
	}
	if !inst.activated() {
		log.Printf("[store] instancia SIN ACTIVAR: abre http://localhost:%s para el asistente de bienvenida", cfg.Port)
	}

	staticFS, _ := fs.Sub(web.FS, ".")
	gestor := &admin.Handler{VerifyAccess: inst.verifyAccess, VerifyEntry: inst.verifyEntry, NfactKey: inst.nfactKey, Media: store, Invalidate: resolver.Invalidate, Themes: themes, PublicURL: func(t *models.Tenant) string {
		if t.CustomDomain != nil && *t.CustomDomain != "" {
			return "https://" + *t.CustomDomain
		}
		return cfg.StoreURL(t.Slug)
	}}
	applier := &ingest.Applier{Media: store}
	worker := ingest.NewWorker(applier)
	ih := &ingest.Handlers{Applier: applier, Worker: worker, Invalidate: resolver.Invalidate}
	go worker.Run(ctx)
	// Búsqueda avanzada (Algolia): sólo trabaja si la tienda la contrató en nfact.
	finder := search.New(cfg.Location)
	catalog.TextSearch = finder.Query
	go finder.Run(ctx, models.InstanceTenant)
	// Avisos de pedidos (correo y SMS por nfact).
	notify.StoreURL = gestor.PublicURL
	// Códigos de las cuentas de comprador: se mandan al momento (no por la cola).
	storefront.SendMessage = func(m nfact.Message) error {
		c := inst.client()
		if c == nil {
			return errors.New("la tienda no está activada")
		}
		return c.SendMessage(m)
	}
	gestor.SMSBalance = func() (int, error) {
		c := inst.client()
		if c == nil {
			return 0, errors.New("la tienda no está activada")
		}
		return c.SMSBalance()
	}
	go notify.Run(ctx, inst.client)
	shop := servers.NewRouter(servers.Deps{Cfg: cfg, Themes: themes, Media: store, Resolver: resolver,
		Static: staticFS, Admin: gestor, Ingest: ih, Build: build, Status: inst.status})
	wz := &setup.Wizard{DefaultNfact: cfg.NfactURL, Activated: inst.activated, Progress: inst.progress,
		EnsureTenant: inst.ensureTenant, NeedsAdmin: inst.needsAdmin,
		TokenFile:   filepath.Join(filepath.Dir(cfg.InstanceFile), "permiso-asistente"),
		OnActivated: func(id *nfact.Identity) error { return inst.adopt(id) }}
	handler := setupGate(inst, wz, shop)

	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				editor.PurgeExpired()
				ingest.PurgeApplied(7 * 24 * time.Hour)
			}
		}
	}()

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		log.Printf("[store] escuchando en :%s · %d plantillas", cfg.Port, len(themes.List()))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	shut, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(shut)
	log.Println("[store] detenido")
}
