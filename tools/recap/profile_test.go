package recap

import (
	"testing"
	"time"
)

func TestChooseProfile(t *testing.T) {
	all := [traitCount]bool{true, true, true, true}
	cases := []struct {
		name     string
		scores   [traitCount]float64
		eligible [traitCount]bool
		want     string
	}{
		{"vince il punteggio piu' alto", [traitCount]float64{0.2, 0.5, 0.9, 0.1}, all, ProfileRegular},
		{"parita': giramondo prima di tutti", [traitCount]float64{0.7, 0.7, 0.7, 0.7}, all, ProfileGlobetrotter},
		{"parita' tra nazionali e presenza", [traitCount]float64{0.1, 0.6, 0.6, 0.6}, all, ProfileNational},
		{"parita' tra presenza e colonna", [traitCount]float64{0, 0, 0.4, 0.4}, all, ProfileRegular},
		{"solo la colonna e' sopra il minimo", [traitCount]float64{0.9, 0.9, 0.9, 0.2}, [traitCount]bool{false, false, false, true}, ProfilePillar},
		{"sopra il minimo con punteggio zero conta", [traitCount]float64{}, [traitCount]bool{false, false, true, false}, ProfileRegular},
		{"nessun minimo: nuova leva", [traitCount]float64{0.9, 0.9, 0.9, 0.9}, [traitCount]bool{}, ProfileNewcomer},
	}
	for _, c := range cases {
		if got := chooseProfile(c.scores, c.eligible); got != c.want {
			t.Errorf("%s: %s, atteso %s", c.name, got, c.want)
		}
	}
}

func TestTraitsEligible(t *testing.T) {
	cases := []struct {
		name string
		t    traits
		want [traitCount]bool
	}{
		{"tutto sotto", traits{Regions: 1, Months: 2, Regional: 2, Home: 2}, [traitCount]bool{}},
		{"minimi esatti", traits{Regions: 2, National: 1, Months: 3, Regional: 4, Home: 3}, [traitCount]bool{true, true, true, true}},
		{"quota sotto i tre quarti", traits{Regional: 5, Home: 3}, [traitCount]bool{}},
		{"tre timbri regionali tutti in casa", traits{Regional: 3, Home: 3}, [traitCount]bool{false, false, false, true}},
	}
	for _, c := range cases {
		if got := c.t.eligible(); got != c.want {
			t.Errorf("%s: %v, atteso %v", c.name, got, c.want)
		}
	}
}

func TestTraitsOf(t *testing.T) {
	at := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 12, 0, 0, 0, time.UTC) }
	list := []traitInput{
		{at: at(time.January, 3), state: "Valle d'Aosta"},
		{at: at(time.January, 9), state: "Piemonte"},
		{at: at(time.March, 1), state: "Lazio", national: true},
		{at: at(time.April, 1), state: "Lombardia"},
		{at: at(time.May, 1)}, // timbro libero o evento senza posizione
		{at: at(time.May, 2), national: true},
	}
	got := traitsOf(list, "Piemonte")
	want := traits{Stamps: 6, Regions: 4, National: 2, Months: 4, Regional: 3, Home: 2}
	if got != want {
		t.Errorf("tratti %+v, attesi %+v", got, want)
	}
	// Basilicata e Puglia sono la stessa regione del socio.
	south := traitsOf([]traitInput{{at: at(time.June, 1), state: "Basilicata"}, {at: at(time.June, 2), state: "Puglia"}}, "Puglia")
	if south.Home != 2 || south.Regions != 2 {
		t.Errorf("accorpamento Basilicata/Puglia: %+v", south)
	}
	if none := traitsOf(list, ""); none.Home != 0 {
		t.Errorf("senza regione nessun timbro e' in casa: %+v", none)
	}
	// Il 31 dicembre alle 23:30 UTC e' gennaio a Roma.
	ny := traitsOf([]traitInput{{at: time.Date(2025, time.December, 31, 23, 30, 0, 0, time.UTC)}, {at: at(time.January, 2)}}, "")
	if ny.Months != 1 {
		t.Errorf("mesi in ora di Roma: %d, atteso 1", ny.Months)
	}
}

func TestPopulationScores(t *testing.T) {
	pop := newPopulation(map[string]traits{
		"a": {Regions: 1, National: 0, Months: 3},
		"b": {Regions: 2, National: 1, Months: 3},
		"c": {Regions: 2, National: 0, Months: 5},
		"d": {Regions: 4, National: 3, Months: 1},
		"e": {Regions: 1, National: 0, Months: 3, Regional: 4, Home: 4},
	})
	// b supera strettamente a ed e nelle regioni (c ha le sue stesse): 2 su 4.
	s := pop.scores("b", traits{Regions: 2, National: 1, Months: 3})
	if s[traitRegions] != 0.5 || s[traitNational] != 0.75 || s[traitMonths] != 0.25 || s[traitPillar] != 0 {
		t.Errorf("punteggi di b: %v", s)
	}
	if got := assignProfile(pop, "b", traits{Regions: 2, National: 1, Months: 3}); got != ProfileNational {
		t.Errorf("profilo di b: %s", got)
	}
	// d e' il primo per regioni e nazionali: parita' a 1, vince giramondo.
	if got := assignProfile(pop, "d", traits{Regions: 4, National: 3, Months: 1}); got != ProfileGlobetrotter {
		t.Errorf("profilo di d: %s", got)
	}
	// e: unico sopra il minimo della colonna, la supera a tutti.
	if s := pop.scores("e", traits{Regions: 1, Months: 3, Regional: 4, Home: 4}); s[traitPillar] != 1 {
		t.Errorf("colonna di e: %v", s)
	}
	// Chi non e' nella popolazione si confronta con tutti e cinque.
	if s := pop.scores("x", traits{Regions: 3}); s[traitRegions] != 0.8 {
		t.Errorf("esterno: %v", s)
	}
	// Se i tratti del socio sono cresciuti dopo il calcolo, la sua riga
	// vecchia non conta come uno che supera.
	if s := pop.scores("a", traits{Regions: 2}); s[traitRegions] != 0.25 {
		t.Errorf("a cresciuto: %v", s)
	}
	// Popolazione di uno: nessuno da superare.
	solo := newPopulation(map[string]traits{"a": {Regions: 3}})
	if got := assignProfile(solo, "a", traits{Regions: 3}); got != ProfileGlobetrotter {
		t.Errorf("solo: %s", got)
	}
	if got := assignProfile(nil, "a", traits{Months: 1}); got != ProfileNewcomer {
		t.Errorf("nuova leva senza popolazione: %s", got)
	}
}
