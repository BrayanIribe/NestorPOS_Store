// Package nfact conecta la instancia con nfact, la plataforma.
//
// La instancia sirve UNA tienda y es dueña de sus datos. De nfact obtiene su
// credencial (activación con código de un solo uso) y consulta periódicamente el
// registro de la tienda: estado comercial, dirección y dominio. Plan:
// TEC/PLAN_TIENDA_INSTANCIAS.md.
package nfact

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// ErrStoreDeleted — la tienda se eliminó en nfact (410): la instancia se apaga.
var ErrStoreDeleted = errors.New("la tienda fue eliminada en nfact")

// ErrNoBalance — el cliente no tiene paquete de SMS con saldo (402): el SMS no sale.
var ErrNoBalance = errors.New("sin saldo de SMS")

// ErrRejected — nfact rechazó el mensaje (datos inválidos, tienda inactiva): no
// tiene caso reintentarlo.
type ErrRejected struct{ Msg string }

func (e *ErrRejected) Error() string { return "nfact rechazó el mensaje: " + e.Msg }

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
	if res.StatusCode == http.StatusGone && c.Token != "" {
		return ErrStoreDeleted
	}
	if res.StatusCode == http.StatusUnauthorized && c.Token != "" {
		return ErrUnauthorized
	}
	if res.StatusCode == http.StatusPaymentRequired {
		return ErrNoBalance
	}
	if res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusForbidden {
		return &ErrRejected{Msg: env.Message}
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

// Store — el registro de la tienda en nfact. Theme es la plantilla con la que
// NACE; después manda el gestor de la instancia.
type Store struct {
	ID           uint   `json:"id"`
	Name         string `json:"name"`
	Slug         string `json:"slug"`
	Status       string `json:"status"`
	StatusReason string `json:"status_reason"`
	Theme        string `json:"theme"`
	PublicURL    string `json:"public_url"`
	CustomDomain string `json:"custom_domain"`
	// Search — búsqueda avanzada contratada (nil = no). La llave es de esta tienda.
	Search *SearchService `json:"search"`
	// Seed — lo que se eligió en el asistente de instalación de nfact (acomodo,
	// almacenes, nivel de precio). Sólo se usa al NACER la tienda, como el nombre y
	// la plantilla; después manda el gestor.
	Seed *StoreSeed `json:"seed"`
}

type StoreSeed struct {
	DeptSource  string   `json:"dept_source"`
	BrandSource string   `json:"brand_source"`
	StockKeys   []string `json:"stock_keys"`
	PriceLevel  *int     `json:"price_level"`
}

type SearchService struct {
	Provider string `json:"provider"`
	AppID    string `json:"app_id"`
	APIKey   string `json:"api_key"`
	Index    string `json:"index"`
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

// Message — un correo o SMS que nfact manda por la tienda (avisos y códigos).
type Message struct {
	Canal   string `json:"canal"` // email | sms
	Tipo    string `json:"tipo"`  // tienda_…
	Destino string `json:"destino"`
	Asunto  string `json:"asunto,omitempty"`
	HTML    string `json:"html,omitempty"`
	Texto   string `json:"texto,omitempty"`
}

// SendMessage — POST /store-instance/v1/mensajes.
func (c *Client) SendMessage(m Message) error {
	return c.do(http.MethodPost, "/store-instance/v1/mensajes", m, nil)
}

// SMSBalance — SMS que le quedan al cliente (-1 = sin paquete configurado).
func (c *Client) SMSBalance() (int, error) {
	var out struct {
		Left int `json:"sms_restantes"`
	}
	err := c.do(http.MethodGet, "/store-instance/v1/mensajes/saldo", nil, &out)
	return out.Left, err
}

func (c *Client) Store() (*Store, error) {
	var s Store
	return &s, c.do("GET", "/store-instance/v1/tienda", nil, &s)
}

// VerifyAccess — ¿el código de acceso (NSA-XXXX-XXXX) es el vigente de esta
// tienda? nfact lo consume si sí: sólo se llama cuando todo lo demás ya se validó.
func (c *Client) VerifyAccess(code string) error {
	return c.do("POST", "/store-instance/v1/verificar-acceso", map[string]string{"codigo": code}, nil)
}

// VerifyEntry — canjea el boleto de «Administrar tienda» que nfact le dio a alguien
// del staff. nfact lo consume si es de esta tienda y no ha vencido, y dice quién
// lo pidió.
func (c *Client) VerifyEntry(ticket string) (name, email string, err error) {
	var out struct {
		Nombre string `json:"nombre"`
		Email  string `json:"email"`
	}
	err = c.do("POST", "/store-instance/v1/verificar-entrada", map[string]string{"boleto": ticket}, &out)
	return out.Nombre, out.Email, err
}
