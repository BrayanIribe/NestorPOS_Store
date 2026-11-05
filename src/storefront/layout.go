package storefront

import (
	"fmt"
	"html/template"
	"regexp"
	"strings"

	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/theme"
)

// Lo que el editor visual acomoda fuera de la portada: botones flotantes, pie por
// bloques y los colores por sección/pie/botón. Los colores salen como una hoja de
// estilo generada aquí (sólo #RRGGBB validados y clases saneadas): nada de
// atributos style, que html/template convertiría en ZgotmplZ.

type FloatView struct {
	ID, Type, Label, Icon, Side, Device, Class string
	Href                                       template.URL
	IconOnly, External, Top                    bool
}

var nonCSS = regexp.MustCompile(`[^A-Za-z0-9_-]`)

func cssID(id string) string { return nonCSS.ReplaceAllString(id, "") }

// floats: los botones que tocan en esta página. product = nombre del producto
// (ficha): el mensaje de WhatsApp lo menciona.
func floats(cfg *storecfg.Config, si *StoreInfo, path, product string) []FloatView {
	out := []FloatView{}
	for _, b := range cfg.EffectiveFloating() {
		if len(out) >= storecfg.FloatingMax {
			break
		}
		_, icon, label, _, ok := storecfg.FloatType(b.Type)
		if !ok {
			continue
		}
		switch b.Pages {
		case "home":
			if path != "/" {
				continue
			}
		case "no_checkout":
			if strings.HasPrefix(path, "/checkout") || strings.HasPrefix(path, "/carrito") {
				continue
			}
		}
		v := FloatView{ID: b.ID, Type: b.Type, Icon: icon, Label: firstNonEmpty(b.Label, label), Side: "right",
			Device: b.Device, IconOnly: b.IconOnly, Class: "fl-" + cssID(b.ID)}
		if b.Side == "left" {
			v.Side = "left"
		}
		val := strings.TrimSpace(b.Value)
		switch b.Type {
		case "whatsapp":
			msg := firstNonEmpty(b.Message, "Hola "+si.Name+", tengo una pregunta")
			if product != "" {
				msg += " sobre: " + product
			}
			v.Href, v.External = theme.WhatsAppLink(firstNonEmpty(val, si.Contact.WhatsApp), msg), true
		case "phone":
			if d := onlyDigits(firstNonEmpty(val, si.Contact.Phone, si.Contact.WhatsApp)); d != "" {
				v.Href = template.URL("tel:" + d) // #nosec: sólo dígitos
			}
		case "email":
			if e := firstNonEmpty(val, si.Contact.Email); strings.Contains(e, "@") {
				v.Href = theme.SafeURL("mailto:" + e)
			}
		case "location":
			v.Href = theme.SafeURL(firstNonEmpty(val, si.Contact.MapURL, "/sucursales"))
			v.External = strings.HasPrefix(string(v.Href), "http")
		case "top":
			v.Href, v.Top = "#main", true
		case "link":
			v.Href = theme.SafeURL(val)
			v.External = strings.HasPrefix(string(v.Href), "http")
		case "messenger":
			if val == "" {
				val = messengerFrom(si.Social.Facebook)
			}
			v.Href, v.External = theme.SafeURL(val), true
		case "instagram":
			v.Href, v.External = theme.SafeURL(firstNonEmpty(val, si.Social.Instagram)), true
		}
		if v.Href == "" || v.Href == "#" {
			continue // sin número, correo o liga: no se pinta un botón muerto
		}
		out = append(out, v)
	}
	return out
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// messengerFrom: facebook.com/mi.pagina → https://m.me/mi.pagina
func messengerFrom(fb string) string {
	fb = strings.TrimSpace(fb)
	i := strings.Index(fb, "facebook.com/")
	if i < 0 {
		return ""
	}
	name := strings.Trim(strings.SplitN(fb[i+len("facebook.com/"):], "?", 2)[0], "/")
	if name == "" || strings.Contains(name, "/") {
		return ""
	}
	return "https://m.me/" + name
}

// FooterView: un bloque del pie listo para pintar (los vacíos no se pintan).
type FooterView struct {
	storecfg.FooterBlock
	Pages []storecfg.Page
	Class string
}

func footerViews(cfg *storecfg.Config, si *StoreInfo) []FooterView {
	out := []FooterView{}
	extra := theme.FooterExtraPages(cfg)
	s := si.Social
	for _, b := range cfg.EffectiveFooter() {
		v := FooterView{FooterBlock: b, Class: "fb-" + cssID(b.ID)}
		switch b.Type {
		case "links":
			if len(b.Links) == 0 && b.Title == "" {
				continue
			}
		case "pages":
			if len(extra) == 0 {
				continue
			}
			v.Pages = extra
		case "contact":
			c := si.Contact
			if c.Phone == "" && c.WhatsApp == "" && c.Email == "" && !cfg.Nav.ShowInvoice {
				continue
			}
		case "social":
			if s.Facebook == "" && s.Instagram == "" && s.TikTok == "" && s.YouTube == "" {
				continue
			}
		case "text":
			if strings.TrimSpace(b.Text) == "" && b.Title == "" {
				continue
			}
		}
		out = append(out, v)
	}
	return out
}

// layoutCSS: colores por sección, del pie y de los botones flotantes.
func layoutCSS(cfg *storecfg.Config, footerN int, fl []FloatView) template.CSS {
	var b strings.Builder
	for _, s := range cfg.Home {
		bg, fg := s.Bg, s.Fg
		if !theme.ValidColor(bg) {
			bg = ""
		}
		if !theme.ValidColor(fg) {
			fg = ""
		}
		if bg == "" && fg == "" {
			continue
		}
		if fg == "" {
			fg = theme.InkFor(bg)
		}
		sel := ".sw-" + cssID(s.ID)
		if bg != "" {
			fmt.Fprintf(&b, "%s{background:%s}%s .slogan{background:transparent}", sel, bg, sel)
		}
		// Sólo el texto propio de la sección (título, eslogan, texto libre): lo que
		// va dentro de tarjetas blancas conserva sus colores.
		fmt.Fprintf(&b, "%s{color:%s}%s .sec__title,%s .sec__head,%s .slogan,%s .richtext{color:%s}", sel, fg, sel, sel, sel, sel, fg)
	}
	f := cfg.Footer
	if theme.ValidColor(f.Bg) {
		fg := f.Fg
		if !theme.ValidColor(fg) {
			fg = theme.InkFor(f.Bg)
		}
		fmt.Fprintf(&b, ".ftr{background:%s;color:%s}.ftr .logo__mark{background:%s;color:%s}", f.Bg, fg, fg, f.Bg)
	} else if theme.ValidColor(f.Fg) {
		fmt.Fprintf(&b, ".ftr{color:%s}", f.Fg)
	}
	if theme.ValidColor(f.Link) {
		fmt.Fprintf(&b, ".ftr__col a,.ftr__text a{color:%s;opacity:1}", f.Link)
	}
	if footerN > 1 {
		fmt.Fprintf(&b, "@media (min-width:800px){.ftr__grid--blocks{grid-template-columns:1.3fr repeat(%d,1fr)}}", footerN-1)
	}
	byID := map[string]storecfg.FloatButton{}
	for _, x := range cfg.EffectiveFloating() {
		byID[x.ID] = x
	}
	for _, v := range fl {
		c := byID[v.ID].Color
		if !theme.ValidColor(c) {
			_, _, _, c, _ = storecfg.FloatType(v.Type)
		}
		fmt.Fprintf(&b, ".%s{background:%s;color:%s}", v.Class, c, theme.InkFor(c))
	}
	return template.CSS(b.String()) // #nosec: colores validados, clases saneadas
}
