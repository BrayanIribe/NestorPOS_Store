package storecfg

import (
	"encoding/json"
	"strings"

	"nestorpos_store/src/models"
)

// businessGeneral: lo mínimo de SyncBusinessGeneral que la configuración usa para
// prellenar el contacto (se declara aquí para no importar el paquete ingest).
type businessGeneral struct {
	Name         string `json:"name"`
	BusinessLine string `json:"business_line"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	AddrStreet   string `json:"addr_street"`
	AddrNumber   string `json:"addr_number"`
	AddrColony   string `json:"addr_colony"`
	AddrZipCode  string `json:"addr_zip_code"`
	AddrCity     string `json:"addr_city"`
	AddrState    string `json:"addr_state"`
}

// DefaultTheme se usa cuando la tienda todavía no eligió plantilla.
const DefaultTheme = "mercado"

// ForTenant devuelve la configuración efectiva: el borrador si se pide (vista
// previa del editor) o la publicada. Si el comercio nunca publicó, salen los
// defaults armados con los datos que mandó el POS.
func ForTenant(t *models.Tenant, draft bool) *Config {
	raw := t.ConfigPublished
	if draft && strings.TrimSpace(t.ConfigDraft) != "" {
		raw = t.ConfigDraft
	}
	return Parse(raw, FallbackForTenant(t, ""))
}

// FallbackForTenant arma los defaults con el negocio del POS. theme vacío = default.
func FallbackForTenant(t *models.Tenant, theme string) *Config {
	var bg businessGeneral
	_ = json.Unmarshal([]byte(t.BusinessJSON), &bg)
	name := firstNonEmpty(t.Name, t.POSName, bg.Name)
	addr := strings.Join(nonEmpty(strings.TrimSpace(bg.AddrStreet+" "+bg.AddrNumber), bg.AddrColony, bg.AddrCity, bg.AddrState, bg.AddrZipCode), ", ")
	if theme == "" {
		theme = DefaultTheme
	}
	return Defaults(theme, name, bg.Phone, bg.Email, addr)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func nonEmpty(vals ...string) []string {
	var out []string
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}
