package main

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"strings"
)

// Catálogos de demostración. Nombres genéricos (sin marcas reales) y precios de
// mostrador realistas. Los precios se mandan como los manda HOY el POS: ×1_000_000
// (numbers.Scale, desde migrate.v2) y las tasas ×10_000 (16 % = 160000).

type demoProduct struct {
	Name    string
	Price   float64
	Family  string
	Desc    string
	Bulk    bool
	NoTax   bool // precio SIN impuestos (el POS suma IVA encima)
	Stock   float64
	Offer   int // % de descuento en la oferta vigente (0 = sin oferta)
	NoImage bool
}

type demoDept struct {
	Name     string
	Color    string // color base de las imágenes generadas
	Products []demoProduct
}

type demoStore struct {
	Slug     string
	Name     string
	Preset   string // nc_ui_preset de Fact → plantilla sugerida
	Style    string // estilo de imágenes: box | jar | tile | cafe
	IEPS     bool
	Phone    string
	WhatsApp string
	Address  string
	Hours    string
	Primary  string
	Second   string
	Depts    []demoDept
	// SinContenido: se da de alta y se sincroniza, pero NO se toca el editor. Enseña lo
	// que ve el comercio en cuanto activa la tienda, sin personalizar nada.
	SinContenido bool
}

func uid(parts ...string) string {
	sum := sha1.Sum([]byte(strings.Join(parts, "|")))
	h := hex.EncodeToString(sum[:])
	return fmt.Sprintf("%s-%s-4%s-a%s-%s", h[:8], h[8:12], h[13:16], h[17:20], h[20:32])
}

// ean13 arma un código de barras válido (con dígito verificador).
func ean13(seed int) string {
	base := fmt.Sprintf("750%09d", seed)
	sum := 0
	for i, c := range base {
		d := int(c - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return base + fmt.Sprint((10-sum%10)%10)
}

var papeleria = demoStore{
	Slug: "papeleria-estrella", Name: "Papelería La Estrella", Preset: "generico", Style: "box",
	Phone: "81 8344 1200", WhatsApp: "8183441200", Address: "Av. Juárez 1450, Centro, Monterrey, N.L.", Hours: "Lun a Sáb 8:00 a 20:00 · Dom 10:00 a 15:00",
	Primary: "#14409a", Second: "#e3002b",
	Depts: []demoDept{
		{"Escolar", "#2563eb", []demoProduct{
			{"Cuaderno profesional raya 100 hojas", 32.5, "Cuadernos", "Cuaderno cosido tamaño profesional, 100 hojas de raya, pasta dura plastificada.", false, false, 180, 15, false},
			{"Cuaderno profesional cuadro grande 100 hojas", 32.5, "Cuadernos", "Cuadro de 7 mm, ideal para matemáticas.", false, false, 140, 15, false},
			{"Cuaderno francés raya 100 hojas", 24.5, "Cuadernos", "", false, false, 95, 0, false},
			{"Bolígrafo punto mediano azul caja 12 pz", 46.6, "Escritura", "Tinta de secado rápido, cuerpo hexagonal.", false, false, 60, 0, false},
			{"Bolígrafo punto fino negro caja 12 pz", 57.2, "Escritura", "", false, false, 44, 0, false},
			{"Lápiz de grafito No. 2 caja 12 pz", 39.9, "Escritura", "", false, false, 88, 20, false},
			{"Colores largos 24 piezas", 64.9, "Colores", "Minas resistentes, colores intensos.", false, false, 52, 18, false},
			{"Marcatextos colores pastel 6 pz", 72.0, "Escritura", "", false, false, 30, 0, false},
			{"Mochila escolar con ruedas", 489.0, "Mochilas", "Con dos compartimentos y asa retráctil.", false, false, 9, 10, false},
			{"Lapicera doble cierre", 89.0, "Mochilas", "", false, false, 25, 0, false},
			{"Juego de geometría 4 piezas", 34.5, "Geometría", "Regla, escuadras y transportador.", false, false, 70, 0, false},
			{"Tijeras escolares punta roma", 18.9, "Geometría", "", false, false, 120, 0, false},
			{"Pegamento en barra 21 g", 21.5, "Pegamentos", "", false, false, 200, 25, false},
			{"Sacapuntas con depósito", 23.3, "Geometría", "", false, false, 0, 0, false},
		}},
		{"Oficina", "#0f766e", []demoProduct{
			{"Engrapadora metálica de escritorio", 149.0, "Engrapado", "Capacidad de 25 hojas.", false, false, 18, 0, false},
			{"Grapas estándar caja 5000 pz", 32.0, "Engrapado", "", false, false, 64, 0, false},
			{"Folder tamaño carta crema 100 pz", 198.0, "Archivo", "", false, false, 22, 0, false},
			{"Carpeta de argollas 1 pulgada", 64.5, "Archivo", "", false, false, 35, 0, false},
			{"Notas adhesivas 3x3 pulgadas 12 blocks", 119.0, "Escritorio", "", false, false, 40, 12, false},
			{"Clips mariposa caja 50 pz", 29.0, "Escritorio", "", false, false, 0, 0, false},
			{"Calculadora de escritorio 12 dígitos", 219.0, "Calculadoras", "Solar y batería, pantalla grande.", false, false, 12, 0, false},
			{"Cinta adhesiva transparente 6 rollos", 54.0, "Cintas", "", false, false, 75, 0, false},
			{"Despachador de cinta de escritorio", 89.0, "Cintas", "", false, false, 14, 0, false},
			{"Cojín para sello con tinta", 47.0, "Escritorio", "", false, false, 9, 0, true},
		}},
		{"Papel", "#64748b", []demoProduct{
			{"Papel bond carta 500 hojas 75 g", 104.0, "Papel cortado", "Blancura 93 %, ideal para impresión láser e inyección.", false, false, 300, 24, false},
			{"Papel bond oficio 500 hojas", 128.0, "Papel cortado", "", false, false, 120, 0, false},
			{"Papel de colores surtidos 100 hojas", 85.1, "Papel cortado", "", false, false, 60, 0, false},
			{"Cartulina blanca 50 x 65 cm", 2.6, "Cartulinas", "", false, false, 900, 0, false},
			{"Cartulina fluorescente surtida", 6.5, "Cartulinas", "", false, false, 400, 0, false},
			{"Papel kraft rollo 1 m x 10 m", 69.0, "Especiales", "", false, false, 15, 0, false},
			{"Hojas opalina carta 100 pz", 112.0, "Especiales", "", false, false, 20, 0, false},
		}},
		{"Arte y Manualidades", "#db2777", []demoProduct{
			{"Pintura acrílica 12 colores", 129.0, "Pinturas", "Secado rápido, alta pigmentación.", false, false, 28, 15, false},
			{"Pinceles de pelo sintético 6 pz", 59.0, "Pinceles", "", false, false, 40, 0, false},
			{"Block de dibujo 30 hojas", 48.0, "Blocks", "", false, false, 33, 0, false},
			{"Plastilina 10 barras", 15.8, "Modelado", "", false, false, 150, 0, false},
			{"Silicón en barra delgada 10 pz", 40.3, "Pegamentos", "", false, false, 85, 0, false},
			{"Pistola de silicón chica", 79.0, "Pegamentos", "", false, false, 16, 0, false},
			{"Foami diamantado surtido 10 hojas", 62.0, "Foami", "", false, false, 45, 0, false},
		}},
		{"Cómputo e Impresión", "#7c3aed", []demoProduct{
			{"Mouse inalámbrico ergonómico", 199.0, "Accesorios", "Receptor USB, 1600 DPI.", false, false, 25, 0, false},
			{"Teclado alámbrico USB en español", 249.0, "Accesorios", "", false, false, 14, 0, false},
			{"Memoria USB 64 GB", 159.0, "Almacenamiento", "", false, false, 40, 10, false},
			{"Audífonos con micrófono", 289.0, "Audio", "", false, false, 11, 0, false},
			{"Tinta negra para impresora 70 ml", 165.0, "Tintas", "Rinde hasta 4,500 páginas.", false, true, 30, 0, false},
			{"Tinta color para impresora 3 piezas", 420.0, "Tintas", "", false, true, 12, 0, false},
			{"Impresora multifuncional de tinta continua", 4290.0, "Impresoras", "Imprime, copia y escanea. Wi-Fi.", false, true, 3, 7, false},
			{"Laptop 14 pulgadas 8 GB RAM 512 GB", 8350.0, "Computadoras", "Procesador de cuatro núcleos, Windows 11.", false, true, 2, 0, false},
		}},
		{"Regalos y Fiestas", "#ea580c", []demoProduct{
			{"Bolsa de regalo mediana", 24.0, "Envolturas", "", false, false, 90, 0, false},
			{"Papel para envolver pliego", 9.5, "Envolturas", "", false, false, 300, 0, false},
			{"Globos de látex surtidos 50 pz", 69.0, "Fiestas", "", false, false, 35, 0, false},
			{"Velas de cumpleaños 24 pz", 22.0, "Fiestas", "", false, false, 60, 0, false},
			{"Juego de mesa de memoria", 189.0, "Juegos", "", false, false, 7, 0, false},
		}},
		{"Higiene y Limpieza", "#0891b2", []demoProduct{
			{"Gel antibacterial 1 litro", 89.0, "Cuidado personal", "", false, false, 40, 0, false},
			{"Toallas desinfectantes 80 pz", 74.0, "Limpieza", "", false, false, 25, 0, false},
			{"Limpiador multiusos 1 litro", 38.0, "Limpieza", "", false, false, 50, 0, false},
		}},
		{"Electrónica", "#4f46e5", []demoProduct{
			{"Ventilador de escritorio USB", 189.0, "Ventiladores", "", false, false, 14, 0, false},
			{"Pilas alcalinas AA 4 pz", 59.0, "Pilas", "", false, false, 80, 0, false},
			{"Extensión eléctrica 3 m", 79.0, "Eléctrico", "", false, false, 22, 0, false},
			{"Cargador USB-C de pared", 219.0, "Celular", "", false, false, 0, 0, false},
		}},
	},
}

var dulceria = demoStore{
	Slug: "dulceria-golosa", Name: "Dulcería La Golosa", Preset: "abarrotes", Style: "jar", IEPS: true,
	Phone: "33 3615 2290", WhatsApp: "3336152290", Address: "Calle Hidalgo 210, Centro, Guadalajara, Jal.", Hours: "Todos los días 9:00 a 21:00",
	Primary: "#0f7b4f", Second: "#ff7a1a",
	Depts: []demoDept{
		{"Dulces", "#f43f5e", []demoProduct{
			{"Paleta de caramelo surtida 40 pz", 89.0, "Paletas", "", false, false, 30, 15, false},
			{"Caramelo suave de fresa bolsa 1 kg", 118.0, "Caramelos", "", false, false, 22, 0, false},
			{"Malvaviscos bombón grande 400 g", 42.0, "Malvaviscos", "", false, false, 45, 0, false},
			{"Chicle de menta 100 pz", 64.0, "Chicles", "", false, false, 26, 0, false},
			{"Dulce de tamarindo enchilado 30 pz", 72.0, "Enchilados", "", false, false, 33, 12, false},
			{"Pulparindo tradicional 20 pz", 58.0, "Enchilados", "", false, false, 0, 0, false},
		}},
		{"Chocolates", "#92400e", []demoProduct{
			{"Chocolate de leche barra 40 g", 18.0, "Barras", "", false, false, 120, 0, false},
			{"Bombones de chocolate surtidos caja", 149.0, "Cajas", "", false, false, 14, 10, false},
			{"Chocolate en polvo 400 g", 69.0, "Para preparar", "", false, false, 20, 0, false},
			{"Monedas de chocolate bolsa 50 pz", 85.0, "Fiesta", "", false, false, 18, 0, false},
		}},
		{"Botanas", "#f59e0b", []demoProduct{
			{"Papas fritas sal de mar 170 g", 46.0, "Papas", "", false, false, 40, 20, false},
			{"Cacahuate japonés 1 kg", 98.0, "Cacahuates", "", false, false, 15, 0, false},
			{"Palomitas de microondas 3 pz", 39.0, "Palomitas", "", false, false, 35, 0, false},
			{"Churritos de maíz 250 g", 29.0, "Frituras", "", false, false, 50, 0, false},
		}},
		{"Bebidas", "#0ea5e9", []demoProduct{
			{"Refresco de cola 600 ml", 18.0, "Refrescos", "", false, false, 96, 0, false},
			{"Agua natural 1 litro", 12.0, "Agua", "", false, false, 140, 0, false},
			{"Jugo de mango 1 litro", 32.0, "Jugos", "", false, false, 36, 0, false},
		}},
		{"Desechables", "#64748b", []demoProduct{
			{"Vaso desechable 12 oz 50 pz", 54.0, "Vasos", "", false, false, 40, 0, false},
			{"Plato desechable redondo 25 pz", 38.0, "Platos", "", false, false, 50, 0, false},
			{"Servilletas 500 pz", 45.0, "Servilletas", "", false, false, 28, 0, false},
		}},
		{"Granel", "#16a34a", []demoProduct{
			{"Gomitas de grenetina surtidas", 132.0, "Gomitas", "Precio por kilo. Pídelo por medio kilo o más.", true, false, 18.5, 0, false},
			{"Lunetas de chocolate", 168.0, "Chocolate", "Precio por kilo.", true, false, 9.2, 10, false},
			{"Cacahuate garapiñado", 112.0, "Cacahuates", "Precio por kilo.", true, false, 12, 0, false},
			{"Mazapán de cacahuate", 145.0, "Mazapanes", "Precio por kilo.", true, false, 7.5, 0, false},
		}},
	},
}

var boutique = demoStore{
	Slug: "boutique-aurora", Name: "Aurora Boutique", Preset: "boutique", Style: "tile",
	Phone: "55 5550 1180", WhatsApp: "5555501180", Address: "Av. Michoacán 34, Condesa, CDMX", Hours: "Mar a Dom 11:00 a 20:00",
	Primary: "#1f1b18", Second: "#b07a4f",
	Depts: []demoDept{
		{"Vestidos", "#c08a6e", []demoProduct{
			{"Vestido midi de lino arena", 1290.0, "Midi", "Lino lavado, caída ligera. Tallas CH a G.", false, false, 6, 0, false},
			{"Vestido camisero a rayas", 1150.0, "Casual", "", false, false, 4, 20, false},
			{"Vestido satinado verde olivo", 1490.0, "Noche", "", false, false, 3, 0, false},
		}},
		{"Blusas", "#9a8c7d", []demoProduct{
			{"Blusa de algodón con bordado", 690.0, "Algodón", "", false, false, 8, 0, false},
			{"Camisa oversize blanca", 750.0, "Básicos", "", false, false, 10, 15, false},
			{"Top de punto rib terracota", 420.0, "Básicos", "", false, false, 12, 0, false},
		}},
		{"Accesorios", "#b5835a", []demoProduct{
			{"Sombrero de palma natural", 540.0, "Sombreros", "", false, false, 5, 0, false},
			{"Pañoleta de seda estampada", 390.0, "Pañoletas", "", false, false, 9, 0, false},
			{"Cinturón de piel trenzado", 480.0, "Cinturones", "", false, false, 7, 0, false},
		}},
		{"Bolsas", "#7c5a43", []demoProduct{
			{"Bolsa tote de piel camel", 1890.0, "Piel", "", false, false, 3, 0, false},
			{"Bolsa de palma tejida", 720.0, "Artesanal", "", false, false, 6, 10, false},
			{"Cartera de mano color vino", 650.0, "Piel", "", false, false, 4, 0, false},
		}},
		{"Joyería", "#c9a227", []demoProduct{
			{"Arracadas de plata .925", 560.0, "Aretes", "", false, false, 10, 0, false},
			{"Collar de perlas de río", 890.0, "Collares", "", false, false, 4, 0, false},
			{"Anillo de plata con piedra luna", 610.0, "Anillos", "", false, false, 6, 0, false},
		}},
	},
}

var cafe = demoStore{
	Slug: "cafe-esquina", Name: "Café La Esquina", Preset: "restaurante", Style: "cafe",
	Phone: "222 246 7781", WhatsApp: "2222467781", Address: "5 de Mayo 402, Centro Histórico, Puebla, Pue.", Hours: "Lun a Sáb 7:30 a 21:00",
	Primary: "#3b2f2f", Second: "#d97706",
	Depts: []demoDept{
		{"Café caliente", "#78350f", []demoProduct{
			{"Americano", 38.0, "Espresso", "Café de altura de Puebla, tueste medio. 12 oz.", false, false, 0, 0, false},
			{"Capuchino", 52.0, "Espresso", "Doble espresso con leche texturizada. 12 oz.", false, false, 0, 0, false},
			{"Latte de vainilla", 58.0, "Espresso", "Con jarabe de vainilla de la casa.", false, false, 0, 10, false},
			{"Café de olla", 42.0, "Tradicional", "Con piloncillo y canela.", false, false, 0, 0, false},
		}},
		{"Bebidas frías", "#0e7490", []demoProduct{
			{"Frappé de moka", 69.0, "Frappés", "Café, chocolate y hielo frappé con crema batida.", false, false, 0, 0, false},
			{"Cold brew", 55.0, "Café frío", "Infusión en frío por 18 horas.", false, false, 0, 0, false},
			{"Limonada mineral", 39.0, "Refrescantes", "Limón recién exprimido y agua mineral.", false, false, 0, 0, false},
		}},
		{"Panadería", "#b45309", []demoProduct{
			{"Concha de vainilla", 18.0, "Pan dulce", "Horneada cada mañana.", false, false, 0, 0, false},
			{"Croissant de mantequilla", 32.0, "Hojaldre", "", false, false, 0, 0, false},
			{"Rol de canela", 36.0, "Pan dulce", "Con glaseado de queso crema.", false, false, 0, 0, false},
		}},
		{"Desayunos", "#15803d", []demoProduct{
			{"Chilaquiles verdes con pollo", 115.0, "Platillos", "Con crema, queso fresco y frijoles.", false, false, 0, 0, false},
			{"Molletes con pico de gallo", 79.0, "Platillos", "", false, false, 0, 0, false},
			{"Bowl de fruta con granola", 85.0, "Ligero", "Fruta de temporada, yogur y miel.", false, false, 0, 0, false},
		}},
	},
}

var ferreteria = demoStore{
	Slug: "ferreteria-el-tornillo", Name: "Ferretería El Tornillo", Preset: "ferreteria", Style: "box", SinContenido: true,
	Phone: "442 215 3380", WhatsApp: "4422153380", Address: "Av. Zaragoza 118, Centro, Querétaro, Qro.", Hours: "Lun a Sáb 8:00 a 19:00",
	Primary: "#c2410c", Second: "#1f2937",
	Depts: []demoDept{
		{"Herramientas", "#b45309", []demoProduct{
			{"Martillo de uña 16 oz mango de fibra", 189.0, "Manuales", "", false, false, 14, 0, false},
			{"Juego de desarmadores 6 piezas", 159.0, "Manuales", "", false, false, 20, 12, false},
			{"Pinzas de electricista 8 pulgadas", 145.0, "Manuales", "", false, false, 11, 0, false},
			{"Llave ajustable 10 pulgadas", 169.0, "Manuales", "", false, false, 9, 0, false},
			{"Flexómetro 5 m", 89.0, "Medición", "", false, false, 30, 0, false},
			{"Taladro inalámbrico 12 V con batería", 1290.0, "Eléctricas", "Incluye cargador y estuche.", false, true, 4, 8, false},
		}},
		{"Eléctrico", "#ca8a04", []demoProduct{
			{"Cable calibre 12 rollo 100 m", 1180.0, "Cable", "", false, true, 6, 0, false},
			{"Contacto doble polarizado", 42.0, "Accesorios", "", false, false, 60, 0, false},
			{"Apagador sencillo", 35.0, "Accesorios", "", false, false, 55, 0, false},
			{"Foco LED 9 W luz blanca", 39.0, "Iluminación", "", false, false, 80, 15, false},
			{"Cinta de aislar negra 18 m", 24.0, "Accesorios", "", false, false, 90, 0, false},
		}},
		{"Plomería", "#0369a1", []demoProduct{
			{"Tubo PVC hidráulico 1/2 pulgada 6 m", 98.0, "PVC", "", false, false, 25, 0, false},
			{"Codo PVC 1/2 pulgada 90 grados", 6.5, "PVC", "", false, false, 300, 0, false},
			{"Llave de paso 1/2 pulgada", 129.0, "Llaves", "", false, false, 12, 0, false},
			{"Cinta teflón 1/2 pulgada", 12.0, "Selladores", "", false, false, 150, 0, false},
		}},
		{"Pintura", "#7c3aed", []demoProduct{
			{"Pintura vinílica blanca 4 L", 489.0, "Vinílica", "Rinde hasta 40 m² por mano.", false, false, 16, 10, false},
			{"Brocha de cerda 3 pulgadas", 49.0, "Accesorios", "", false, false, 40, 0, false},
			{"Rodillo de felpa 9 pulgadas", 85.0, "Accesorios", "", false, false, 22, 0, false},
		}},
		{"Tornillería", "#475569", []demoProduct{
			{"Tornillo para madera 1 1/2 pulgada caja 100 pz", 58.0, "Tornillos", "", false, false, 35, 0, false},
			{"Taquete plástico 1/4 pulgada bolsa 100 pz", 39.0, "Taquetes", "", false, false, 48, 0, false},
		}},
		{"Seguridad", "#15803d", []demoProduct{
			{"Candado de latón 40 mm", 129.0, "Candados", "", false, false, 18, 0, false},
			{"Guantes de carnaza par", 69.0, "Protección", "", false, false, 40, 0, false},
			{"Lentes de seguridad transparentes", 45.0, "Protección", "", false, false, 33, 0, false},
		}},
	},
}

var demoStores = []*demoStore{&papeleria, &dulceria, &boutique, &cafe, &ferreteria}
