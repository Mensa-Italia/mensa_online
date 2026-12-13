package recap

import (
	_ "embed"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"mensadb/tools/regionkey"
)

var (
	//go:embed sql/member.sql
	memberSQL string
	//go:embed sql/stamps.sql
	stampsSQL string
	//go:embed sql/redemptions.sql
	redemptionsSQL string
	//go:embed sql/events.sql
	eventsSQL string
	//go:embed sql/event_people.sql
	eventPeopleSQL string
	//go:embed sql/next_events.sql
	nextEventsSQL string
)

type memberRow struct {
	ID           string `db:"id"`
	Name         string `db:"name"`
	Active       int    `db:"active"`
	RegistryName string `db:"registry_name"`
	Area         string `db:"area"`
	Province     string `db:"province"`
	Hidden       int    `db:"hidden"`
}

// displayName e' il nome dell'account, come lo mostra l'app; il registro
// soci solo se l'account non ne ha uno.
func (m memberRow) displayName() string {
	if n := strings.TrimSpace(m.Name); n != "" {
		return n
	}
	return strings.TrimSpace(m.RegistryName)
}

func loadMember(app core.App, userID string) (memberRow, error) {
	var m memberRow
	err := app.DB().NewQuery(memberSQL).Bind(dbx.Params{"user": userID}).One(&m)
	return m, err
}

type stampRow struct {
	ID          string  `db:"id"`
	Image       string  `db:"image"`
	Description string  `db:"description"`
	Ink         string  `db:"ink"`
	Created     string  `db:"created"`
	EventID     string  `db:"event_id"`
	EventName   string  `db:"event_name"`
	National    int     `db:"national"`
	HasPosition int     `db:"has_position"`
	Lat         float64 `db:"lat"`
	Lon         float64 `db:"lon"`
	State       string  `db:"state"`
	Address     string  `db:"address"`
}

func (s stampRow) at() time.Time { return parseTime(s.Created) }

// hasPoint: la posizione c'e' e ha coordinate (0,0 vuol dire mai
// impostate).
func (s stampRow) hasPoint() bool {
	return s.HasPosition != 0 && (s.Lat != 0 || s.Lon != 0)
}

func loadStamps(app core.App, userID string, w window) ([]stampRow, error) {
	params := dbx.Params(w.params())
	params["user"] = userID
	var rows []stampRow
	err := app.DB().NewQuery(stampsSQL).Bind(params).All(&rows)
	return rows, err
}

type redemptionRow struct {
	User     string `db:"user"`
	Stamp    string `db:"stamp"`
	Created  string `db:"created"`
	National int    `db:"national"`
	State    string `db:"state"`
	Active   int    `db:"active"`
	Area     string `db:"area"`
}

type eventRow struct {
	ID           string  `db:"id"`
	Name         string  `db:"name"`
	WhenStart    string  `db:"when_start"`
	Owner        string  `db:"owner"`
	National     int     `db:"national"`
	HasPosition  int     `db:"has_position"`
	Lat          float64 `db:"lat"`
	Lon          float64 `db:"lon"`
	State        string  `db:"state"`
	Address      string  `db:"address"`
	OfficeRegion string  `db:"office_region"`
}

func (e eventRow) hasPoint() bool {
	return e.HasPosition != 0 && (e.Lat != 0 || e.Lon != 0)
}

// inRegion dice se l'evento e' della regione accorpata region: per
// l'indirizzo (positions.state) o per la sede che lo organizza.
func (e eventRow) inRegion(region string) bool {
	if region == "" {
		return false
	}
	if s := validState(e.State); s != "" && regionkey.OfPositionState(s) == region {
		return true
	}
	return e.OfficeRegion != "" && regionkey.Of(e.OfficeRegion) == region
}

type eventPersonRow struct {
	Event string `db:"event"`
	User  string `db:"user"`
}

// loadNextEvent e' il primo evento dopo now nella regione del socio.
func loadNextEvent(app core.App, region string, now time.Time) (*NextEvent, error) {
	var rows []eventRow
	if err := app.DB().NewQuery(nextEventsSQL).Bind(dbx.Params{"now": now.UTC().Format(sqlLayout)}).All(&rows); err != nil {
		return nil, err
	}
	for _, e := range rows {
		if !e.inRegion(region) {
			continue
		}
		n := &NextEvent{ID: e.ID, Label: e.Name, WhenStart: parseTime(e.WhenStart).In(rome).Format(localLayout)}
		if e.hasPoint() {
			n.City = cityOf(e.Address, e.State, e.Lat, e.Lon)
		}
		return n, nil
	}
	return nil, nil
}

// parseTime legge una data di PocketBase ("2026-01-01 00:00:00.000Z").
func parseTime(s string) time.Time {
	dt, err := types.ParseDateTime(s)
	if err != nil {
		return time.Time{}
	}
	return dt.Time()
}
