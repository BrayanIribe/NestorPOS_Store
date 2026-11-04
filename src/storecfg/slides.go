package storecfg

import "time"

// SlideSourceNPOS — diapositiva que llegó de la propaganda digital de Nestor POS.
const SlideSourceNPOS = "npos"

// FromPOS — la diapositiva la manda la caja.
func (b Image) FromPOS() bool { return b.Source == SlideSourceNPOS }

// HasMedia — tiene lo que necesita para mostrarse (un anuncio de la caja puede
// estar esperando su archivo).
func (b Image) HasMedia() bool {
	switch b.Kind {
	case "text":
		return b.Title != ""
	case "video":
		return b.VideoURL != ""
	}
	return b.URL != ""
}

// LiveAt — la diapositiva se muestra ahora: no está en pausa (en la tienda ni en la
// caja), está dentro de su vigencia y tiene su archivo.
func (b Image) LiveAt(now time.Time) bool {
	if b.Off || b.SourceOff || !b.HasMedia() {
		return false
	}
	if t, err := time.Parse(time.RFC3339, b.StartsAt); err == nil && now.Before(t) {
		return false
	}
	if t, err := time.Parse(time.RFC3339, b.EndsAt); err == nil && now.After(t) {
		return false
	}
	return true
}

// SlideState — para el gestor: vigente | pausada | programada | vencida | pendiente.
func (b Image) SlideState(now time.Time) string {
	switch {
	case !b.HasMedia():
		return "pendiente"
	case b.Off || b.SourceOff:
		return "pausada"
	}
	if t, err := time.Parse(time.RFC3339, b.StartsAt); err == nil && now.Before(t) {
		return "programada"
	}
	if t, err := time.Parse(time.RFC3339, b.EndsAt); err == nil && now.After(t) {
		return "vencida"
	}
	return "vigente"
}
