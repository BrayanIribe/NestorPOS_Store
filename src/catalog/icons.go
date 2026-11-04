package catalog

import (
	"strings"

	"nestorpos_store/src/textutil"
)

// iconRules: palabra clave del nombre del departamento → ícono. Es lo que hace que la
// cuadrícula de "Nuestras categorías" se vea armada el día uno sin que el comercio
// suba una sola imagen (el POS tiene imagen por departamento pero no la replica).
// Gana la primera regla que coincide; el orden importa.
var iconRules = []struct {
	icon  string
	words []string
}{
	{"laptop", []string{"computo", "comput", "laptop", "impres", "tecnolog", "gaming", "tinta", "toner"}},
	{"plug", []string{"electron", "electric", "audio", "cable", "celular", "telefon"}},
	{"backpack", []string{"escolar", "escuela", "mochila", "utiles"}},
	{"palette", []string{"arte", "manualidad", "pintura", "dibujo"}},
	{"file", []string{"papel", "cuaderno", "libreta", "hoja"}},
	{"briefcase", []string{"oficina", "archivo", "escritorio"}},
	{"sparkles", []string{"limpieza", "higiene", "aseo", "detergente"}},
	{"gift", []string{"regalo", "fiesta", "juguete", "juego", "envoltura", "piñata", "pinata"}},
	{"armchair", []string{"mueble", "pizarr", "silla", "hogar", "decor"}},
	{"candy", []string{"dulce", "chocolate", "golosina", "confit", "chicle", "paleta", "bombon"}},
	{"cookie", []string{"galleta", "botana", "snack", "frituras", "papas"}},
	{"cup", []string{"bebida", "refresco", "jugo", "agua", "cafe", "te "}},
	{"bottle", []string{"vino", "licor", "cerveza", "vinos"}},
	{"apple", []string{"fruta", "verdura", "abarrote", "despensa", "semilla", "granos"}},
	{"beef", []string{"carne", "carnic", "pollo", "cerdo", "salchich", "embutido", "tablajer"}},
	{"milk", []string{"lacteo", "leche", "queso", "crema", "yogur"}},
	{"bread", []string{"pan", "panaderia", "reposteria", "pastel"}},
	{"pill", []string{"farmac", "medic", "salud", "vitamina"}},
	{"heart", []string{"cuidado personal", "belleza", "cosmet", "perfum"}},
	{"gem", []string{"joyer", "anillo", "collar", "arete", "arracada", "pulsera", "reloj"}},
	{"bag", []string{"bolsa", "cartera", "maleta"}},
	{"shirt", []string{"ropa", "moda", "playera", "vestido", "blusa", "camisa", "calzado", "zapato"}},
	{"sparkles", []string{"accesorio"}},
	{"droplet", []string{"plomer", "fontaner", "hidraul", "tuberi"}},
	{"nut", []string{"tornill", "tuerca", "fijacion", "clavo"}},
	{"wrench", []string{"ferreter", "herramient", "electricidad"}},
	{"lock", []string{"seguridad", "candado", "cerradura"}},
	{"paw", []string{"mascota", "perro", "gato", "veterin"}},
	{"baby", []string{"bebe", "infantil", "pañal", "panal"}},
	{"utensils", []string{"cocina", "desechable", "plato", "vaso", "cubierto", "restaurante", "comida"}},
	{"fan", []string{"ventilador", "clima", "aire"}},
	{"leaf", []string{"jardin", "planta", "natural", "organico"}},
}

// IconFor elige el ícono de un departamento por su nombre ("tag" si nada coincide).
func IconFor(name string) string {
	n := " " + textutil.Fold(name) + " "
	for _, r := range iconRules {
		for _, w := range r.words {
			if strings.Contains(n, w) {
				return r.icon
			}
		}
	}
	return "tag"
}
