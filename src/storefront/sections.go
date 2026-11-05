package storefront

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"nestorpos_store/src/catalog"
	"nestorpos_store/src/storecfg"
	"nestorpos_store/src/theme"
)

// RenderedSection: una sección del inicio con sus datos ya resueltos. Las plantillas
// no consultan la base: reciben esto.
type RenderedSection struct {
	S        storecfg.Section
	Type     string
	ID       string
	Products []catalog.ProductView
	Depts    []catalog.DeptView
	Tabs     []Tab
	Banners  []storecfg.Image
	Side     []storecfg.Image
	Trust    []storecfg.TrustItem
	Groups   []Group
	Pickup   []storecfg.PickupPoint
	Text     string
	MoreURL  string
	FAQ      []QA
}

type QA struct{ Q, A string }

var reYouTube = regexp.MustCompile(`(?:youtu\.be/|youtube(?:-nocookie)?\.com/(?:watch\?(?:.*&)?v=|embed/|shorts/|live/))([A-Za-z0-9_-]{11})`)

// YouTubeID: el id de 11 caracteres de una liga de YouTube ("" si no es una).
func YouTubeID(u string) string {
	if m := reYouTube.FindStringSubmatch(u); m != nil {
		return m[1]
	}
	return ""
}

// parseFAQ: bloques separados por renglón en blanco; la primera línea es la pregunta.
func parseFAQ(raw string) []QA {
	out := []QA{}
	for _, blk := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n\n") {
		lines := strings.SplitN(strings.TrimSpace(blk), "\n", 2)
		if lines[0] == "" {
			continue
		}
		qa := QA{Q: strings.TrimSpace(lines[0])}
		if len(lines) > 1 {
			qa.A = strings.TrimSpace(lines[1])
		}
		out = append(out, qa)
	}
	return out
}

type Tab struct {
	ID       string
	Dept     catalog.DeptView
	Products []catalog.ProductView
}

type Group struct {
	Dept     catalog.DeptView
	Products []catalog.ProductView
}

// HomeSections: las del comercio o, si nunca las tocó, las de la plantilla. Una
// sección sin contenido (sin banners, sin ofertas vigentes…) se omite en silencio:
// una tienda recién creada no debe enseñar huecos.
func HomeSections(th *theme.Theme, cfg *storecfg.Config, cat *catalog.Catalog, depts []catalog.DeptView) []RenderedSection {
	list := cfg.Home
	if len(list) == 0 {
		list = th.Home
	}
	var out []RenderedSection
	for i, s := range list {
		if !s.Enabled {
			continue
		}
		id := s.ID
		if id == "" {
			id = fmt.Sprintf("s%d", i)
		}
		rs := RenderedSection{S: s, Type: s.Type, ID: id}
		limit := intSetting(s, "limit", 10)
		switch s.Type {
		case "hero":
			// Sólo lo que se muestra AHORA: sin pausa (en la tienda ni en la caja),
			// dentro de su vigencia y con su archivo. La hora es la de la tienda.
			now := time.Now().In(cat.Loc)
			for _, b := range cfg.Banners.Hero {
				if b.LiveAt(now) {
					rs.Banners = append(rs.Banners, b)
				}
			}
			rs.Side = cfg.Banners.Side
			// Sin banners se muestra un héroe de texto con los colores de la marca.
		case "category_grid":
			rs.Depts = depts
			if limit > 0 && len(rs.Depts) > limit {
				rs.Depts = rs.Depts[:limit]
			}
			if len(rs.Depts) == 0 {
				continue
			}
		case "product_shelf":
			src := strSetting(s, "source", "featured")
			dept := ""
			if src == "department" {
				dept = strSetting(s, "department", "")
				if dept == "" {
					continue
				}
				for _, d := range depts {
					if d.UUID == dept {
						rs.MoreURL = d.URL
					}
				}
			}
			if src == "offers" {
				rs.MoreURL = "/ofertas"
			}
			rs.Products = cat.Shelf(src, dept, limit)
			if len(rs.Products) == 0 {
				continue
			}
		case "tabbed_shelf":
			chosen := listSetting(s, "departments")
			var tabDepts []catalog.DeptView
			if len(chosen) > 0 {
				for _, id := range chosen {
					for _, d := range depts {
						if d.UUID == id {
							tabDepts = append(tabDepts, d)
						}
					}
				}
			} else {
				tabDepts = append(tabDepts, depts...)
				sort.SliceStable(tabDepts, func(i, j int) bool { return tabDepts[i].Count > tabDepts[j].Count })
				if len(tabDepts) > 5 {
					tabDepts = tabDepts[:5]
				}
			}
			for j, d := range tabDepts {
				ps := cat.Shelf("featured", d.UUID, intSetting(s, "limit", 8))
				if len(ps) > 0 {
					rs.Tabs = append(rs.Tabs, Tab{ID: fmt.Sprintf("%s-t%d", id, j), Dept: d, Products: ps})
				}
			}
			if len(rs.Tabs) == 0 {
				continue
			}
		case "promo_banners":
			rs.Banners = cfg.Banners.Promo
			if len(rs.Banners) == 0 {
				continue
			}
		case "brand_logos":
			rs.Banners = cfg.Brands
			if len(rs.Banners) == 0 {
				continue
			}
		case "trust_badges":
			rs.Trust = cfg.Trust
			if len(rs.Trust) == 0 {
				continue
			}
		case "slogan":
			rs.Text = cfg.Slogan
			if rs.Text == "" {
				continue
			}
		case "rich_text":
			if strSetting(s, "body", "") == "" && strSetting(s, "title", "") == "" {
				continue
			}
		case "department_showcase":
			for _, d := range depts {
				ps := cat.Shelf("featured", d.UUID, intSetting(s, "limit", 8))
				if len(ps) > 0 {
					rs.Groups = append(rs.Groups, Group{Dept: d, Products: ps})
				}
			}
			if len(rs.Groups) == 0 {
				continue
			}
		case "whatsapp_cta":
			if cfg.Contact.WhatsApp == "" {
				continue
			}
		case "image_text":
			if strSetting(s, "image", "") == "" && strSetting(s, "title", "") == "" {
				continue
			}
		case "double_banner":
			if strSetting(s, "image1", "") == "" && strSetting(s, "image2", "") == "" {
				continue
			}
		case "faq":
			if rs.FAQ = parseFAQ(strSetting(s, "items", "")); len(rs.FAQ) == 0 {
				continue
			}
		case "video":
			if rs.Text = YouTubeID(strSetting(s, "url", "")); rs.Text == "" {
				continue
			}
		case "spacer":
			// siempre se pinta
		case "locations":
			for _, p := range cfg.Pickup {
				if p.Enabled {
					rs.Pickup = append(rs.Pickup, p)
				}
			}
			if len(rs.Pickup) == 0 {
				continue
			}
		default:
			continue
		}
		out = append(out, rs)
	}
	return out
}

func strSetting(s storecfg.Section, k, def string) string {
	if v, ok := s.Settings[k]; ok {
		if str, ok := v.(string); ok && str != "" {
			return str
		}
	}
	return def
}

func intSetting(s storecfg.Section, k string, def int) int {
	switch v := s.Settings[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		var n int
		if _, err := fmt.Sscan(v, &n); err == nil {
			return n
		}
	}
	return def
}

func listSetting(s storecfg.Section, k string) []string {
	var out []string
	if arr, ok := s.Settings[k].([]any); ok {
		for _, x := range arr {
			if str, ok := x.(string); ok && str != "" {
				out = append(out, str)
			}
		}
	}
	return out
}
