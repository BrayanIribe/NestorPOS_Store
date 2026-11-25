package admin

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"gorm.io/gorm"

	"nestorpos_store/src/httpx"
	"nestorpos_store/src/media"
	"nestorpos_store/src/models"
	"nestorpos_store/src/theme"
	"nestorpos_store/src/web"
)

//go:embed templates/*.html
var files embed.FS

var funcs = template.FuncMap{
	"roleLabel":  RoleLabel,
	"can":        Can,
	"add":        func(a, b int) int { return a + b },
	"icon":       theme.Icon,
	"slideCSS":   theme.SlideCSS,
	"slideClass": theme.SlideClass,
	"slideIcon":  theme.SlideIcon,
	"v":          web.Version, // versión de los estáticos: la caché del navegador se renueva en cada publicación
	"dict": func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[fmt.Sprint(kv[i])] = kv[i+1]
		}
		return m
	},
	"hasPrefix": strings.HasPrefix,
	"fecha": func(t *time.Time) string {
		if t == nil {
			return "nunca"
		}
		return t.Local().Format("02/01/2006 15:04")
	},
}

// page — layout + la página. extra: plantillas de las que toma bloques (la
// página se parsea AL FINAL para que su "content" sea el que manda).
func page(name string, extra ...string) *template.Template {
	pats := []string{"templates/layout.html"}
	for _, e := range extra {
		pats = append(pats, "templates/"+e+".html")
	}
	pats = append(pats, "templates/"+name+".html")
	return template.Must(template.New("").Funcs(funcs).ParseFS(files, pats...))
}

var (
	tLogin     = page("entrar")
	tRecuperar = page("recuperar")
	tInicio    = page("inicio")
	tUsuarios  = page("usuarios")
	tCuenta    = page("cuenta")
	tPronto    = page("pronto")

	tCatalogo      = page("catalogo")
	tProducto      = page("producto")
	tDepartamentos = page("departamentos", "catalogo")
	tConectores    = page("conectores")
	tOfertas       = page("ofertas", "catalogo")
	tOferta        = page("oferta", "catalogo")
	tImportar      = page("importar", "catalogo")
	tPedidos       = page("pedidos")
	tResenas       = page("resenas", "catalogo")
	tApariencia    = page("apariencia")
	tCarrusel      = page("carrusel", "apariencia")
	tCarruselAjust = page("carrusel_ajustes", "apariencia")
	tTiendaGeneral = page("tienda_general", "tienda")
	tTiendaEntrega = page("tienda_entrega", "tienda")
	tTiendaPagos   = page("tienda_pagos")
	tTiendaPaginas = page("tienda_paginas", "tienda")
	tTiendaSEO     = page("tienda_seo", "tienda")
	tTiendaAvisos  = page("tienda_avisos", "tienda")
	tPedido        = page("pedido")
)

// Handler — el gestor. VerifyAccess pregunta a nfact por un código de acceso
// (nil si la instancia no está activada); PublicURL arma la liga de la tienda.
type Handler struct {
	VerifyAccess func(code string) error
	// VerifyEntry canjea en nfact un boleto de «Administrar tienda» (panel de
	// Nestor) y devuelve quién del staff lo pidió.
	VerifyEntry func(ticket string) (staffName, staffEmail string, err error)
	// NfactKey — llave con la que nfact firma sus peticiones a la API del panel
	// (SHA-256 hex de la credencial de la instancia; "" sin activar).
	NfactKey   func() string
	PublicURL  func(t *models.Tenant) string
	Media      *media.Store // fotos de productos
	Invalidate func()       // olvida la caché del sitio tras un cambio
	Themes     *theme.Registry
	SMSBalance func() (int, error) // saldo de SMS del cliente en nfact (-1 = sin paquete)
}

// avisos — mensajes de una sola vez tras una redirección (?notice=clave).
var avisos = map[string]string{
	"welcome":       "Tu cuenta quedó lista. Bienvenido a tu tienda.",
	"saved":         "Cambios guardados.",
	"created":       "Usuario creado. Compártele su correo y su contraseña.",
	"password":      "Contraseña actualizada.",
	"deleted":       "Usuario eliminado.",
	"recovered":     "Contraseña restablecida. Ya estás dentro.",
	"sso":           "Entraste desde el panel de Nestor como Soporte Nestor.",
	"no_access":     "Tu usuario no tiene acceso a esa sección.",
	"session_ended": "Tu sesión terminó. Vuelve a entrar.",
	"archived":      "Producto archivado: ya no aparece en la tienda.",
	"photos":        "Fotos agregadas.",
}

type view struct {
	Title     string
	Section   string
	Tenant    *models.Tenant
	StoreURL  string
	User      *models.AdminUser
	CSRF      string
	Aviso     string
	Error     string
	Form      url.Values
	Data      map[string]any
	NoLayout  bool
	SinAdmins bool
}

func (h *Handler) base(r *http.Request, title, section string) *view {
	v := &view{Title: title, Section: section, Tenant: models.InstanceTenant(), Form: url.Values{}, Data: map[string]any{}}
	if v.Tenant != nil && h.PublicURL != nil {
		v.StoreURL = h.PublicURL(v.Tenant)
	}
	if c := FromContext(r.Context()); c != nil {
		v.User, v.CSRF = c.User, c.Session.CSRF
	}
	if k := r.URL.Query().Get("notice"); k != "" {
		v.Aviso = avisos[k]
	}
	return v
}

func render(w http.ResponseWriter, t *template.Template, v *view) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("X-Frame-Options", "DENY")
	if err := t.ExecuteTemplate(w, "layout", v); err != nil {
		log.Printf("[admin] plantilla: %v", err)
	}
}

func redirect(w http.ResponseWriter, r *http.Request, to string) {
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// Routes monta /admin/*.
func (h *Handler) Routes(r *mux.Router) {
	a := r.PathPrefix("/admin").Subrouter()
	a.HandleFunc("/login", h.loginPage).Methods("GET")
	a.HandleFunc("/login", h.loginPost).Methods("POST")
	a.HandleFunc("/logout", h.need("", h.logout)).Methods("POST")
	a.HandleFunc("/forgot-password", h.recoverPage).Methods("GET")
	a.HandleFunc("/forgot-password", h.recoverPost).Methods("POST")
	a.HandleFunc("/sso", h.sso).Methods("GET")
	h.nfactRoutes(a)

	a.HandleFunc("", h.need(SecInicio, h.inicio)).Methods("GET")
	a.HandleFunc("/", h.need(SecInicio, h.inicio)).Methods("GET")
	a.HandleFunc("/account", h.need("", h.cuenta)).Methods("GET")
	a.HandleFunc("/account", h.need("", h.cuentaPost)).Methods("POST")

	a.HandleFunc("/users", h.need(SecUsuarios, h.usuarios)).Methods("GET")
	a.HandleFunc("/users", h.need(SecUsuarios, h.usuarioCrear)).Methods("POST")
	a.HandleFunc("/users/{id:[0-9]+}", h.need(SecUsuarios, h.usuarioEditar)).Methods("POST")
	a.HandleFunc("/users/{id:[0-9]+}/password", h.need(SecUsuarios, h.usuarioContrasena)).Methods("POST")
	a.HandleFunc("/users/{id:[0-9]+}/delete", h.need(SecUsuarios, h.usuarioBorrar)).Methods("POST")

	a.HandleFunc("/connectors", h.need(SecConectores, h.conectores)).Methods("GET")
	a.HandleFunc("/connectors", h.need(SecConectores, h.conectoresPost)).Methods("POST")
	a.HandleFunc("/catalog", h.need(SecCatalogo, h.catalogo)).Methods("GET")
	a.HandleFunc("/catalog/new", h.need(SecCatalogo, h.productoNuevo)).Methods("GET")
	a.HandleFunc("/catalog/new", h.need(SecCatalogo, h.productoGuardar)).Methods("POST")
	a.HandleFunc("/catalog/import", h.need(SecCatalogo, h.importar)).Methods("GET")
	a.HandleFunc("/catalog/import", h.need(SecCatalogo, h.importarSubir)).Methods("POST")
	a.HandleFunc("/catalog/import/apply", h.need(SecCatalogo, h.importarAplicar)).Methods("POST")
	a.HandleFunc("/catalog/import/{file:(?:template|catalog)\\.(?:csv|xlsx)}", h.need(SecCatalogo, h.importarDescargar)).Methods("GET")
	a.HandleFunc("/catalog/reviews", h.need(SecCatalogo, h.resenas)).Methods("GET")
	a.HandleFunc("/catalog/reviews", h.need(SecCatalogo, h.resenasPost)).Methods("POST")
	a.HandleFunc("/catalog/offers", h.need(SecCatalogo, h.ofertas)).Methods("GET")
	a.HandleFunc("/catalog/offers/new", h.need(SecCatalogo, h.ofertaNueva)).Methods("GET")
	a.HandleFunc("/catalog/offers/new", h.need(SecCatalogo, h.ofertaGuardar)).Methods("POST")
	a.HandleFunc("/catalog/offers/{id:[0-9]+}", h.need(SecCatalogo, h.ofertaVer)).Methods("GET")
	a.HandleFunc("/catalog/offers/{id:[0-9]+}", h.need(SecCatalogo, h.ofertaGuardar)).Methods("POST")
	a.HandleFunc("/catalog/departments", h.need(SecCatalogo, h.departamentos)).Methods("GET")
	a.HandleFunc("/catalog/departments", h.need(SecCatalogo, h.departamentosPost)).Methods("POST")
	a.HandleFunc("/catalog/{id:[0-9]+}", h.need(SecCatalogo, h.productoEditar)).Methods("GET")
	a.HandleFunc("/catalog/{id:[0-9]+}", h.need(SecCatalogo, h.productoGuardar)).Methods("POST")
	a.HandleFunc("/catalog/{id:[0-9]+}/archive", h.need(SecCatalogo, h.productoArchivar)).Methods("POST")
	a.HandleFunc("/catalog/{id:[0-9]+}/publish", h.need(SecCatalogo, h.productoPublicar)).Methods("POST")
	a.HandleFunc("/catalog/{id:[0-9]+}/photos", h.need(SecCatalogo, h.fotosSubir)).Methods("POST")
	a.HandleFunc("/catalog/{id:[0-9]+}/photos/{foto:[0-9]+}", h.need(SecCatalogo, h.fotoAccion)).Methods("POST")

	a.HandleFunc("/orders", h.need(SecPedidos, h.pedidos)).Methods("GET")
	a.HandleFunc("/orders/{id:[0-9]+}", h.need(SecPedidos, h.pedidoVer)).Methods("GET")
	a.HandleFunc("/orders/{id:[0-9]+}", h.need(SecPedidos, h.pedidoAccion)).Methods("POST")

	a.HandleFunc("/appearance", h.need(SecApariencia, h.apariencia)).Methods("GET")
	a.HandleFunc("/appearance", h.need(SecApariencia, h.aparienciaPost)).Methods("POST")
	a.HandleFunc("/appearance/carousel", h.need(SecApariencia, h.carrusel)).Methods("GET")
	a.HandleFunc("/appearance/carousel", h.need(SecApariencia, h.carruselPost)).Methods("POST")
	a.HandleFunc("/appearance/carousel/settings", h.need(SecApariencia, h.carruselAjustes)).Methods("GET")
	a.HandleFunc("/appearance/carousel/settings", h.need(SecApariencia, h.carruselPost)).Methods("POST")

	h.routesTienda(a)
	h.routesEditor(a)
}

// need — exige sesión (y la sección, si se indica). Los POST además exigen CSRF.
func (h *Handler) need(section string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cur := load(r)
		if cur == nil {
			to := "/admin/login"
			if r.Method == http.MethodGet && r.URL.Path != "/admin" && r.URL.Path != "/admin/" {
				to += "?next=" + url.QueryEscape(r.URL.Path)
			}
			redirect(w, r, to)
			return
		}
		if section != "" && !Can(cur.User.Role, section) {
			redirect(w, r, "/admin?notice=no_access")
			return
		}
		if r.Method == http.MethodPost {
			// Multipart (fotos): ParseForm NO lee ese cuerpo, y luego PostFormValue
			// tampoco (ya hay PostForm): el _csrf llegaría vacío. Se parsea completo.
			var err error
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				r.Body = http.MaxBytesReader(w, r.Body, maxPhotos*maxPhotoBytes+(1<<20))
				err = r.ParseMultipartForm(32 << 20)
			} else {
				err = r.ParseForm()
			}
			if err != nil || !checkCSRF(r, cur) {
				http.Error(w, "Formulario vencido: recarga la página e inténtalo de nuevo.", http.StatusForbidden)
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, cur)))
	}
}

// ── Entrar / salir ───────────────────────────────────────────────────────────

func (h *Handler) loginPage(w http.ResponseWriter, r *http.Request) {
	if load(r) != nil {
		redirect(w, r, "/admin")
		return
	}
	v := h.base(r, "Entrar", "")
	v.NoLayout = true
	if v.Tenant != nil {
		v.SinAdmins = models.CountSuperadmins(v.Tenant.ID) == 0
	}
	v.Form.Set("next", r.URL.Query().Get("next"))
	render(w, tLogin, v)
}

// volverSeguro — sólo rutas internas del gestor (nunca a otro sitio).
func volverSeguro(p string) string {
	if strings.HasPrefix(p, "/admin") && !strings.HasPrefix(p, "//") && !strings.Contains(p, "://") {
		return p
	}
	return "/admin"
}

func (h *Handler) loginPost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	v := h.base(r, "Entrar", "")
	v.NoLayout = true
	v.Form = r.PostForm
	if v.Tenant == nil {
		v.Error = "La tienda todavía no está instalada."
		render(w, tLogin, v)
		return
	}
	if _, err := Login(w, r, v.Tenant.ID, r.PostFormValue("email"), r.PostFormValue("password")); err != nil {
		v.Error = err.Error()
		if !errors.Is(err, ErrBadLogin) && !errors.Is(err, ErrTooMany) {
			v.Error = "No se pudo iniciar sesión."
			log.Printf("[admin] login: %v", err)
		}
		v.SinAdmins = models.CountSuperadmins(v.Tenant.ID) == 0
		render(w, tLogin, v)
		return
	}
	redirect(w, r, volverSeguro(r.PostFormValue("next")))
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	Logout(w, r)
	redirect(w, r, "/admin/login")
}

// ── Recuperar / crear superadmin con código de acceso ────────────────────────

func (h *Handler) recoverPage(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Recuperar acceso", "")
	v.NoLayout = true
	if v.Tenant != nil {
		v.SinAdmins = models.CountSuperadmins(v.Tenant.ID) == 0
	}
	render(w, tRecuperar, v)
}

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && strings.Contains(s, ".")
}

func (h *Handler) recoverPost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	v := h.base(r, "Recuperar acceso", "")
	v.NoLayout = true
	v.Form = r.PostForm
	fail := func(msg string) {
		v.Error = msg
		render(w, tRecuperar, v)
	}
	if v.Tenant == nil || h.VerifyAccess == nil {
		fail("La tienda todavía no está conectada con Nestor.")
		return
	}
	v.SinAdmins = models.CountSuperadmins(v.Tenant.ID) == 0
	if !attempts.hit("rec:"+httpx.ClientIP(r), 10, 10*time.Minute) {
		fail(ErrTooMany.Error())
		return
	}
	// Confusión frecuente: aquí va el código de ACCESO (NSA-…), no el de
	// instalación (NST-…). Se avisa sin ir a nfact.
	codigo := strings.ToUpper(strings.TrimSpace(r.PostFormValue("codigo")))
	if strings.HasPrefix(codigo, "NST") {
		fail("Ese es el código de instalación (NST-…), que ya se usó al conectar la tienda. Aquí va el código de ACCESO (NSA-…): pídelo en el panel de Nestor, en Tiendas en línea, botón «Código de acceso».")
		return
	}
	if !strings.HasPrefix(codigo, "NSA") {
		fail("El código de acceso tiene la forma NSA-XXXX-XXXX.")
		return
	}
	email := models.NormalizeEmail(r.PostFormValue("email"))
	name := strings.TrimSpace(r.PostFormValue("nombre"))
	pass, pass2 := r.PostFormValue("password"), r.PostFormValue("password2")
	if !validEmail(email) {
		fail("Escribe un correo válido.")
		return
	}
	if pass != pass2 {
		fail("Las contraseñas no coinciden.")
		return
	}
	hash, err := HashPassword(pass)
	if err != nil {
		fail(err.Error())
		return
	}
	db := models.DB()
	var target models.AdminUser
	if v.SinAdmins {
		if name == "" {
			fail("Escribe tu nombre.")
			return
		}
	} else if db.Where("tenant_id = ? AND email = ? AND role = ? AND system = ?", v.Tenant.ID, email, models.RoleSuperadmin, false).First(&target).Error != nil {
		// Antes de gastar el código: si el correo no es de un superadmin no se
		// consume (y no se dice si el correo existe con otro rol).
		fail("Ese correo no corresponde a un superadministrador de esta tienda. Los demás usuarios los restablece el superadministrador.")
		return
	}
	// Todo lo local es válido: ahora sí se canjea el código (nfact lo consume).
	if err := h.VerifyAccess(r.PostFormValue("codigo")); err != nil {
		log.Printf("[admin] código de acceso rechazado: %v", err)
		fail("El código no es válido, ya se usó o venció. Pide otro a Nestor.")
		return
	}
	if v.SinAdmins {
		u, err := CreateUser(v.Tenant.ID, name, email, hash, models.RoleSuperadmin)
		if err != nil {
			fail("No se pudo crear la cuenta: " + err.Error())
			return
		}
		log.Printf("[admin] superadmin %s creado con código de acceso desde %s", email, httpx.ClientIP(r))
		_ = OpenSession(w, r, u)
		redirect(w, r, "/admin?notice=welcome")
		return
	}
	db.Model(&models.AdminUser{}).Where("id = ?", target.ID).Updates(map[string]any{"password_hash": hash, "active": true})
	CloseUserSessions(target.ID, 0)
	log.Printf("[admin] contraseña de %s restablecida con código de acceso desde %s", email, httpx.ClientIP(r))
	_ = OpenSession(w, r, &target)
	redirect(w, r, "/admin?notice=recovered")
}

// CreateUser — alta con el hash ya calculado.
func CreateUser(tenantID uint, name, email, hash, role string) (*models.AdminUser, error) {
	u := models.AdminUser{TenantID: tenantID, Name: strings.TrimSpace(name), Email: models.NormalizeEmail(email),
		PasswordHash: hash, Role: role, Active: true}
	if err := models.DB().Create(&u).Error; err != nil {
		if models.IsUniqueViolation(err) {
			return nil, errors.New("ya existe un usuario con ese correo")
		}
		return nil, err
	}
	return &u, nil
}

// ── Inicio ───────────────────────────────────────────────────────────────────

func (h *Handler) inicio(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Inicio", SecInicio)
	if v.Tenant != nil {
		db := models.DB()
		var productos, publicados, pedidos int64
		db.Model(&models.Product{}).Where("tenant_id = ? AND deleted = ?", v.Tenant.ID, false).Count(&productos)
		db.Model(&models.Product{}).Where("tenant_id = ? AND deleted = ? AND is_hidden = ?", v.Tenant.ID, false, false).Count(&publicados)
		db.Model(&models.Order{}).Where("tenant_id = ?", v.Tenant.ID).Count(&pedidos)
		v.Data["productos"], v.Data["publicados"], v.Data["pedidos"] = productos, publicados, pedidos
		if t := v.Tenant; t.SearchIndex != "" {
			var hoy, mes int64
			now := time.Now().In(h.loc())
			db.Model(&models.SearchUsage{}).Where("tenant_id = ? AND day = ?", t.ID, now.Format("2006-01-02")).Select("COALESCE(SUM(queries),0)").Scan(&hoy)
			db.Model(&models.SearchUsage{}).Where("tenant_id = ? AND day >= ?", t.ID, now.Format("2006-01")+"-01").Select("COALESCE(SUM(queries),0)").Scan(&mes)
			bs := map[string]any{"registros": t.SearchRecords, "error": t.SearchError, "hoy": hoy, "mes": mes, "listo": t.SearchFullAt != nil}
			if t.SearchSyncedAt != nil {
				bs["sync"] = t.SearchSyncedAt.In(h.loc()).Format("02/01 15:04")
			}
			v.Data["busqueda"] = bs
		}
	}
	render(w, tInicio, v)
}

// ── Mi cuenta ────────────────────────────────────────────────────────────────

func (h *Handler) cuenta(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Mi cuenta", "")
	v.Form.Set("nombre", v.User.Name)
	render(w, tCuenta, v)
}

func (h *Handler) cuentaPost(w http.ResponseWriter, r *http.Request) {
	cur := FromContext(r.Context())
	v := h.base(r, "Mi cuenta", "")
	v.Form = r.PostForm
	name := strings.TrimSpace(r.PostFormValue("nombre"))
	if name == "" {
		v.Error = "Escribe tu nombre."
		render(w, tCuenta, v)
		return
	}
	upd := map[string]any{"name": name}
	if cur.User.System {
		v.Error = "La cuenta de Soporte Nestor no se edita: entra siempre desde el panel de Nestor."
		render(w, tCuenta, v)
		return
	}
	if nueva := r.PostFormValue("password"); nueva != "" {
		if bcryptCompare(cur.User.PasswordHash, r.PostFormValue("actual")) != nil {
			v.Error = "Tu contraseña actual no es correcta."
			render(w, tCuenta, v)
			return
		}
		if nueva != r.PostFormValue("password2") {
			v.Error = "Las contraseñas nuevas no coinciden."
			render(w, tCuenta, v)
			return
		}
		hash, err := HashPassword(nueva)
		if err != nil {
			v.Error = err.Error()
			render(w, tCuenta, v)
			return
		}
		upd["password_hash"] = hash
		CloseUserSessions(cur.User.ID, cur.Session.ID) // las otras sesiones se cierran
	}
	models.DB().Model(&models.AdminUser{}).Where("id = ?", cur.User.ID).Updates(upd)
	redirect(w, r, "/admin/account?notice=saved")
}

// ── Usuarios (superadmin) ────────────────────────────────────────────────────

func (h *Handler) usuarios(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Usuarios", SecUsuarios)
	h.renderUsuarios(w, v)
}

func (h *Handler) renderUsuarios(w http.ResponseWriter, v *view) {
	var users []models.AdminUser
	models.DB().Where("tenant_id = ? AND system = ?", v.Tenant.ID, false).Order("role, name").Find(&users)
	v.Data["usuarios"] = users
	v.Data["roles"] = models.AdminRoles
	render(w, tUsuarios, v)
}

func (h *Handler) usuarioCrear(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Usuarios", SecUsuarios)
	v.Form = r.PostForm
	fail := func(msg string) { v.Error = msg; h.renderUsuarios(w, v) }
	name := strings.TrimSpace(r.PostFormValue("nombre"))
	email := models.NormalizeEmail(r.PostFormValue("email"))
	role := r.PostFormValue("rol")
	if name == "" || !validEmail(email) {
		fail("Escribe nombre y un correo válido.")
		return
	}
	if !models.ValidAdminRole(role) {
		fail("Rol inválido.")
		return
	}
	hash, err := HashPassword(r.PostFormValue("password"))
	if err != nil {
		fail(err.Error())
		return
	}
	if _, err := CreateUser(v.Tenant.ID, name, email, hash, role); err != nil {
		fail(err.Error())
		return
	}
	redirect(w, r, "/admin/users?notice=created")
}

// target — el usuario {id} de ESTA tienda.
func (h *Handler) target(r *http.Request, tenantID uint) (*models.AdminUser, error) {
	id, _ := strconv.Atoi(mux.Vars(r)["id"])
	var u models.AdminUser
	err := models.DB().Where("id = ? AND tenant_id = ? AND system = ?", id, tenantID, false).First(&u).Error
	return &u, err
}

// dejaSinSuperadmin — ¿quitarle el rol o desactivar a u deja la tienda sin
// superadmin activo?
func dejaSinSuperadmin(u *models.AdminUser) bool {
	return u.Role == models.RoleSuperadmin && u.Active && models.CountSuperadmins(u.TenantID) <= 1
}

func (h *Handler) usuarioEditar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Usuarios", SecUsuarios)
	u, err := h.target(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("nombre"))
	role := r.PostFormValue("rol")
	active := r.PostFormValue("activo") == "1"
	if name == "" || !models.ValidAdminRole(role) {
		v.Error = "Nombre y rol son obligatorios."
		h.renderUsuarios(w, v)
		return
	}
	if (role != models.RoleSuperadmin || !active) && dejaSinSuperadmin(u) {
		v.Error = "La tienda necesita al menos un superadministrador activo."
		h.renderUsuarios(w, v)
		return
	}
	models.DB().Model(&models.AdminUser{}).Where("id = ?", u.ID).Updates(map[string]any{"name": name, "role": role, "active": active})
	if !active {
		CloseUserSessions(u.ID, 0)
	}
	redirect(w, r, "/admin/users?notice=saved")
}

func (h *Handler) usuarioContrasena(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Usuarios", SecUsuarios)
	u, err := h.target(r, v.Tenant.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	hash, err := HashPassword(r.PostFormValue("password"))
	if err != nil {
		v.Error = err.Error()
		h.renderUsuarios(w, v)
		return
	}
	models.DB().Model(&models.AdminUser{}).Where("id = ?", u.ID).Update("password_hash", hash)
	cur := FromContext(r.Context())
	except := uint(0)
	if u.ID == cur.User.ID {
		except = cur.Session.ID
	}
	CloseUserSessions(u.ID, except)
	redirect(w, r, "/admin/users?notice=password")
}

func (h *Handler) usuarioBorrar(w http.ResponseWriter, r *http.Request) {
	v := h.base(r, "Usuarios", SecUsuarios)
	u, err := h.target(r, v.Tenant.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		http.NotFound(w, r)
		return
	}
	if u.ID == FromContext(r.Context()).User.ID {
		v.Error = "No puedes eliminar tu propio usuario."
		h.renderUsuarios(w, v)
		return
	}
	if dejaSinSuperadmin(u) {
		v.Error = "La tienda necesita al menos un superadministrador activo."
		h.renderUsuarios(w, v)
		return
	}
	CloseUserSessions(u.ID, 0)
	models.DB().Delete(&models.AdminUser{}, u.ID)
	redirect(w, r, "/admin/users?notice=deleted")
}
