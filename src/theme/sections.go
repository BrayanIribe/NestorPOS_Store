package theme

// Field: un ajuste de sección. El editor genera el formulario a partir de esto, así
// que agregar un ajuste es tocar una tabla, no la interfaz.
type Field struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Type    string   `json:"type"` // text | textarea | number | toggle | select | department | departments
	Options []Option `json:"options,omitempty"`
	Default any      `json:"default,omitempty"`
	Help    string   `json:"help,omitempty"`
}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type SectionType struct {
	Type        string  `json:"type"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Icon        string  `json:"icon"`
	Content     string  `json:"content,omitempty"` // de dónde sale el contenido (para orientar al comercio)
	Fields      []Field `json:"fields"`
}

var sourceOptions = []Option{
	{"featured", "Destacados (rotan cada día)"},
	{"best_sellers", "Más vendidos"},
	{"offers", "Ofertas vigentes del POS"},
	{"new", "Novedades"},
	{"department", "De un departamento"},
}

// SectionTypes: la biblioteca de secciones (común a todas las plantillas).
var SectionTypes = []SectionType{
	{Type: "hero", Name: "Banner principal", Icon: "star", Content: "Contenido › Banners principales",
		Description: "Carrusel de banners. «Dividido» agrega dos banners laterales, como en las superpapelerías.",
		Fields: []Field{
			{Key: "layout", Label: "Acomodo", Type: "select", Default: "full", Options: []Option{{"full", "Ancho completo"}, {"split", "Dividido (principal + 2 laterales)"}, {"boxed", "En caja"}}},
			{Key: "height", Label: "Alto", Type: "select", Default: "md", Options: []Option{{"sm", "Bajo"}, {"md", "Medio"}, {"lg", "Alto"}}},
			{Key: "autoplay", Label: "Cambiar cada (segundos, 0 = no)", Type: "number", Default: 6},
		}},
	{Type: "category_grid", Name: "Departamentos", Icon: "grid",
		Description: "Los departamentos del POS con ícono automático o la imagen que subas.",
		Fields: []Field{
			{Key: "title", Label: "Título", Type: "text", Default: "Nuestras categorías"},
			{Key: "style", Label: "Estilo", Type: "select", Default: "icons", Options: []Option{{"icons", "Tarjetas con ícono"}, {"tiles", "Mosaico con imagen"}, {"chips", "Botones"}}},
			{Key: "limit", Label: "Máximo", Type: "number", Default: 12},
		}},
	{Type: "product_shelf", Name: "Vitrina de productos", Icon: "bag",
		Description: "Una fila de productos elegidos automáticamente.",
		Fields: []Field{
			{Key: "title", Label: "Título", Type: "text", Default: "Los más buscados"},
			{Key: "source", Label: "Productos", Type: "select", Default: "featured", Options: sourceOptions},
			{Key: "department", Label: "Departamento", Type: "department", Help: "Sólo si elegiste «De un departamento»"},
			{Key: "limit", Label: "Cuántos", Type: "number", Default: 10},
			{Key: "layout", Label: "Acomodo", Type: "select", Default: "carousel", Options: []Option{{"carousel", "Carrusel"}, {"grid", "Cuadrícula"}}},
		}},
	{Type: "tabbed_shelf", Name: "Vitrina por pestañas", Icon: "grid",
		Description: "Una pestaña por departamento («Nuestro TOP de productos»).",
		Fields: []Field{
			{Key: "title", Label: "Título", Type: "text", Default: "Nuestro TOP de productos"},
			{Key: "departments", Label: "Departamentos (vacío = los 5 más grandes)", Type: "departments"},
			{Key: "limit", Label: "Productos por pestaña", Type: "number", Default: 8},
		}},
	{Type: "promo_banners", Name: "Banners promocionales", Icon: "percent", Content: "Contenido › Banners promocionales",
		Description: "Franja de 2 a 4 banners con liga.",
		Fields: []Field{
			{Key: "columns", Label: "Columnas", Type: "select", Default: "3", Options: []Option{{"2", "2"}, {"3", "3"}, {"4", "4"}}},
		}},
	{Type: "brand_logos", Name: "Marcas", Icon: "star", Content: "Contenido › Marcas",
		Description: "Logos de las marcas que vendes.",
		Fields:      []Field{{Key: "title", Label: "Título", Type: "text", Default: ""}}},
	{Type: "trust_badges", Name: "Beneficios", Icon: "check", Content: "Contenido › Beneficios",
		Description: "Envío, pago seguro, atención… con íconos.", Fields: []Field{}},
	{Type: "slogan", Name: "Franja de eslogan", Icon: "info", Content: "Contenido › Eslogan",
		Description: "Una línea de texto a todo lo ancho.", Fields: []Field{}},
	{Type: "rich_text", Name: "Texto", Icon: "file-text",
		Description: "Un bloque de texto libre (acepta **negritas**, listas y ligas).",
		Fields: []Field{
			{Key: "title", Label: "Título", Type: "text", Default: "Sobre nosotros"},
			{Key: "body", Label: "Texto", Type: "textarea", Default: ""},
			{Key: "align", Label: "Alineación", Type: "select", Default: "center", Options: []Option{{"left", "Izquierda"}, {"center", "Centro"}}},
		}},
	{Type: "department_showcase", Name: "Catálogo por departamento", Icon: "utensils",
		Description: "Todos los departamentos con sus productos en una sola página (ideal para menús y catálogos chicos).",
		Fields: []Field{
			{Key: "title", Label: "Título", Type: "text", Default: "Nuestro menú"},
			{Key: "limit", Label: "Productos por departamento", Type: "number", Default: 8},
		}},
	{Type: "whatsapp_cta", Name: "Llamado a WhatsApp", Icon: "whatsapp",
		Description: "Invita a pedir o cotizar por WhatsApp (usa el número de Contacto).",
		Fields: []Field{
			{Key: "title", Label: "Título", Type: "text", Default: "¿Pedido grande o cotización?"},
			{Key: "text", Label: "Texto", Type: "text", Default: "Escríbenos y te ayudamos a armar tu pedido."},
			{Key: "button", Label: "Botón", Type: "text", Default: "Escribir por WhatsApp"},
		}},
	{Type: "locations", Name: "Sucursales", Icon: "map-pin", Content: "Entrega y pago › Puntos de entrega",
		Description: "Dónde recoger, con horario y mapa.",
		Fields:      []Field{{Key: "title", Label: "Título", Type: "text", Default: "Recoge en tienda"}}},
}

func SectionTypeByID(t string) *SectionType {
	for i := range SectionTypes {
		if SectionTypes[i].Type == t {
			return &SectionTypes[i]
		}
	}
	return nil
}
