package recap

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"mensadb/tools/stamps"
)

// checkInvariants verifica che un recap sia coerente con se stesso: slide
// accese secondo i dati, numeri che si tengono tra le slide. Vale per cio'
// che esce da Build e per i recap di prova di Fixture, cosi' contratto e
// implementazione non divergono.
func checkInvariants(r *Recap) error {
	n := len(r.Stamps)
	if r.Stamps == nil {
		return fmt.Errorf("Stamps nil: deve essere un elenco, anche vuoto")
	}
	if want := slidesFor(n, r.Map != nil, r.Organizer != nil, r.LocalGroup != nil); !slices.Equal(r.Slides, want) {
		return fmt.Errorf("slide %v, attese %v", r.Slides, want)
	}

	// Timbri: in ordine di riscatto, dentro l'anno, inchiostro valido.
	from := strconv.Itoa(r.Year) + "-01-01T00:00"
	to := strconv.Itoa(r.Year+1) + "-01-01T00:00"
	for i, s := range r.Stamps {
		if s.RedeemedAt < from || s.RedeemedAt >= to {
			return fmt.Errorf("timbro %s riscattato %s, fuori dal %d", s.ID, s.RedeemedAt, r.Year)
		}
		if i > 0 && s.RedeemedAt < r.Stamps[i-1].RedeemedAt {
			return fmt.Errorf("timbri non in ordine di riscatto: %s dopo %s", s.ID, r.Stamps[i-1].ID)
		}
		if !stamps.Ink(s.Ink).Valid() {
			return fmt.Errorf("timbro %s: inchiostro %q", s.ID, s.Ink)
		}
		if s.Redemptions < 1 {
			return fmt.Errorf("timbro %s: %d riscatti, lui compreso", s.ID, s.Redemptions)
		}
		if s.EventID == "" && (s.Region != "" || s.Position != nil || s.City != "" || s.IsNational) {
			return fmt.Errorf("timbro %s senza evento con dati dell'evento", s.ID)
		}
	}

	// Mappa: le regioni dei timbri, nell'ordine della prima visita.
	var regions []string
	for _, s := range r.Stamps {
		if name := mapRegionName(s.Region); name != "" && !slices.Contains(regions, name) {
			regions = append(regions, name)
		}
	}
	switch {
	case len(regions) == 0 && r.Map != nil:
		return fmt.Errorf("mappa senza timbri in una regione")
	case len(regions) > 0 && r.Map == nil:
		return fmt.Errorf("mappa mancante con %d regioni", len(regions))
	case r.Map != nil:
		if !slices.Equal(r.Map.Regions, regions) {
			return fmt.Errorf("regioni della mappa %v, attese %v", r.Map.Regions, regions)
		}
		wantFar := r.Member.Home != nil && len(regions) >= 2
		if (r.Map.Farthest != nil) != wantFar {
			return fmt.Errorf("piu' lontano presente=%v, atteso %v", r.Map.Farthest != nil, wantFar)
		}
		if f := r.Map.Farthest; f != nil {
			if km := roundTen(haversineKm(*r.Member.Home, f.Position)); km != f.Km {
				return fmt.Errorf("piu' lontano a %d km, calcolati %d", f.Km, km)
			}
			for _, s := range r.Stamps {
				if s.Position != nil && haversineKm(*r.Member.Home, *s.Position) > haversineKm(*r.Member.Home, f.Position)+0.001 {
					return fmt.Errorf("%q e' piu' lontano di %q", s.Label, f.Label)
				}
			}
		}
	}

	// Mese.
	if (r.Month != nil) != (n >= 3) {
		return fmt.Errorf("mese presente=%v con %d timbri", r.Month != nil, n)
	}
	if m := r.Month; m != nil {
		var counts [12]int
		night, morning := 0, 0
		for _, s := range r.Stamps {
			at, err := time.Parse(localLayout, s.RedeemedAt)
			if err != nil {
				return err
			}
			counts[at.Month()-1]++
			if at.Hour() < 4 {
				night++
			}
			if at.Hour() >= 5 && at.Hour() <= 8 {
				morning++
			}
		}
		best, active := bestMonth(counts)
		if counts != m.Counts || best != m.Best || active != m.ActiveMonths {
			return fmt.Errorf("mese %+v, atteso conteggi %v migliore %d attivi %d", m, counts, best, active)
		}
		if night != m.NightStamps || morning != m.MorningStamps {
			return fmt.Errorf("notte/alba %d/%d, attesi %d/%d", m.NightStamps, m.MorningStamps, night, morning)
		}
	}

	// Profilo.
	if (r.Profile != nil) != (n >= 3) {
		return fmt.Errorf("profilo presente=%v con %d timbri", r.Profile != nil, n)
	}
	if p := r.Profile; p != nil {
		national := 0
		for _, s := range r.Stamps {
			if s.IsNational {
				national++
			}
		}
		switch p.Key {
		case ProfileGlobetrotter:
			if p.Value != len(regions) || !slices.Equal(p.Regions, regions) || p.Value < 2 {
				return fmt.Errorf("giramondo %+v con regioni %v", p, regions)
			}
		case ProfileNational:
			if p.Value != national || p.Value < 1 {
				return fmt.Errorf("nazionali %+v con %d timbri nazionali", p, national)
			}
		case ProfileRegular:
			if p.Value != r.Month.ActiveMonths || p.Total != 12 || p.Value < 3 {
				return fmt.Errorf("presenza fissa %+v con %d mesi", p, r.Month.ActiveMonths)
			}
		case ProfilePillar:
			if p.Total < 3 || p.Value > p.Total || 4*p.Value < 3*p.Total || r.Member.Region == "" {
				return fmt.Errorf("colonna del gruppo %+v", p)
			}
		case ProfileNewcomer:
			if p.Value != 0 || p.Total != 0 {
				return fmt.Errorf("nuova leva con numeri %+v", p)
			}
		default:
			return fmt.Errorf("profilo %q sconosciuto", p.Key)
		}
		if p.Key != ProfileGlobetrotter && len(p.Regions) > 0 {
			return fmt.Errorf("regioni nel profilo %s", p.Key)
		}
	}

	// Compagnia.
	if (r.Company != nil) != (n >= 1) {
		return fmt.Errorf("compagnia presente=%v con %d timbri", r.Company != nil, n)
	}
	if c := r.Company; c != nil {
		busiest := Stamp{}
		for _, s := range r.Stamps {
			if s.Redemptions > busiest.Redemptions {
				busiest = s
			}
		}
		if c.BusiestPeople != busiest.Redemptions || c.BusiestLabel != busiest.Label {
			return fmt.Errorf("piu' affollato %q (%d), atteso %q (%d)", c.BusiestLabel, c.BusiestPeople, busiest.Label, busiest.Redemptions)
		}
		if c.Members < c.BusiestPeople-1 {
			return fmt.Errorf("%d soci in compagnia, ma il timbro piu' affollato ne ha %d oltre a lui", c.Members, c.BusiestPeople-1)
		}
	}

	// Organizzatore.
	if o := r.Organizer; o != nil {
		sum := 0
		for i, e := range o.Top {
			sum += e.People
			if i > 0 && e.People > o.Top[i-1].People {
				return fmt.Errorf("eventi organizzati non in ordine: %+v", o.Top)
			}
		}
		if o.Events < 1 || len(o.Top) > 3 || len(o.Top) > o.Events || sum > o.People {
			return fmt.Errorf("organizzatore incoerente: %+v", o)
		}
	}

	// Gruppo locale.
	if (r.LocalGroup != nil) != (r.Member.Region != "") {
		return fmt.Errorf("gruppo locale presente=%v con regione %q", r.LocalGroup != nil, r.Member.Region)
	}
	if lg := r.LocalGroup; lg != nil {
		if lg.Region != r.Member.Region {
			return fmt.Errorf("gruppo locale di %q, socio di %q", lg.Region, r.Member.Region)
		}
		if lg.TopPercent != topPercent(n, r.Member.HiddenFromLeaderboard) {
			return fmt.Errorf("gradino %d con %d timbri (nascosto %v)", lg.TopPercent, n, r.Member.HiddenFromLeaderboard)
		}
		events, attended := 0, 0
		for i, c := range lg.Cities {
			events += c.Events
			attended += c.Attended
			if c.Attended > c.Events || i > 0 && c.Events > lg.Cities[i-1].Events {
				return fmt.Errorf("citta' incoerenti: %+v", lg.Cities)
			}
		}
		if lg.Attended > lg.Events || events > lg.Events || attended > lg.Attended {
			return fmt.Errorf("gruppo locale incoerente: %+v", lg)
		}
		if n == 0 && lg.Attended != 0 {
			return fmt.Errorf("senza timbri ma presente a %d eventi", lg.Attended)
		}
	}
	if r.Member.Region == "" && r.NextEvent != nil {
		return fmt.Errorf("prossimo evento senza regione")
	}

	a := r.Association
	if a.Attendances < a.Stamps || a.Regions > 20 || (a.Regions > 0) != (a.TopRegion != "") {
		return fmt.Errorf("associazione incoerente: %+v", a)
	}
	return nil
}

func TestFixturesRespectInvariants(t *testing.T) {
	for _, name := range []string{FixtureFull, FixtureNoStamps} {
		r := Fixture(name)
		if r == nil {
			t.Fatalf("Fixture(%q) nil", name)
		}
		if err := checkInvariants(r); err != nil {
			t.Errorf("Fixture(%q): %v", name, err)
		}
	}
	if Fixture("nessuno") != nil {
		t.Error("Fixture di un nome che non c'e' deve essere nil")
	}
}
