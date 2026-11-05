package editor

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"nestorpos_store/src/catalog"
	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/textutil"
	"nestorpos_store/src/theme"
)

func iconFor(name string) string { return catalog.IconFor(name) }

// sanitize acota y limpia lo que manda el editor. El render ya escapa todo; esto
// evita basura persistida (colores inválidos, ligas javascript:, listas enormes) y
// mantiene el JSON de configuración chico.
// Sanitize: la misma limpieza, para el editor visual del gestor.
func Sanitize(c *storecfg.Config, themes *theme.Registry) { sanitize(c, themes) }

func sanitize(c *storecfg.Config, themes *theme.Registry) {
	c.Version = storecfg.CurrentVersion
	if themes.Get(c.Theme).ID != c.Theme {
		c.Theme = themes.Get(c.Theme).ID
	}
	c.Brand.Name = clip(c.Brand.Name, 80)
	c.Brand.LogoURL = imageURL(c.Brand.LogoURL)
	c.Brand.LogoWide = false
	if strings.HasPrefix(c.Brand.LogoURL, "/media/") {
		var a models.Asset
		if models.DB().Where("path = ?", strings.TrimPrefix(c.Brand.LogoURL, "/media/")).First(&a).Error == nil && a.Height > 0 {
			c.Brand.LogoWide = float64(a.Width)/float64(a.Height) >= 1.8
		}
	}
	if !theme.ValidColor(c.Brand.Primary) {
		c.Brand.Primary = ""
	}
	if !theme.ValidColor(c.Brand.Accent) {
		c.Brand.Accent = ""
	}
	if !theme.IsStoreFont(c.Brand.Font) {
		c.Brand.Font = ""
	}
	switch c.Brand.Radius {
	case "round", "soft", "square":
	default:
		c.Brand.Radius = ""
	}
	msgs := []string{}
	for _, m := range c.Announcement.Messages {
		if m = clip(strings.TrimSpace(m), 140); m != "" && len(msgs) < 6 {
			msgs = append(msgs, m)
		}
	}
	c.Announcement.Messages = msgs
	// c.Banners.Hero lo administra el gestor (Apariencia › Carrusel): diapositivas
	// de texto, video y anuncios de npos que images() descartaría.
	c.Banners.Side = images(c.Banners.Side, 2)
	c.Banners.Promo = images(c.Banners.Promo, 8)
	c.Brands = images(c.Brands, 18)
	if len(c.Trust) > 6 {
		c.Trust = c.Trust[:6]
	}
	for i := range c.Trust {
		c.Trust[i].Title, c.Trust[i].Text = clip(c.Trust[i].Title, 60), clip(c.Trust[i].Text, 120)
	}
	c.Slogan = clip(c.Slogan, 120)

	sanitizeHome(c)

	c.Contact.WhatsApp = digitsOnly(c.Contact.WhatsApp, 15)
	c.Contact.Phone = clip(c.Contact.Phone, 30)
	c.Contact.Email = clip(c.Contact.Email, 120)
	c.Contact.Address, c.Contact.Hours = clip(c.Contact.Address, 240), clip(c.Contact.Hours, 160)
	c.Contact.MapURL = linkURL(c.Contact.MapURL)
	c.Social.Facebook, c.Social.Instagram = linkURL(c.Social.Facebook), linkURL(c.Social.Instagram)
	c.Social.TikTok, c.Social.YouTube = linkURL(c.Social.TikTok), linkURL(c.Social.YouTube)
	c.Nav.Links = links(c.Nav.Links, 6)
	sanitizeHeader(&c.Header)
	c.SyncNavFromHeader()
	sanitizeFooter(&c.Footer)
	c.SyncFooterColumns()
	sanitizeFloating(&c.Floating)
	sanitizePageLayout(&c.Layout)
	if len(c.Footer.Columns) > 4 {
		c.Footer.Columns = c.Footer.Columns[:4]
	}
	for i := range c.Footer.Columns {
		c.Footer.Columns[i].Title = clip(c.Footer.Columns[i].Title, 40)
		c.Footer.Columns[i].Links = links(c.Footer.Columns[i].Links, 8)
	}
	c.Footer.Legal = clip(c.Footer.Legal, 200)

	if c.Catalog.DepartmentImages == nil {
		c.Catalog.DepartmentImages = map[string]string{}
	}
	for k, v := range c.Catalog.DepartmentImages {
		if v = imageURL(v); v == "" {
			delete(c.Catalog.DepartmentImages, k)
		} else {
			c.Catalog.DepartmentImages[k] = v
		}
	}
	c.Catalog.SKULabel = clip(c.Catalog.SKULabel, 20)

	for _, p := range []*int64{&c.Checkout.DeliveryFeeCents, &c.Checkout.FreeDeliveryOverCents, &c.Checkout.MinOrderCents} {
		if *p < 0 || *p > 100_000_00 {
			*p = 0
		}
	}
	zips := []string{}
	for _, z := range c.Checkout.DeliveryZips {
		if z = digitsOnly(z, 5); len(z) == 5 && len(zips) < 500 {
			zips = append(zips, z)
		}
	}
	c.Checkout.DeliveryZips = zips
	c.Checkout.DeliveryNote, c.Checkout.ConfirmationNote = clip(c.Checkout.DeliveryNote, 300), clip(c.Checkout.ConfirmationNote, 300)
	t := &c.Checkout.Payments.Transfer
	t.Bank, t.Holder, t.Note, t.CLABE = clip(t.Bank, 60), clip(t.Holder, 120), clip(t.Note, 200), digitsOnly(t.CLABE, 18)
	c.Checkout.Payments.MercadoPago.PublicKey = clip(c.Checkout.Payments.MercadoPago.PublicKey, 120)
	c.Checkout.Payments.MercadoPago.HasAccessToken = false // lo calcula el servidor, nunca el cliente

	if len(c.Pickup) > 30 {
		c.Pickup = c.Pickup[:30]
	}
	for i := range c.Pickup {
		p := &c.Pickup[i]
		p.Key, p.Name, p.Address, p.Hours = clip(p.Key, 64), clip(p.Name, 80), clip(p.Address, 240), clip(p.Hours, 160)
		p.MapURL = linkURL(p.MapURL)
		if p.Key == "" {
			p.Key = textutil.Slugify(p.Name, 40)
		}
	}
	pages := []storecfg.Page{}
	for _, p := range c.Pages {
		p.Slug = textutil.Slugify(firstNonEmpty(p.Slug, p.Title), 60)
		p.Title, p.Body = clip(p.Title, 100), clip(p.Body, 20000)
		if p.Title != "" && len(pages) < 15 {
			pages = append(pages, p)
		}
	}
	c.Pages = pages
	c.SEO.Title, c.SEO.Description = clip(c.SEO.Title, 70), clip(c.SEO.Description, 170)
	c.SEO.ShareImage = imageURL(c.SEO.ShareImage)
	c.SEO.GA4, c.SEO.MetaPixel = clip(c.SEO.GA4, 20), clip(c.SEO.MetaPixel, 20)
	c.Normalize()
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

var nonDigit = regexp.MustCompile(`\D`)

func digitsOnly(s string, n int) string { return clip(nonDigit.ReplaceAllString(s, ""), n) }

// imageURL: sólo imágenes propias (/media/…, /static/…) o https.
func imageURL(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "/media/") || strings.HasPrefix(s, "/static/") {
		return clip(s, 300)
	}
	if u, err := url.Parse(s); err == nil && u.Scheme == "https" && u.Host != "" {
		return clip(s, 500)
	}
	return ""
}

// linkURL: rutas propias, http(s), mailto, tel.
func linkURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return clip(s, 300)
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto", "tel":
		return clip(s, 500)
	}
	if u.Scheme == "" && strings.Contains(s, ".") { // "facebook.com/minegocio"
		return clip("https://"+s, 500)
	}
	return ""
}

func images(list []storecfg.Image, max int) []storecfg.Image {
	out := []storecfg.Image{}
	for _, im := range list {
		if im.URL = imageURL(im.URL); im.URL == "" || len(out) >= max {
			continue
		}
		im.Link = linkURL(im.Link)
		im.Alt, im.Title, im.Subtitle, im.CTA = clip(im.Alt, 120), clip(im.Title, 80), clip(im.Subtitle, 140), clip(im.CTA, 30)
		out = append(out, im)
	}
	return out
}

func links(list []storecfg.Link, max int) []storecfg.Link {
	out := []storecfg.Link{}
	for _, l := range list {
		l.Label, l.URL = clip(strings.TrimSpace(l.Label), 40), linkURL(l.URL)
		if l.Label != "" && l.URL != "" && len(out) < max {
			out = append(out, l)
		}
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// sanitizeHeader: tipos conocidos, sin repetir los que van una sola vez, ligas
// válidas, colores #RRGGBB y — si está personalizado — los obligatorios presentes
// (logo, Departamentos, buscador y carrito se mueven, no se quitan).
func sanitizeHeader(h *storecfg.Header) {
	for _, p := range []*string{&h.Bg, &h.Fg, &h.BarBg, &h.BarFg} {
		if !theme.ValidColor(*p) {
			*p = ""
		}
	}
	if !h.Custom {
		h.Left, h.Center, h.Right = nil, nil, nil
		return
	}
	seen := map[string]bool{}
	ids := map[string]bool{}
	n := 0
	clean := func(in []storecfg.HeaderItem) []storecfg.HeaderItem {
		out := []storecfg.HeaderItem{}
		for _, it := range in {
			_, _, _, single, ok := storecfg.HeaderItemType(it.Type)
			if !ok || (single && seen[it.Type]) || n >= 24 {
				continue
			}
			if it.Type == "link" {
				it.Label, it.URL = clip(strings.TrimSpace(it.Label), 40), linkURL(it.URL)
				if it.Label == "" || it.URL == "" {
					continue
				}
			} else {
				it.Label, it.URL = "", ""
			}
			it.ID = clip(textutil.Slugify(it.ID, 40), 40)
			if it.ID == "" || ids[it.ID] {
				it.ID = fmt.Sprintf("%s-%d", it.Type, n+1)
			}
			seen[it.Type], ids[it.ID] = true, true
			n++
			out = append(out, it)
		}
		return out
	}
	h.Left, h.Center, h.Right = clean(h.Left), clean(h.Center), clean(h.Right)
	for _, t := range storecfg.HeaderItemTypes {
		if t.Required && !seen[t.Type] {
			it := storecfg.HeaderItem{ID: t.Type, Type: t.Type}
			switch t.Type {
			case "logo":
				h.Left = append([]storecfg.HeaderItem{it}, h.Left...)
			case "departments":
				h.Left = append(h.Left, it)
			case "search":
				h.Center = append(h.Center, it)
			default:
				h.Right = append(h.Right, it)
			}
		}
	}
}

// SanitizeLayout: sólo lo que toca el editor visual (portada y encabezado).
func SanitizeLayout(c *storecfg.Config) {
	sanitizeHome(c)
	sanitizeHeader(&c.Header)
	c.SyncNavFromHeader()
	sanitizeFooter(&c.Footer)
	c.SyncFooterColumns()
	sanitizeFloating(&c.Floating)
	sanitizePageLayout(&c.Layout)
}

// sanitizePageLayout: ficha, catálogo y checkout (textos acotados, bloques conocidos).
func sanitizePageLayout(l *storecfg.Layout) {
	p := &l.Product
	p.Notice = clip(strings.TrimSpace(p.Notice), 160)
	seen, ids := map[string]bool{}, map[string]bool{}
	out := []storecfg.ProductBlock{}
	for _, bl := range p.Blocks {
		if _, _, _, ok := storecfg.ProductBlockType(bl.Type); !ok || len(out) >= 8 || (bl.Type != "text" && seen[bl.Type]) {
			continue
		}
		seen[bl.Type] = true
		bl.Title = clip(strings.TrimSpace(bl.Title), 60)
		if bl.Type == "text" {
			bl.Text = clip(strings.TrimSpace(bl.Text), 2000)
		} else {
			bl.Text = ""
		}
		if bl.Type == "related" {
			if bl.Limit < 0 || bl.Limit > 20 {
				bl.Limit = 0
			}
		} else {
			bl.Limit = 0
		}
		bl.ID = uniqueID(bl.ID, bl.Type, len(out), ids)
		out = append(out, bl)
	}
	p.Blocks = out
	li := &l.Listing
	if li.Columns != 3 && li.Columns != 4 && li.Columns != 5 {
		li.Columns = 0
	}
	li.Notice = clip(strings.TrimSpace(li.Notice), 200)
	co := &l.Checkout
	co.Title, co.Step1, co.Step2, co.Step3 = clip(strings.TrimSpace(co.Title), 60), clip(strings.TrimSpace(co.Step1), 60), clip(strings.TrimSpace(co.Step2), 60), clip(strings.TrimSpace(co.Step3), 60)
	co.Button, co.Notice = clip(strings.TrimSpace(co.Button), 40), clip(strings.TrimSpace(co.Notice), 300)
}

func uniqueID(id, typ string, n int, ids map[string]bool) string {
	id = clip(textutil.Slugify(id, 40), 40)
	if id == "" || ids[id] {
		id = fmt.Sprintf("%s-%d", typ, n+1)
	}
	ids[id] = true
	return id
}

// sanitizeFooter: bloques conocidos (los de un solo uso, una vez), hasta 8; ligas
// válidas; colores #RRGGBB.
func sanitizeFooter(f *storecfg.Footer) {
	for _, p := range []*string{&f.Bg, &f.Fg, &f.Link} {
		if !theme.ValidColor(*p) {
			*p = ""
		}
	}
	f.Legal = clip(f.Legal, 200)
	if !f.Custom {
		f.Blocks = nil
		return
	}
	seen, ids := map[string]bool{}, map[string]bool{}
	out := []storecfg.FooterBlock{}
	for _, b := range f.Blocks {
		if _, _, _, ok := storecfg.FooterBlockType(b.Type); !ok || len(out) >= 8 {
			continue
		}
		if b.Type != "links" && b.Type != "text" && seen[b.Type] {
			continue
		}
		seen[b.Type] = true
		b.Title = clip(strings.TrimSpace(b.Title), 40)
		if b.Type == "links" {
			b.Links = links(b.Links, 8)
		} else {
			b.Links = nil
		}
		if b.Type == "text" {
			b.Text = clip(strings.TrimSpace(b.Text), 600)
		} else {
			b.Text = ""
		}
		b.ID = uniqueID(b.ID, b.Type, len(out), ids)
		out = append(out, b)
	}
	f.Blocks = out
}

// sanitizeFloating: hasta 3 botones de tipos conocidos, con sus datos acotados.
func sanitizeFloating(fl *storecfg.Floating) {
	if !fl.Custom {
		fl.Buttons = nil
		return
	}
	ids := map[string]bool{}
	out := []storecfg.FloatButton{}
	for _, b := range fl.Buttons {
		if _, _, _, _, ok := storecfg.FloatType(b.Type); !ok || len(out) >= storecfg.FloatingMax {
			continue
		}
		b.Label = clip(strings.TrimSpace(b.Label), 30)
		b.Message = clip(strings.TrimSpace(b.Message), 200)
		switch b.Type {
		case "whatsapp", "phone":
			b.Value = digitsOnly(b.Value, 15)
		case "email":
			if b.Value = clip(strings.TrimSpace(b.Value), 120); !strings.Contains(b.Value, "@") {
				b.Value = ""
			}
		case "top":
			b.Value = ""
		default:
			b.Value = linkURL(b.Value)
		}
		if b.Type != "whatsapp" {
			b.Message = ""
		}
		if !theme.ValidColor(b.Color) {
			b.Color = ""
		}
		if b.Side != "left" {
			b.Side = "right"
		}
		if b.Pages != "home" && b.Pages != "no_checkout" {
			b.Pages = ""
		}
		if b.Device != "desktop" && b.Device != "mobile" {
			b.Device = ""
		}
		b.ID = uniqueID(b.ID, b.Type, len(out), ids)
		out = append(out, b)
	}
	fl.Buttons = out
}

func sanitizeHome(c *storecfg.Config) {
	home := []storecfg.Section{}
	for _, s := range c.Home {
		if theme.SectionTypeByID(s.Type) == nil || len(home) >= 30 {
			continue
		}
		if s.Settings == nil {
			s.Settings = map[string]any{}
		}
		for k, v := range s.Settings {
			if str, ok := v.(string); ok {
				s.Settings[k] = clip(str, 4000)
			}
		}
		// Imágenes sólo de la tienda o https; ligas sólo http(s) o rutas propias.
		for _, f := range theme.SectionTypeByID(s.Type).Fields {
			str, ok := s.Settings[f.Key].(string)
			if !ok {
				continue
			}
			switch f.Type {
			case "image":
				s.Settings[f.Key] = imageURL(str)
			case "link":
				s.Settings[f.Key] = linkURL(str)
			}
		}
		s.ID = clip(s.ID, 40)
		if s.Device != "desktop" && s.Device != "mobile" {
			s.Device = ""
		}
		if !theme.ValidColor(s.Bg) {
			s.Bg = ""
		}
		if !theme.ValidColor(s.Fg) {
			s.Fg = ""
		}
		home = append(home, s)
	}
	c.Home = home
}
