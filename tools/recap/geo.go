package recap

import (
	"math"
	"regexp"
	"strings"
	"unicode"
)

// earthRadiusKm e' il raggio medio della Terra.
const earthRadiusKm = 6371.0

// haversineKm e' la distanza in linea d'aria tra due punti.
func haversineKm(a, b Point) float64 {
	rad := math.Pi / 180
	dLat := (b.Lat - a.Lat) * rad
	dLon := (b.Lon - a.Lon) * rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusKm * math.Asin(math.Min(1, math.Sqrt(h)))
}

// roundTen arrotonda i km alla decina piu' vicina (785 -> 790).
func roundTen(km float64) int {
	return int(math.Round(km/10)) * 10
}

// validState e' la regione di positions.state, "" se manca o se e' "NaN"
// (l'indirizzo e' fuori dall'Italia: vedi tools/spatial.LoadState).
func validState(state string) string {
	state = strings.TrimSpace(state)
	if state == "NaN" {
		return ""
	}
	return state
}

// mapRegionName converte la regione di positions.state nel nome che ha nei
// confini di pb_public/limits_IT_regions.geojson (proprieta' reg_name).
// Diverse solo le due regioni bilingui: positions.state le scrive come
// tools/spatial.IntToName, i confini con il nome ufficiale ISTAT.
func mapRegionName(state string) string {
	switch state = validState(state); state {
	case "Trentino-Alto Adige":
		return "Trentino-Alto Adige/Südtirol"
	case "Valle d'Aosta":
		return "Valle d'Aosta/Vallée d'Aoste"
	}
	return state
}

// countrySegments sono le parti finali di un indirizzo che dicono il paese.
var countrySegments = map[string]bool{"italia": true, "italy": true, "it": true}

// capCityRe riconosce la parte "CAP citta' SIGLA" degli indirizzi completi
// ("20121 Milano MI").
var capCityRe = regexp.MustCompile(`^\d{5}\s+(.+?)(?:\s+\(?[A-Z]{2}\)?)?$`)

// cityOf ricava una citta' leggibile per un evento. positions non ha un
// campo citta': c'e' l'indirizzo come lo scrive chi crea la posizione,
// tipicamente quello di un geocoder ("Via Roma, 1, 20121 Milano MI,
// Italia"). Si cerca la parte con il CAP; se non c'e', l'ultima parte
// senza numeri di un indirizzo con piu' parti ("Via Roma 1, Matera"). Se
// l'indirizzo non dice nulla, il capoluogo di provincia piu' vicino nella
// stessa regione, cosi' l'evento ha comunque un punto sulla mappa.
func cityOf(address, state string, lat, lon float64) string {
	if c := cityFromAddress(address); c != "" {
		return c
	}
	if p, ok := nearestCapital(state, Point{Lat: lat, Lon: lon}); ok {
		return p.Capital
	}
	return ""
}

func cityFromAddress(address string) string {
	var parts []string
	for _, p := range strings.Split(address, ",") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	for len(parts) > 0 && countrySegments[strings.ToLower(parts[len(parts)-1])] {
		parts = parts[:len(parts)-1]
	}
	for i := len(parts) - 1; i >= 0; i-- {
		if m := capCityRe.FindStringSubmatch(parts[i]); m != nil {
			return strings.TrimSpace(m[1])
		}
	}
	if len(parts) < 2 {
		return ""
	}
	last := parts[len(parts)-1]
	if strings.IndexFunc(last, unicode.IsDigit) >= 0 {
		return ""
	}
	// "Milano MI": la sigla della provincia in coda non fa parte del nome.
	if f := strings.Fields(last); len(f) > 1 && len(f[len(f)-1]) == 2 && strings.ToUpper(f[len(f)-1]) == f[len(f)-1] {
		last = strings.Join(f[:len(f)-1], " ")
	}
	return last
}

// normalize riduce un nome di luogo per il confronto: minuscole, senza
// accenti, ogni carattere che non e' una lettera diventa uno spazio.
func normalize(s string) string {
	var b strings.Builder
	space := true
	for _, r := range strings.ToLower(s) {
		r = unaccent(r)
		if unicode.IsLetter(r) {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func unaccent(r rune) rune {
	switch r {
	case 'à', 'á', 'â', 'ä':
		return 'a'
	case 'è', 'é', 'ê', 'ë':
		return 'e'
	case 'ì', 'í', 'î', 'ï':
		return 'i'
	case 'ò', 'ó', 'ô', 'ö':
		return 'o'
	case 'ù', 'ú', 'û', 'ü':
		return 'u'
	}
	return r
}

// provinceIndex trova le province per nome, sigla, capoluogo e alias.
var provinceIndex = func() map[string]*province {
	idx := map[string]*province{}
	for i := range provinces {
		p := &provinces[i]
		for _, k := range append([]string{p.Name, p.Capital}, p.Aliases...) {
			idx[normalize(k)] = p
		}
	}
	return idx
}()

// lookupProvince riconosce la provincia di members_registry.state. Il campo
// viene da Area32 (colonna "Provincia" dell'elenco soci, area32/scraper.go)
// ed e' il nome della provincia: e' lo stesso valore da cui
// tools/spatial.CheckProvinceFromState ricava members_registry.area. Si
// accettano anche la sigla e il nome del capoluogo, e come quella funzione
// un nome contenuto in quello ufficiale ("Bolzano" per "Bolzano/Bozen"),
// purche' porti a una provincia sola.
func lookupProvince(state string) (province, bool) {
	state = strings.TrimSpace(state)
	if state == "" || state == "NaN" {
		return province{}, false
	}
	if len(state) == 2 {
		up := strings.ToUpper(state)
		for _, p := range provinces {
			if p.Code == up {
				return p, true
			}
		}
	}
	key := normalize(state)
	if key == "" {
		return province{}, false
	}
	if p, ok := provinceIndex[key]; ok {
		return *p, true
	}
	if len(key) < 4 {
		return province{}, false
	}
	var found *province
	for k, p := range provinceIndex {
		if strings.Contains(k, key) {
			if found != nil && found != p {
				return province{}, false
			}
			found = p
		}
	}
	if found == nil {
		return province{}, false
	}
	return *found, true
}

// capitalNamed trova il capoluogo con quel nome.
func capitalNamed(city string) (province, bool) {
	key := normalize(city)
	for _, p := range provinces {
		if normalize(p.Capital) == key {
			return p, true
		}
	}
	return province{}, false
}

// nearestCapital e' il capoluogo piu' vicino a pt tra quelli della regione
// state (positions.state). false se la regione non e' italiana.
func nearestCapital(state string, pt Point) (province, bool) {
	state = validState(state)
	if state == "" {
		return province{}, false
	}
	best, found := 0.0, -1
	for i, p := range provinces {
		if p.state() != state {
			continue
		}
		if d := haversineKm(pt, Point{Lat: p.Lat, Lon: p.Lon}); found < 0 || d < best {
			best, found = d, i
		}
	}
	if found < 0 {
		return province{}, false
	}
	return provinces[found], true
}
