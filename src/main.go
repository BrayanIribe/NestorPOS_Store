// NestorPOS_Store — tiendas en línea multi-tenant para comercios Nestor POS.
//
// Un solo binario sirve: el storefront de cada tienda (SSR, plantillas), el editor
// visual, el canal de sucursal por el que el POS empuja el catálogo y la API interna
// que llama Fact. Ver docs/INVESTIGACION.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	// tzdata embebido: las ofertas del POS se evalúan en la hora del negocio y sin
	// zoneinfo en el servidor time.LoadLocation caería en silencio a UTC.
	_ "time/tzdata"

	"nestorpos_store/src/config"
	"nestorpos_store/src/editor"
	"nestorpos_store/src/httpx"
	"nestorpos_store/src/ingest"
	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/servers"
	"nestorpos_store/src/storefront"
	"nestorpos_store/src/theme"
	"nestorpos_store/src/web"
)

func main() {
	editorLink := flag.String("editor-link", "", "imprime una liga de un solo uso al editor de la tienda <slug> y sale (desarrollo)")
	flag.Parse()

	cfg := config.Get()
	httpx.SetTrustProxy(cfg.TrustProxy)
	models.DB()

	if *editorLink != "" {
		t, err := models.FindTenantBySlug(*editorLink)
		if err != nil {
			log.Fatalf("no existe la tienda %q", *editorLink)
		}
		tok, exp, err := editor.MintLink(t.ID, "cli")
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s/_editor?t=%s\n(vence %s)\n", cfg.StoreURL(t.Slug), tok, exp.Local().Format("15:04"))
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
	applier := &ingest.Applier{Media: store}
	worker := ingest.NewWorker(applier)
	ih := &ingest.Handlers{Applier: applier, Worker: worker, HostTenant: resolver.ByHost}

	staticFS, _ := fs.Sub(web.FS, ".")
	handler := servers.NewRouter(servers.Deps{Cfg: cfg, Themes: themes, Media: store, Resolver: resolver, Ingest: ih, Static: staticFS})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go worker.Run(ctx)
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				ingest.PurgeApplied(7 * 24 * time.Hour)
				editor.PurgeExpired()
			}
		}
	}()

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		// El snapshot de un catálogo grande sube ~10 MB por enlaces lentos de tienda.
		ReadTimeout:  120 * time.Second,
		WriteTimeout: 120 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	go func() {
		log.Printf("[store] escuchando en :%s · base %s · ingesta %s · %d plantillas", cfg.Port, cfg.BaseDomain, cfg.IngestBaseURL, len(themes.List()))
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
