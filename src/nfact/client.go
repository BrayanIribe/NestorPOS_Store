// Package nfact conecta la instancia con nfact, la fuente de verdad de la tienda.
//
// La instancia sirve UNA tienda. Todo lo que muestra (la tienda, su apariencia,
// el catálogo y las fotos) lo replica de nfact por la API /store-instance/v1/* y
// lo guarda en su propia base, para vender aunque nfact no responda. Plan:
// TEC/PLAN_TIENDA_INSTANCIAS.md.
package nfact

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Version de la instancia; la reporta a nfact en cada petición.
var Version = "dev"

// Identity — lo que la instancia sabe de sí misma ante nfact. Vive en un archivo
// 0600 (STORE_INSTANCE_FILE): la credencial no se escribe en ningún otro lado.
type Identity struct {
	NfactURL string `json:"nfact_url"`
	Token    string `json:"token"`
	StoreID  uint   `json:"store_id"`
	Slug     string `json:"slug"`
}

func LoadIdentity(path string) (*Identity, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var id Identity
	if err := json.Unmarshal(b, &id); err != nil {
		return nil, fmt.Errorf("%s ilegible: %w", path, err)
	}
	if id.NfactURL == "" || id.Token == "" || id.StoreID == 0 {
		return nil, fmt.Errorf("%s incompleto: vuelve a activar la instancia", path)
	}
	return &id, nil
}

func (id *Identity) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(id, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ── Cliente ──────────────────────────────────────────────────────────────────

type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

func NewClient(id *Identity) *Client {
	return &Client{Base: strings.TrimRight(id.NfactURL, "/"), Token: id.Token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// ErrUnauthorized — la credencial ya no sirve (otra instancia se activó con la
// misma tienda, o la revocaron). No se reintenta: hay que volver a activar.
var ErrUnauthorized = errors.New("nfact rechazó la credencial de la instancia")

type envelope struct {
	OK      bool            `json:"ok"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (c *Client) do(method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.Base+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("X-Nstore-Version", Version)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	var env envelope
	_ = json.Unmarshal(raw, &env)
	if res.StatusCode == http.StatusUnauthorized && c.Token != "" {
		return ErrUnauthorized
	}
	if res.StatusCode >= 300 || !env.OK {
		msg := env.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return fmt.Errorf("nfact %s %s: HTTP %d: %s", method, path, res.StatusCode, msg)
	}
	if out != nil {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}

// ── Contrato /store-instance/v1 ──────────────────────────────────────────────

type Store struct {
	ID            uint            `json:"id"`
	Name          string          `json:"name"`
	Slug          string          `json:"slug"`
	Status        string          `json:"status"`
	StatusReason  string          `json:"status_reason"`
	Theme         string          `json:"theme"`
	Config        json.RawMessage `json:"config"`
	ConfigVersion int             `json:"config_version"`
	PublicURL     string          `json:"public_url"`
	CustomDomain  string          `json:"custom_domain"`
	Rev           int64           `json:"rev"`
}

type Change struct {
	Rev    int64  `json:"rev"`
	Entity string `json:"entity"`
	ID     uint   `json:"id"`
	Op     string `json:"op"`
}

type Category struct {
	ID       uint   `json:"id"`
	ParentID *uint  `json:"parent_id"`
	Name     string `json:"name"`
	Visible  bool   `json:"visible"`
	Position int    `json:"position"`
	Removed  bool   `json:"removed"`
}

type Image struct {
	ID          uint   `json:"id"`
	Hash        string `json:"hash"`
	ContentType string `json:"content_type"`
	Position    int    `json:"position"`
}

// Product — valores efectivos (curación aplicada). Precio SIN impuestos; importes,
// existencia y tasas ×1 000 000.
type Product struct {
	ID          uint    `json:"id"`
	ExternalID  string  `json:"external_id"`
	SKU         string  `json:"sku"`
	Barcode     string  `json:"barcode"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	CategoryID  *uint   `json:"category_id"`
	Unit        string  `json:"unit"`
	IsBulk      bool    `json:"is_bulk"`
	PriceMx     int64   `json:"price_mx"`
	IvaMx       int64   `json:"iva_mx"`
	IepsMx      int64   `json:"ieps_mx"`
	TrackStock  bool    `json:"track_stock"`
	StockMx     int64   `json:"stock_mx"`
	Active      bool    `json:"active"`
	Published   bool    `json:"published"`
	Featured    bool    `json:"featured"`
	Position    int     `json:"position"`
	Images      []Image `json:"images"`
}

// Activate canjea el código de un solo uso por la credencial.
func Activate(nfactURL, code, urlBase string) (*Identity, *Store, error) {
	c := &Client{Base: strings.TrimRight(nfactURL, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}}
	var out struct {
		Token  string `json:"token"`
		Tienda Store  `json:"tienda"`
	}
	err := c.do("POST", "/store-instance/v1/activar", map[string]string{
		"codigo": code, "url_base": urlBase, "version": Version}, &out)
	if err != nil {
		return nil, nil, err
	}
	id := &Identity{NfactURL: c.Base, Token: out.Token, StoreID: out.Tienda.ID, Slug: out.Tienda.Slug}
	return id, &out.Tienda, nil
}

func (c *Client) Store() (*Store, error) {
	var s Store
	return &s, c.do("GET", "/store-instance/v1/tienda", nil, &s)
}

func (c *Client) Changes(since int64) (rev int64, changes []Change, more bool, err error) {
	var out struct {
		Rev     int64    `json:"rev"`
		Cambios []Change `json:"cambios"`
		Mas     bool     `json:"mas"`
	}
	err = c.do("GET", fmt.Sprintf("/store-instance/v1/cambios?desde=%d", since), nil, &out)
	return out.Rev, out.Cambios, out.Mas, err
}

func idList(ids []uint) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprint(id)
	}
	return strings.Join(parts, ",")
}

// Categories — todas (ids vacío) o las indicadas.
func (c *Client) Categories(ids []uint) ([]Category, error) {
	path := "/store-instance/v1/categorias"
	if len(ids) > 0 {
		path += "?ids=" + url.QueryEscape(idList(ids))
	}
	var out []Category
	return out, c.do("GET", path, nil, &out)
}

func (c *Client) ProductsByID(ids []uint) ([]Product, error) {
	var out struct {
		Productos []Product `json:"productos"`
	}
	err := c.do("GET", "/store-instance/v1/productos?ids="+url.QueryEscape(idList(ids)), nil, &out)
	return out.Productos, err
}

func (c *Client) ProductsPage(afterID uint) ([]Product, bool, error) {
	var out struct {
		Productos []Product `json:"productos"`
		Mas       bool      `json:"mas"`
	}
	err := c.do("GET", fmt.Sprintf("/store-instance/v1/productos?desde_id=%d", afterID), nil, &out)
	return out.Productos, out.Mas, err
}

// ImageBytes baja el original de una foto.
func (c *Client) ImageBytes(id uint) ([]byte, error) {
	req, err := http.NewRequest("GET", fmt.Sprintf("%s/store-instance/v1/imagenes/%d", c.Base, id), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("X-Nstore-Version", Version)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("foto %d: HTTP %d", id, res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 32<<20))
}
