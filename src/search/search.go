// Package search — búsqueda avanzada con Algolia (servicio adicional que se
// contrata en nfact; la cuenta es de Nestor).
//
// Algolia sólo decide QUÉ productos coinciden y en qué ORDEN (tolerancia a errores
// de dedo, sinónimos, plurales). Precio, oferta, existencia, visibilidad y filtros
// siguen saliendo de la base local (catalog.Search), así que nada de lo que se
// muestra puede estar viejo aunque el índice lleve unos segundos de atraso.
//
// Si Algolia tarda o falla, Query devuelve ok=false y la tienda usa la búsqueda
// normal (SQL) en esa misma petición; tras un error se deja de intentar un minuto.
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"nestorpos_store/src/models"
	"nestorpos_store/src/secrets"
)

const (
	queryTimeout = 1500 * time.Millisecond
	breakerFor   = time.Minute
	batchSize    = 1000
	fullEvery    = 24 * time.Hour
	tickEvery    = 15 * time.Second
)

// Engine — una por proceso.
type Engine struct {
	Loc *time.Location

	mu        sync.Mutex
	downUntil time.Time
	usage     map[string]int64 // día → búsquedas pendientes de guardar
	httpQ     *http.Client
	httpW     *http.Client
}

func New(loc *time.Location) *Engine {
	return &Engine{Loc: loc, usage: map[string]int64{},
		httpQ: &http.Client{Timeout: queryTimeout}, httpW: &http.Client{Timeout: 60 * time.Second}}
}

type creds struct{ app, key, index string }

func credsFor(t *models.Tenant) (*creds, bool) {
	if t == nil || t.SearchIndex == "" || t.SearchAppID == "" {
		return nil, false
	}
	key, err := secrets.Get(t.ID, secrets.AlgoliaKey)
	if err != nil || key == "" {
		return nil, false
	}
	return &creds{app: t.SearchAppID, key: key, index: t.SearchIndex}, true
}

// Enabled — la tienda tiene el servicio y ya se construyó el índice.
func Enabled(t *models.Tenant) bool {
	return t != nil && t.SearchIndex != "" && t.SearchFullAt != nil
}

// hosts — STORE_ALGOLIA_BASE sólo para pruebas.
func readHosts(app string) []string {
	if b := strings.TrimRight(os.Getenv("STORE_ALGOLIA_BASE"), "/"); b != "" {
		return []string{b}
	}
	return []string{"https://" + app + "-dsn.algolia.net", "https://" + app + "-1.algolianet.com"}
}

func writeHosts(app string) []string {
	if b := strings.TrimRight(os.Getenv("STORE_ALGOLIA_BASE"), "/"); b != "" {
		return []string{b}
	}
	return []string{"https://" + app + ".algolia.net", "https://" + app + "-2.algolianet.com", "https://" + app + "-3.algolianet.com"}
}

// call prueba los hosts en orden: un error de red o un 5xx pasa al siguiente.
func call(ctx context.Context, hc *http.Client, hosts []string, c *creds, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	var last error
	for _, h := range hosts {
		req, err := http.NewRequestWithContext(ctx, method, h+path, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("X-Algolia-Application-Id", c.app)
		req.Header.Set("X-Algolia-API-Key", c.key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := hc.Do(req)
		if err != nil {
			last = err
			if ctx.Err() != nil {
				return err
			}
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode >= 500 {
			last = fmt.Errorf("algolia %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode >= 300 {
			return fmt.Errorf("algolia %s %s: %d %s", method, path, resp.StatusCode, truncate(string(raw), 200))
		}
		if out != nil {
			return json.Unmarshal(raw, out)
		}
		return nil
	}
	return last
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// Query devuelve los sync_uuid que coinciden, en orden de relevancia. ok=false:
// usar la búsqueda normal.
func (e *Engine) Query(t *models.Tenant, q string, limit int) ([]string, bool) {
	q = strings.TrimSpace(q)
	if q == "" || !Enabled(t) {
		return nil, false
	}
	e.mu.Lock()
	down := time.Now().Before(e.downUntil)
	e.mu.Unlock()
	if down {
		return nil, false
	}
	c, ok := credsFor(t)
	if !ok {
		return nil, false
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	var out struct {
		Hits []struct {
			ObjectID string `json:"objectID"`
		} `json:"hits"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	err := call(ctx, e.httpQ, readHosts(c.app), c, http.MethodPost, "/1/indexes/"+url.PathEscape(c.index)+"/query",
		map[string]any{"query": q, "hitsPerPage": limit, "attributesToRetrieve": []string{"objectID"},
			"attributesToHighlight": []string{}, "attributesToSnippet": []string{}, "analytics": true}, &out)
	if err != nil {
		e.mu.Lock()
		e.downUntil = time.Now().Add(breakerFor)
		e.mu.Unlock()
		log.Printf("[search] Algolia no respondió (%v): búsqueda normal por %s", err, breakerFor)
		return nil, false
	}
	ids := make([]string, 0, len(out.Hits))
	for _, h := range out.Hits {
		ids = append(ids, h.ObjectID)
	}
	e.count()
	return ids, true
}

func (e *Engine) count() {
	day := time.Now().In(e.Loc).Format("2006-01-02")
	e.mu.Lock()
	e.usage[day]++
	e.mu.Unlock()
}

// flushUsage guarda el conteo de búsquedas (base del cobro por consumo).
func (e *Engine) flushUsage(tenantID uint) {
	e.mu.Lock()
	pend := e.usage
	e.usage = map[string]int64{}
	e.mu.Unlock()
	db := models.DB()
	for day, n := range pend {
		res := db.Model(&models.SearchUsage{}).Where("tenant_id = ? AND day = ?", tenantID, day).
			UpdateColumn("queries", gormExpr("queries + ?", n))
		if res.Error == nil && res.RowsAffected == 0 {
			if err := db.Create(&models.SearchUsage{TenantID: tenantID, Day: day, Queries: n}).Error; err != nil {
				log.Printf("[search] conteo de búsquedas: %v", err)
			}
		}
	}
}
