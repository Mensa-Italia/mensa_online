package recap

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"mensadb/tools/regionkey"
	"mensadb/tools/stamps"
)

// ErrNotImplemented non viene piu' restituito: resta perche' chi mostra il
// recap lo controllava quando il calcolo era uno stub.
var ErrNotImplemented = errors.New("recap: calcolo non ancora implementato")

// ErrUserNotFound: nessun socio con quell'id.
var ErrUserNotFound = errors.New("recap: socio non trovato")

// systemAccount e' l'account di sistema (5366): non e' un socio, non conta
// in nessun conteggio e non ha un recap.
const systemAccount = "5366"

// HasRecap dice se per quell'id si puo` chiedere un recap: non per un id
// vuoto ne' per l'account di sistema. Chi mostra o annuncia il recap lo
// chiede prima, cosi` non propone una pagina che poi non c'e`.
func HasRecap(userID string) bool {
	return userID != "" && userID != systemAccount
}

// Build calcola il recap del socio userID per l'anno solare year.
func Build(app core.App, userID string, year int) (*Recap, error) {
	return build(app, userID, year, time.Now())
}

// build e' Build con l'orologio passato da fuori: now decide solo il
// prossimo evento.
func build(app core.App, userID string, year int, now time.Time) (*Recap, error) {
	if !HasRecap(userID) {
		return nil, ErrUserNotFound
	}
	w := yearWindow(year)

	m, err := loadMember(app, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("recap: socio %s: %w", userID, err)
	}
	own, err := loadStamps(app, userID, w)
	if err != nil {
		return nil, fmt.Errorf("recap: timbri di %s: %w", userID, err)
	}
	sh, err := sharedFor(app, year)
	if err != nil {
		return nil, fmt.Errorf("recap: dati dell'associazione %d: %w", year, err)
	}

	region := regionkey.OfRegistryArea(m.Area)
	r := &Recap{
		Year: year,
		Member: Member{
			ID:                    m.ID,
			Name:                  m.displayName(),
			Region:                region,
			HiddenFromLeaderboard: m.Hidden != 0,
			MembershipActive:      m.Active != 0,
		},
		Stamps:      make([]Stamp, 0, len(own)),
		Association: sh.association,
	}
	if p, ok := lookupProvince(m.Province); ok {
		r.Member.Home = &Point{Lat: p.Lat, Lon: p.Lon}
	}

	inputs := make([]traitInput, 0, len(own))
	attended := map[string]bool{}
	for _, s := range own {
		at := s.at()
		st := Stamp{
			ID:          s.ID,
			Label:       s.Description,
			RedeemedAt:  at.In(rome).Format(localLayout),
			Redemptions: sh.redemptionsOf(s.ID, userID),
		}
		if s.Image != "" {
			st.Image = "/api/files/stamp/" + s.ID + "/" + s.Image
		}
		if s.EventID != "" {
			attended[s.EventID] = true
			st.EventID = s.EventID
			if s.EventName != "" {
				st.Label = s.EventName
			}
			st.IsNational = s.National != 0
			st.Region = validState(s.State)
			if s.hasPoint() {
				st.Position = &Point{Lat: s.Lat, Lon: s.Lon}
				st.City = cityOf(s.Address, s.State, s.Lat, s.Lon)
			}
		}
		st.Ink = string(stamps.Ink(s.Ink))
		if !stamps.Ink(s.Ink).Valid() {
			st.Ink = string(stamps.InkForEvent(st.IsNational))
		}
		r.Stamps = append(r.Stamps, st)
		inputs = append(inputs, traitInput{at: at, national: st.IsNational, state: st.Region})
	}
	n := len(r.Stamps)

	r.Map = mapOf(r.Stamps, r.Member.Home)
	if n >= 3 {
		r.Month = monthOf(r.Stamps)
		t := traitsOf(inputs, region)
		r.Profile = profileOf(assignProfile(sh.population, userID, t), t, r.Map)
	}
	if n >= 1 {
		r.Company = sh.companyOf(r.Stamps, userID)
	}
	r.Organizer = sh.organizerOf(userID)
	if region != "" {
		r.LocalGroup = sh.localGroupOf(region, attended)
		r.LocalGroup.TopPercent = topPercent(n, r.Member.HiddenFromLeaderboard)
		next, err := loadNextEvent(app, region, now)
		if err != nil {
			return nil, fmt.Errorf("recap: prossimo evento in %s: %w", region, err)
		}
		r.NextEvent = next
	}
	r.Slides = slidesFor(n, r.Map != nil, r.Organizer != nil, r.LocalGroup != nil)
	return r, nil
}

// mapOf costruisce la slide "Dove sei stato": nil senza timbri in una
// regione italiana. Le regioni hanno i nomi dei confini della mappa.
func mapOf(list []Stamp, home *Point) *Map {
	var regions []string
	seen := map[string]bool{}
	for _, s := range list {
		name := mapRegionName(s.Region)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		regions = append(regions, name)
	}
	if len(regions) == 0 {
		return nil
	}
	m := &Map{Regions: regions}
	if home == nil || len(regions) < 2 {
		return m
	}
	best := -1.0
	for _, s := range list {
		if s.Position == nil {
			continue
		}
		d := haversineKm(*home, *s.Position)
		if d > best {
			best = d
			m.Farthest = &Farthest{Label: s.Label, City: s.City, Position: *s.Position, Km: roundTen(d)}
		}
	}
	return m
}

// monthOf costruisce la slide "Il tuo mese" dagli istanti di riscatto.
func monthOf(list []Stamp) *Month {
	m := &Month{}
	for _, s := range list {
		at, err := time.ParseInLocation(localLayout, s.RedeemedAt, rome)
		if err != nil {
			continue
		}
		m.Counts[at.Month()-1]++
		switch h := at.Hour(); {
		case h < 4:
			m.NightStamps++
		case h >= 5 && h <= 8:
			// come stamps_morning delle medaglie: dalle 5:00 alle 8:59
			m.MorningStamps++
		}
	}
	m.Best, m.ActiveMonths = bestMonth(m.Counts)
	return m
}

// profileOf riempie i numeri della riga che spiega il profilo.
func profileOf(key string, t traits, mp *Map) *Profile {
	p := &Profile{Key: key}
	switch key {
	case ProfileGlobetrotter:
		p.Value = t.Regions
		if mp != nil {
			p.Regions = append([]string(nil), mp.Regions...)
		}
	case ProfileNational:
		p.Value = t.National
	case ProfileRegular:
		p.Value, p.Total = t.Months, 12
	case ProfilePillar:
		p.Value, p.Total = t.Home, t.Regional
	}
	return p
}

// companyOf: i soci con almeno un timbro in comune nell'anno e il timbro
// piu' riscattato. Il conteggio usa i riscatti dell'anno di quei timbri.
func (sh *shared) companyOf(list []Stamp, userID string) *Company {
	others := map[string]bool{}
	c := &Company{}
	for _, s := range list {
		for u := range sh.stampUsers[s.ID] {
			if u != userID {
				others[u] = true
			}
		}
		if s.Redemptions > c.BusiestPeople {
			c.BusiestPeople, c.BusiestLabel = s.Redemptions, s.Label
		}
	}
	c.Members = len(others)
	return c
}

// organizerOf: gli eventi dell'anno di cui il socio e' proprietario. Le
// persone sono i soci che hanno il timbro di quell'evento, lui escluso,
// riscattato quando che sia: un evento di fine dicembre si timbra anche a
// gennaio.
func (sh *shared) organizerOf(userID string) *Organizer {
	var o *Organizer
	for _, e := range sh.events {
		if e.Owner != userID {
			continue
		}
		if o == nil {
			o = &Organizer{Top: []OrganizedEvent{}}
		}
		people := 0
		for u := range sh.eventPeople[e.ID] {
			if u != userID {
				people++
			}
		}
		o.Events++
		o.People += people
		// Un evento senza nessuno non e' "il piu' partecipato".
		if people > 0 {
			o.Top = append(o.Top, OrganizedEvent{Label: e.Name, People: people})
		}
	}
	if o == nil {
		return nil
	}
	// sh.events e' in ordine di data: a parita' di persone vince il primo.
	sort.SliceStable(o.Top, func(i, j int) bool { return o.Top[i].People > o.Top[j].People })
	if len(o.Top) > 3 {
		o.Top = o.Top[:3]
	}
	return o
}

// localGroupOf: gli eventi dell'anno nella regione (accorpata) del socio.
// Un evento e' della regione se lo e' il suo indirizzo o la sede che lo
// organizza, come nella pagina "Gruppo locale" (tools/officestats): i
// nazionali tenuti nella regione contano, quelli altrove no. Un evento
// senza posizione, o tenuto fuori dall'Italia (una sede di confine che
// organizza a Lugano), conta solo per la sede e non finisce in nessuna
// citta': sulla sagoma della regione non avrebbe un posto.
func (sh *shared) localGroupOf(region string, attended map[string]bool) *LocalGroup {
	lg := &LocalGroup{Region: region, Cities: []CityEvents{}}
	type acc struct {
		city            CityEvents
		latSum, lonSum  float64
		points, ordinal int
	}
	byCity := map[string]*acc{}
	for _, e := range sh.events {
		if !e.inRegion(region) {
			continue
		}
		lg.Events++
		here := attended[e.ID]
		if here {
			lg.Attended++
		}
		if !e.hasPoint() || validState(e.State) == "" {
			continue
		}
		name := cityOf(e.Address, e.State, e.Lat, e.Lon)
		if name == "" {
			continue
		}
		a := byCity[name]
		if a == nil {
			a = &acc{city: CityEvents{City: name}, ordinal: len(byCity)}
			byCity[name] = a
		}
		a.city.Events++
		if here {
			a.city.Attended++
		}
		a.latSum += e.Lat
		a.lonSum += e.Lon
		a.points++
	}
	list := make([]*acc, 0, len(byCity))
	for _, a := range byCity {
		// Il punto della citta': il capoluogo se lo e', altrimenti la media
		// delle posizioni dei suoi eventi.
		if p, ok := capitalNamed(a.city.City); ok {
			a.city.Position = Point{Lat: p.Lat, Lon: p.Lon}
		} else {
			a.city.Position = Point{Lat: a.latSum / float64(a.points), Lon: a.lonSum / float64(a.points)}
		}
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i].city, list[j].city
		if a.Events != b.Events {
			return a.Events > b.Events
		}
		if a.Attended != b.Attended {
			return a.Attended > b.Attended
		}
		return list[i].ordinal < list[j].ordinal
	})
	for _, a := range list {
		lg.Cities = append(lg.Cities, a.city)
	}
	return lg
}
