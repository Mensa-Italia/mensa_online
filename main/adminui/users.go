package adminui

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"mensadb/tools/integrity"
	"mensadb/tools/medals"
	"mensadb/tools/regionkey"
	"mensadb/tools/season"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/tidwall/gjson"
)

// Vista "Utenti": ricerca e scheda di un socio, sola lettura.
//
// Il socio e` identificato dal numero di tessera, che e` sia users.id (chi
// usa l'app) sia members_registry.id (il registro soci di Area32): la scheda
// funziona anche per chi e` solo nel registro e non ha mai aperto l'app.
//
// Niente segreti nella risposta: ogni campo e` scelto a mano (usersPick), mai un
// record intero. Restano fuori password e tokenKey, users_secrets,
// users_payment_method (solo il conteggio), i token push di users_devices,
// l'hash di calendar_link, le chiavi di app_attest_keys (solo il
// conteggio), qr/link/customer_data dei biglietti, callme_url delle
// richieste di export, il sub di user_zitadel_auth.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/users", usersSearch)
		g.GET("/users/{id}", usersGetOverview)
	})
}

// usersIDRe e` il pattern di users.id (members_registry.id e` piu` stretto).
var usersIDRe = regexp.MustCompile(`^[a-z0-9_]{1,15}$`)

const (
	usersSearchLimit = 30
	// usersListLimit e` quante righe al massimo si mandano per sezione: il resto
	// si apre dalla collection filtrata.
	usersListLimit = 20
	// avatarMaxBytes: sopra, l'avatar non si manda (e` un data URL nel JSON).
	usersAvatarMaxBytes = 1 << 20
	// usersMetadataMaxLen tronca i valori di users_metadata (sono preferenze
	// dell'app, a volte liste lunghe).
	usersMetadataMaxLen = 500
)

// ---------------------------------------------------------------------
// Ricerca

type usersSearchResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Area       string `json:"area"`
	HasApp     bool   `json:"has_app"`
	InRegistry bool   `json:"in_registry"`
	// Active e` users.is_membership_active per chi ha l'app,
	// members_registry.is_active per gli altri.
	Active  bool   `json:"active"`
	Created string `json:"created,omitempty"`
}

type usersSearchRow struct {
	ID       string         `db:"id"`
	Name     string         `db:"name"`
	Email    string         `db:"email"`
	Username string         `db:"username"`
	Active   bool           `db:"active"`
	Created  string         `db:"created"`
	RegID    sql.NullString `db:"rid"`
	Area     sql.NullString `db:"area"`
}

type usersRegistrySearchRow struct {
	ID       string         `db:"id"`
	Name     string         `db:"name"`
	Original string         `db:"original_mail"`
	Area     string         `db:"area"`
	Active   bool           `db:"is_active"`
	UserID   sql.NullString `db:"uid"`
}

// usersSearch cerca per numero di tessera, nome (ogni parola, in qualunque
// ordine), email o username, sia tra gli utenti dell'app sia nel registro
// soci. Senza q restituisce gli ultimi iscritti all'app.
func usersSearch(e *core.RequestEvent) error {
	q := strings.TrimSpace(e.Request.URL.Query().Get("q"))
	results, err := usersFind(e.App, q)
	if err != nil {
		e.App.Logger().Error("ricerca utenti da dashboard fallita", "err", err)
		return e.InternalServerError("Ricerca non riuscita.", nil)
	}
	return e.JSON(http.StatusOK, map[string]any{"items": results})
}

func usersFind(app core.App, q string) ([]usersSearchResult, error) {
	if len(q) > 200 {
		q = q[:200]
	}

	usersQ := app.DB().
		Select("u.id", "u.name", "u.email", "u.username", "u.is_membership_active AS active", "u.created", "mr.id AS rid", "mr.area").
		From("users u").
		LeftJoin("members_registry mr", dbx.NewExp("mr.id = u.id"))

	if q == "" {
		var rows []usersSearchRow
		if err := usersQ.OrderBy("u.created DESC").Limit(usersSearchLimit).All(&rows); err != nil {
			return nil, err
		}
		out := make([]usersSearchResult, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.result())
		}
		return out, nil
	}

	lower := strings.ToLower(q)
	words := strings.Fields(q)
	if len(words) > 6 {
		words = words[:6]
	}

	userConds := []dbx.Expression{
		dbx.Like("u.email", lower),
		dbx.Like("u.username", lower),
		dbx.Like("u.name", words...),
	}
	regConds := []dbx.Expression{
		dbx.Like("mr.original_mail", lower),
		dbx.Like("mr.alias_mail", lower),
		dbx.Like("mr.name", words...),
	}
	if usersIDRe.MatchString(lower) {
		userConds = append(userConds, dbx.HashExp{"u.id": lower})
		regConds = append(regConds, dbx.HashExp{"mr.id": lower})
	}

	var userRows []usersSearchRow
	if err := usersQ.Where(dbx.Or(userConds...)).OrderBy("u.name").Limit(usersSearchLimit).All(&userRows); err != nil {
		return nil, err
	}

	var regRows []usersRegistrySearchRow
	err := app.DB().
		Select("mr.id", "mr.name", "mr.original_mail", "mr.area", "mr.is_active", "u.id AS uid").
		From("members_registry mr").
		LeftJoin("users u", dbx.NewExp("u.id = mr.id")).
		Where(dbx.Or(regConds...)).
		OrderBy("mr.name").
		Limit(usersSearchLimit).
		All(&regRows)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]usersSearchResult, len(userRows)+len(regRows))
	for _, r := range userRows {
		byID[r.ID] = r.result()
	}
	for _, r := range regRows {
		if _, ok := byID[r.ID]; ok {
			continue
		}
		byID[r.ID] = usersSearchResult{
			ID:         r.ID,
			Name:       r.Name,
			Email:      r.Original,
			Area:       r.Area,
			HasApp:     r.UserID.Valid,
			InRegistry: true,
			Active:     r.Active,
		}
	}

	out := make([]usersSearchResult, 0, len(byID))
	for _, r := range byID {
		out = append(out, r)
	}
	// prima la tessera esatta, poi per nome
	sort.SliceStable(out, func(i, j int) bool {
		ei, ej := out[i].ID == lower, out[j].ID == lower
		if ei != ej {
			return ei
		}
		ni, nj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > usersSearchLimit {
		out = out[:usersSearchLimit]
	}
	return out, nil
}

func (r usersSearchRow) result() usersSearchResult {
	return usersSearchResult{
		ID:         r.ID,
		Name:       r.Name,
		Email:      r.Email,
		Area:       r.Area.String,
		HasApp:     true,
		InRegistry: r.RegID.Valid,
		Active:     r.Active,
		Created:    r.Created,
	}
}

// ---------------------------------------------------------------------
// Scheda

// usersSection e` un elenco di record legati al socio: il totale, le prime righe
// e il filtro per aprire la collection nella dashboard.
type usersSection struct {
	Collection string           `json:"collection"`
	Filter     string           `json:"filter"`
	Total      int              `json:"total"`
	Items      []map[string]any `json:"items"`
	Error      string           `json:"error,omitempty"`
}

type usersAlert struct {
	// Level: info, warning, danger (le classi .alert della dashboard).
	Level string `json:"level"`
	Text  string `json:"text"`
}

type usersMedalInfo struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Family    string `json:"family"`
	Tier      string `json:"tier"`
	TierLabel string `json:"tier_label"`
	Season    int    `json:"season"`
	Updated   string `json:"updated"`
}

type usersOverview struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar,omitempty"`
	// User e` il record users (campi scelti), nil per chi non ha l'app.
	User map[string]any `json:"user"`
	// Registry e` il record members_registry, nil se non c'e`.
	Registry map[string]any `json:"registry"`
	// RegistryData e` members_registry.full_data, nell'ordine di Area32.
	RegistryData [][2]string    `json:"registry_data"`
	RegionKey    string         `json:"region_key"`
	LocalOffice  map[string]any `json:"local_office"`
	Alerts       []usersAlert   `json:"alerts"`

	Season      string           `json:"season"`
	Medals      []usersMedalInfo `json:"medals"`
	MedalStats  map[string]any   `json:"medal_stats"`
	Leaderboard map[string]any   `json:"leaderboard"`

	// Conteggi di cose che non si mostrano.
	AppAttestKeys       int `json:"app_attest_keys"`
	PaymentMethods      int `json:"payment_methods"`
	UnseenNotifications int `json:"unseen_notifications"`

	Sections map[string]*usersSection `json:"sections"`
}

func usersGetOverview(e *core.RequestEvent) error {
	id := e.Request.PathValue("id")
	if !usersIDRe.MatchString(id) {
		return e.BadRequestError("Numero di tessera non valido.", nil)
	}
	out, err := usersBuildOverview(e.App, id, time.Now())
	if err != nil {
		if errors.Is(err, errUsersNotFound) {
			return e.NotFoundError("Nessun utente né socio con questo numero di tessera.", nil)
		}
		e.App.Logger().Error("scheda utente da dashboard fallita", "err", err)
		return e.InternalServerError("Lettura della scheda non riuscita.", nil)
	}
	return e.JSON(http.StatusOK, out)
}

var errUsersNotFound = errors.New("utente non trovato")

func usersBuildOverview(app core.App, id string, now time.Time) (*usersOverview, error) {
	user, _ := app.FindRecordById("users", id)
	reg, _ := app.FindRecordById("members_registry", id)
	if user == nil && reg == nil {
		return nil, errUsersNotFound
	}

	out := &usersOverview{
		ID:       id,
		Sections: map[string]*usersSection{},
		Alerts:   []usersAlert{},
		Season:   season.Label(season.Current(now)),
	}

	if user != nil {
		out.Name = user.GetString("name")
		out.User = usersPick(user, "name", "username", "email", "emailVisibility", "verified", "powers",
			"expire_membership", "is_membership_active", "access_level", "area32_password_rejected_at",
			"created", "updated")
		out.User["effective_access_level"] = string(integrity.LevelOf(user))
		out.User["deactivated"] = integrity.Deactivated(user)
		out.User["addons"] = usersNamedList(app, "addons", "name", user.GetStringSlice("addons"))
		out.Avatar = usersRecordImage(app, user, "avatar")
	}

	if reg != nil {
		if out.Name == "" {
			out.Name = reg.GetString("name")
		}
		out.Registry = usersPick(reg, "name", "city", "state", "area", "is_active", "birthdate",
			"full_profile_link", "alias_mail", "original_mail", "created", "updated")
		out.RegistryData = usersOrderedJSON(reg.GetString("full_data"))
		out.RegionKey = regionkey.OfRegistryArea(reg.GetString("area"))
		if out.RegionKey != "" {
			if office, err := app.FindFirstRecordByData("local_offices", "region_key", out.RegionKey); err == nil {
				out.LocalOffice = usersPick(office, "name", "region", "slug")
			}
		}
		if out.Avatar == "" {
			out.Avatar = usersRecordImage(app, reg, "image")
		}
	}

	s := out.Sections

	// accesso
	s["zitadel"] = usersList(app, "user_zitadel_auth", "user", id, "-created", usersListLimit, "email", "created", "updated")
	s["devices"] = usersList(app, "users_devices", "user", id, "-updated", usersListLimit, "device_name", "language", "created", "updated")
	if sec := s["devices"]; sec.Error == "" {
		// solo se c'e` un token push, non il token
		devs, _ := app.FindAllRecords("users_devices", dbx.HashExp{"user": id})
		push := map[string]bool{}
		for _, d := range devs {
			push[d.Id] = d.GetString("firebase_id") != ""
		}
		for _, it := range sec.Items {
			it["push"] = push[it["id"].(string)]
		}
	}
	out.AppAttestKeys = usersCount(app, "app_attest_keys", dbx.HashExp{"user": id})
	s["metadata"] = usersList(app, "users_metadata", "user", id, "key", 100, "key", "value", "updated")
	for _, it := range s["metadata"].Items {
		if v, ok := it["value"].(string); ok && len(v) > usersMetadataMaxLen {
			it["value"] = v[:usersMetadataMaxLen] + "…"
		}
	}
	s["calendar"] = usersList(app, "calendar_link", "user", id, "-created", usersListLimit, "state", "created", "updated")

	// sede e ruoli (puntano a members_registry, stesso id)
	s["admin_of"] = usersList(app, "local_offices_admins", "user", id, "-created", usersListLimit, "local_office", "is_the_officer", "created")
	usersAddNames(app, s["admin_of"], "local_office", "local_offices", "name", "local_office_name")
	s["test_assistant"] = usersList(app, "local_offices_test_assistants", "user", id, "-created", usersListLimit, "local_office", "created")
	usersAddNames(app, s["test_assistant"], "local_office", "local_offices", "name", "local_office_name")
	s["test_dates"] = usersListMulti(app, "local_offices_test_dates", "assistants", id, "-date", usersListLimit, "local_office", "date", "location")
	usersAddNames(app, s["test_dates"], "local_office", "local_offices", "name", "local_office_name")
	s["org_chart"] = usersList(app, "org_chart_members", "user", id, "order", usersListLimit, "group", "role", "inactive", "is_master", "order")
	usersAddNames(app, s["org_chart"], "group", "org_chart_groups", "title", "group_title")
	s["registry_changes"] = usersList(app, "members_registry_changes", "member", id, "-day", usersListLimit, "kind", "day", "region_key", "local_office")
	usersAddNames(app, s["registry_changes"], "local_office", "local_offices", "name", "local_office_name")

	// attivita`
	s["stamps"] = usersList(app, "stamp_users", "user", id, "-created", usersListLimit, "stamp", "created")
	usersAddStampInfo(app, s["stamps"])
	s["events"] = usersList(app, "events", "owner", id, "-when_start", usersListLimit, "name", "when_start", "when_end", "is_national", "is_spot", "is_public", "local_office")
	usersAddNames(app, s["events"], "local_office", "local_offices", "name", "local_office_name")
	s["registrations"] = usersList(app, "events_schedule_subscribers", "user", id, "-created", usersListLimit, "event_schedule", "paid", "qt", "show", "payment", "created")
	usersAddScheduleInfo(app, s["registrations"])

	// soldi
	s["payments"] = usersList(app, "payments", "user", id, "-created", usersListLimit, "description", "status", "amount", "stripe_code", "created")
	s["boutique"] = usersList(app, "boutique_orders", "user", id, "-created", usersListLimit, "status", "total", "boutique_products", "payment", "delivery_data", "created")
	for _, it := range s["boutique"].Items {
		ids, _ := it["boutique_products"].([]string)
		it["products"] = usersNamedList(app, "boutique", "name", ids)
	}
	out.PaymentMethods = usersCount(app, "users_payment_method", dbx.HashExp{"user": id})
	s["tickets"] = usersList(app, "tickets", "user_id", id, "-created", usersListLimit, "name", "description", "start_date", "end_date", "deadline", "internal_ref_id", "created")

	// comunicazioni e app esterne
	s["notifications"] = usersList(app, "user_notifications", "user", id, "-created", usersListLimit, "title", "description", "tr", "seen", "created")
	out.UnseenNotifications = usersCount(app, "user_notifications", dbx.And(dbx.HashExp{"user": id}, dbx.NewExp("(seen = '' OR seen IS NULL)")))
	s["ex_permissions"] = usersList(app, "ex_granted_permissions", "user", id, "-created", usersListLimit, "ex_app", "permissions", "created", "updated")
	usersAddNames(app, s["ex_permissions"], "ex_app", "ex_apps", "name", "ex_app_name")
	s["ex_exports"] = usersList(app, "ex_export_requests", "user", id, "-created", usersListLimit, "ex_app", "scope", "status", "expires_at", "decided_at", "consumed_at", "created")
	usersAddNames(app, s["ex_exports"], "ex_app", "ex_apps", "name", "ex_app_name")

	// cose che gestisce
	s["deals"] = usersList(app, "deals", "owner", id, "-created", usersListLimit, "name", "commercial_sector", "is_active", "is_local", "starting", "ending")
	s["addons_owned"] = usersListMulti(app, "addons", "owners", id, "name", usersListLimit, "name", "version", "is_ready")
	s["documents"] = usersList(app, "documents", "uploaded_by", id, "-created", usersListLimit, "name", "category", "published", "hidden", "created")

	// medaglie e classifica
	out.Medals = usersMedals(app, id, now)
	if row, err := app.FindRecordById(medals.Table, id); err == nil {
		out.MedalStats = row.FieldsData()
	}
	s["medals_history"] = usersList(app, medals.HistoryTable, "user", id, "-season", 100, "season", "medal", "tier")
	for _, it := range s["medals_history"].Items {
		medal, _ := it["medal"].(string)
		tier, _ := it["tier"].(string)
		if r, ok := medals.RuleByID(medal); ok {
			it["title"] = r.Title
		}
		it["tier_label"] = medals.ParseTier(tier).Label()
		if n, ok := it["season"].(float64); ok {
			it["season_label"] = season.Label(int(n))
		}
	}
	out.Leaderboard = usersLeaderboard(app, id)
	s["leaderboard_seasons"] = usersList(app, "leaderboard_seasons", "subject", id, "-season", usersListLimit, "board", "season", "position", "score")
	for _, it := range s["leaderboard_seasons"].Items {
		if n, ok := it["season"].(float64); ok {
			it["season_label"] = season.Label(int(n))
		}
	}

	out.Alerts = usersAlerts(app, user, reg, out, now)
	return out, nil
}

// usersPick copia dal record solo i campi elencati, piu` l'id.
func usersPick(rec *core.Record, fields ...string) map[string]any {
	m := make(map[string]any, len(fields)+1)
	m["id"] = rec.Id
	for _, f := range fields {
		m[f] = rec.Get(f)
	}
	return m
}

func usersList(app core.App, coll, field, id, sortBy string, limit int, fields ...string) *usersSection {
	return usersListWhere(app, coll, field, id, sortBy, limit, false, fields)
}

// usersListMulti e` list per le relazioni multiple (field contiene id).
func usersListMulti(app core.App, coll, field, id, sortBy string, limit int, fields ...string) *usersSection {
	return usersListWhere(app, coll, field, id, sortBy, limit, true, fields)
}

// usersListWhere legge i record di coll con field = id (o, se multi, field che
// contiene id). L'id e` gia` validato con userIDRe: nel filtro per la
// dashboard si puo` scrivere tra virgolette senza escape.
func usersListWhere(app core.App, coll, field, id, sortBy string, limit int, multi bool, fields []string) *usersSection {
	// Per le relazioni multiple serve field.id: "field ?= {:id}" con un
	// numero di tessera tutto cifre non trova niente.
	cond := field + " ="
	if multi {
		cond = field + ".id ?="
	}
	filter := cond + " {:id}"
	sec := &usersSection{Collection: coll, Filter: cond + ` "` + id + `"`, Items: []map[string]any{}}

	// le relazioni multiple non si contano con un'espressione semplice: sono
	// sempre poche righe, si leggono tutte
	fetch := limit
	if multi {
		fetch = 0
	}
	recs, err := app.FindRecordsByFilter(coll, filter, sortBy, fetch, 0, dbx.Params{"id": id})
	if err != nil {
		// una sezione rotta (collection assente, campo rinominato) non deve
		// far cadere la scheda intera
		app.Logger().Warn("scheda utente: sezione non leggibile", "collection", coll, "err", err)
		sec.Error = "Non leggibile: " + err.Error()
		return sec
	}
	if multi {
		sec.Total = len(recs)
		if len(recs) > limit {
			recs = recs[:limit]
		}
	} else {
		sec.Total = usersCount(app, coll, dbx.HashExp{field: id})
	}
	for _, r := range recs {
		sec.Items = append(sec.Items, usersPick(r, fields...))
	}
	return sec
}

func usersCount(app core.App, coll string, expr dbx.Expression) int {
	n, err := app.CountRecords(coll, expr)
	if err != nil {
		return 0
	}
	return int(n)
}

// usersLookup legge col dei record di coll con questi id: id -> valore.
func usersLookup(app core.App, coll, col string, ids []string) map[string]string {
	out := map[string]string{}
	if len(ids) == 0 {
		return out
	}
	vals := make([]any, 0, len(ids))
	for _, id := range ids {
		vals = append(vals, id)
	}
	var rows []struct {
		ID string `db:"id"`
		V  string `db:"v"`
	}
	err := app.DB().
		Select("id", col+" AS v").
		From(coll).
		Where(dbx.In("id", vals...)).
		All(&rows)
	if err != nil {
		return out
	}
	for _, r := range rows {
		out[r.ID] = r.V
	}
	return out
}

type usersNamed struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// usersNamedList restituisce gli id con il loro nome, nell'ordine dato.
func usersNamedList(app core.App, coll, col string, ids []string) []usersNamed {
	names := usersLookup(app, coll, col, ids)
	out := make([]usersNamed, 0, len(ids))
	for _, id := range ids {
		out = append(out, usersNamed{ID: id, Name: names[id]})
	}
	return out
}

// usersAddNames aggiunge a ogni riga il nome del record collegato da field.
func usersAddNames(app core.App, sec *usersSection, field, coll, col, as string) {
	var ids []string
	for _, it := range sec.Items {
		if v, ok := it[field].(string); ok && v != "" {
			ids = append(ids, v)
		}
	}
	names := usersLookup(app, coll, col, ids)
	for _, it := range sec.Items {
		if v, ok := it[field].(string); ok {
			it[as] = names[v]
		}
	}
}

func usersAddStampInfo(app core.App, sec *usersSection) {
	var ids []any
	for _, it := range sec.Items {
		if v, ok := it["stamp"].(string); ok && v != "" {
			ids = append(ids, v)
		}
	}
	if len(ids) == 0 {
		return
	}
	var rows []struct {
		ID          string         `db:"id"`
		Description string         `db:"description"`
		Event       sql.NullString `db:"event"`
		EventName   sql.NullString `db:"event_name"`
		EventStart  sql.NullString `db:"event_start"`
	}
	err := app.DB().
		Select("s.id", "s.description", "s.event", "e.name AS event_name", "e.when_start AS event_start").
		From("stamp s").
		LeftJoin("events e", dbx.NewExp("e.id = s.event")).
		Where(dbx.In("s.id", ids...)).
		All(&rows)
	if err != nil {
		app.Logger().Warn("scheda utente: timbri non leggibili", "err", err)
		return
	}
	byID := make(map[string]int, len(rows))
	for i, r := range rows {
		byID[r.ID] = i
	}
	for _, it := range sec.Items {
		i, ok := byID[it["stamp"].(string)]
		if !ok {
			continue
		}
		r := rows[i]
		it["description"] = r.Description
		it["event"] = r.Event.String
		it["event_name"] = r.EventName.String
		it["event_start"] = r.EventStart.String
	}
}

func usersAddScheduleInfo(app core.App, sec *usersSection) {
	var ids []any
	for _, it := range sec.Items {
		if v, ok := it["event_schedule"].(string); ok && v != "" {
			ids = append(ids, v)
		}
	}
	if len(ids) == 0 {
		return
	}
	var rows []struct {
		ID        string         `db:"id"`
		Title     string         `db:"title"`
		WhenStart string         `db:"when_start"`
		Event     sql.NullString `db:"event"`
		EventName sql.NullString `db:"event_name"`
	}
	err := app.DB().
		Select("es.id", "es.title", "es.when_start", "es.event", "e.name AS event_name").
		From("events_schedule es").
		LeftJoin("events e", dbx.NewExp("e.id = es.event")).
		Where(dbx.In("es.id", ids...)).
		All(&rows)
	if err != nil {
		app.Logger().Warn("scheda utente: programmi eventi non leggibili", "err", err)
		return
	}
	byID := make(map[string]int, len(rows))
	for i, r := range rows {
		byID[r.ID] = i
	}
	for _, it := range sec.Items {
		i, ok := byID[it["event_schedule"].(string)]
		if !ok {
			continue
		}
		r := rows[i]
		it["schedule_title"] = r.Title
		it["schedule_start"] = r.WhenStart
		it["event"] = r.Event.String
		it["event_name"] = r.EventName.String
	}
}

// usersMedals e` il medagliere attuale: l'ultimo metallo visto dal cron in
// medals_notify_state, per la stagione in corso (stagionali) e per la
// stagione 0 (permanenti), nell'ordine delle regole.
func usersMedals(app core.App, id string, now time.Time) []usersMedalInfo {
	out := []usersMedalInfo{}
	current := season.Current(now)
	recs, err := app.FindRecordsByFilter(medals.StateTable, "user = {:id} && (season = {:s} || season = 0)", "", 0, 0,
		dbx.Params{"id": id, "s": current})
	if err != nil {
		return out
	}
	state := map[string]*core.Record{}
	for _, r := range recs {
		rule, ok := medals.RuleByID(r.GetString("medal"))
		if !ok || r.GetInt("season") != rule.StateSeason(current) {
			continue
		}
		state[rule.ID] = r
	}
	for _, rule := range medals.Rules {
		r, ok := state[rule.ID]
		if !ok {
			continue
		}
		tier := medals.ParseTier(r.GetString("tier"))
		if tier == medals.TierNone {
			continue
		}
		out = append(out, usersMedalInfo{
			ID:        rule.ID,
			Title:     rule.Title,
			Family:    rule.Family.String(),
			Tier:      tier.String(),
			TierLabel: tier.Label(),
			Season:    r.GetInt("season"),
			Updated:   r.GetDateTime("updated").String(),
		})
	}
	return out
}

func usersLeaderboard(app core.App, id string) map[string]any {
	out := map[string]any{}
	if row, err := app.FindRecordById("view_leaderboard", id); err == nil {
		out["members"] = usersPick(row, "position", "score", "stamps_points", "medal_points", "events_points", "stamps_total", "stamps_distinct_regions")
	}
	if row, err := app.FindRecordById("view_leaderboard_segretari", id); err == nil {
		out["secretaries"] = usersPick(row, "position", "score", "region", "local_office")
	}
	hidden := false
	if r, err := app.FindFirstRecordByFilter("users_metadata", "user = {:id} && key = 'leaderboard_hidden'", dbx.Params{"id": id}); err == nil {
		hidden = r.GetString("value") == "true"
	}
	out["hidden"] = hidden
	return out
}

// usersAlerts sono le cose da guardare subito, calcolate dai dati.
func usersAlerts(app core.App, user, reg *core.Record, out *usersOverview, now time.Time) []usersAlert {
	var a []usersAlert
	add := func(level, text string) { a = append(a, usersAlert{Level: level, Text: text}) }

	if user == nil {
		add("info", "Non registrato in app: c'è solo nel registro soci.")
	}
	if reg == nil {
		add("warning", "Non presente nel registro soci (members_registry): il sync con Area32 non lo conosce.")
	}

	if user != nil {
		active := user.GetBool("is_membership_active")
		expire := user.GetDateTime("expire_membership")

		if integrity.Deactivated(user) {
			add("danger", "Disattivato su Area32 con la tessera ancora valida: l'app lo tratta come bloccato.")
		}
		switch integrity.Level(user.GetString("access_level")) {
		case integrity.LevelBlocked:
			add("danger", "Livello d'accesso \"blocked\": ogni richiesta autenticata viene respinta.")
		case integrity.LevelWatched:
			add("info", "Livello d'accesso \"watched\": ogni richiesta deve portare la prova d'integrità dell'app.")
		}
		if t := user.GetDateTime("area32_password_rejected_at"); !t.IsZero() {
			add("danger", "Area32 ha rifiutato la sua password il "+season.Local(t.Time()).Format("02/01/2006 15:04")+
				": riceve 401 finché non rifà il login con la password giusta.")
		}
		if !user.Verified() {
			add("warning", "Email non verificata.")
		}
		if reg != nil && active != reg.GetBool("is_active") {
			add("warning", "Stato iscrizione disallineato: in app "+usersYesNo(active, "attivo", "non attivo")+
				", nel registro soci "+usersYesNo(reg.GetBool("is_active"), "attivo", "non attivo")+".")
		}
		if !expire.IsZero() {
			days := int(expire.Time().Sub(now).Hours() / 24)
			switch {
			case active && days < 0:
				add("info", "Tessera scaduta il "+usersRomeDay(expire.Time())+
					" ma ancora attivo: periodo di grazia, o rinnovo che l'app vedrà al prossimo login.")
			case !active && days < 0:
				add("warning", "Tessera scaduta il "+usersRomeDay(expire.Time())+".")
			case active && days <= 30:
				add("info", "La tessera scade tra "+strconv.Itoa(days)+" giorni.")
			}
		}
		if reg != nil {
			email := strings.ToLower(user.Email())
			if email != "" && email != strings.ToLower(reg.GetString("original_mail")) && email != strings.ToLower(reg.GetString("alias_mail")) {
				add("info", "L'email dell'app non coincide con quella del registro soci.")
			}
		}
		if devices := out.Sections["devices"]; devices != nil && devices.Error == "" {
			push := false
			for _, it := range devices.Items {
				if p, _ := it["push"].(bool); p {
					push = true
				}
			}
			if !push {
				add("info", "Nessun dispositivo con le notifiche push attive.")
			}
		}
		if hidden, _ := out.Leaderboard["hidden"].(bool); hidden {
			add("info", "Ha scelto di non apparire nella classifica dei soci.")
		}
	}
	if a == nil {
		a = []usersAlert{}
	}
	return a
}

func usersYesNo(b bool, yes, no string) string {
	if b {
		return yes
	}
	return no
}

// usersRomeDay e` la data di Roma, come la legge un italiano.
func usersRomeDay(t time.Time) string {
	return season.Local(t).Format("02/01/2006")
}

// usersOrderedJSON legge un oggetto JSON piatto mantenendo l'ordine delle chiavi.
func usersOrderedJSON(raw string) [][2]string {
	out := [][2]string{}
	if !gjson.Valid(raw) || !gjson.Parse(raw).IsObject() {
		return out
	}
	gjson.Parse(raw).ForEach(func(k, v gjson.Result) bool {
		out = append(out, [2]string{k.String(), v.String()})
		return true
	})
	return out
}

// usersRecordImage legge il file di un campo immagine e lo restituisce come data
// URL: la CSP della dashboard non accetta immagini da S3. "" se non c'e`,
// non e` un'immagine o e` troppo grande.
func usersRecordImage(app core.App, rec *core.Record, field string) string {
	name := rec.GetString(field)
	if name == "" {
		return ""
	}
	fsys, err := app.NewFilesystem()
	if err != nil {
		return ""
	}
	defer func() { _ = fsys.Close() }()
	r, err := fsys.GetReader(rec.BaseFilesPath() + "/" + name)
	if err != nil {
		return ""
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(io.LimitReader(r, usersAvatarMaxBytes+1))
	if err != nil || len(b) == 0 || len(b) > usersAvatarMaxBytes {
		return ""
	}
	if !strings.HasPrefix(http.DetectContentType(b), "image/") {
		return ""
	}
	return dataURL(b)
}
