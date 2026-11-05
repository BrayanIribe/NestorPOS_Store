// Package editor: el editor visual de la tienda.
//
// Un solo editor, hospedado por el servicio de tiendas y abierto DESDE el POS (o
// desde el panel de Fact) con una liga de un solo uso. Vive aquí y no en el
// Frontend del POS a propósito: el editor evoluciona con la tienda en la nube, sin
// esperar a que cientos de instalaciones on-premise se actualicen.
package editor

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"

	"nestorpos_store/src/models"
)

const (
	cookieName = "nc_ed"
	linkTTL    = 15 * time.Minute
	sessionTTL = 12 * time.Hour
)

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// MintLink crea la liga de un solo uso. La llama la API interna (Fact) o el CLI de
// desarrollo; nunca un endpoint público.
func MintLink(tenantID uint, createdBy string) (token string, exp time.Time, err error) {
	token = newToken()
	exp = time.Now().UTC().Add(linkTTL)
	err = models.DB().Create(&models.EditorSession{TenantID: tenantID, TokenHash: hashToken(token), Kind: "link",
		CreatedBy: createdBy, ExpiresAt: exp}).Error
	return token, exp, err
}

// exchange canjea la liga por una sesión de cookie. La liga deja de servir al usarse
// (alguien que la vea en el historial o en un log ya no entra).
func exchange(tenantID uint, linkToken string) (string, error) {
	db := models.DB()
	var s models.EditorSession
	now := time.Now().UTC()
	if err := db.Where("token_hash = ? AND kind = ? AND tenant_id = ? AND used_at IS NULL AND expires_at > ?",
		hashToken(linkToken), "link", tenantID, now).First(&s).Error; err != nil {
		return "", err
	}
	res := db.Model(&models.EditorSession{}).Where("id = ? AND used_at IS NULL", s.ID).Update("used_at", now)
	if res.RowsAffected != 1 {
		return "", http.ErrNoCookie
	}
	cookieTok := newToken()
	err := db.Create(&models.EditorSession{TenantID: tenantID, TokenHash: hashToken(cookieTok), Kind: "cookie",
		CreatedBy: s.CreatedBy, ExpiresAt: now.Add(sessionTTL)}).Error
	return cookieTok, err
}

// Check valida la sesión de cookie para la tienda (también la usa la vista previa).
func Check(r *http.Request, t *models.Tenant) bool {
	if t == nil {
		return false
	}
	c, err := r.Cookie(cookieName)
	if err != nil || len(c.Value) < 32 {
		return false
	}
	var n int64
	models.DB().Model(&models.EditorSession{}).
		Where("token_hash = ? AND kind = ? AND tenant_id = ? AND expires_at > ?", hashToken(c.Value), "cookie", t.ID, time.Now().UTC()).
		Count(&n)
	return n == 1
}

// PurgeExpired limpia sesiones vencidas.
func PurgeExpired() {
	models.DB().Where("expires_at < ?", time.Now().UTC().Add(-24*time.Hour)).Delete(&models.EditorSession{})
}

// OpenCookie abre una sesión de cookie del editor para la tienda (la usa el gestor
// al abrir el editor visual: con ella la vista previa en el iframe muestra el
// borrador).
func OpenCookie(w http.ResponseWriter, tenantID uint, createdBy string, secure bool) error {
	tok := newToken()
	if err := models.DB().Create(&models.EditorSession{TenantID: tenantID, TokenHash: hashToken(tok), Kind: "cookie",
		CreatedBy: createdBy, ExpiresAt: time.Now().UTC().Add(sessionTTL)}).Error; err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: secure, MaxAge: int(sessionTTL.Seconds())})
	return nil
}

// VistaTTL: lo que dura una liga de vista previa del borrador.
const VistaTTL = 7 * 24 * time.Hour

// MintVista crea una liga de vista previa del borrador (sólo lectura).
func MintVista(tenantID uint, createdBy string) (token string, exp time.Time, err error) {
	token, exp = newToken(), time.Now().UTC().Add(VistaTTL)
	err = models.DB().Create(&models.EditorSession{TenantID: tenantID, TokenHash: hashToken(token), Kind: "vista",
		CreatedBy: createdBy, ExpiresAt: exp}).Error
	return token, exp, err
}

// ValidVista: ¿el token es una liga de vista previa vigente de esta tienda?
func ValidVista(token string, t *models.Tenant) bool {
	if t == nil || len(token) < 32 {
		return false
	}
	var n int64
	models.DB().Model(&models.EditorSession{}).
		Where("token_hash = ? AND kind = ? AND tenant_id = ? AND expires_at > ?", hashToken(token), "vista", t.ID, time.Now().UTC()).
		Count(&n)
	return n == 1
}
