package storefront

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"

	"nestorpos_store/src/catalog"
	"nestorpos_store/src/money"
	"nestorpos_store/src/storecfg"
)

// El carrito vive en una cookie firmada: navegar y agregar no escriben en la base
// (los bots no crean filas) y la cookie es de host, así que no cruza entre tiendas.
// El precio NUNCA viaja en la cookie: se recalcula en cada vista y al confirmar.
const (
	cartCookie   = "nc_cart"
	maxCartLines = 60
)

type cartLine struct {
	U string `json:"u"` // sync_uuid del producto
	Q int64  `json:"q"` // cantidad en milésimas
}

type cart struct {
	Lines []cartLine `json:"l"`
}

func sign(key []byte, payload string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))[:27]
}

func readCart(r *http.Request, key []byte) *cart {
	c := &cart{}
	ck, err := r.Cookie(cartCookie)
	if err != nil {
		return c
	}
	parts := strings.SplitN(ck.Value, ".", 2)
	if len(parts) != 2 || !hmac.Equal([]byte(sign(key, parts[0])), []byte(parts[1])) {
		return c
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return c
	}
	_ = json.Unmarshal(raw, c)
	return c
}

func (c *cart) write(w http.ResponseWriter, key []byte, secure bool) {
	if len(c.Lines) == 0 {
		http.SetCookie(w, &http.Cookie{Name: cartCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure})
		return
	}
	b, _ := json.Marshal(c)
	payload := base64.RawURLEncoding.EncodeToString(b)
	http.SetCookie(w, &http.Cookie{Name: cartCookie, Value: payload + "." + sign(key, payload), Path: "/",
		MaxAge: 30 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure})
}

func (c *cart) set(uuid string, qty int64, add bool) {
	for i := range c.Lines {
		if c.Lines[i].U == uuid {
			if add {
				c.Lines[i].Q += qty
			} else {
				c.Lines[i].Q = qty
			}
			if c.Lines[i].Q <= 0 {
				c.Lines = append(c.Lines[:i], c.Lines[i+1:]...)
			}
			return
		}
	}
	if qty > 0 && len(c.Lines) < maxCartLines {
		c.Lines = append(c.Lines, cartLine{U: uuid, Q: qty})
	}
}

func (c *cart) summary() CartSummary {
	n := 0
	for _, l := range c.Lines {
		n += int(math.Ceil(float64(l.Q) / float64(money.QtyMilli)))
	}
	return CartSummary{Count: n}
}

// parseQty: "3" → 3000; "0.5" → 500 (granel). Acota a 1..9999 unidades.
func parseQty(s string, bulk bool) int64 {
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), 64)
	if err != nil || f <= 0 {
		return money.QtyMilli
	}
	if !bulk {
		f = math.Round(f)
		if f < 1 {
			f = 1
		}
	}
	f = math.Min(f, 9999)
	return int64(math.Round(f * float64(money.QtyMilli)))
}

// ---- Vista del carrito ----

type CartLineView struct {
	P         catalog.ProductView
	QtyMilli  int64
	QtyInput  string
	LineCents int64
	Capped    bool
}

type CartView struct {
	Lines            []CartLineView
	SubtotalCents    int64
	Count            int
	Warnings         []string
	MinOrderCents    int64
	BelowMin         bool
	FreeOverCents    int64
	RemainingForFree int64
}

// buildCartView recalcula todo contra el catálogo vigente: lo que ya no se vende sale
// del carrito con aviso, y lo que excede la existencia se acota.
func buildCartView(cat *catalog.Catalog, cfg *storecfg.Config, c *cart) (*CartView, bool) {
	uuids := make([]string, 0, len(c.Lines))
	for _, l := range c.Lines {
		uuids = append(uuids, l.U)
	}
	products := cat.ProductsByUUID(uuids)
	cv := &CartView{MinOrderCents: cfg.Checkout.MinOrderCents, FreeOverCents: cfg.Checkout.FreeDeliveryOverCents}
	changed := false
	kept := c.Lines[:0]
	for _, l := range c.Lines {
		p, ok := products[l.U]
		if !ok || !p.InStock {
			if ok {
				cv.Warnings = append(cv.Warnings, p.Name+" se agotó y lo quitamos de tu carrito.")
			} else {
				cv.Warnings = append(cv.Warnings, "Un producto ya no está disponible y lo quitamos de tu carrito.")
			}
			changed = true
			continue
		}
		q := l.Q
		capped := false
		if !p.IsBulk && q%money.QtyMilli != 0 {
			q = int64(math.Max(1, math.Round(float64(q)/float64(money.QtyMilli)))) * money.QtyMilli
		}
		if cat.TracksStock() && p.AvailableUnits > 0 {
			maxQ := int64(math.Floor(p.AvailableUnits * float64(money.QtyMilli)))
			if !p.IsBulk {
				maxQ = maxQ / money.QtyMilli * money.QtyMilli
			}
			if maxQ > 0 && q > maxQ {
				q, capped, changed = maxQ, true, true
				cv.Warnings = append(cv.Warnings, "Ajustamos "+p.Name+" a la existencia disponible.")
			}
		}
		if q != l.Q {
			changed = true
		}
		kept = append(kept, cartLine{U: l.U, Q: q})
		line := money.LineTotalCents(p.RawPrice, cat.Scale, q, p.MxIva, p.MxIeps, p.PricesIncludeTaxes)
		cv.Lines = append(cv.Lines, CartLineView{P: p, QtyMilli: q, QtyInput: money.FormatQty(q, p.IsBulk), LineCents: line, Capped: capped})
		cv.SubtotalCents += line
	}
	c.Lines = kept
	cv.Count = c.summary().Count
	cv.BelowMin = cv.MinOrderCents > 0 && cv.SubtotalCents < cv.MinOrderCents
	if cv.FreeOverCents > 0 && cv.SubtotalCents < cv.FreeOverCents {
		cv.RemainingForFree = cv.FreeOverCents - cv.SubtotalCents
	}
	return cv, changed
}

// ---- Handlers ----

// parseForm lee urlencoded Y multipart. Llamar sólo r.ParseForm() deja r.Form
// inicializado sin leer un cuerpo multipart, y después FormValue ya no lo parsea:
// así se perdía el producto al agregar desde un fetch con FormData.
func parseForm(r *http.Request) {
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		_ = r.ParseForm()
	}
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json") || r.Header.Get("X-Requested-With") == "fetch"
}

func (s *Server) secure() bool { return s.Cfg.PublicScheme == "https" }

func (s *Server) CartAdd(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	parseForm(r)
	uuid := r.FormValue("u")
	p := cat.ProductsByUUID([]string{uuid})[uuid]
	if p.UUID == "" || !p.InStock {
		if wantsJSON(r) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": "Este producto no está disponible por ahora."})
			return
		}
		http.Redirect(w, r, "/carrito", http.StatusSeeOther)
		return
	}
	c := readCart(r, s.Cfg.SecretKey)
	c.set(uuid, parseQty(r.FormValue("q"), p.IsBulk), true)
	cv, _ := buildCartView(cat, pd.Cfg, c)
	c.write(w, s.Cfg.SecretKey, s.secure())
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": cv.Count, "subtotal": money.Format(cv.SubtotalCents),
			"message": p.Name + " se agregó al carrito", "image": p.ImageSm, "name": p.Name})
		return
	}
	http.Redirect(w, r, "/carrito", http.StatusSeeOther)
}

func (s *Server) CartUpdate(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	parseForm(r)
	c := readCart(r, s.Cfg.SecretKey)
	uuid := r.FormValue("u")
	if r.FormValue("remove") != "" {
		c.set(uuid, 0, false)
	} else {
		bulk := false
		if p, ok := cat.ProductsByUUID([]string{uuid})[uuid]; ok {
			bulk = p.IsBulk
		}
		c.set(uuid, parseQty(r.FormValue("q"), bulk), false)
	}
	cv, _ := buildCartView(cat, pd.Cfg, c)
	c.write(w, s.Cfg.SecretKey, s.secure())
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": cv.Count, "subtotal": money.Format(cv.SubtotalCents)})
		return
	}
	http.Redirect(w, r, "/carrito", http.StatusSeeOther)
}

func (s *Server) CartPage(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	c := readCart(r, s.Cfg.SecretKey)
	cv, changed := buildCartView(cat, pd.Cfg, c)
	if changed {
		c.write(w, s.Cfg.SecretKey, s.secure())
	}
	pd.CartView = cv
	pd.Cart.Count = cv.Count
	pd.Title = "Mi carrito"
	pd.Meta.Title = "Mi carrito · " + pd.S.Name
	pd.Meta.Robots = "noindex"
	s.render(w, r, pd, "page:cart", http.StatusOK)
}

// CartPanel — el panel lateral del carrito (fragmento HTML, sin la página).
func (s *Server) CartPanel(w http.ResponseWriter, r *http.Request) {
	pd, cat, _ := s.base(w, r)
	c := readCart(r, s.Cfg.SecretKey)
	cv, changed := buildCartView(cat, pd.Cfg, c)
	if changed {
		c.write(w, s.Cfg.SecretKey, s.secure())
	}
	pd.CartView = cv
	pd.Cart.Count = cv.Count
	w.Header().Set("X-Robots-Tag", "noindex")
	s.render(w, r, pd, "cart:panel", http.StatusOK)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
