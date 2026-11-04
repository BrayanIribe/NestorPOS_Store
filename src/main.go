// NestorPOS_Store (nstore) — la instancia de UNA tienda en línea de Nestor Store.
//
// Sirve el sitio público (SSR, plantillas), el carrito y el cobro. Todo lo que
// muestra lo replica de nfact, la fuente de verdad (TEC/PLAN_TIENDA_INSTANCIAS.md).
//
//	nstore -activar NST-XXXX-XXXX -nfact http://127.0.0.1:8530   # una vez
//	nstore -port 8641                                             # servir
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
	"strings"
	"syscall"
	"time"

	// tzdata embebido: las ofertas se evalúan en la hora del negocio y sin
	// zoneinfo en el servidor time.LoadLocation caería en silencio a UTC.
	_ "time/tzdata"

	"nestorpos_store/src/config"
	"nestorpos_store/src/editor"
	"nestorpos_store/src/httpx"
	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/nfact"
	"nestorpos_store/src/servers"
	"nestorpos_store/src/storefront"
	"nestorpos_store/src/theme"
	"nestorpos_store/src/web"
)

// build lo inyecta el build: -ldflags "-X main.build=<commit>".
var build = "dev"

func main() {
	activar := flag.String("activar", "", "canjea un código de activación (NST-XXXX-XXXX) por la credencial de esta instancia y sale")
	nfactURL := flag.String("nfact", "", "URL de nfact para -activar (p. ej. http://127.0.0.1:8530)")
	urlBase := flag.String("url-base", "", "URL donde nfact puede alcanzar esta instancia (por omisión http://127.0.0.1:<puerto>)")
	port := flag.String("port", "", "puerto HTTP (sobrescribe STORE_PORT)")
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
		// Una instancia nueva arranca su réplica desde cero: si la carpeta traía
		// otra tienda, la revisión vieja no sirve para ésta.
		models.DB().Model(&models.Tenant{}).Where("nfact_store_id <> ?", id.StoreID).Update("nfact_store_id", 0)
		models.DB().Model(&models.Tenant{}).Where("nfact_store_id = ?", id.StoreID).Update("nfact_rev", 0)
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

	id, err := nfact.LoadIdentity(cfg.InstanceFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			log.Fatalf("esta instancia no está activada: pide un código en nfact (Tiendas en línea › Conectar instancia) y corre «nstore -activar <código> -nfact <url>»")
		}
		log.Fatalf("[nfact] %v", err)
	}
	syncer := &nfact.Syncer{Client: nfact.NewClient(id), Media: store, StoreID: id.StoreID, Invalidate: resolver.Invalidate}

	staticFS, _ := fs.Sub(web.FS, ".")
	handler := servers.NewRouter(servers.Deps{Cfg: cfg, Themes: themes, Media: store, Resolver: resolver,
		Static: staticFS, Build: build, Status: syncer.Status})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go syncer.Run(ctx, cfg.SyncEvery)
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				editor.PurgeExpired()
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
		log.Printf("[store] tienda %d («%s») en :%s · nfact %s · %d plantillas", id.StoreID, id.Slug, cfg.Port, id.NfactURL, len(themes.List()))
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
