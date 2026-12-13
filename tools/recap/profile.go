package recap

import (
	"sort"
	"time"

	"mensadb/tools/regionkey"
)

// Ordine dei tratti: e' anche l'ordine con cui si rompono le parita'
// (capitolo 4 della specifica).
const (
	traitRegions = iota
	traitNational
	traitMonths
	traitPillar
	traitCount
)

var traitProfiles = [traitCount]string{ProfileGlobetrotter, ProfileNational, ProfileRegular, ProfilePillar}

// traitInput e' un timbro come lo vedono i tratti: quando, se di un evento
// nazionale, in quale regione vera (positions.state, "" se senza posizione o
// all'estero).
type traitInput struct {
	at       time.Time
	national bool
	state    string
}

// traits sono i numeri con cui un socio concorre ai profili.
type traits struct {
	Stamps   int
	Regions  int // regioni vere diverse
	National int // timbri di eventi nazionali
	Months   int // mesi diversi, ora di Roma
	// Regional sono i timbri di eventi non nazionali in una regione
	// italiana; Home quelli tra loro nella regione (accorpata) del socio.
	Regional int
	Home     int
}

// traitsOf calcola i tratti di un socio, la cui regione accorpata e'
// region ("" se non ce l'ha: allora Home resta zero).
func traitsOf(list []traitInput, region string) traits {
	t := traits{Stamps: len(list)}
	regions := map[string]bool{}
	months := map[time.Month]bool{}
	for _, s := range list {
		months[s.at.In(rome).Month()] = true
		if s.national {
			t.National++
		}
		if s.state == "" {
			continue
		}
		regions[s.state] = true
		if !s.national {
			t.Regional++
			if region != "" && regionkey.OfPositionState(s.state) == region {
				t.Home++
			}
		}
	}
	t.Regions, t.Months = len(regions), len(months)
	return t
}

// values sono i tratti grezzi, quelli su cui si confrontano i soci. Per la
// colonna del gruppo e' la quota dei timbri regionali presi in casa.
func (t traits) values() [traitCount]float64 {
	var v [traitCount]float64
	v[traitRegions] = float64(t.Regions)
	v[traitNational] = float64(t.National)
	v[traitMonths] = float64(t.Months)
	if t.Regional > 0 {
		v[traitPillar] = float64(t.Home) / float64(t.Regional)
	}
	return v
}

// eligible dice per ogni tratto se il socio raggiunge il minimo.
func (t traits) eligible() [traitCount]bool {
	var e [traitCount]bool
	e[traitRegions] = t.Regions >= 2
	e[traitNational] = t.National >= 1
	e[traitMonths] = t.Months >= 3
	e[traitPillar] = t.Regional >= 3 && 4*t.Home >= 3*t.Regional
	return e
}

// population sono i soci con cui ci si confronta: iscrizione attiva e
// almeno 3 timbri nell'anno. Per ogni tratto i valori ordinati, e i tratti
// di ognuno per togliere il socio dal confronto con se stesso.
type population struct {
	sorted [traitCount][]float64
	byUser map[string][traitCount]float64
}

func newPopulation(members map[string]traits) *population {
	p := &population{byUser: make(map[string][traitCount]float64, len(members))}
	for id, t := range members {
		v := t.values()
		p.byUser[id] = v
		for i := range v {
			p.sorted[i] = append(p.sorted[i], v[i])
		}
	}
	for i := range p.sorted {
		sort.Float64s(p.sorted[i])
	}
	return p
}

// scores e' il punteggio di ogni tratto: la quota degli altri soci della
// popolazione che il socio supera strettamente (come PERCENT_RANK), zero
// sotto il minimo. I tratti del socio sono quelli appena calcolati; se e'
// nella popolazione, la sua riga (forse di qualche minuto prima) non conta.
func (p *population) scores(userID string, t traits) [traitCount]float64 {
	var s [traitCount]float64
	if p == nil {
		return s
	}
	v, ok := t.values(), t.eligible()
	self, inPop := p.byUser[userID]
	for i := range s {
		if !ok[i] {
			continue
		}
		others := len(p.sorted[i])
		below := sort.SearchFloat64s(p.sorted[i], v[i]) // valori < v
		if inPop {
			others--
			if self[i] < v[i] {
				below--
			}
		}
		if others > 0 {
			s[i] = float64(below) / float64(others)
		}
	}
	return s
}

// chooseProfile sceglie tra i tratti sopra il minimo quello con il
// punteggio piu' alto; a parita' vale l'ordine dei tratti. Nessun tratto
// sopra il minimo: nuova leva.
func chooseProfile(scores [traitCount]float64, eligible [traitCount]bool) string {
	best := -1
	for i := 0; i < traitCount; i++ {
		if eligible[i] && (best < 0 || scores[i] > scores[best]) {
			best = i
		}
	}
	if best < 0 {
		return ProfileNewcomer
	}
	return traitProfiles[best]
}

// assignProfile e' il profilo del socio userID con i tratti t.
func assignProfile(p *population, userID string, t traits) string {
	return chooseProfile(p.scores(userID, t), t.eligible())
}
