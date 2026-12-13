package recap

import (
	"fmt"
	"sync"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"mensadb/tools/leaderboard"
	"mensadb/tools/regionkey"
)

// sharedTTL e' quanto restano in memoria le parti uguali per tutti. La
// pagina chiede un socio alla volta: chi ne apre dieci di fila non deve
// rifare dieci volte le query su tutti i riscatti dell'anno, e qualche
// minuto di ritardo su numeri dell'intera associazione non si vede.
const sharedTTL = 5 * time.Minute

// shared sono le parti del recap uguali per tutti i soci di un anno.
type shared struct {
	loadedAt time.Time
	// stampUsers: per timbro, i soci che lo hanno riscattato nell'anno.
	stampUsers map[string]map[string]bool
	// events sono gli eventi dell'anno in ordine di data; eventPeople, per
	// evento, chi ne ha il timbro.
	events      []eventRow
	eventPeople map[string]map[string]bool
	association Association
	population  *population
}

// redemptionsOf e' quanti soci hanno riscattato il timbro nell'anno, il
// socio compreso anche se il suo riscatto e' piu' recente del calcolo.
func (sh *shared) redemptionsOf(stampID, userID string) int {
	users := sh.stampUsers[stampID]
	if users[userID] {
		return len(users)
	}
	return len(users) + 1
}

// sharedMu tiene un calcolo alla volta: con la cache scaduta, dieci
// richieste insieme aspettano il primo invece di rifare tutte le query.
var sharedMu sync.Mutex

// sharedFor ritorna le parti comuni dell'anno, dalla memoria dell'app
// (app.Store, quindi una cache per istanza) se hanno meno di sharedTTL.
func sharedFor(app core.App, year int) (*shared, error) {
	key := fmt.Sprintf("recap.shared.%d", year)
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if sh, ok := app.Store().Get(key).(*shared); ok && time.Since(sh.loadedAt) < sharedTTL {
		return sh, nil
	}
	sh, err := loadShared(app, yearWindow(year))
	if err != nil {
		return nil, err
	}
	app.Store().Set(key, sh)
	return sh, nil
}

func loadShared(app core.App, w window) (*shared, error) {
	params := dbx.Params(w.params())
	var redemptions []redemptionRow
	if err := app.DB().NewQuery(redemptionsSQL).Bind(params).All(&redemptions); err != nil {
		return nil, fmt.Errorf("riscatti: %w", err)
	}
	var events []eventRow
	if err := app.DB().NewQuery(eventsSQL).Bind(params).All(&events); err != nil {
		return nil, fmt.Errorf("eventi: %w", err)
	}
	var people []eventPersonRow
	if err := app.DB().NewQuery(eventPeopleSQL).Bind(params).All(&people); err != nil {
		return nil, fmt.Errorf("partecipanti: %w", err)
	}

	sh := &shared{
		loadedAt:    time.Now(),
		stampUsers:  map[string]map[string]bool{},
		events:      events,
		eventPeople: map[string]map[string]bool{},
	}
	byUser := map[string][]traitInput{}
	area := map[string]string{}
	for _, r := range redemptions {
		if sh.stampUsers[r.Stamp] == nil {
			sh.stampUsers[r.Stamp] = map[string]bool{}
		}
		sh.stampUsers[r.Stamp][r.User] = true
		if r.Active == 0 {
			continue
		}
		area[r.User] = r.Area
		byUser[r.User] = append(byUser[r.User], traitInput{at: parseTime(r.Created), national: r.National != 0, state: validState(r.State)})
	}
	for _, p := range people {
		if sh.eventPeople[p.Event] == nil {
			sh.eventPeople[p.Event] = map[string]bool{}
		}
		sh.eventPeople[p.Event][p.User] = true
	}

	// La popolazione dei profili: iscrizione attiva e almeno 3 timbri,
	// la stessa base delle misure fatte sui dati veri.
	members := map[string]traits{}
	for user, list := range byUser {
		if len(list) >= 3 {
			members[user] = traitsOf(list, regionkey.OfRegistryArea(area[user]))
		}
	}
	sh.population = newPopulation(members)
	sh.association = associationOf(events, len(sh.stampUsers), len(redemptions))
	// La regione piu' attiva e` la prima della classifica delle regioni,
	// ricalcolata sull'anno solare invece che sulla stagione: lo stesso
	// calcolo (partecipazione, comunita', nazionali ospitati), non un
	// conteggio di eventi o di timbri. La classifica serve a quello.
	ranking, err := leaderboard.RegionsBetween(app, params["start"].(string), params["end"].(string))
	if err != nil {
		return nil, err
	}
	if len(ranking) > 0 && ranking[0].Score > 0 {
		sh.association.TopRegion = ranking[0].Region
	}
	return sh, nil
}

// associationOf: gli eventi dell'anno, i timbri diversi e i riscatti, e le
// regioni (vere, positions.state) con almeno un evento. La regione piu'
// attiva la mette loadShared, dalla classifica delle regioni.
func associationOf(events []eventRow, stamps, attendances int) Association {
	a := Association{Events: len(events), Stamps: stamps, Attendances: attendances}
	regions := map[string]bool{}
	for _, e := range events {
		if s := validState(e.State); s != "" {
			regions[s] = true
		}
	}
	a.Regions = len(regions)
	return a
}
