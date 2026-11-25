package admin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"

	"nestorpos_store/src/models"
)

// API para el panel de Nestor: usuarios del gestor administrados desde nfact
// (Tiendas › Usuarios). Los datos siguen viviendo aquí; nfact sólo los pide.
//
// Autenticación: cada petición va firmada con HMAC-SHA256. La llave es el SHA-256
// (hex) de la credencial de la instancia: la instancia tiene la credencial y nfact
// guarda exactamente ese hash, así que nadie más la conoce y no hay secreto nuevo
// que repartir. Lo firmado:
//
//	METHOD \n PATH \n X-Nfact-Ts \n X-Nfact-Nonce \n X-Nfact-Staff \n sha256hex(body)
//
// La hora vale ±60 s y cada nonce se acepta una sola vez (se recuerdan 2 min).
// Sin instancia activada (NfactKey vacía) todo responde 503.

const nfactSkew = 60 * time.Second

var nfactNonces sync.Map // nonce → vence (time.Time)

// NfactSignature — la firma que espera la instancia (la usa también nfact).
func NfactSignature(key, method, path, ts, nonce, staff string, body []byte) string {
	sum := sha256.Sum256(body)
	m := hmac.New(sha256.New, []byte(key))
	io.WriteString(m, method+"\n"+path+"\n"+ts+"\n"+nonce+"\n"+staff+"\n"+hex.EncodeToString(sum[:]))
	return hex.EncodeToString(m.Sum(nil))
}

// nfactAuth — verifica la firma; deja el cuerpo leído en r.Body de nuevo.
func (h *Handler) nfactAuth(next func(w http.ResponseWriter, r *http.Request, body []byte, staff string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		key := ""
		if h.NfactKey != nil {
			key = h.NfactKey()
		}
		if key == "" || models.InstanceTenant() == nil {
			nfactJSON(w, http.StatusServiceUnavailable, nil, "la tienda no está activada")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err != nil {
			nfactJSON(w, http.StatusBadRequest, nil, "cuerpo ilegible")
			return
		}
		ts, nonce, staff := r.Header.Get("X-Nfact-Ts"), r.Header.Get("X-Nfact-Nonce"), r.Header.Get("X-Nfact-Staff")
		sec, err := strconv.ParseInt(ts, 10, 64)
		if err != nil || len(nonce) < 16 || len(nonce) > 64 {
			nfactJSON(w, http.StatusUnauthorized, nil, "firma incompleta")
			return
		}
		if d := time.Since(time.Unix(sec, 0)); d > nfactSkew || d < -nfactSkew {
			nfactJSON(w, http.StatusUnauthorized, nil, "hora fuera de rango (revisa el reloj del servidor)")
			return
		}
		want := NfactSignature(key, r.Method, r.URL.Path, ts, nonce, staff, body)
		if !hmac.Equal([]byte(want), []byte(strings.ToLower(r.Header.Get("X-Nfact-Sig")))) {
			nfactJSON(w, http.StatusUnauthorized, nil, "firma inválida")
			return
		}
		now := time.Now()
		if _, dup := nfactNonces.LoadOrStore(nonce, now.Add(2*nfactSkew)); dup {
			nfactJSON(w, http.StatusUnauthorized, nil, "petición repetida")
			return
		}
		nfactNonces.Range(func(k, v any) bool {
			if now.After(v.(time.Time)) {
				nfactNonces.Delete(k)
			}
			return true
		})
		if s, err := url.QueryUnescape(staff); err == nil { // nfact lo manda codificado
			staff = s
		}
		next(w, r, body, staff)
	}
}

func nfactJSON(w http.ResponseWriter, code int, data any, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": code < 300, "message": msg, "data": data})
}

type nfactUser struct {
	ID          uint       `json:"id"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	Role        string     `json:"role"`
	RoleLabel   string     `json:"role_label"`
	Active      bool       `json:"active"`
	LastLoginAt *time.Time `json:"last_login_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func toNfactUser(u models.AdminUser) nfactUser {
	return nfactUser{ID: u.ID, Name: u.Name, Email: u.Email, Role: u.Role, RoleLabel: RoleLabel(u.Role),
		Active: u.Active, LastLoginAt: u.LastLoginAt, CreatedAt: u.CreatedAt}
}

func (h *Handler) nfactRoutes(a *mux.Router) {
	a.HandleFunc("/api/nfact/users", h.nfactAuth(h.nfactUsersList)).Methods("POST")
	a.HandleFunc("/api/nfact/users/create", h.nfactAuth(h.nfactUserCreate)).Methods("POST")
	a.HandleFunc("/api/nfact/users/{id:[0-9]+}/update", h.nfactAuth(h.nfactUserUpdate)).Methods("POST")
	a.HandleFunc("/api/nfact/users/{id:[0-9]+}/password", h.nfactAuth(h.nfactUserPassword)).Methods("POST")
	a.HandleFunc("/api/nfact/users/{id:[0-9]+}/delete", h.nfactAuth(h.nfactUserDelete)).Methods("POST")
}

func (h *Handler) nfactUsersList(w http.ResponseWriter, r *http.Request, _ []byte, _ string) {
	t := models.InstanceTenant()
	var users []models.AdminUser
	models.DB().Where("tenant_id = ? AND system = ?", t.ID, false).Order("role, name").Find(&users)
	out := make([]nfactUser, 0, len(users))
	for _, u := range users {
		out = append(out, toNfactUser(u))
	}
	roles := make([]map[string]string, 0, len(models.AdminRoles))
	for _, k := range models.AdminRoles {
		roles = append(roles, map[string]string{"key": k, "label": RoleLabel(k)})
	}
	nfactJSON(w, http.StatusOK, map[string]any{"users": out, "roles": roles}, "")
}

// genPassword — 14 caracteres sin los que se confunden al dictarlos.
func genPassword() string {
	const alph = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 14)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alph))))
		b[i] = alph[n.Int64()]
	}
	return string(b)
}

// passwordOrGenerated — la que mandaron, o una nueva que se devuelve UNA vez.
func passwordOrGenerated(p string) (plain, hash string, generated bool, err error) {
	if strings.TrimSpace(p) == "" {
		p, generated = genPassword(), true
	}
	hash, err = HashPassword(p)
	return p, hash, generated, err
}

func (h *Handler) nfactUserCreate(w http.ResponseWriter, r *http.Request, body []byte, staff string) {
	t := models.InstanceTenant()
	var req struct {
		Name, Email, Role, Password string
	}
	if json.Unmarshal(body, &req) != nil {
		nfactJSON(w, http.StatusBadRequest, nil, "cuerpo inválido")
		return
	}
	email := models.NormalizeEmail(req.Email)
	if strings.TrimSpace(req.Name) == "" || !validEmail(email) {
		nfactJSON(w, http.StatusBadRequest, nil, "Escribe nombre y un correo válido.")
		return
	}
	if !models.ValidAdminRole(req.Role) {
		nfactJSON(w, http.StatusBadRequest, nil, "Rol inválido.")
		return
	}
	if email == SupportEmail {
		nfactJSON(w, http.StatusBadRequest, nil, "Ese correo está reservado para Soporte Nestor.")
		return
	}
	plain, hash, gen, err := passwordOrGenerated(req.Password)
	if err != nil {
		nfactJSON(w, http.StatusBadRequest, nil, err.Error())
		return
	}
	u, err := CreateUser(t.ID, req.Name, email, hash, req.Role)
	if err != nil {
		nfactJSON(w, http.StatusConflict, nil, err.Error())
		return
	}
	log.Printf("[admin] usuario %s (%s) creado desde nfact por %s", email, req.Role, staff)
	out := map[string]any{"user": toNfactUser(*u)}
	if gen {
		out["password"] = plain
	}
	nfactJSON(w, http.StatusOK, out, "")
}

func nfactTarget(r *http.Request) (*models.AdminUser, error) {
	t := models.InstanceTenant()
	id, _ := strconv.Atoi(mux.Vars(r)["id"])
	var u models.AdminUser
	err := models.DB().Where("id = ? AND tenant_id = ? AND system = ?", id, t.ID, false).First(&u).Error
	return &u, err
}

func (h *Handler) nfactUserUpdate(w http.ResponseWriter, r *http.Request, body []byte, staff string) {
	u, err := nfactTarget(r)
	if err != nil {
		nfactJSON(w, http.StatusNotFound, nil, "El usuario ya no existe.")
		return
	}
	var req struct {
		Name   string `json:"name"`
		Role   string `json:"role"`
		Active bool   `json:"active"`
	}
	if json.Unmarshal(body, &req) != nil {
		nfactJSON(w, http.StatusBadRequest, nil, "cuerpo inválido")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || !models.ValidAdminRole(req.Role) {
		nfactJSON(w, http.StatusBadRequest, nil, "Nombre y rol son obligatorios.")
		return
	}
	if (req.Role != models.RoleSuperadmin || !req.Active) && dejaSinSuperadmin(u) {
		nfactJSON(w, http.StatusConflict, nil, "La tienda necesita al menos un superadministrador activo.")
		return
	}
	models.DB().Model(&models.AdminUser{}).Where("id = ?", u.ID).Updates(map[string]any{"name": name, "role": req.Role, "active": req.Active})
	if !req.Active {
		CloseUserSessions(u.ID, 0)
	}
	log.Printf("[admin] usuario %s editado desde nfact por %s (rol %s, activo %v)", u.Email, staff, req.Role, req.Active)
	u.Name, u.Role, u.Active = name, req.Role, req.Active
	nfactJSON(w, http.StatusOK, map[string]any{"user": toNfactUser(*u)}, "")
}

func (h *Handler) nfactUserPassword(w http.ResponseWriter, r *http.Request, body []byte, staff string) {
	u, err := nfactTarget(r)
	if err != nil {
		nfactJSON(w, http.StatusNotFound, nil, "El usuario ya no existe.")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	_ = json.Unmarshal(body, &req)
	plain, hash, gen, err := passwordOrGenerated(req.Password)
	if err != nil {
		nfactJSON(w, http.StatusBadRequest, nil, err.Error())
		return
	}
	models.DB().Model(&models.AdminUser{}).Where("id = ?", u.ID).Update("password_hash", hash)
	CloseUserSessions(u.ID, 0)
	log.Printf("[admin] contraseña de %s restablecida desde nfact por %s", u.Email, staff)
	out := map[string]any{}
	if gen {
		out["password"] = plain
	}
	nfactJSON(w, http.StatusOK, out, "")
}

func (h *Handler) nfactUserDelete(w http.ResponseWriter, r *http.Request, _ []byte, staff string) {
	u, err := nfactTarget(r)
	if err != nil {
		nfactJSON(w, http.StatusNotFound, nil, "El usuario ya no existe.")
		return
	}
	if dejaSinSuperadmin(u) {
		nfactJSON(w, http.StatusConflict, nil, "La tienda necesita al menos un superadministrador activo.")
		return
	}
	CloseUserSessions(u.ID, 0)
	if err := models.DB().Delete(&models.AdminUser{}, u.ID).Error; err != nil {
		nfactJSON(w, http.StatusInternalServerError, nil, "No se pudo eliminar.")
		return
	}
	log.Printf("[admin] usuario %s eliminado desde nfact por %s", u.Email, staff)
	nfactJSON(w, http.StatusOK, nil, "")
}
