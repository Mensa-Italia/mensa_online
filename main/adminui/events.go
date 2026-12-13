package adminui

import (
	"errors"
	"fmt"
	"mensadb/tools/regionkey"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // il fuso di Roma per i filtri per data, anche senza tzdata nell'immagine

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Vista Eventi della dashboard: elenco con filtri e conteggi (questo file) e
// scheda del singolo evento con tutto quello che vi e` collegato
// (events_detail.go). Solo lettura.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/events", listEvents)
		g.GET("/events/filters", eventFilters)
		g.GET("/events/{id}", getEvent)
	})
}

const (
	eventsDefaultPerPage = 30
	eventsMaxPerPage     = 100
)

// eventRegionSQL e` la chiave di regione dell'evento (tools/regionkey): quella
// della sezione se c'e`, altrimenti quella dell'indirizzo.
var eventRegionSQL = "CASE WHEN COALESCE(lo.region, '') != '' THEN (" + regionkey.OfficeRegionSQL("lo.region") +
	") WHEN COALESCE(p.state, '') NOT IN ('', 'NaN') THEN (" + regionkey.PositionStateSQL("p.state") + ") ELSE '' END"

// eventEndSQL e` la fine dell'evento, o l'inizio se la fine manca.
const eventEndSQL = "COALESCE(NULLIF(e.when_end, ''), e.when_start)"

// eventsQuery sono i filtri dell'elenco, dalla query string.
type eventsQuery struct {
	Q string
	// Period: "" (tutti), "future" (in corso o futuri), "past", "range".
	Period string
	// From e To (YYYY-MM-DD, ora di Roma, estremi inclusi) valgono con
	// Period "range": eventi che si sovrappongono all'intervallo.
	From, To string
	// tri-stato: nil = indifferente
	National, Spot, Public *bool
	LocalOffice            string
	Region                 string
	// Owner e` un id utente o un pezzo di nome o email.
	Owner string
	// Sort: "-when_start" (default), "when_start", "-redemptions".
	Sort    string
	Page    int
	PerPage int
}

func parseTriState(s string) *bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "si", "yes":
		v := true
		return &v
	case "false", "0", "no":
		v := false
		return &v
	}
	return nil
}

func parseEventsQuery(v url.Values) eventsQuery {
	q := eventsQuery{
		Q:           strings.TrimSpace(v.Get("q")),
		Period:      v.Get("period"),
		From:        strings.TrimSpace(v.Get("from")),
		To:          strings.TrimSpace(v.Get("to")),
		National:    parseTriState(v.Get("national")),
		Spot:        parseTriState(v.Get("spot")),
		Public:      parseTriState(v.Get("public")),
		LocalOffice: strings.TrimSpace(v.Get("local_office")),
		Region:      strings.TrimSpace(v.Get("region")),
		Owner:       strings.TrimSpace(v.Get("owner")),
		Sort:        v.Get("sort"),
	}
	q.Page, _ = strconv.Atoi(v.Get("page"))
	if q.Page < 1 {
		q.Page = 1
	}
	q.PerPage, _ = strconv.Atoi(v.Get("perPage"))
	if q.PerPage < 1 {
		q.PerPage = eventsDefaultPerPage
	}
	if q.PerPage > eventsMaxPerPage {
		q.PerPage = eventsMaxPerPage
	}
	return q
}

// likePattern: s cercato come sottostringa, con % e _ presi alla lettera
// (va usato con ESCAPE '\').
func likePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// errBadDate: data del filtro non valida (risposta 400).
var errBadDate = errors.New("data non valida")

func romeLocation() *time.Location {
	if loc, err := time.LoadLocation("Europe/Rome"); err == nil {
		return loc
	}
	return time.UTC
}

// dayStart: mezzanotte (ora di Roma) del giorno YYYY-MM-DD, nel formato
// delle date di PocketBase.
func dayStart(day string, addDays int) (string, error) {
	t, err := time.ParseInLocation("2006-01-02", day, romeLocation())
	if err != nil {
		return "", fmt.Errorf("%w: %q, usa AAAA-MM-GG", errBadDate, day)
	}
	d, err := types.ParseDateTime(t.AddDate(0, 0, addDays))
	if err != nil {
		return "", err
	}
	return d.String(), nil
}

// where costruisce la clausola WHERE (senza la parola) sulle tabelle con gli
// alias di eventsFromSQL. Errore solo per date non valide.
func (q eventsQuery) where(now time.Time) (string, dbx.Params, error) {
	var conds []string
	params := dbx.Params{}

	if q.Q != "" {
		conds = append(conds, `(e.name LIKE {:q} ESCAPE '\' OR e.id = {:qid})`)
		params["q"] = likePattern(q.Q)
		params["qid"] = q.Q
	}

	nowDT, err := types.ParseDateTime(now)
	if err != nil {
		return "", nil, err
	}
	switch q.Period {
	case "future":
		conds = append(conds, eventEndSQL+" >= {:now}")
		params["now"] = nowDT.String()
	case "past":
		conds = append(conds, eventEndSQL+" < {:now}")
		params["now"] = nowDT.String()
	case "range":
		if q.From != "" {
			from, err := dayStart(q.From, 0)
			if err != nil {
				return "", nil, err
			}
			conds = append(conds, eventEndSQL+" >= {:from}")
			params["from"] = from
		}
		if q.To != "" {
			to, err := dayStart(q.To, 1)
			if err != nil {
				return "", nil, err
			}
			conds = append(conds, "e.when_start < {:to}")
			params["to"] = to
		}
	}

	for _, f := range []struct {
		col string
		val *bool
	}{{"is_national", q.National}, {"is_spot", q.Spot}, {"is_public", q.Public}} {
		if f.val != nil {
			conds = append(conds, fmt.Sprintf("COALESCE(e.%s, FALSE) = {:%s}", f.col, f.col))
			params[f.col] = *f.val
		}
	}

	if q.LocalOffice != "" {
		conds = append(conds, "e.local_office = {:lo}")
		params["lo"] = q.LocalOffice
	}
	if q.Region != "" {
		conds = append(conds, "("+eventRegionSQL+") = {:region}")
		params["region"] = q.Region
	}
	if q.Owner != "" {
		conds = append(conds, `(e.owner = {:owner} OR u.name LIKE {:ownerLike} ESCAPE '\' OR u.email LIKE {:ownerLike} ESCAPE '\')`)
		params["owner"] = q.Owner
		params["ownerLike"] = likePattern(q.Owner)
	}

	if len(conds) == 0 {
		return "1 = 1", params, nil
	}
	return strings.Join(conds, " AND "), params, nil
}

func (q eventsQuery) orderBy() string {
	switch q.Sort {
	case "when_start":
		return "e.when_start ASC, e.id ASC"
	case "-redemptions":
		return "redemptions DESC, e.when_start DESC, e.id DESC"
	}
	return "e.when_start DESC, e.id DESC"
}

const eventsFromSQL = `
FROM events e
LEFT JOIN local_offices lo ON lo.id = e.local_office
LEFT JOIN positions p ON p.id = e.position
LEFT JOIN users u ON u.id = e.owner`

type eventListItem struct {
	ID         string `db:"id" json:"id"`
	Name       string `db:"name" json:"name"`
	WhenStart  string `db:"when_start" json:"when_start"`
	WhenEnd    string `db:"when_end" json:"when_end"`
	IsNational bool   `db:"is_national" json:"is_national"`
	IsSpot     bool   `db:"is_spot" json:"is_spot"`
	IsPublic   bool   `db:"is_public" json:"is_public"`
	HasImage   bool   `db:"has_image" json:"has_image"`

	LocalOfficeID   string `db:"local_office_id" json:"local_office_id"`
	LocalOfficeName string `db:"local_office_name" json:"local_office_name"`
	Region          string `db:"region" json:"region"`
	PositionName    string `db:"position_name" json:"position_name"`
	PositionState   string `db:"position_state" json:"position_state"`

	OwnerID    string `db:"owner_id" json:"owner_id"`
	OwnerName  string `db:"owner_name" json:"owner_name"`
	OwnerEmail string `db:"owner_email" json:"owner_email"`

	// timbri collegati con stamp.event e riscatti di quei timbri
	Stamps      int `db:"stamps" json:"stamps"`
	Redemptions int `db:"redemptions" json:"redemptions"`
	// righe di events_schedule_subscribers sul programma dell'evento
	Subscriptions int `db:"subscriptions" json:"subscriptions"`
	// tickets con internal_ref_id "event:<id>"
	Tickets int `db:"tickets" json:"tickets"`
}

type eventsPage struct {
	Page       int             `json:"page"`
	PerPage    int             `json:"perPage"`
	TotalItems int             `json:"totalItems"`
	TotalPages int             `json:"totalPages"`
	Items      []eventListItem `json:"items"`
}

// queryEvents restituisce una pagina dell'elenco, conteggi compresi, con due
// query (conteggio totale e pagina).
func queryEvents(app core.App, q eventsQuery, now time.Time) (*eventsPage, error) {
	where, params, err := q.where(now)
	if err != nil {
		return nil, err
	}

	page := &eventsPage{Page: q.Page, PerPage: q.PerPage, Items: []eventListItem{}}

	if err := app.DB().NewQuery("SELECT COUNT(*)" + eventsFromSQL + " WHERE " + where).
		Bind(params).Row(&page.TotalItems); err != nil {
		return nil, err
	}
	page.TotalPages = (page.TotalItems + q.PerPage - 1) / q.PerPage

	sql := `SELECT
	e.id, e.name,
	COALESCE(e.when_start, '') AS when_start, COALESCE(e.when_end, '') AS when_end,
	COALESCE(e.is_national, FALSE) AS is_national,
	COALESCE(e.is_spot, FALSE) AS is_spot,
	COALESCE(e.is_public, FALSE) AS is_public,
	COALESCE(e.image, '') != '' AS has_image,
	COALESCE(lo.id, '') AS local_office_id, COALESCE(lo.name, '') AS local_office_name,
	(` + eventRegionSQL + `) AS region,
	COALESCE(p.name, '') AS position_name, COALESCE(p.state, '') AS position_state,
	COALESCE(u.id, '') AS owner_id, COALESCE(u.name, '') AS owner_name, COALESCE(u.email, '') AS owner_email,
	(SELECT COUNT(*) FROM stamp s WHERE s.event = e.id) AS stamps,
	(SELECT COUNT(*) FROM stamp_users su JOIN stamp s ON s.id = su.stamp WHERE s.event = e.id) AS redemptions,
	(SELECT COUNT(*) FROM events_schedule_subscribers ess JOIN events_schedule es ON es.id = ess.event_schedule WHERE es.event = e.id) AS subscriptions,
	(SELECT COUNT(*) FROM tickets t WHERE t.internal_ref_id = 'event:' || e.id) AS tickets` +
		eventsFromSQL + " WHERE " + where +
		" ORDER BY " + q.orderBy() +
		fmt.Sprintf(" LIMIT %d OFFSET %d", q.PerPage, (q.Page-1)*q.PerPage)

	if err := app.DB().NewQuery(sql).Bind(params).All(&page.Items); err != nil {
		return nil, err
	}
	return page, nil
}

func listEvents(e *core.RequestEvent) error {
	q := parseEventsQuery(e.Request.URL.Query())
	page, err := queryEvents(e.App, q, time.Now())
	if err != nil {
		if errors.Is(err, errBadDate) {
			return e.BadRequestError(err.Error(), nil)
		}
		return e.InternalServerError("Lettura degli eventi non riuscita.", err)
	}
	return e.JSON(http.StatusOK, page)
}

type localOfficeOption struct {
	ID     string `db:"id" json:"id"`
	Name   string `db:"name" json:"name"`
	Region string `db:"region" json:"region"`
}

type eventFiltersResponse struct {
	LocalOffices []localOfficeOption `json:"local_offices"`
	// Regions sono le chiavi di regione (tools/regionkey) presenti negli eventi.
	Regions []string `json:"regions"`
}

func loadEventFilters(app core.App) (*eventFiltersResponse, error) {
	resp := &eventFiltersResponse{LocalOffices: []localOfficeOption{}, Regions: []string{}}
	if err := app.DB().NewQuery(
		"SELECT id, COALESCE(name, '') AS name, COALESCE(region, '') AS region FROM local_offices ORDER BY name",
	).All(&resp.LocalOffices); err != nil {
		return nil, err
	}

	var rows []struct {
		Region string `db:"region"`
	}
	if err := app.DB().NewQuery(
		"SELECT DISTINCT (" + eventRegionSQL + ") AS region" + eventsFromSQL,
	).All(&rows); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Region != "" {
			resp.Regions = append(resp.Regions, r.Region)
		}
	}
	sort.Strings(resp.Regions)
	return resp, nil
}

func eventFilters(e *core.RequestEvent) error {
	resp, err := loadEventFilters(e.App)
	if err != nil {
		return e.InternalServerError("Lettura dei filtri non riuscita.", err)
	}
	return e.JSON(http.StatusOK, resp)
}
