package theme

import (
	"html/template"
	"strings"
)

// icons: trazos de 24×24 estilo "lucide" (stroke = currentColor). En línea para que
// la tienda no dependa de una fuente de íconos ni de un CDN.
var icons = map[string]string{
	"search":        `<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`,
	"cart":          `<circle cx="9" cy="20" r="1.4"/><circle cx="18" cy="20" r="1.4"/><path d="M2.5 3h2.6l2.4 12.2a1.6 1.6 0 0 0 1.6 1.3h8.8a1.6 1.6 0 0 0 1.6-1.2L21 7H6"/>`,
	"user":          `<circle cx="12" cy="8" r="4"/><path d="M4 21c0-4 3.6-7 8-7s8 3 8 7"/>`,
	"heart":         `<path d="M19 14c1.5-1.5 3-3.2 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.8 0-3 .5-4.5 2-1.5-1.5-2.7-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4 3 5.5l7 7z"/>`,
	"menu":          `<path d="M4 6h16M4 12h16M4 18h16"/>`,
	"grid":          `<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`,
	"map-pin":       `<path d="M12 21s-7-6.2-7-11.5A7 7 0 0 1 19 9.5C19 14.8 12 21 12 21z"/><circle cx="12" cy="9.5" r="2.5"/>`,
	"phone":         `<path d="M22 16.9v3a2 2 0 0 1-2.2 2 19.8 19.8 0 0 1-8.6-3.1 19.5 19.5 0 0 1-6-6A19.8 19.8 0 0 1 2.1 4.2 2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.7c.1 1 .4 1.9.7 2.8a2 2 0 0 1-.5 2.1L8.1 9.9a16 16 0 0 0 6 6l1.3-1.3a2 2 0 0 1 2.1-.4c.9.3 1.8.6 2.8.7a2 2 0 0 1 1.7 2z"/>`,
	"whatsapp":      `<path d="M20.5 11.6a8.5 8.5 0 0 1-12.6 7.4L3.5 20.5l1.5-4.3A8.5 8.5 0 1 1 20.5 11.6z"/><path d="M9 8.6c.2-.5.5-.6.8-.6h.5c.2 0 .4.1.5.4l.7 1.6c.1.2 0 .5-.1.6l-.5.6c-.1.2-.1.4 0 .6.5.9 1.3 1.7 2.2 2.2.2.1.4.1.6 0l.6-.5c.2-.1.4-.2.6-.1l1.6.7c.3.1.4.3.4.5v.5c0 .3 0 .6-.5.8-.6.3-1.4.4-2.4.1-2.1-.7-4-2.6-4.7-4.7-.3-1-.2-1.8.1-2.4z"/>`,
	"truck":         `<path d="M3 6.5h11v9.5H3zM14 9.5h4l3 3.5v3h-7"/><circle cx="7" cy="17.5" r="1.8"/><circle cx="17" cy="17.5" r="1.8"/>`,
	"lock":          `<rect x="4" y="10.5" width="16" height="10" rx="2"/><path d="M8 10.5V7a4 4 0 0 1 8 0v3.5"/>`,
	"headset":       `<path d="M4 14v-2a8 8 0 0 1 16 0v2"/><rect x="3" y="14" width="4" height="6" rx="1.5"/><rect x="17" y="14" width="4" height="6" rx="1.5"/>`,
	"store":         `<path d="M4 10v10h16V10M3 4h18l-1 6H4L3 4zM9 20v-5h6v5"/>`,
	"card":          `<rect x="2.5" y="5" width="19" height="14" rx="2"/><path d="M2.5 10h19M6 15h4"/>`,
	"gift":          `<rect x="3" y="8" width="18" height="4" rx="1"/><path d="M5 12v8h14v-8M12 8v12M12 8S10.5 3.5 8 4.5 9 8 12 8zm0 0s1.5-4.5 4-3.5S15 8 12 8z"/>`,
	"clock":         `<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`,
	"chevron-right": `<path d="m9 6 6 6-6 6"/>`,
	"chevron-left":  `<path d="m15 6-6 6 6 6"/>`,
	"chevron-down":  `<path d="m6 9 6 6 6-6"/>`,
	"x":             `<path d="M6 6l12 12M18 6 6 18"/>`,
	"plus":          `<path d="M12 5v14M5 12h14"/>`,
	"minus":         `<path d="M5 12h14"/>`,
	"tag":           `<path d="M3 12V4h8l10 10-8 8L3 12z"/><circle cx="7.5" cy="8.5" r="1.5"/>`,
	"percent":       `<path d="M19 5 5 19"/><circle cx="7" cy="7" r="2.5"/><circle cx="17" cy="17" r="2.5"/>`,
	"mail":          `<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m3 7 9 6 9-6"/>`,
	"facebook":      `<path d="M14 8h3V4h-3a4 4 0 0 0-4 4v3H7v4h3v6h4v-6h3l1-4h-4V8z"/>`,
	"instagram":     `<rect x="3" y="3" width="18" height="18" rx="5"/><circle cx="12" cy="12" r="4"/><circle cx="17.5" cy="6.5" r=".8"/>`,
	"tiktok":        `<path d="M14 3v11.5a3.5 3.5 0 1 1-3.5-3.5M14 3c.5 2.5 2.3 4.2 5 4.5"/>`,
	"youtube":       `<rect x="2.5" y="5.5" width="19" height="13" rx="3.5"/><path d="m10 9 5 3-5 3z"/>`,
	"file-text":     `<path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z"/><path d="M14 3v6h6M8 13h8M8 17h6"/>`,
	"laptop":        `<rect x="4" y="5" width="16" height="11" rx="1.5"/><path d="M2 19h20"/>`,
	"plug":          `<path d="M9 2v6M15 2v6M7 8h10v4a5 5 0 0 1-10 0V8zM12 17v5"/>`,
	"backpack":      `<path d="M6 20V10a6 6 0 0 1 12 0v10a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1z"/><path d="M9 4.5V3h6v1.5M8 13h8v4H8z"/>`,
	"palette":       `<path d="M12 3a9 9 0 1 0 0 18c1.1 0 1.6-.8 1.6-1.6 0-.5-.2-.8-.4-1.1-.3-.3-.4-.6-.4-1.1 0-.9.7-1.6 1.6-1.6H16a5 5 0 0 0 5-5C21 6.4 17 3 12 3z"/><circle cx="7.5" cy="11" r="1.2"/><circle cx="10" cy="7" r="1.2"/><circle cx="15" cy="7.5" r="1.2"/>`,
	"file":          `<path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z"/><path d="M14 3v6h6"/>`,
	"briefcase":     `<rect x="3" y="7" width="18" height="13" rx="2"/><path d="M9 7V5a2 2 0 0 1 2-2h2a2 2 0 0 1 2 2v2M3 12h18"/>`,
	"sparkles":      `<path d="M12 3l1.8 4.7 4.7 1.8-4.7 1.8L12 16l-1.8-4.7-4.7-1.8 4.7-1.8zM19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8z"/>`,
	"armchair":      `<path d="M6 11V7a3 3 0 0 1 3-3h6a3 3 0 0 1 3 3v4"/><path d="M4 11a2 2 0 0 1 2 2v2h12v-2a2 2 0 1 1 4 0v4a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-4a2 2 0 0 1 2-2zM6 19v2M18 19v2"/>`,
	"candy":         `<circle cx="12" cy="12" r="4.5"/><path d="M8.8 8.8 4 7 3 3l4 1 1.8 4.8M15.2 15.2 20 17l1 4-4-1-1.8-4.8"/>`,
	"cookie":        `<path d="M12 3a9 9 0 1 0 9 9 3 3 0 0 1-3-3 3 3 0 0 1-3-3 3 3 0 0 1-3-3z"/><circle cx="8.5" cy="11" r="1"/><circle cx="12.5" cy="15.5" r="1"/><circle cx="16" cy="12" r="1"/>`,
	"cup":           `<path d="M5 8h12v6a5 5 0 0 1-5 5h-2a5 5 0 0 1-5-5V8zM17 10h1.5a2.5 2.5 0 0 1 0 5H17M8 2.5v3M12 2.5v3"/>`,
	"bottle":        `<path d="M10 2h4v4l1.5 3V21a1 1 0 0 1-1 1h-5a1 1 0 0 1-1-1V9L10 6z"/><path d="M8.5 13h7"/>`,
	"apple":         `<path d="M12 7c-2-1.5-6-1.2-6.5 3-.5 4 2 9 4.5 9 1 0 1.3-.5 2-.5s1 .5 2 .5c2.5 0 5-5 4.5-9-.5-4.2-4.5-4.5-6.5-3z"/><path d="M12 7c0-2 1-3.5 3-4"/>`,
	"beef":          `<path d="M16.5 4.5c3 1.2 4.5 4.7 3 8.2-1.6 3.8-6.4 7.3-10.4 6.3C5 18 3 14.3 4.2 10.8 5.6 6.7 12 2.7 16.5 4.5z"/><circle cx="14" cy="10" r="2.2"/>`,
	"milk":          `<path d="M8 2h8v3l2 3v13a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V8l2-3z"/><path d="M6 12h12"/>`,
	"bread":         `<path d="M5 10a4 4 0 0 1 3-6.9h8A4 4 0 0 1 19 10v9a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1z"/>`,
	"pill":          `<path d="m10.5 20.5 10-10a4.95 4.95 0 1 0-7-7l-10 10a4.95 4.95 0 1 0 7 7zM8.5 8.5l7 7"/>`,
	"heart-pulse":   `<path d="M19 14c1.5-1.5 3-3.2 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.8 0-3 .5-4.5 2-1.5-1.5-2.7-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4 3 5.5l7 7z"/><path d="M3.5 12h5l1.5-3 2 6 1.5-3h7"/>`,
	"shirt":         `<path d="M8 3 3 6l2 4 2-1v12h10V9l2 1 2-4-5-3a4 4 0 0 1-8 0z"/>`,
	"wrench":        `<path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.8-3.8a6 6 0 0 1-7.9 7.9l-6.9 6.9a2.1 2.1 0 0 1-3-3l6.9-6.9a6 6 0 0 1 7.9-7.9z"/>`,
	"droplet":       `<path d="M12 22a7 7 0 0 0 7-7c0-2-1-3.9-3-5.5s-3.5-4-4-6.5c-.5 2.5-2 4.9-4 6.5C6 11.1 5 13 5 15a7 7 0 0 0 7 7z"/>`,
	"nut":           `<path d="M12 2.5 20.2 7.25v9.5L12 21.5l-8.2-4.75v-9.5z"/><circle cx="12" cy="12" r="3.2"/>`,
	"paw":           `<circle cx="7" cy="9" r="2"/><circle cx="17" cy="9" r="2"/><circle cx="10" cy="5" r="2"/><circle cx="14" cy="5" r="2"/><path d="M12 12c-3 0-5.5 3.5-5.5 6 0 1.4 1.2 2 2.5 2 1 0 2-.6 3-.6s2 .6 3 .6c1.3 0 2.5-.6 2.5-2 0-2.5-2.5-6-5.5-6z"/>`,
	"baby":          `<circle cx="12" cy="12" r="9"/><path d="M9 10h.01M15 10h.01M9.5 15c1.4 1 3.6 1 5 0"/>`,
	"utensils":      `<path d="M5 2v7a2 2 0 0 0 2 2 2 2 0 0 0 2-2V2M7 11v11M17 22V2c-2 1-3 3.5-3 7v3h3"/>`,
	"fan":           `<circle cx="12" cy="12" r="1.5"/><path d="M12 10.5C12 7 10 4 7.5 4S4 7 7 9.5s5 1 5 1zM13.5 12c3.5 0 6.5-2 6.5-4.5S17 4 14.5 7s-1 5-1 5zM12 13.5c0 3.5 2 6.5 4.5 6.5s3.5-3 .5-5.5-5-1-5-1zM10.5 12C7 12 4 14 4 16.5S7 20 9.5 17s1-5 1-5z"/>`,
	"leaf":          `<path d="M11 20A7 7 0 0 1 9.8 6.1C15.5 5 17 4.5 19 2c1 2 2 4.2 2 8 0 5.5-4.8 10-10 10z"/><path d="M2 21c0-3 1.9-5.4 5.2-6"/>`,
	"home":          `<path d="M3 11 12 3l9 8M5 9.5V21h14V9.5"/>`,
	"check":         `<path d="m5 12.5 4.5 4.5L19 7.5"/>`,
	"info":          `<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>`,
	"trash":         `<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13"/>`,
	"arrow-right":   `<path d="M5 12h14M13 6l6 6-6 6"/>`,
	"arrow-up":      `<path d="M12 19V5M6 11l6-6 6 6"/>`,
	"play":          `<rect x="3" y="5" width="18" height="14" rx="3"/><path d="m10 9 5 3-5 3z"/>`,
	"messenger":     `<path d="M12 3C7 3 3 6.7 3 11.3c0 2.6 1.3 4.9 3.3 6.4V21l3-1.7c.9.3 1.8.4 2.7.4 5 0 9-3.7 9-8.3S17 3 12 3z"/><path d="m7.5 13.5 3-3.2 2 2 3.5-3.3"/>`,
	"volume-x":      `<path d="M11 5 6 9H2v6h4l5 4z"/><path d="m22 9-6 6"/><path d="m16 9 6 6"/>`,
	"volume-2":      `<path d="M11 5 6 9H2v6h4l5 4z"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07"/><path d="M19.07 4.93a10 10 0 0 1 0 14.14"/>`,
	"star":          `<path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2L12 17.3l-5.6 2.9 1.1-6.2L3 9.6l6.2-.9z"/>`,
	"bag":           `<path d="M5 8h14l-1 13H6L5 8z"/><path d="M9 8V6a3 3 0 0 1 6 0v2"/>`,
	"package":       `<path d="M21 8 12 3 3 8v8l9 5 9-5z"/><path d="M3 8l9 5 9-5M12 13v8"/>`,
	"gem":           `<path d="M6 3h12l4 6-10 12L2 9z"/><path d="M11 3 8 9l4 12 4-12-3-6M2 9h20"/>`,
	"cash":          `<rect x="2.5" y="6" width="19" height="12" rx="2"/><circle cx="12" cy="12" r="2.5"/><path d="M6 9.5v.01M18 14.5v.01"/>`,
	"bank":          `<path d="M3 10h18L12 4zM5 10v8M9.5 10v8M14.5 10v8M19 10v8M3 20h18"/>`,
}

// Icon devuelve el SVG en línea (vacío si no existe el nombre).
func Icon(name string) template.HTML {
	p, ok := icons[strings.TrimSpace(name)]
	if !ok {
		p = icons["tag"]
	}
	return template.HTML(`<svg class="ic" viewBox="0 0 24 24" aria-hidden="true" focusable="false">` + p + `</svg>`) // #nosec: tabla interna
}

// IconNames: para el selector del editor (insignias de confianza).
func IconNames() []string {
	return []string{"truck", "store", "lock", "card", "headset", "whatsapp", "gift", "clock", "percent", "star", "package", "cash", "bank", "check"}
}
