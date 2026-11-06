// Package storecfg define la configuración de una tienda: el documento JSON que
// edita el comercio en el editor visual.
//
// Principio de diseño: el CONTENIDO (banners, textos, contacto, pagos) es del
// comercio y vive aquí, independiente de la plantilla. La plantilla sólo decide
// cómo se acomoda. Por eso cambiar de plantilla no pierde nada: se conservan los
// banners y sólo cambian el orden de secciones, la tipografía y el estilo.
package storecfg

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const CurrentVersion = 1

type Config struct {
	Version      int           `json:"version"`
	Theme        string        `json:"theme"`
	Brand        Brand         `json:"brand"`
	Announcement Announcement  `json:"announcement"`
	Banners      Banners       `json:"banners"`
	Brands       []Image       `json:"brands"`
	Trust        []TrustItem   `json:"trust"`
	Slogan       string        `json:"slogan"`
	Home         []Section     `json:"home"` // vacío = el inicio por omisión de la plantilla
	Contact      Contact       `json:"contact"`
	Social       Social        `json:"social"`
	Nav          Nav           `json:"nav"`
	Header       Header        `json:"header"`   // acomodo del encabezado (editor visual)
	Floating     Floating      `json:"floating"` // botones flotantes (editor visual)
	Layout       Layout        `json:"layout"`   // ficha, catálogo y checkout (editor visual)
	Footer       Footer        `json:"footer"`
	Catalog      Catalog       `json:"catalog"`
	Checkout     Checkout      `json:"checkout"`
	Pickup       []PickupPoint `json:"pickup"`
	Pages        []Page        `json:"pages"`
	SEO          SEO           `json:"seo"`
	Reviews      Reviews       `json:"reviews"`
	Notify       Notify        `json:"notify"`
}

type Brand struct {
	Name    string `json:"name"`     // vacío = nombre que manda el POS
	LogoURL string `json:"logo_url"` // vacío = logo del POS
	// LogoWide lo calcula el servidor con las medidas de la imagen subida (nunca se
	// toma del cliente): decide si el nombre va junto al logo.
	LogoWide bool `json:"logo_wide"`
	// Ícono de la tienda (favicon, ícono de app e iPhone): cuadrado, en los tamaños
	// que piden los navegadores. Vacío = sin ícono propio.
	Icon512 string `json:"icon_512,omitempty"`
	Icon192 string `json:"icon_192,omitempty"`
	Icon180 string `json:"icon_180,omitempty"`
	Icon32  string `json:"icon_32,omitempty"`
	// Colores: vacíos = los de la plantilla, o los del POS si UsePOSColors.
	Primary      string `json:"primary"`
	Accent       string `json:"accent"`
	UsePOSColors bool   `json:"use_pos_colors"`
	// HeaderStyle — color del encabezado, independiente de los colores de marca:
	// "" = el de la plantilla | white | gray | primary.
	HeaderStyle string `json:"header_style"`
	Font        string `json:"font"`   // preset (ver theme.Fonts); vacío = el de la plantilla
	Radius      string `json:"radius"` // round | soft | square; vacío = el de la plantilla
}

type Announcement struct {
	Enabled  bool     `json:"enabled"`
	Messages []string `json:"messages"`
}

type Image struct {
	// Kind (sólo diapositivas del carrusel): "" o "image" | "video" | "text".
	// En un video, URL es la imagen de portada (poster) y VideoURL el archivo.
	Kind      string `json:"kind,omitempty"`
	MobileURL string `json:"mobile_url,omitempty"` // imagen para celular (opcional)
	VideoURL  string `json:"video_url,omitempty"`
	// Ajuste en el cuadro del carrusel: Fit "" (recortar para llenar) | "contain"
	// (mostrar completa con relleno Bg); Focus: center | top | bottom | left | right.
	// Editor de imagen del gestor: la original (para volver a ajustar sin perder
	// calidad) y su posición en el cuadro («x,y,w,bg» relativos al cuadro).
	OrigURL string `json:"orig_url,omitempty"`
	Crop    string `json:"crop,omitempty"`
	Fit     string `json:"fit,omitempty"`
	Focus   string `json:"focus,omitempty"`
	Bg      string `json:"bg,omitempty"`
	// Opciones por pieza (las mismas de la propaganda digital de npos).
	Off      bool   `json:"off,omitempty"`       // en pausa en la tienda
	StartsAt string `json:"starts_at,omitempty"` // RFC3339; vacío = sin límite
	EndsAt   string `json:"ends_at,omitempty"`
	Duration int    `json:"duration,omitempty"` // s en pantalla; 0 = el del carrusel (imagen) o hasta el final (video)
	Sound    bool   `json:"sound,omitempty"`    // video con audio: el comprador lo activa con un botón
	// Anuncio de Nestor POS (propaganda digital, conector): imagen/video, vigencia,
	// duración, audio y orden los manda la caja; la tienda sólo pone lo de la web.
	Source     string `json:"source,omitempty"` // "npos"
	SourceID   uint   `json:"source_id,omitempty"`
	SourceHash string `json:"source_hash,omitempty"`
	SourceOff  bool   `json:"source_off,omitempty"` // en pausa en la caja
	SourceSort int    `json:"source_sort,omitempty"`
	Name       string `json:"name,omitempty"` // nombre interno (el de la campaña en npos)
	// Style — diseño del banner de texto (nil = el de la marca, como siempre).
	Style    *SlideStyle `json:"style,omitempty"`
	URL      string      `json:"url"`
	Link     string      `json:"link"`
	Alt      string      `json:"alt"`
	Title    string      `json:"title"`
	Subtitle string      `json:"subtitle"`
	CTA      string      `json:"cta"`
}

// Banners: Hero = carrusel principal; Side = banners laterales del héroe dividido
// (estilo superpapelería); Promo = franja de banners promocionales.
type Banners struct {
	Hero  []Image `json:"hero"`
	Side  []Image `json:"side"`
	Promo []Image `json:"promo"`
	// RemovedPOS — anuncios de Nestor POS que el comercio quitó de la tienda: la
	// sincronización ya no los vuelve a meter (siguen en npos). «Restaurar» los saca
	// de aquí; si npos los borra, también.
	RemovedPOS []RemovedAd `json:"removed_pos,omitempty"`
}

// SlideStyle — diseño de un banner de texto. Todo se valida al pintarlo
// (theme.SlideCSS): un valor inválido cae a lo de la marca.
type SlideStyle struct {
	Bg      string `json:"bg,omitempty"` // "" (de la marca) | color | gradient | image
	Color1  string `json:"color1,omitempty"`
	Color2  string `json:"color2,omitempty"`
	Angle   int    `json:"angle,omitempty"`
	Image   string `json:"image,omitempty"`   // /media/… (fondo)
	Overlay int    `json:"overlay,omitempty"` // 0-80: cuánto se oscurece la imagen
	Text    string `json:"text,omitempty"`    // color del texto
	BtnBg   string `json:"btn_bg,omitempty"`
	BtnFg   string `json:"btn_fg,omitempty"`
	Font    string `json:"font,omitempty"`   // clave de theme.Fonts ("" = la de la tienda)
	Size    string `json:"size,omitempty"`   // s | m | l | xl
	Align   string `json:"align,omitempty"`  // left | center | right
	VAlign  string `json:"valign,omitempty"` // top | middle | bottom
	Eyebrow string `json:"eyebrow,omitempty"`
	Icon    string `json:"icon,omitempty"` // "none" | clave de ícono ("" = bolsa)
}

type RemovedAd struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type TrustItem struct {
	Icon  string `json:"icon"` // truck | lock | headset | store | card | whatsapp | gift | clock
	Title string `json:"title"`
	Text  string `json:"text"`
}

type Section struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Enabled  bool           `json:"enabled"`
	Settings map[string]any `json:"settings"`
	Device   string         `json:"device,omitempty"` // "" ambos | desktop | mobile
	Bg       string         `json:"bg,omitempty"`     // fondo y texto de la sección ("" = los de la tienda)
	Fg       string         `json:"fg,omitempty"`
}

// Header: el encabezado armado en el editor visual, con tres huecos (izquierda,
// centro, derecha) para escritorio. En celular el acomodo es fijo (menú, logo,
// cuenta, carrito y el buscador abajo); lo demás vive en el menú lateral.
// Custom=false: el de la plantilla (DefaultHeader lo reproduce en huecos).
type Header struct {
	Custom bool         `json:"custom,omitempty"`
	Left   []HeaderItem `json:"left,omitempty"`
	Center []HeaderItem `json:"center,omitempty"`
	Right  []HeaderItem `json:"right,omitempty"`
	Bg     string       `json:"bg,omitempty"` // fondo y texto del encabezado ("" = los del estilo elegido)
	Fg     string       `json:"fg,omitempty"`
	BarBg  string       `json:"bar_bg,omitempty"` // franja de anuncios
	BarFg  string       `json:"bar_fg,omitempty"`
}

type HeaderItem struct {
	ID    string `json:"id"`
	Type  string `json:"type"`            // ver HeaderItemTypes
	Label string `json:"label,omitempty"` // sólo «link»
	URL   string `json:"url,omitempty"`   // sólo «link»
}

// HeaderItemTypes: lo que se puede poner en el encabezado. Required = se mueve,
// no se quita (decisión 6 del editor visual).
var HeaderItemTypes = []struct {
	Type, Name, Icon string
	Required, Single bool
}{
	{"logo", "Logo", "home", true, true},
	{"departments", "Departamentos", "grid", true, true},
	{"search", "Buscador", "search", true, true},
	{"cart", "Carrito", "cart", true, true},
	{"account", "Mi cuenta", "user", false, true},
	{"offers", "Ofertas", "tag", false, true},
	{"locations", "Sucursales", "map-pin", false, true},
	{"invoice", "Facturación", "file-text", false, true},
	{"whatsapp", "WhatsApp", "whatsapp", false, true},
	{"link", "Liga propia", "arrow-right", false, false},
}

func HeaderItemType(t string) (name, icon string, required, single, ok bool) {
	for _, h := range HeaderItemTypes {
		if h.Type == t {
			return h.Name, h.Icon, h.Required, h.Single, true
		}
	}
	return "", "", false, false, false
}

// EffectiveHeader: el acomodo con el que se pinta. Sin personalizar, se deriva de
// los ajustes de siempre (Nav), así la tienda se ve igual hasta que alguien lo mueva.
func (c *Config) EffectiveHeader() Header {
	if c.Header.Custom {
		return c.Header
	}
	h := Header{Bg: c.Header.Bg, Fg: c.Header.Fg, BarBg: c.Header.BarBg, BarFg: c.Header.BarFg}
	h.Left = []HeaderItem{{ID: "logo", Type: "logo"}, {ID: "departments", Type: "departments"}}
	if c.Nav.ShowOffers {
		h.Left = append(h.Left, HeaderItem{ID: "offers", Type: "offers"})
	}
	h.Center = []HeaderItem{{ID: "search", Type: "search"}}
	if c.Nav.ShowLocations {
		h.Right = append(h.Right, HeaderItem{ID: "locations", Type: "locations"})
	}
	for i, l := range c.Nav.Links {
		h.Right = append(h.Right, HeaderItem{ID: fmt.Sprintf("link-%d", i+1), Type: "link", Label: l.Label, URL: l.URL})
	}
	if c.Contact.WhatsApp != "" {
		h.Right = append(h.Right, HeaderItem{ID: "whatsapp", Type: "whatsapp"})
	}
	if c.Nav.ShowInvoice {
		h.Right = append(h.Right, HeaderItem{ID: "invoice", Type: "invoice"})
	}
	h.Right = append(h.Right, HeaderItem{ID: "account", Type: "account"}, HeaderItem{ID: "cart", Type: "cart"})
	return h
}

// SyncNavFromHeader: con el encabezado personalizado, los ajustes de siempre (que
// usan el menú lateral y otras plantillas) se derivan de lo que está en él.
func (c *Config) SyncNavFromHeader() {
	if !c.Header.Custom {
		return
	}
	has := map[string]bool{}
	var links []Link
	for _, slot := range [][]HeaderItem{c.Header.Left, c.Header.Center, c.Header.Right} {
		for _, it := range slot {
			has[it.Type] = true
			if it.Type == "link" {
				links = append(links, Link{Label: it.Label, URL: it.URL})
			}
		}
	}
	c.Nav.ShowOffers, c.Nav.ShowLocations, c.Nav.ShowInvoice, c.Nav.Links = has["offers"], has["locations"], has["invoice"], links
}

type Contact struct {
	WhatsApp string `json:"whatsapp"` // 10 dígitos MX o con lada internacional
	Phone    string `json:"phone"`
	Email    string `json:"email"`
	Address  string `json:"address"`
	Hours    string `json:"hours"`
	MapURL   string `json:"map_url"`
	// FloatingWhatsApp: botón flotante de WhatsApp en todas las páginas.
	FloatingWhatsApp bool `json:"floating_whatsapp"`
}

type Social struct {
	Facebook  string `json:"facebook"`
	Instagram string `json:"instagram"`
	TikTok    string `json:"tiktok"`
	YouTube   string `json:"youtube"`
}

type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type Nav struct {
	ShowOffers    bool   `json:"show_offers"`
	ShowLocations bool   `json:"show_locations"`
	ShowInvoice   bool   `json:"show_invoice"` // liga al portal de autofacturación de Nestor
	Links         []Link `json:"links"`
}

type FooterColumn struct {
	Title string `json:"title"`
	Links []Link `json:"links"`
}

type Footer struct {
	Columns      []FooterColumn `json:"columns"`
	ShowPayments bool           `json:"show_payments"`
	Legal        string         `json:"legal"`
	// Editor visual: el pie como bloques reacomodables. Custom=false: se deriva de
	// lo de siempre (EffectiveFooter) y se ve igual que antes.
	Custom bool          `json:"custom,omitempty"`
	Blocks []FooterBlock `json:"blocks,omitempty"`
	Bg     string        `json:"bg,omitempty"`
	Fg     string        `json:"fg,omitempty"`
	Link   string        `json:"link,omitempty"` // color de las ligas
}

// FooterBlock: un bloque del pie. Links sólo en «links»; Text sólo en «text».
type FooterBlock struct {
	ID    string `json:"id"`
	Type  string `json:"type"` // ver FooterBlockTypes
	Title string `json:"title,omitempty"`
	Links []Link `json:"links,omitempty"`
	Text  string `json:"text,omitempty"`
}

var FooterBlockTypes = []struct{ Type, Name, Icon, Title string }{
	{"brand", "Logo y dirección", "home", ""},
	{"links", "Columna de ligas", "file-text", "Ayuda"},
	{"pages", "Páginas de la tienda", "file-text", "Más información"},
	{"contact", "Contacto", "phone", "Contacto"},
	{"social", "Redes sociales", "instagram", "Síguenos"},
	{"text", "Texto libre", "info", "Sobre nosotros"},
}

func FooterBlockType(t string) (name, icon, title string, ok bool) {
	for _, x := range FooterBlockTypes {
		if x.Type == t {
			return x.Name, x.Icon, x.Title, true
		}
	}
	return "", "", "", false
}

// EffectiveFooter: los bloques con que se pinta el pie.
func (c *Config) EffectiveFooter() []FooterBlock {
	if c.Footer.Custom {
		return c.Footer.Blocks
	}
	out := []FooterBlock{{ID: "brand", Type: "brand"}}
	for i, col := range c.Footer.Columns {
		out = append(out, FooterBlock{ID: fmt.Sprintf("col-%d", i+1), Type: "links", Title: col.Title, Links: col.Links})
	}
	out = append(out, FooterBlock{ID: "pages", Type: "pages", Title: "Más información"}, FooterBlock{ID: "contact", Type: "contact", Title: "Contacto"})
	return out
}

// SyncFooterColumns: con el pie personalizado, Columns (que leen otras plantillas)
// se deriva de los bloques de ligas.
func (c *Config) SyncFooterColumns() {
	if !c.Footer.Custom {
		return
	}
	cols := []FooterColumn{}
	for _, b := range c.Footer.Blocks {
		if b.Type == "links" {
			cols = append(cols, FooterColumn{Title: b.Title, Links: b.Links})
		}
	}
	c.Footer.Columns = cols
}

// Floating: botones flotantes (máximo FloatingMax a la vez). Custom=false: se
// deriva de Contact.FloatingWhatsApp (el botón de WhatsApp de siempre).
type Floating struct {
	Custom  bool          `json:"custom,omitempty"`
	Buttons []FloatButton `json:"buttons,omitempty"`
}

type FloatButton struct {
	ID       string `json:"id"`
	Type     string `json:"type"`              // ver FloatTypes
	Label    string `json:"label,omitempty"`   // texto junto al ícono
	Value    string `json:"value,omitempty"`   // teléfono, correo o liga (vacío = el de Contacto/Redes)
	Message  string `json:"message,omitempty"` // WhatsApp: mensaje inicial
	Color    string `json:"color,omitempty"`   // fondo ("" = el del tipo)
	Side     string `json:"side,omitempty"`    // right | left
	Pages    string `json:"pages,omitempty"`   // "" todas | home | no_checkout
	Device   string `json:"device,omitempty"`  // "" ambos | desktop | mobile
	IconOnly bool   `json:"icon_only,omitempty"`
}

const FloatingMax = 3

var FloatTypes = []struct{ Type, Name, Icon, Label, Color string }{
	{"whatsapp", "WhatsApp", "whatsapp", "WhatsApp", "#25d366"},
	{"phone", "Llamar", "phone", "Llámanos", "#2563eb"},
	{"email", "Correo", "mail", "Escríbenos", "#475569"},
	{"location", "Ubicación", "map-pin", "Cómo llegar", "#dc2626"},
	{"top", "Subir", "arrow-up", "Subir", "#111827"},
	{"link", "Liga propia", "arrow-right", "Ver más", "#111827"},
	{"messenger", "Messenger", "messenger", "Messenger", "#0084ff"},
	{"instagram", "Instagram", "instagram", "Instagram", "#c13584"},
}

func FloatType(t string) (name, icon, label, color string, ok bool) {
	for _, x := range FloatTypes {
		if x.Type == t {
			return x.Name, x.Icon, x.Label, x.Color, true
		}
	}
	return "", "", "", "", false
}

func (c *Config) EffectiveFloating() []FloatButton {
	if c.Floating.Custom {
		return c.Floating.Buttons
	}
	if c.Contact.FloatingWhatsApp && c.Contact.WhatsApp != "" {
		return []FloatButton{{ID: "whatsapp", Type: "whatsapp", Label: "WhatsApp", Side: "right"}}
	}
	return []FloatButton{}
}

type Catalog struct {
	PriceLevel int `json:"price_level"` // 0-4: price0..price4 del POS
	// StockKeys: ubicaciones SURTIBLES (llaves compuestas local:1, sys:7:1). Vacío =
	// todos los almacenes locales de la matriz. Nunca el `total` a ciegas: incluye
	// bodegas y otras sucursales y se sobrevende.
	StockKeys []string `json:"stock_keys"`
	// InventoryMode: "track" respeta existencias; "ignore" vende sin mirarlas (para
	// comercios cuyo inventario del POS no es confiable todavía).
	InventoryMode  string `json:"inventory_mode"`
	HideOutOfStock bool   `json:"hide_out_of_stock"`
	// Conector de npos: qué clasificación es el «departamento» de la tienda
	// (section | family | subfamily; "" = section) y cuál, si alguna, la marca.
	DeptSource          string            `json:"dept_source,omitempty"`
	BrandSource         string            `json:"brand_source,omitempty"`
	HideWithoutImage    bool              `json:"hide_without_image"`
	ShowSKU             bool              `json:"show_sku"`
	SKULabel            string            `json:"sku_label"`
	ExcludedDepartments []string          `json:"excluded_departments"`
	DepartmentOrder     []string          `json:"department_order"`
	DepartmentImages    map[string]string `json:"department_images"`
	ProductsPerPage     int               `json:"products_per_page"`
}

type Checkout struct {
	Pickup                bool     `json:"pickup"`
	Delivery              bool     `json:"delivery"`
	DeliveryFeeCents      int64    `json:"delivery_fee_cents"`
	FreeDeliveryOverCents int64    `json:"free_delivery_over_cents"`
	DeliveryZips          []string `json:"delivery_zips"` // vacío = cualquier CP
	DeliveryNote          string   `json:"delivery_note"`
	MinOrderCents         int64    `json:"min_order_cents"`
	AllowInvoiceRequest   bool     `json:"allow_invoice_request"`
	ConfirmationNote      string   `json:"confirmation_note"`
	Payments              Payments `json:"payments"`
}

type Payments struct {
	Transfer       Transfer    `json:"transfer"`
	CashOnPickup   bool        `json:"cash_on_pickup"`
	CashOnDelivery bool        `json:"cash_on_delivery"`
	CardOnDelivery bool        `json:"card_on_delivery"`
	WhatsApp       bool        `json:"whatsapp"`
	MercadoPago    MercadoPago `json:"mercadopago"`
}

type Transfer struct {
	Enabled bool   `json:"enabled"`
	Bank    string `json:"bank"`
	Holder  string `json:"holder"`
	CLABE   string `json:"clabe"`
	Note    string `json:"note"`
}

// MercadoPago: el access token NO vive aquí (va cifrado en tenant_secrets);
// HasAccessToken sólo informa al editor.
type MercadoPago struct {
	Enabled        bool   `json:"enabled"`
	Sandbox        bool   `json:"sandbox"`
	PublicKey      string `json:"public_key"`
	HasAccessToken bool   `json:"has_access_token"`
}

type PickupPoint struct {
	Key     string `json:"key"` // ubicación de existencias que surte este punto
	Name    string `json:"name"`
	Address string `json:"address"`
	Hours   string `json:"hours"`
	MapURL  string `json:"map_url"`
	Enabled bool   `json:"enabled"`
}

type Page struct {
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	Body     string `json:"body"` // markdown mínimo
	InFooter bool   `json:"in_footer"`
}

// Notify — avisos de pedidos. El correo siempre sale (si hay a dónde); el SMS sólo
// en los avisos que el comercio encendió (descuentan de su paquete en nfact).
type Notify struct {
	MerchantEmail string `json:"merchant_email,omitempty"` // vacío = el de contacto
	MerchantPhone string `json:"merchant_phone,omitempty"` // SMS de pedido nuevo
	SmsNew        bool   `json:"sms_new,omitempty"`        // al comercio: pedido nuevo
	SmsReceived   bool   `json:"sms_received,omitempty"`   // al comprador: recibido
	SmsReady      bool   `json:"sms_ready,omitempty"`      // listo para recoger / en camino
	SmsDelivered  bool   `json:"sms_delivered,omitempty"`
	SmsCancelled  bool   `json:"sms_cancelled,omitempty"`
}

// Reviews — reseñas de compradores verificados. Los ceros son el default:
// encendidas, con aprobación del comercio y visibles desde la primera.
type Reviews struct {
	Off         bool `json:"off"`          // apagadas: ni se piden ni se muestran
	AutoPublish bool `json:"auto_publish"` // publicar sin aprobación
	MinToShow   int  `json:"min_to_show"`  // reseñas publicadas para mostrar estrellas
}

type SEO struct {
	// ReturnDays — política de devoluciones que se declara a Google (Merchant
	// listings): 0 = no se declara; -1 = no se aceptan devoluciones; N = N días.
	ReturnDays  int    `json:"return_days"`
	Title       string `json:"title"`
	Description string `json:"description"`
	ShareImage  string `json:"share_image"`
	GA4         string `json:"ga4"`
	MetaPixel   string `json:"meta_pixel"`
}

// Defaults arma la configuración inicial de una tienda nueva. Todo lo que se puede
// deducir del POS se deduce: el comercio publica sin escribir una línea y después
// afina lo que quiera.
func Defaults(theme, businessName, phone, email, address string) *Config {
	name := strings.TrimSpace(businessName)
	if name == "" {
		name = "Mi tienda"
	}
	c := &Config{
		Version: CurrentVersion,
		Theme:   theme,
		Brand:   Brand{UsePOSColors: false},
		Announcement: Announcement{
			Enabled:  true,
			Messages: []string{"Compra en línea y recoge en tienda sin costo", "Paga al recoger o con transferencia"},
		},
		Trust: []TrustItem{
			{Icon: "store", Title: "Recoge en tienda", Text: "Sin costo de envío"},
			{Icon: "lock", Title: "Compra segura", Text: "Tus datos están protegidos"},
			{Icon: "whatsapp", Title: "Atención por WhatsApp", Text: "Te ayudamos con tu pedido"},
		},
		Contact: Contact{Phone: phone, Email: email, Address: address, FloatingWhatsApp: true},
		Nav:     Nav{ShowOffers: true, ShowLocations: true, ShowInvoice: true},
		Footer: Footer{
			ShowPayments: true,
			Columns: []FooterColumn{
				{Title: "Ayuda", Links: []Link{{Label: "Preguntas frecuentes", URL: "/page/faq"}, {Label: "Envíos y entregas", URL: "/page/shipping"}, {Label: "Cambios y devoluciones", URL: "/page/returns"}}},
				{Title: "Legal", Links: []Link{{Label: "Aviso de privacidad", URL: "/page/privacy"}, {Label: "Términos y condiciones", URL: "/page/terms"}}},
			},
		},
		Catalog: Catalog{
			PriceLevel:      0,
			InventoryMode:   "track",
			ShowSKU:         true,
			SKULabel:        "Código",
			ProductsPerPage: 24,
		},
		Checkout: Checkout{
			Pickup:              true,
			AllowInvoiceRequest: true,
			Payments:            Payments{CashOnPickup: true, WhatsApp: true},
		},
		Pages: DefaultPages(name),
	}
	return c
}

// DefaultPages: políticas base con el nombre del negocio. Son un punto de partida
// razonable, no asesoría legal; el editor invita a revisarlas.
func DefaultPages(name string) []Page {
	return []Page{
		{Slug: "faq", Title: "Preguntas frecuentes", InFooter: true, Body: fmt.Sprintf("## ¿Cómo compro?\nAgrega tus productos al carrito, elige si recoges en tienda o te lo enviamos y confirma tu pedido.\n\n## ¿Cómo pago?\nPuedes pagar al recoger, con transferencia o en línea si %s lo tiene habilitado.\n\n## ¿Puedo pedir factura?\nSí. Con tu ticket de compra puedes facturar en línea desde la sección **Facturación**.", name)},
		{Slug: "shipping", Title: "Envíos y entregas", InFooter: true, Body: "Los pedidos para recoger en tienda se preparan en horario de atención. Te avisamos por WhatsApp o correo cuando estén listos.\n\nSi la entrega a domicilio está disponible, el costo y la cobertura se muestran antes de confirmar tu pedido."},
		{Slug: "returns", Title: "Cambios y devoluciones", InFooter: true, Body: "Puedes solicitar cambios o devoluciones presentando tu ticket dentro de los primeros 7 días naturales, con el producto en su empaque original.\n\nLos productos de higiene y consumibles abiertos no aplican para devolución."},
		{Slug: "privacy", Title: "Aviso de privacidad", InFooter: true, Body: fmt.Sprintf("%s es responsable del tratamiento de los datos personales que nos proporcionas al hacer un pedido (nombre, teléfono, correo y dirección de entrega).\n\nLos usamos únicamente para preparar, entregar y facturar tu pedido, y para contactarte sobre él. No los vendemos ni los compartimos con terceros ajenos a la operación del pedido.\n\nPara ejercer tus derechos ARCO escríbenos a los datos de contacto de esta tienda.", name)},
		{Slug: "terms", Title: "Términos y condiciones", InFooter: true, Body: fmt.Sprintf("Los precios incluyen impuestos y pueden cambiar sin previo aviso. Las existencias mostradas son informativas: %s confirmará la disponibilidad de tu pedido.\n\nUn pedido se considera aceptado cuando recibes la confirmación.", name)},
	}
}

// Parse lee un JSON guardado y completa lo que falte con valores seguros. Un JSON
// vacío o roto no tumba la tienda: cae a los defaults.
// legacyPathRe / legacySlugs: las rutas de la tienda pasaron a inglés (4-nov-2026)
// y las viejas ya no existen. Lo guardado antes (ligas de menús, pie, banners,
// secciones; slugs de las páginas que creó el sistema) se traduce al leerlo.
var legacyPathRe = regexp.MustCompile(`"/(pagina/[a-z0-9-]+|catalogo|ofertas|sucursales|carrito|buscar|cuenta)(["/?#])`)

var legacySlugs = map[string]string{
	"preguntas-frecuentes": "faq", "envios": "shipping", "envios-y-entregas": "shipping", "devoluciones": "returns",
	"cambios-y-devoluciones": "returns", "aviso-de-privacidad": "privacy", "terminos": "terms", "terminos-y-condiciones": "terms",
}

var legacySlugRe = regexp.MustCompile(`"slug":"([a-z0-9-]+)"`)

func migrateLegacyPaths(raw string) string {
	if !strings.Contains(raw, `"/pagina/`) && !legacyPathRe.MatchString(raw) && !legacySlugRe.MatchString(raw) {
		return raw
	}
	raw = legacyPathRe.ReplaceAllStringFunc(raw, func(m string) string {
		end := m[len(m)-1:]
		p := m[2 : len(m)-1]
		if strings.HasPrefix(p, "pagina/") {
			slug := strings.TrimPrefix(p, "pagina/")
			if n, ok := legacySlugs[slug]; ok {
				slug = n
			}
			return `"/page/` + slug + end
		}
		return `"/` + map[string]string{"catalogo": "catalog", "ofertas": "offers", "sucursales": "locations", "carrito": "cart",
			"buscar": "search", "cuenta": "account"}[p] + end
	})
	return legacySlugRe.ReplaceAllStringFunc(raw, func(m string) string {
		slug := m[len(`"slug":"`) : len(m)-1]
		if n, ok := legacySlugs[slug]; ok {
			return `"slug":"` + n + `"`
		}
		return m
	})
}

func Parse(raw string, fallback *Config) *Config {
	raw = migrateLegacyPaths(raw)
	c := *fallback
	if strings.TrimSpace(raw) != "" {
		var parsed Config
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			c = parsed
		}
	}
	c.Normalize()
	return &c
}

// Normalize acota valores para que el render nunca tenga que validar.
func (c *Config) Normalize() {
	if c.Version == 0 {
		c.Version = CurrentVersion
	}
	if c.Catalog.PriceLevel < 0 || c.Catalog.PriceLevel > 4 {
		c.Catalog.PriceLevel = 0
	}
	if c.Catalog.InventoryMode != "ignore" {
		c.Catalog.InventoryMode = "track"
	}
	if c.Catalog.ProductsPerPage <= 0 || c.Catalog.ProductsPerPage > 60 {
		c.Catalog.ProductsPerPage = 24
	}
	if c.Catalog.SKULabel == "" {
		c.Catalog.SKULabel = "Código"
	}
	if !c.Checkout.Pickup && !c.Checkout.Delivery {
		c.Checkout.Pickup = true
	}
	for i := range c.Home {
		if c.Home[i].Settings == nil {
			c.Home[i].Settings = map[string]any{}
		}
		if c.Home[i].ID == "" {
			c.Home[i].ID = fmt.Sprintf("s%d", i+1)
		}
	}
	if c.Reviews.MinToShow < 1 || c.Reviews.MinToShow > 50 {
		c.Reviews.MinToShow = 1
	}
	if c.SEO.ReturnDays < -1 || c.SEO.ReturnDays > 365 {
		c.SEO.ReturnDays = 0
	}
	if len(c.Announcement.Messages) > 6 {
		c.Announcement.Messages = c.Announcement.Messages[:6]
	}
}

// IsExcluded: el comercio sacó este departamento de la tienda.
func (c *Config) IsExcluded(deptUUID string) bool {
	for _, d := range c.Catalog.ExcludedDepartments {
		if d == deptUUID {
			return true
		}
	}
	return false
}

func (c *Config) JSON() string {
	b, _ := json.Marshal(c)
	return string(b)
}

// PageBySlug devuelve una página de contenido.
func (c *Config) PageBySlug(slug string) *Page {
	for i := range c.Pages {
		if c.Pages[i].Slug == slug {
			return &c.Pages[i]
		}
	}
	return nil
}

// AnyOnlinePayment: hay al menos un método de pago habilitado.
func (p Payments) Any() bool {
	return p.Transfer.Enabled || p.CashOnPickup || p.CashOnDelivery || p.CardOnDelivery || p.WhatsApp || p.MercadoPago.Enabled
}

// Layout: lo que el editor visual acomoda en la ficha de producto, el catálogo y el
// checkout. Vacío = como siempre.
type Layout struct {
	Product  ProductLayout  `json:"product"`
	Listing  ListingLayout  `json:"listing"`
	Checkout CheckoutLayout `json:"checkout"`
}

type ProductLayout struct {
	GalleryRight bool   `json:"gallery_right,omitempty"` // fotos a la derecha
	HidePerks    bool   `json:"hide_perks,omitempty"`    // recoge en tienda, envío, factura…
	HideAsk      bool   `json:"hide_ask,omitempty"`      // «Pregúntanos por WhatsApp»
	Notice       string `json:"notice,omitempty"`        // aviso bajo el precio
	// Bloques bajo la ficha. Vacío = descripción, opiniones y relacionados.
	Blocks []ProductBlock `json:"blocks,omitempty"`
}

type ProductBlock struct {
	ID      string `json:"id"`
	Type    string `json:"type"` // description | reviews | related | text
	Enabled bool   `json:"enabled"`
	Title   string `json:"title,omitempty"`
	Text    string `json:"text,omitempty"`  // sólo «text»
	Limit   int    `json:"limit,omitempty"` // sólo «related» (0 = 10)
}

var ProductBlockTypes = []struct{ Type, Name, Icon, Title string }{
	{"description", "Descripción", "file-text", "Descripción"},
	{"reviews", "Opiniones", "star", "Opiniones de compradores"},
	{"related", "Productos relacionados", "bag", "También te puede interesar"},
	{"text", "Texto libre", "info", "Información importante"},
}

func ProductBlockType(t string) (name, icon, title string, ok bool) {
	for _, x := range ProductBlockTypes {
		if x.Type == t {
			return x.Name, x.Icon, x.Title, true
		}
	}
	return "", "", "", false
}

func (p ProductLayout) EffectiveBlocks() []ProductBlock {
	if len(p.Blocks) > 0 {
		return p.Blocks
	}
	return []ProductBlock{{ID: "description", Type: "description", Enabled: true}, {ID: "reviews", Type: "reviews", Enabled: true},
		{ID: "related", Type: "related", Enabled: true}}
}

type ListingLayout struct {
	FiltersRight bool   `json:"filters_right,omitempty"`
	Columns      int    `json:"columns,omitempty"` // 3 | 4 | 5 en escritorio (0 = 4)
	Notice       string `json:"notice,omitempty"`  // aviso arriba de los productos
}

// CheckoutLayout: textos del checkout (el flujo y las reglas de pago no cambian).
type CheckoutLayout struct {
	Title  string `json:"title,omitempty"`
	Step1  string `json:"step1,omitempty"`
	Step2  string `json:"step2,omitempty"`
	Step3  string `json:"step3,omitempty"`
	Button string `json:"button,omitempty"`
	Notice string `json:"notice,omitempty"` // aviso arriba
}

// Txt: el texto del comercio o el de siempre.
func Txt(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}
