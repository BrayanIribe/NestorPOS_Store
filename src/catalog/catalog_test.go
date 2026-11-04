package catalog

import (
	"testing"
	"time"

	"nestorpos_store/src/models"
)

func TestOfferActiveAt(t *testing.T) {
	loc, _ := time.LoadLocation("America/Mexico_City")
	mon := time.Date(2026, 10, 26, 12, 0, 0, 0, loc) // lunes
	sun := time.Date(2026, 11, 1, 12, 0, 0, 0, loc)  // domingo
	o := models.Offer{StartDate: "2026-10-01", EndDate: "2026-10-31"}
	if !OfferActiveAt(o, mon) {
		t.Error("dentro del rango")
	}
	if OfferActiveAt(o, sun) {
		t.Error("fuera del rango (1-nov)")
	}
	// Sólo lunes (bit 1).
	o = models.Offer{ActiveDays: 1}
	if !OfferActiveAt(o, mon) || OfferActiveAt(o, mon.AddDate(0, 0, 1)) {
		t.Error("días de la semana: Lu=1")
	}
	// Domingo = bit 64.
	o = models.Offer{ActiveDays: 64}
	if !OfferActiveAt(o, sun) {
		t.Error("días de la semana: Do=64")
	}
	// Horario 08:00–11:00.
	o = models.Offer{StartHour: "08:00", EndHour: "11:00"}
	if OfferActiveAt(o, mon) {
		t.Error("12:00 está fuera de 08–11")
	}
	// Horario que cruza la medianoche 22:00–02:00.
	o = models.Offer{StartHour: "22:00", EndHour: "02:00"}
	if !OfferActiveAt(o, time.Date(2026, 10, 26, 23, 30, 0, 0, loc)) || OfferActiveAt(o, mon) {
		t.Error("cruce de medianoche")
	}
}

func TestIconFor(t *testing.T) {
	for name, want := range map[string]string{"Cómputo e Impresión": "laptop", "Dulces": "candy", "Joyería": "gem", "Bolsas": "bag", "Departamento X": "tag",
		"Herramientas": "wrench", "Plomería": "droplet", "Tornillería": "nut", "Eléctrico": "plug"} {
		if got := IconFor(name); got != want {
			t.Errorf("IconFor(%q) = %s, want %s", name, got, want)
		}
	}
}
