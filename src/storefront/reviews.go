package storefront

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"gorm.io/gorm"

	"nestorpos_store/src/httpx"
	"nestorpos_store/src/models"
	"nestorpos_store/src/storecfg"
)

// Reseñas de compradores verificados: se piden en la página del pedido cuando ya
// se ENTREGÓ, una por producto. Nada más puede crear una reseña.

type ReviewItem struct {
	ProductUUID string
	Name        string
	Done        bool // ya la dejó
	Rating      int
}

func reviewItems(o *models.Order, cfg *storecfg.Config) []ReviewItem {
	if cfg.Reviews.Off || o.Status != models.OrderDelivered {
		return nil
	}
	var rs []models.Review
	models.DB().Where("tenant_id = ? AND order_id = ?", o.TenantID, o.ID).Find(&rs)
	done := map[string]int{}
	for _, r := range rs {
		done[r.ProductUUID] = r.Rating
	}
	seen := map[string]bool{}
	var out []ReviewItem
	for _, it := range o.Items {
		if it.ProductUUID == "" || seen[it.ProductUUID] {
			continue
		}
		seen[it.ProductUUID] = true
		r, ok := done[it.ProductUUID]
		out = append(out, ReviewItem{ProductUUID: it.ProductUUID, Name: it.Name, Done: ok, Rating: r})
	}
	return out
}

// defaultAuthor — «María G.»: nombre y la inicial del apellido.
func defaultAuthor(full string) string {
	parts := strings.Fields(full)
	switch len(parts) {
	case 0:
		return "Cliente"
	case 1:
		return parts[0]
	}
	last, _ := utf8.DecodeRuneInString(parts[1])
	return parts[0] + " " + strings.ToUpper(string(last)) + "."
}

func (s *Server) ReviewSubmit(w http.ResponseWriter, r *http.Request) {
	pd, _, t := s.base(w, r)
	token := mux.Vars(r)["token"]
	back := "/order/" + url.PathEscape(token)
	if !s.limiter.allow("review:"+httpx.ClientIP(r), 30, time.Hour) {
		http.Error(w, "Demasiadas reseñas seguidas. Intenta más tarde.", http.StatusTooManyRequests)
		return
	}
	parseForm(r)
	db := models.DB()
	var o models.Order
	if err := db.Preload("Items").Where("tenant_id = ? AND public_token = ?", t.ID, token).First(&o).Error; err != nil {
		s.NotFound(w, r)
		return
	}
	fail := func(code string) { http.Redirect(w, r, back+"?review="+code, http.StatusSeeOther) }
	if pd.Cfg.Reviews.Off || o.Status != models.OrderDelivered {
		fail("closed")
		return
	}
	prod := r.FormValue("producto")
	inOrder := false
	for _, it := range o.Items {
		if it.ProductUUID == prod && prod != "" {
			inOrder = true
		}
	}
	rating, _ := strconv.Atoi(r.FormValue("calificacion"))
	if !inOrder || rating < 1 || rating > 5 {
		fail("missing")
		return
	}
	body := strings.TrimSpace(r.FormValue("comentario"))
	if utf8.RuneCountInString(body) > 1000 {
		body = string([]rune(body)[:1000])
	}
	author := strings.TrimSpace(r.FormValue("nombre"))
	if author == "" {
		author = defaultAuthor(o.CustomerName)
	}
	if utf8.RuneCountInString(author) > 60 {
		author = string([]rune(author)[:60])
	}
	rv := models.Review{TenantID: t.ID, ProductUUID: prod, OrderID: o.ID, Rating: rating, Body: body,
		AuthorName: author, Status: models.ReviewPending}
	if pd.Cfg.Reviews.AutoPublish {
		now := time.Now().UTC()
		rv.Status, rv.PublishedAt = models.ReviewPublished, &now
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&rv).Error; err != nil {
			return err
		}
		if rv.Status == models.ReviewPublished {
			if err := models.RecountRating(tx, t.ID, prod); err != nil {
				return err
			}
			models.BumpContentRev(tx, t.ID)
		}
		return nil
	})
	if err != nil {
		if models.IsUniqueViolation(err) {
			fail("duplicate")
			return
		}
		fail("error")
		return
	}
	if rv.Status == models.ReviewPublished {
		fail("published")
		return
	}
	fail("thanks")
}
