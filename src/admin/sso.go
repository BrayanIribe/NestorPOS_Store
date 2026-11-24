package admin

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"nestorpos_store/src/httpx"
	"nestorpos_store/src/models"
)

// Entrada desde el panel de Nestor («Administrar tienda» en nfact /admin/tiendas).
//
// nfact emite un boleto de un solo uso que vence en un minuto y abre
// /admin/sso?t=<boleto> en el navegador del staff. La instancia lo canjea con SU
// credencial (POST /store-instance/v1/verificar-entrada): nfact lo consume en la
// misma escritura y responde quién lo pidió. Con eso se abre la sesión del usuario
// de sistema «Soporte Nestor» (superadmin, sin contraseña, fuera de Usuarios), así
// que el staff no necesita una cuenta en la tienda.

// SupportEmail — correo del usuario de sistema (único por tienda).
const SupportEmail = "soporte@nestor-pos.mx"

func (h *Handler) sso(w http.ResponseWriter, r *http.Request) {
	// El boleto viaja en la URL: que no se filtre por Referer a otro sitio.
	w.Header().Set("Referrer-Policy", "no-referrer")
	v := h.base(r, "Entrar", "")
	v.NoLayout = true
	fail := func(msg string) {
		v.Error = msg
		render(w, tLogin, v)
	}
	if v.Tenant == nil || h.VerifyEntry == nil {
		fail("La tienda todavía no está conectada con Nestor.")
		return
	}
	if !attempts.hit("sso:"+httpx.ClientIP(r), 20, 10*time.Minute) {
		fail(ErrTooMany.Error())
		return
	}
	ticket := strings.TrimSpace(r.URL.Query().Get("t"))
	if len(ticket) < 32 || len(ticket) > 128 {
		fail("La liga para entrar desde Nestor no es válida. Vuelve a pulsar «Administrar tienda» en el panel.")
		return
	}
	staffName, staffEmail, err := h.VerifyEntry(ticket)
	if err != nil {
		log.Printf("[admin] entrada desde nfact rechazada (%s): %v", httpx.ClientIP(r), err)
		fail("La liga para entrar desde Nestor ya se usó o venció (dura un minuto). Vuelve a pulsar «Administrar tienda» en el panel.")
		return
	}
	u, err := supportUser(v.Tenant.ID, staffName)
	if err != nil {
		log.Printf("[admin] usuario de soporte: %v", err)
		fail("No se pudo abrir la sesión de soporte.")
		return
	}
	if err := OpenSession(w, r, u); err != nil {
		fail("No se pudo abrir la sesión de soporte.")
		return
	}
	now := time.Now().UTC()
	models.DB().Model(&models.AdminUser{}).Where("id = ?", u.ID).Update("last_login_at", now)
	log.Printf("[admin] entrada desde el panel de Nestor: %s <%s> desde %s", staffName, staffEmail, httpx.ClientIP(r))
	redirect(w, r, "/admin?notice=sso")
}

// supportUser — el usuario de sistema de la tienda; se crea la primera vez. El
// nombre lleva a quién del staff entró por última vez (se ve en el gestor).
func supportUser(tenantID uint, staffName string) (*models.AdminUser, error) {
	name := "Soporte Nestor"
	if s := strings.TrimSpace(staffName); s != "" {
		if len(s) > 100 {
			s = s[:100]
		}
		name += " · " + s
	}
	db := models.DB()
	var u models.AdminUser
	err := db.Where("tenant_id = ? AND email = ?", tenantID, SupportEmail).First(&u).Error
	if err == nil {
		if !u.System {
			// Un comercio dio de alta ese correo a mano: no se toma su cuenta.
			return nil, errors.New(SupportEmail + " existe como usuario normal de la tienda")
		}
		db.Model(&models.AdminUser{}).Where("id = ?", u.ID).Updates(map[string]any{
			"name": name, "role": models.RoleSuperadmin, "active": true, "password_hash": ""})
		u.Name, u.Role, u.Active = name, models.RoleSuperadmin, true
		return &u, nil
	}
	u = models.AdminUser{TenantID: tenantID, Email: SupportEmail, Name: name, Role: models.RoleSuperadmin,
		Active: true, System: true}
	if err := db.Create(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}
