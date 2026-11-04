package admin

import "testing"

// Las plantillas del gestor se compilan al cargar el paquete (page → template.Must):
// una función que no existe tumbaría la instancia al arrancar. Basta con que este
// paquete cargue para que la prueba lo detecte.
func TestTemplatesParse(t *testing.T) {
	for _, tp := range []any{tCarrusel, tApariencia, tPedido, tImportar, tResenas} {
		if tp == nil {
			t.Fatal("plantilla sin compilar")
		}
	}
}
