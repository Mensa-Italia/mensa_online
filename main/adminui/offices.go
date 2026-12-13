package adminui

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/pocketbase/pocketbase/tools/types"

	"mensadb/tools/leaderboard"
	"mensadb/tools/memberchanges"
	"mensadb/tools/officestats"
	"mensadb/tools/regionkey"
)

// Pagina "Sezioni": le sedi regionali (local_offices) viste dai superuser.
// Tutto in sola lettura, tranne il ricalcolo delle statistiche, che e` lo
// stesso del cron (officestats.Refresh). Gli admin e gli assistenti al test
// li scrive tools/localofficesync dalla pagina referenti di mensa.it: qui
// non si modificano, verrebbero sovrascritti al giro dopo.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/offices", officeListHandler)
		g.GET("/offices/{id}", officeGetHandler)
		g.POST("/offices/refresh-stats", officeRefreshStatsHandler)
	})
}

// Finestre della scheda sezione.
const (
	officeChangesDays    = 90  // movimenti del registro
	officeChangesLimit   = 300 // ...ma non piu` di tante righe
	officeEventsPastDays = 180 // eventi passati della regione
	officeEventsLimit    = 60
	officeTestDaysPast   = 365 // date dei test gia` passate
	officeImageMaxBytes  = 2 << 20
)

// officePerson e` un socio legato alla sezione (admin o assistente).
type officePerson struct {
	ID         string `json:"id" db:"id"` // numero tessera (members_registry.id, = users.id)
	RecordID   string `json:"record_id" db:"record_id"`
	Name       string `json:"name" db:"name"`
	Email      string `json:"email" db:"email"` // alias @mensa.it, mai la mail originale
	IsOfficer  bool   `json:"is_officer,omitempty" db:"is_officer"`
	IsActive   bool   `json:"is_active" db:"is_active"`
	InRegistry bool   `json:"in_registry" db:"in_registry"`
	HasApp     bool   `json:"has_app" db:"has_app"` // ha un record users
}

type officeRanking struct {
	Position         int `json:"position"`
	Score            int `json:"score"`
	PreviousPosition int `json:"previous_position"`
	PreviousScore    int `json:"previous_score"`
}

type officeSummary struct {
	ID             string         `json:"id" db:"id"`
	Name           string         `json:"name" db:"name"`
	Region         string         `json:"region" db:"region"`
	RegionKey      string         `json:"region_key" db:"region_key"`
	Slug           string         `json:"slug" db:"slug"`
	MembersActive  int            `json:"members_active" db:"members_active"`
	MembersNew7d   int            `json:"members_new_7d" db:"members_new_7d"`
	MembersNew30d  int            `json:"members_new_30d" db:"members_new_30d"`
	MembersLeft30d int            `json:"members_left_30d" db:"members_left_30d"`
	EventsSeason   int            `json:"events_season" db:"events_season"`
	EventsUpcoming int            `json:"events_upcoming" db:"events_upcoming"`
	HasStats       bool           `json:"has_stats" db:"has_stats"`
	Officers       []officePerson `json:"officers" db:"officers"`
	Admins         int            `json:"admins" db:"admins"`
	Assistants     int            `json:"assistants" db:"assistants"`
	Links          int            `json:"links" db:"links"`
	UpcomingTests  int            `json:"upcoming_tests" db:"upcoming_tests"`
	LastChange     string         `json:"last_change" db:"last_change"`
	LastChangeKind string         `json:"last_change_kind" db:"last_change_kind"`
	Ranking        *officeRanking `json:"ranking" db:"ranking"`
	Warnings       []string       `json:"warnings" db:"warnings"`
}

type officeListResponse struct {
	Offices []officeSummary `json:"offices"`
	// RankingTotal e` il numero di righe della classifica regioni.
	RankingTotal int `json:"ranking_total"`
	// StatsComputedAt e` l'ultimo ricalcolo di local_office_stats.
	StatsComputedAt string `json:"stats_computed_at"`
	StatsSeason     string `json:"stats_season"`
}

func officeListHandler(e *core.RequestEvent) error {
	resp, err := officeBuildList(e.App)
	if err != nil {
		return e.InternalServerError("Lettura delle sezioni non riuscita.", err)
	}
	return e.JSON(http.StatusOK, resp)
}

// officeRow e` la riga di local_offices con le cifre di contorno, letta in
// una query sola.
type officeRow struct {
	ID              string `db:"id"`
	Name            string `db:"name"`
	Region          string `db:"region"`
	RegionKey       string `db:"region_key"`
	Slug            string `db:"slug"`
	HasStats        bool   `db:"has_stats"`
	MembersActive   int    `db:"members_active"`
	MembersNew7d    int    `db:"members_new_7d"`
	MembersNew30d   int    `db:"members_new_30d"`
	MembersLeft30d  int    `db:"members_left_30d"`
	EventsSeason    int    `db:"events_season"`
	EventsUpcoming  int    `db:"events_upcoming"`
	ComputedAt      string `db:"computed_at"`
	Season          string `db:"season"`
	HasRanking      bool   `db:"has_ranking"`
	Position        int    `db:"position"`
	Score           int    `db:"score"`
	PrevPosition    int    `db:"previous_position"`
	PrevScore       int    `db:"previous_score"`
	Admins          int    `db:"admins"`
	Assistants      int    `db:"assistants"`
	Links           int    `db:"links"`
	UpcomingTests   int    `db:"upcoming_tests"`
	LastChange      string `db:"last_change"`
	LastChangeKind  string `db:"last_change_kind"`
	RegistryMembers int    `db:"registry_members"`
}

// officeListSQL legge le sedi; {:where} si sostituisce con il filtro.
const officeListSQL = `
	SELECT lo.id AS id,
	  COALESCE(lo.name, '') AS name,
	  COALESCE(lo.region, '') AS region,
	  COALESCE(lo.region_key, '') AS region_key,
	  COALESCE(lo.slug, '') AS slug,
	  s.id IS NOT NULL AS has_stats,
	  COALESCE(s.members_active, 0) AS members_active,
	  COALESCE(s.members_new_7d, 0) AS members_new_7d,
	  COALESCE(s.members_new_30d, 0) AS members_new_30d,
	  COALESCE(s.members_left_30d, 0) AS members_left_30d,
	  COALESCE(s.events_season, 0) AS events_season,
	  COALESCE(s.events_upcoming, 0) AS events_upcoming,
	  COALESCE(s.computed_at, '') AS computed_at,
	  COALESCE(s.season, '') AS season,
	  lb.id IS NOT NULL AS has_ranking,
	  COALESCE(lb.position, 0) AS position,
	  COALESCE(lb.score, 0) AS score,
	  COALESCE(lb.previous_position, 0) AS previous_position,
	  COALESCE(lb.previous_score, 0) AS previous_score,
	  (SELECT COUNT(*) FROM local_offices_admins a WHERE a.local_office = lo.id) AS admins,
	  (SELECT COUNT(*) FROM local_offices_test_assistants ta WHERE ta.local_office = lo.id) AS assistants,
	  (SELECT COUNT(*) FROM local_offices_links l WHERE l.local_office = lo.id AND l.active) AS links,
	  (SELECT COUNT(*) FROM local_offices_test_dates td WHERE td.local_office = lo.id AND td.date >= {:now}) AS upcoming_tests,
	  COALESCE((SELECT c.day FROM ` + memberchanges.Table + ` c WHERE c.local_office = lo.id ORDER BY c.day DESC, c.created DESC LIMIT 1), '') AS last_change,
	  COALESCE((SELECT c.kind FROM ` + memberchanges.Table + ` c WHERE c.local_office = lo.id ORDER BY c.day DESC, c.created DESC LIMIT 1), '') AS last_change_kind,
	  0 AS registry_members
	FROM local_offices lo
	LEFT JOIN ` + officestats.Table + ` s ON s.id = lo.id
	LEFT JOIN ` + leaderboard.RegionsTable + ` lb ON lb.id = lo.id
`

func officeLoadRows(app core.App, where string, params dbx.Params) ([]officeRow, error) {
	nowValue, err := types.ParseDateTime(time.Now())
	if err != nil {
		return nil, err
	}
	if params == nil {
		params = dbx.Params{}
	}
	params["now"] = nowValue.String()
	var rows []officeRow
	q := officeListSQL
	if where != "" {
		q += " WHERE " + where
	}
	q += " ORDER BY lo.name, lo.id"
	if err := app.DB().NewQuery(q).Bind(params).All(&rows); err != nil {
		return nil, err
	}

	// Soci attivi del registro per chiave di regione: servono agli avvisi
	// (una chiave che non trova soci e` quasi sempre un nome sbagliato).
	var counts []struct {
		Key string `db:"region_key"`
		N   int    `db:"n"`
	}
	if err := app.DB().NewQuery(`
		SELECT ` + regionkey.RegistryAreaSQL("mr.area") + ` AS region_key, COUNT(*) AS n
		FROM members_registry mr
		WHERE mr.is_active AND mr.area NOT IN ('', 'NaN')
		GROUP BY 1
	`).All(&counts); err != nil {
		return nil, fmt.Errorf("soci attivi: %w", err)
	}
	byKey := make(map[string]int, len(counts))
	for _, c := range counts {
		byKey[c.Key] = c.N
	}
	for i := range rows {
		rows[i].RegistryMembers = byKey[officeKey(rows[i])]
	}
	return rows, nil
}

// officeKey e` la chiave di regione come la usano movimenti e statistiche
// (memberchanges.OfficeKey).
func officeKey(r officeRow) string {
	if r.RegionKey != "" {
		return r.RegionKey
	}
	return regionkey.Of(r.Region)
}

// officeLoadPeople legge admin (table local_offices_admins) o assistenti
// (local_offices_test_assistants) delle sedi date, nulla = tutte, con i dati
// del registro. I soci non piu` attivi restano: e` proprio quello da vedere.
func officeLoadPeople(app core.App, table string, officeIDs []string) (map[string][]officePerson, error) {
	officer := "FALSE"
	if table == "local_offices_admins" {
		officer = "COALESCE(x.is_the_officer, FALSE)"
	}
	q := `
		SELECT x.id AS record_id, x.local_office AS local_office, x.user AS id,
		  ` + officer + ` AS is_officer,
		  COALESCE(mr.name, '') AS name,
		  COALESCE(mr.alias_mail, '') AS email,
		  COALESCE(mr.is_active, FALSE) AS is_active,
		  mr.id IS NOT NULL AS in_registry,
		  u.id IS NOT NULL AS has_app
		FROM ` + table + ` x
		LEFT JOIN members_registry mr ON mr.id = x.user
		LEFT JOIN users u ON u.id = x.user`
	params := dbx.Params{}
	if len(officeIDs) > 0 {
		ph := make([]string, len(officeIDs))
		for i, id := range officeIDs {
			k := fmt.Sprintf("o%d", i)
			ph[i] = "{:" + k + "}"
			params[k] = id
		}
		q += " WHERE x.local_office IN (" + strings.Join(ph, ", ") + ")"
	}
	q += " ORDER BY is_officer DESC, name, x.user"
	var rows []struct {
		officePerson
		Office string `db:"local_office"`
	}
	if err := app.DB().NewQuery(q).Bind(params).All(&rows); err != nil {
		return nil, fmt.Errorf("%s: %w", table, err)
	}
	out := map[string][]officePerson{}
	for _, r := range rows {
		out[r.Office] = append(out[r.Office], r.officePerson)
	}
	return out, nil
}

// officeWarnings sono gli avvisi di una sede: cose che non tornano e che
// dalla dashboard non si vedrebbero.
func officeWarnings(r officeRow, admins []officePerson, firstByKey map[string]string, names map[string]string) []string {
	var out []string
	key := officeKey(r)
	officers := 0
	for _, a := range admins {
		if a.IsOfficer {
			officers++
		}
		switch {
		case !a.InRegistry:
			out = append(out, fmt.Sprintf("L'admin %s non è nel registro soci.", a.ID))
		case !a.IsActive:
			out = append(out, fmt.Sprintf("L'admin %s (%s) non è più socio attivo: l'app non lo mostra.", a.Name, a.ID))
		}
	}
	if officers == 0 {
		out = append(out, "Nessun segretario (is_the_officer).")
	}
	if key == "" {
		out = append(out, "Regione vuota: movimenti e statistiche non trovano la sezione.")
	} else {
		if r.RegionKey != "" && r.RegionKey != regionkey.Of(r.Region) {
			out = append(out, fmt.Sprintf("region_key «%s» diversa da quella calcolata dalla regione («%s»).", r.RegionKey, regionkey.Of(r.Region)))
		}
		if r.RegistryMembers == 0 {
			out = append(out, fmt.Sprintf("Nessun socio attivo nel registro con regione «%s».", key))
		}
		if first := firstByKey[key]; first != "" && first != r.ID {
			out = append(out, fmt.Sprintf("Stessa regione di «%s»: i nuovi movimenti vanno a quella.", names[first]))
		}
	}
	if !r.HasStats {
		out = append(out, "Statistiche non ancora calcolate.")
	}
	return out
}

func officeBuildList(app core.App) (*officeListResponse, error) {
	rows, err := officeLoadRows(app, "", nil)
	if err != nil {
		return nil, err
	}
	admins, err := officeLoadPeople(app, "local_offices_admins", nil)
	if err != nil {
		return nil, err
	}
	firstByKey, err := memberchanges.OfficesByKey(app)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(rows))
	for _, r := range rows {
		names[r.ID] = r.Name
	}

	resp := &officeListResponse{Offices: make([]officeSummary, 0, len(rows))}
	for _, r := range rows {
		s := officeSummaryOf(r, admins[r.ID])
		s.Warnings = officeNonNil(officeWarnings(r, admins[r.ID], firstByKey, names))
		resp.Offices = append(resp.Offices, s)
		if r.ComputedAt > resp.StatsComputedAt {
			resp.StatsComputedAt = r.ComputedAt
			resp.StatsSeason = r.Season
		}
	}
	if err := app.DB().NewQuery(`SELECT COUNT(*) FROM ` + leaderboard.RegionsTable).Row(&resp.RankingTotal); err != nil {
		return nil, fmt.Errorf("classifica: %w", err)
	}
	return resp, nil
}

func officeSummaryOf(r officeRow, admins []officePerson) officeSummary {
	s := officeSummary{
		ID: r.ID, Name: r.Name, Region: r.Region, RegionKey: officeKey(r), Slug: r.Slug,
		MembersActive: r.MembersActive, MembersNew7d: r.MembersNew7d, MembersNew30d: r.MembersNew30d,
		MembersLeft30d: r.MembersLeft30d, EventsSeason: r.EventsSeason, EventsUpcoming: r.EventsUpcoming,
		HasStats: r.HasStats, Admins: r.Admins, Assistants: r.Assistants, Links: r.Links,
		UpcomingTests: r.UpcomingTests, LastChange: r.LastChange, LastChangeKind: r.LastChangeKind,
		Officers: []officePerson{}, Warnings: []string{},
	}
	if !r.HasStats {
		// senza statistiche almeno i soci, dal registro
		s.MembersActive = r.RegistryMembers
	}
	for _, a := range admins {
		if a.IsOfficer {
			s.Officers = append(s.Officers, a)
		}
	}
	if r.HasRanking {
		s.Ranking = &officeRanking{Position: r.Position, Score: r.Score, PreviousPosition: r.PrevPosition, PreviousScore: r.PrevScore}
	}
	return s
}

// ---------------------------------------------------------------------------
// Scheda sezione

type officeLink struct {
	ID        string `json:"id" db:"id"`
	Title     string `json:"title" db:"title"`
	URL       string `json:"url" db:"url"`
	Icon      string `json:"icon" db:"icon"`
	Kind      string `json:"kind" db:"kind"`
	Parent    string `json:"parent" db:"parent"`
	SortOrder int    `json:"sort_order" db:"sort_order"`
	Active    bool   `json:"active" db:"active"`
}

type officeTestDate struct {
	ID              string         `json:"id"`
	Date            string         `json:"date"`
	Location        string         `json:"location"`
	Notes           string         `json:"notes"`
	MaxParticipants int            `json:"max_participants"`
	Assistants      []officePerson `json:"assistants"`
}

type officeWelcome struct {
	ID        string `json:"id" db:"id"`
	Subject   string `json:"subject" db:"subject"`
	PlainText string `json:"plain_text" db:"plain_text"`
	HasHTML   bool   `json:"has_html" db:"has_html"`
	Region    string `json:"region" db:"region"`
	Created   string `json:"created" db:"created"`
	Updated   string `json:"updated" db:"updated"`
}

type officeChange struct {
	ID       string `json:"id" db:"id"`
	Member   string `json:"member" db:"member"`
	Name     string `json:"name" db:"name"`
	Kind     string `json:"kind" db:"kind"`
	Day      string `json:"day" db:"day"`
	IsActive bool   `json:"is_active" db:"is_active"`
}

type officeEvent struct {
	ID         string `json:"id" db:"id"`
	Name       string `json:"name" db:"name"`
	WhenStart  string `json:"when_start" db:"when_start"`
	WhenEnd    string `json:"when_end" db:"when_end"`
	IsNational bool   `json:"is_national" db:"is_national"`
	IsSpot     bool   `json:"is_spot" db:"is_spot"`
	IsPublic   bool   `json:"is_public" db:"is_public"`
	// Own: l'evento e` della sezione (events.local_office); altrimenti e`
	// nella regione per indirizzo.
	Own       bool   `json:"own" db:"own"`
	Place     string `json:"place" db:"place"`
	State     string `json:"state" db:"state"`
	Owner     string `json:"owner" db:"owner"`
	OwnerName string `json:"owner_name" db:"owner_name"`
	Stamps    int    `json:"stamps" db:"stamps"`
}

type officeStats struct {
	MembersActive    int    `json:"members_active" db:"members_active"`
	MembersNew7d     int    `json:"members_new_7d" db:"members_new_7d"`
	MembersNew30d    int    `json:"members_new_30d" db:"members_new_30d"`
	MembersLeft30d   int    `json:"members_left_30d" db:"members_left_30d"`
	EventsSeason     int    `json:"events_season" db:"events_season"`
	EventsUpcoming   int    `json:"events_upcoming" db:"events_upcoming"`
	AttendanceSeason int    `json:"attendance_season" db:"attendance_season"`
	DealsActive      int    `json:"deals_active" db:"deals_active"`
	Season           string `json:"season" db:"season"`
	ComputedAt       string `json:"computed_at" db:"computed_at"`
}

type officeMonth struct {
	ID                string `json:"id" db:"id"`
	Month             string `json:"month" db:"month"`
	Season            string `json:"season" db:"season"`
	Events            int    `json:"events" db:"events"`
	Attendance        int    `json:"attendance" db:"attendance"`
	DistinctAttendees int    `json:"distinct_attendees" db:"distinct_attendees"`
	MembersNew        int    `json:"members_new" db:"members_new"`
	MembersLeft       int    `json:"members_left" db:"members_left"`
	MembersActive     int    `json:"members_active" db:"members_active"`
}

type officeLeaderboard struct {
	Position           int `json:"position" db:"position"`
	Score              int `json:"score" db:"score"`
	PreviousPosition   int `json:"previous_position" db:"previous_position"`
	PreviousScore      int `json:"previous_score" db:"previous_score"`
	Participation      int `json:"participation" db:"participation"`
	CommunityPct       int `json:"community_pct" db:"community_pct"`
	NationalPoints     int `json:"national_points" db:"national_points"`
	NationalEvents     int `json:"national_events" db:"national_events"`
	EffectiveAttendees int `json:"effective_attendees" db:"effective_attendees"`
	DistinctAttendees  int `json:"distinct_attendees" db:"distinct_attendees"`
	CorePct            int `json:"core_pct" db:"core_pct"`
	ReachPct           int `json:"reach_pct" db:"reach_pct"`
	EventsTotal        int `json:"events_total" db:"events_total"`
	EventsScoring      int `json:"events_scoring" db:"events_scoring"`
	AttendanceTotal    int `json:"attendance_total" db:"attendance_total"`
	MembersActive      int `json:"members_active" db:"members_active"`
	AvgSharePct        int `json:"avg_share_pct" db:"avg_share_pct"`
	Total              int `json:"total" db:"-"`
}

// officeRankNeighbour e` una riga della classifica attorno alla sezione.
type officeRankNeighbour struct {
	ID       string `json:"id" db:"id"`
	Name     string `json:"name" db:"name"`
	Position int    `json:"position" db:"position"`
	Score    int    `json:"score" db:"score"`
}

type officeSecretary struct {
	ID       string `json:"id" db:"id"`
	Name     string `json:"name" db:"name"`
	Position int    `json:"position" db:"position"`
	Score    int    `json:"score" db:"score"`
}

type officeDetail struct {
	officeSummary
	Bio     string `json:"bio"`
	Image   string `json:"image,omitempty"` // data URL: la CSP accetta solo immagini same-origin
	Created string `json:"created"`
	Updated string `json:"updated"`

	Linktree      []officeLink          `json:"linktree"`
	AdminList     []officePerson        `json:"admin_list"`
	AssistantList []officePerson        `json:"assistant_list"`
	TestDates     []officeTestDate      `json:"test_dates"`
	Welcomes      []officeWelcome       `json:"welcomes"`
	Changes       []officeChange        `json:"changes"`
	ChangesDays   int                   `json:"changes_days"`
	Events        []officeEvent         `json:"events"`
	EventsDays    int                   `json:"events_days"`
	Stats         *officeStats          `json:"stats"`
	Monthly       []officeMonth         `json:"monthly"`
	Leaderboard   *officeLeaderboard    `json:"leaderboard"`
	Neighbours    []officeRankNeighbour `json:"neighbours"`
	Secretaries   []officeSecretary     `json:"secretaries"`
}

func officeGetHandler(e *core.RequestEvent) error {
	d, err := officeBuildDetail(e.App, e.Request.PathValue("id"), time.Now())
	if err != nil {
		return e.InternalServerError("Lettura della sezione non riuscita.", err)
	}
	if d == nil {
		return e.NotFoundError("Sezione non trovata.", nil)
	}
	return e.JSON(http.StatusOK, d)
}

// officeBuildDetail ritorna nil, nil se la sezione non esiste.

func officeBuildDetail(app core.App, id string, now time.Time) (*officeDetail, error) {
	record, err := app.FindRecordById("local_offices", id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := officeLoadRows(app, "lo.id = {:id}", dbx.Params{"id": id})
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, nil
	}
	r := rows[0]
	key := officeKey(r)

	admins, err := officeLoadPeople(app, "local_offices_admins", []string{id})
	if err != nil {
		return nil, err
	}
	assistants, err := officeLoadPeople(app, "local_offices_test_assistants", []string{id})
	if err != nil {
		return nil, err
	}
	firstByKey, err := memberchanges.OfficesByKey(app)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	if first := firstByKey[key]; first != "" && first != id {
		if o, err := app.FindRecordById("local_offices", first); err == nil {
			names[first] = o.GetString("name")
		}
	}

	d := &officeDetail{
		officeSummary: officeSummaryOf(r, admins[id]),
		Bio:           record.GetString("bio"),
		Created:       record.GetDateTime("created").String(),
		Updated:       record.GetDateTime("updated").String(),
		AdminList:     officeNonNil(admins[id]),
		AssistantList: officeNonNil(assistants[id]),
		ChangesDays:   officeChangesDays,
		EventsDays:    officeEventsPastDays,
	}
	d.Warnings = officeNonNil(officeWarnings(r, admins[id], firstByKey, names))
	d.Image = officeImage(app, record)

	params := dbx.Params{"id": id, "key": key}
	db := app.DB()

	d.Linktree = []officeLink{}
	if err := db.NewQuery(`
		SELECT id, COALESCE(title, '') AS title, COALESCE(url, '') AS url, COALESCE(icon, '') AS icon,
		  COALESCE(kind, '') AS kind, COALESCE(parent, '') AS parent,
		  CAST(COALESCE(sort_order, 0) AS INTEGER) AS sort_order, COALESCE(active, FALSE) AS active
		FROM local_offices_links WHERE local_office = {:id}
		ORDER BY sort_order, created, id
	`).Bind(params).All(&d.Linktree); err != nil {
		return nil, fmt.Errorf("link: %w", err)
	}

	if d.TestDates, err = officeLoadTestDates(app, id, now); err != nil {
		return nil, err
	}

	d.Welcomes = []officeWelcome{}
	if err := db.NewQuery(`
		SELECT id, COALESCE(subject, '') AS subject, COALESCE(plain_text, '') AS plain_text,
		  COALESCE(html_text, '') != '' AS has_html, COALESCE(region, '') AS region,
		  created, updated
		FROM local_offices_welcomes_new_members WHERE local_office = {:id}
		ORDER BY updated DESC
	`).Bind(params).All(&d.Welcomes); err != nil {
		return nil, fmt.Errorf("accoglienza: %w", err)
	}

	since, err := types.ParseDateTime(memberchanges.Day(now).AddDate(0, 0, -officeChangesDays))
	if err != nil {
		return nil, err
	}
	d.Changes = []officeChange{}
	if err := db.NewQuery(`
		SELECT c.id AS id, COALESCE(c.member, '') AS member, COALESCE(c.name, '') AS name,
		  c.kind AS kind, c.day AS day, COALESCE(mr.is_active, FALSE) AS is_active
		FROM ` + memberchanges.Table + ` c
		LEFT JOIN members_registry mr ON mr.id = c.member
		WHERE c.local_office = {:id} AND c.day >= {:since}
		ORDER BY c.day DESC, c.name
		LIMIT ` + fmt.Sprint(officeChangesLimit)).
		Bind(dbx.Params{"id": id, "since": since.String()}).All(&d.Changes); err != nil {
		return nil, fmt.Errorf("movimenti: %w", err)
	}

	if d.Events, err = officeLoadEvents(app, id, key, now); err != nil {
		return nil, err
	}

	if r.HasStats {
		d.Stats = &officeStats{}
		if err := db.NewQuery(`
			SELECT COALESCE(members_active, 0) AS members_active, COALESCE(members_new_7d, 0) AS members_new_7d,
			  COALESCE(members_new_30d, 0) AS members_new_30d, COALESCE(members_left_30d, 0) AS members_left_30d,
			  COALESCE(events_season, 0) AS events_season, COALESCE(events_upcoming, 0) AS events_upcoming,
			  COALESCE(attendance_season, 0) AS attendance_season, COALESCE(deals_active, 0) AS deals_active,
			  COALESCE(season, '') AS season, COALESCE(computed_at, '') AS computed_at
			FROM ` + officestats.Table + ` WHERE id = {:id}
		`).Bind(params).One(d.Stats); err != nil {
			return nil, fmt.Errorf("statistiche: %w", err)
		}
	}
	d.Monthly = []officeMonth{}
	if err := db.NewQuery(`
		SELECT id, COALESCE(month, '') AS month, COALESCE(season, '') AS season,
		  COALESCE(events, 0) AS events, COALESCE(attendance, 0) AS attendance,
		  COALESCE(distinct_attendees, 0) AS distinct_attendees, COALESCE(members_new, 0) AS members_new,
		  COALESCE(members_left, 0) AS members_left, COALESCE(members_active, 0) AS members_active
		FROM ` + officestats.MonthlyTable + ` WHERE local_office = {:id}
		ORDER BY month
	`).Bind(params).All(&d.Monthly); err != nil {
		return nil, fmt.Errorf("statistiche mensili: %w", err)
	}

	if err := officeLoadRanking(app, d, id); err != nil {
		return nil, err
	}
	return d, nil
}

func officeNonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// officeLoadTestDates: tutte le date future e quelle dell'ultimo anno, le future
// prima (dalla piu` vicina), poi le passate (dalla piu` recente).
func officeLoadTestDates(app core.App, id string, now time.Time) ([]officeTestDate, error) {
	since, err := types.ParseDateTime(now.AddDate(0, 0, -officeTestDaysPast))
	if err != nil {
		return nil, err
	}
	records, err := app.FindRecordsByFilter("local_offices_test_dates",
		"local_office = {:id} && date >= {:since}", "-date", 0, 0,
		dbx.Params{"id": id, "since": since.String()})
	if err != nil {
		return nil, fmt.Errorf("date dei test: %w", err)
	}

	var ids []string
	for _, rec := range records {
		ids = append(ids, rec.GetStringSlice("assistants")...)
	}
	people, err := officeMembersByID(app, ids)
	if err != nil {
		return nil, err
	}

	var future, past []officeTestDate
	for _, rec := range records {
		td := officeTestDate{
			ID:              rec.Id,
			Date:            rec.GetDateTime("date").String(),
			Location:        rec.GetString("location"),
			Notes:           rec.GetString("notes"),
			MaxParticipants: rec.GetInt("max_participants"),
			Assistants:      []officePerson{},
		}
		for _, a := range rec.GetStringSlice("assistants") {
			p, ok := people[a]
			if !ok {
				p = officePerson{ID: a}
			}
			td.Assistants = append(td.Assistants, p)
		}
		if rec.GetDateTime("date").Time().Before(now) {
			past = append(past, td)
		} else {
			future = append(future, td)
		}
	}
	// i record arrivano dal piu` lontano nel futuro: le future si girano
	sort.SliceStable(future, func(i, j int) bool { return future[i].Date < future[j].Date })
	return append(officeNonNil(future), past...), nil
}

// officeMembersByID legge nome, alias e stato dal registro per i numeri di tessera
// dati.
func officeMembersByID(app core.App, ids []string) (map[string]officePerson, error) {
	out := map[string]officePerson{}
	if len(ids) == 0 {
		return out, nil
	}
	params := dbx.Params{}
	ph := make([]string, 0, len(ids))
	for i, id := range ids {
		k := fmt.Sprintf("m%d", i)
		params[k] = id
		ph = append(ph, "{:"+k+"}")
	}
	var rows []officePerson
	if err := app.DB().NewQuery(`
		SELECT mr.id AS id, COALESCE(mr.name, '') AS name, COALESCE(mr.alias_mail, '') AS email,
		  COALESCE(mr.is_active, FALSE) AS is_active, TRUE AS in_registry, u.id IS NOT NULL AS has_app
		FROM members_registry mr LEFT JOIN users u ON u.id = mr.id
		WHERE mr.id IN (` + strings.Join(ph, ", ") + `)
	`).Bind(params).All(&rows); err != nil {
		return nil, fmt.Errorf("registro soci: %w", err)
	}
	for _, r := range rows {
		out[r.ID] = r
	}
	return out, nil
}

// officeLoadEvents: gli eventi della sezione (events.local_office) o con
// l'indirizzo nella regione, come li conta officestats; i futuri e quelli
// degli ultimi officeEventsPastDays giorni. Stamps conta i timbri presi
// sui timbri collegati all'evento (stamp.event).
func officeLoadEvents(app core.App, id, key string, now time.Time) ([]officeEvent, error) {
	since, err := types.ParseDateTime(now.AddDate(0, 0, -officeEventsPastDays))
	if err != nil {
		return nil, err
	}
	out := []officeEvent{}
	err = app.DB().NewQuery(`
		SELECT e.id AS id, COALESCE(e.name, '') AS name, e.when_start AS when_start,
		  COALESCE(e.when_end, '') AS when_end,
		  COALESCE(e.is_national, FALSE) AS is_national, COALESCE(e.is_spot, FALSE) AS is_spot,
		  COALESCE(e.is_public, FALSE) AS is_public,
		  COALESCE(e.local_office, '') = {:id} AS own,
		  COALESCE(p.name, '') AS place, COALESCE(p.state, '') AS state,
		  COALESCE(e.owner, '') AS owner, COALESCE(u.name, '') AS owner_name,
		  (SELECT COUNT(*) FROM stamp_users su JOIN stamp st ON st.id = su.stamp WHERE st.event = e.id) AS stamps
		FROM events e
		LEFT JOIN positions p ON p.id = e.position
		LEFT JOIN users u ON u.id = e.owner
		WHERE e.when_start != '' AND e.when_start >= {:since}
		  AND (e.local_office = {:id} OR ({:key} != '' AND ` + regionkey.PositionStateSQL("p.state") + ` = {:key}))
		ORDER BY e.when_start DESC
		LIMIT ` + fmt.Sprint(officeEventsLimit)).
		Bind(dbx.Params{"id": id, "key": key, "since": since.String()}).All(&out)
	if err != nil {
		return nil, fmt.Errorf("eventi: %w", err)
	}
	return out, nil
}

// officeLoadRanking: la riga della classifica regioni, le due sezioni sopra
// e sotto, e i segretari in classifica.
func officeLoadRanking(app core.App, d *officeDetail, id string) error {
	db := app.DB()
	params := dbx.Params{"id": id}
	d.Neighbours = []officeRankNeighbour{}
	d.Secretaries = []officeSecretary{}

	lb := &officeLeaderboard{}
	err := db.NewQuery(`
		SELECT COALESCE(position, 0) AS position, COALESCE(score, 0) AS score,
		  COALESCE(previous_position, 0) AS previous_position, COALESCE(previous_score, 0) AS previous_score,
		  COALESCE(participation, 0) AS participation, COALESCE(community_pct, 0) AS community_pct,
		  COALESCE(national_points, 0) AS national_points, COALESCE(national_events, 0) AS national_events,
		  COALESCE(effective_attendees, 0) AS effective_attendees, COALESCE(distinct_attendees, 0) AS distinct_attendees,
		  COALESCE(core_pct, 0) AS core_pct, COALESCE(reach_pct, 0) AS reach_pct,
		  COALESCE(events_total, 0) AS events_total, COALESCE(events_scoring, 0) AS events_scoring,
		  COALESCE(attendance_total, 0) AS attendance_total, COALESCE(members_active, 0) AS members_active,
		  COALESCE(avg_share_pct, 0) AS avg_share_pct
		FROM ` + leaderboard.RegionsTable + ` WHERE id = {:id}
	`).Bind(params).One(lb)
	if err == nil {
		if err := db.NewQuery(`SELECT COUNT(*) FROM ` + leaderboard.RegionsTable).Row(&lb.Total); err != nil {
			return fmt.Errorf("classifica: %w", err)
		}
		d.Leaderboard = lb
		// due sopra e due sotto, per posizione (a pari merito per nome)
		var all []officeRankNeighbour
		if err := db.NewQuery(`
			SELECT id, COALESCE(name, '') AS name, COALESCE(position, 0) AS position, COALESCE(score, 0) AS score
			FROM ` + leaderboard.RegionsTable + ` ORDER BY position, score DESC, name, id
		`).All(&all); err != nil {
			return fmt.Errorf("classifica: %w", err)
		}
		for i, n := range all {
			if n.ID != id {
				continue
			}
			from, to := max(i-2, 0), min(i+3, len(all))
			d.Neighbours = append(d.Neighbours, all[from:to]...)
			break
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("classifica: %w", err)
	}

	if err := db.NewQuery(`
		SELECT id, COALESCE(name, '') AS name, COALESCE(position, 0) AS position, COALESCE(score, 0) AS score
		FROM ` + leaderboard.SecretariesTable + ` WHERE local_office = {:id} ORDER BY name, id
	`).Bind(params).All(&d.Secretaries); err != nil {
		return fmt.Errorf("classifica segretari: %w", err)
	}
	return nil
}

// officeImage e` il logo della sezione come data URL, "" se manca o non si
// legge (meglio la scheda senza logo che niente).
func officeImage(app core.App, record *core.Record) string {
	name := record.GetString("image")
	if name == "" {
		return ""
	}
	fsys, err := app.NewFilesystem()
	if err != nil {
		app.Logger().Warn("logo sezione: filesystem", "office", record.Id, "err", err)
		return ""
	}
	defer func() { _ = fsys.Close() }()
	r, err := fsys.GetReader(record.BaseFilesPath() + "/" + name)
	if err != nil {
		app.Logger().Warn("logo sezione non leggibile", "office", record.Id, "err", err)
		return ""
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(io.LimitReader(r, officeImageMaxBytes+1))
	if err != nil || len(b) > officeImageMaxBytes {
		return ""
	}
	return dataURL(b)
}

// ---------------------------------------------------------------------------
// Azioni

type officeRefreshStatsResponse struct {
	ComputedAt string `json:"computed_at" db:"computed_at"`
	Season     string `json:"season" db:"season"`
	Took       string `json:"took" db:"took"`
}

// officeRefreshStatsHandler ricalcola local_office_stats e le altre tabelle di
// officestats, come il cron ogni quarto d'ora. Non manda notifiche.
func officeRefreshStatsHandler(e *core.RequestEvent) error {
	started := time.Now()
	if err := officestats.Refresh(e.App); err != nil {
		e.App.Logger().Error("[officestats] ricalcolo da dashboard fallito", "err", err)
		return e.InternalServerError("Ricalcolo non riuscito: "+err.Error(), nil)
	}
	resp := officeRefreshStatsResponse{Took: time.Since(started).Round(time.Millisecond).String()}
	_ = e.App.DB().NewQuery(`SELECT COALESCE(MAX(computed_at), '') AS computed_at, COALESCE(MAX(season), '') AS season FROM ` + officestats.Table).
		One(&resp)
	return e.JSON(http.StatusOK, resp)
}
