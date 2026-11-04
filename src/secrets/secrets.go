// Package secrets cifra los secretos por tienda (AES-256-GCM con STORE_SECRET_KEY).
//
// En Fact el token de MercadoPago Point vive en claro por licencia
// (CustomerLicense.MeliAccessToken); aquí no: el token de Checkout Pro mueve dinero
// en línea y una copia de la base no debe bastar para usarlo.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"nestorpos_store/src/config"
	"nestorpos_store/src/models"
)

const MercadoPagoToken = "mercadopago_access_token"

// AlgoliaKey — llave de búsqueda de la tienda (la entrega nfact; ver search).
const AlgoliaKey = "algolia_api_key"

func gcm() (cipher.AEAD, error) {
	block, err := aes.NewCipher(config.Get().SecretKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func Set(tenantID uint, name, value string) error {
	value = strings.TrimSpace(value)
	db := models.DB()
	if value == "" {
		return db.Where("tenant_id = ? AND name = ?", tenantID, name).Delete(&models.TenantSecret{}).Error
	}
	g, err := gcm()
	if err != nil {
		return err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	// El nombre del secreto y el tenant van como datos asociados: un cifrado copiado a
	// otra fila no se descifra.
	ad := []byte(fmt.Sprintf("%s:%d", name, tenantID))
	ct := g.Seal(nonce, nonce, []byte(value), ad)
	row := models.TenantSecret{}
	found := db.Where("tenant_id = ? AND name = ?", tenantID, name).First(&row).Error == nil
	row.TenantID, row.Name, row.Cipher, row.UpdatedAt = tenantID, name, base64.StdEncoding.EncodeToString(ct), time.Now().UTC()
	if found {
		return db.Save(&row).Error
	}
	return db.Create(&row).Error
}

func Get(tenantID uint, name string) (string, error) {
	var row models.TenantSecret
	if err := models.DB().Where("tenant_id = ? AND name = ?", tenantID, name).First(&row).Error; err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(row.Cipher)
	if err != nil {
		return "", err
	}
	g, err := gcm()
	if err != nil {
		return "", err
	}
	if len(raw) < g.NonceSize() {
		return "", errors.New("secreto corrupto")
	}
	ad := []byte(fmt.Sprintf("%s:%d", name, tenantID))
	pt, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], ad)
	if err != nil {
		return "", errors.New("no se pudo descifrar (¿cambió STORE_SECRET_KEY?)")
	}
	return string(pt), nil
}

func Has(tenantID uint, name string) bool {
	var n int64
	models.DB().Model(&models.TenantSecret{}).Where("tenant_id = ? AND name = ?", tenantID, name).Count(&n)
	return n > 0
}
