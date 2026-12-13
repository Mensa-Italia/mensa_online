package recap

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

func TestHaversineAndRounding(t *testing.T) {
	milano := Point{Lat: 45.4642, Lon: 9.19}
	roma := Point{Lat: 41.9028, Lon: 12.4964}
	if d := haversineKm(milano, roma); math.Abs(d-477) > 3 {
		t.Errorf("Milano-Roma %.1f km, attesi circa 477", d)
	}
	if d := haversineKm(milano, milano); d != 0 {
		t.Errorf("distanza da se stessi %.3f", d)
	}
	if a, b := haversineKm(milano, roma), haversineKm(roma, milano); math.Abs(a-b) > 1e-9 {
		t.Errorf("non simmetrica: %f %f", a, b)
	}
	// Il recap di prova: Milano-Bari 790 km.
	if km := roundTen(haversineKm(milano, Point{Lat: 41.1171, Lon: 16.8719})); km != 790 {
		t.Errorf("Milano-Bari %d km, attesi 790", km)
	}
	for in, want := range map[float64]int{0: 0, 4.9: 0, 5: 10, 784.9: 780, 785: 790, 1234.5: 1230} {
		if got := roundTen(in); got != want {
			t.Errorf("roundTen(%v) = %d, atteso %d", in, got, want)
		}
	}
}

// Ogni regione che positions.state puo' contenere ha un confine con quel
// nome (dopo la conversione) in pb_public/limits_IT_regions.geojson.
func TestMapRegionNamesMatchGeoJSON(t *testing.T) {
	raw, err := os.ReadFile("../../pb_public/limits_IT_regions.geojson")
	if err != nil {
		t.Fatal(err)
	}
	var fc struct {
		Features []struct {
			Properties struct {
				Name string `json:"reg_name"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(raw, &fc); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range fc.Features {
		names[f.Properties.Name] = true
	}
	// I valori del select positions.state (production_schema.json).
	states := []string{"Piemonte", "Valle d'Aosta", "Lombardia", "Trentino-Alto Adige", "Veneto", "Friuli-Venezia Giulia",
		"Liguria", "Emilia-Romagna", "Toscana", "Umbria", "Marche", "Lazio", "Abruzzo", "Molise", "Campania", "Puglia",
		"Basilicata", "Calabria", "Sicilia", "Sardegna"}
	for _, s := range states {
		if !names[mapRegionName(s)] {
			t.Errorf("%q -> %q: non c'e' nei confini", s, mapRegionName(s))
		}
	}
	if len(names) != len(states) {
		t.Errorf("%d confini, %d regioni", len(names), len(states))
	}
	for _, s := range []string{"", "NaN"} {
		if got := mapRegionName(s); got != "" {
			t.Errorf("mapRegionName(%q) = %q", s, got)
		}
	}
}

// La tabella delle province ha le stesse province, sigle e regioni di
// pb_public/province.json, e ogni capoluogo sta dentro l'Italia.
func TestProvincesMatchProvinceJSON(t *testing.T) {
	raw, err := os.ReadFile("../../pb_public/province.json")
	if err != nil {
		t.Fatal(err)
	}
	var list []struct {
		Nome, Sigla, Regione string
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != len(provinces) {
		t.Errorf("province.json ne ha %d, la tabella %d", len(list), len(provinces))
	}
	byCode := map[string]province{}
	for _, p := range provinces {
		if _, dup := byCode[p.Code]; dup {
			t.Errorf("sigla %s ripetuta", p.Code)
		}
		byCode[p.Code] = p
		if p.Lat < 35.4 || p.Lat > 47.1 || p.Lon < 6.6 || p.Lon > 18.6 {
			t.Errorf("%s: coordinate fuori dall'Italia %v %v", p.Name, p.Lat, p.Lon)
		}
	}
	for _, j := range list {
		p, ok := byCode[j.Sigla]
		if !ok {
			t.Errorf("%s (%s) manca", j.Nome, j.Sigla)
			continue
		}
		if p.Name != j.Nome || p.Region != j.Regione {
			t.Errorf("%s: tabella %q/%q, province.json %q/%q", j.Sigla, p.Name, p.Region, j.Nome, j.Regione)
		}
		if got, ok := lookupProvince(j.Nome); !ok || got.Code != j.Sigla {
			t.Errorf("lookupProvince(%q) = %s %v", j.Nome, got.Code, ok)
		}
		if got, ok := lookupProvince(j.Sigla); !ok || got.Code != j.Sigla {
			t.Errorf("lookupProvince(%q) = %s %v", j.Sigla, got.Code, ok)
		}
	}
}

func TestLookupProvince(t *testing.T) {
	cases := map[string]string{
		"Milano":               "MI",
		"  milano ":            "MI",
		"MILANO":               "MI",
		"mi":                   "MI",
		"Bolzano":              "BZ",
		"Monza e Brianza":      "MB",
		"Monza":                "MB",
		"Forli-Cesena":         "FC",
		"Forlì Cesena":         "FC",
		"Reggio Emilia":        "RE",
		"Reggio Calabria":      "RC",
		"Aosta":                "AO",
		"Valle d'Aosta":        "AO",
		"Sud Sardegna":         "CI",
		"Pesaro-Urbino":        "PU",
		"Verbano Cusio Ossola": "VB",
		"L'Aquila":             "AQ",
		"Ascoli":               "AP", // contenuto in un nome solo
		"":                     "",
		"NaN":                  "",
		"Reggio":               "", // due province: non si indovina
		"Estero":               "",
		"XX":                   "",
	}
	for in, want := range cases {
		got, ok := lookupProvince(in)
		if want == "" {
			if ok {
				t.Errorf("lookupProvince(%q) = %s, attesa nessuna", in, got.Code)
			}
			continue
		}
		if !ok || got.Code != want {
			t.Errorf("lookupProvince(%q) = %q %v, atteso %s", in, got.Code, ok, want)
		}
	}
}

func TestCityOf(t *testing.T) {
	cases := []struct {
		address, state string
		lat, lon       float64
		want           string
	}{
		{"Piazza del Duomo, 20122 Milano MI, Italia", "Lombardia", 45.46, 9.19, "Milano"},
		{"Via Roma, 1, 37019 Peschiera del Garda VR, Italy", "Veneto", 45.44, 10.69, "Peschiera del Garda"},
		{"Lungomare, 70121 Bari (BA)", "Puglia", 41.12, 16.87, "Bari"},
		{"Via Roma 1, Matera", "Basilicata", 40.66, 16.6, "Matera"},
		{"Corso Italia 3, Pisa PI, Italia", "Toscana", 43.72, 10.4, "Pisa"},
		// senza citta' nell'indirizzo: il capoluogo piu' vicino della regione
		{"", "Valle d'Aosta", 45.74, 7.32, "Aosta"},
		{"Via Garibaldi 12", "Lombardia", 45.70, 9.67, "Bergamo"},
		// Novara e' piu' vicina, ma e' in Piemonte
		{"", "Lombardia", 45.45, 8.70, "Milano"},
		{"", "NaN", 48.85, 2.35, ""},
	}
	for _, c := range cases {
		if got := cityOf(c.address, c.state, c.lat, c.lon); got != c.want {
			t.Errorf("cityOf(%q, %q) = %q, atteso %q", c.address, c.state, got, c.want)
		}
	}
}
