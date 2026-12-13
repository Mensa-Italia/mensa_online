package adminui

import (
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Pagina "App esterne": vista in sola lettura di ex_apps, delle chiavi
// (ex_keys), dei consensi dei soci (ex_granted_permissions) e delle richieste
// di export (ex_export_requests).
//
// Qui non si scrive niente: la macchina a stati delle richieste vive in
// main/api/cs/exapp (export_store.go) e la decisione spetta solo al socio. La
// scadenza "pigra" (pending/approved oltre expires_at) qui si calcola al volo
// senza toccare il DB: la chiude exapp alla prossima lettura, o il cron.
//
// Le chiavi API non escono mai per intero: solo sk_… e le ultime 4 cifre.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/exapps", listExApps)
		g.GET("/exapps/{id}", getExApp)
	})
}

// Stati di ex_export_requests: gli stessi di main/api/cs/exapp/export_store.go
// (la`, non esportati).
const (
	exStatusPending  = "pending"
	exStatusApproved = "approved"
	exStatusDenied   = "denied"
	exStatusConsumed = "consumed"
	exStatusExpired  = "expired"
)

const (
	// exDetailLimit: righe massime per consensi e richieste nella scheda di
	// un'app; il totale c'e` comunque, e il resto si vede dalla collection.
	exDetailLimit = 200
	// exQueueLimit: richieste massime nella coda "in attesa". Vivono 10
	// minuti, quindi sono sempre poche.
	exQueueLimit = 100
	// exImageMaxBytes: oltre, l'icona dell'app non si incorpora.
	exImageMaxBytes = 1 << 20
)

// exappsNow e` l'orologio, sostituibile nei test.
var exappsNow = time.Now

type exAppRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type exUserRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
}

type exAppSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Created     string `json:"created"`
	Updated     string `json:"updated"`
	// Keys e` il numero di chiavi, Permissions l'unione dei loro permessi.
	Keys        int      `json:"keys"`
	Permissions []string `json:"permissions"`
	// Grants: soci distinti con un consenso in ex_granted_permissions.
	Grants int `json:"grants"`
	// Requests: richieste di export per stato effettivo (vedi effectiveState).
	Requests map[string]int `json:"requests"`
}

type exKeyView struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Masked      string   `json:"masked"`
	Permissions []string `json:"permissions"`
	Created     string   `json:"created"`
	Updated     string   `json:"updated"`
}

type exGrantView struct {
	ID          string    `json:"id"`
	User        exUserRef `json:"user"`
	Permissions []string  `json:"permissions"`
	Created     string    `json:"created"`
	Updated     string    `json:"updated"`
}

// exHistoryStep e` un passaggio della richiesta, ricostruito dalle date
// salvate (non c'e` una tabella di storico). Kind: created, approved, denied,
// consumed, expired, superseded, expires (scadenza futura di una richiesta
// ancora aperta).
type exHistoryStep struct {
	Kind string `json:"kind"`
	At   string `json:"at"`
}

type exRequestView struct {
	ID    string    `json:"id"`
	App   exAppRef  `json:"app"`
	User  exUserRef `json:"user"`
	Scope string    `json:"scope"`
	// Status e` quello salvato, State quello effettivo adesso: una pending
	// oltre la scadenza e` gia` expired anche se nessuno l'ha ancora chiusa
	// (Unclosed).
	Status   string `json:"status"`
	State    string `json:"state"`
	Unclosed bool   `json:"unclosed,omitempty"`
	// Callback e` l'URL del partner senza query e frammento.
	Callback   string `json:"callback"`
	Created    string `json:"created"`
	ExpiresAt  string `json:"expires_at"`
	DecidedAt  string `json:"decided_at"`
	ConsumedAt string `json:"consumed_at"`
	Updated    string `json:"updated"`
	// ExpiresIn: secondi alla scadenza, solo per le richieste ancora aperte.
	ExpiresIn int             `json:"expires_in,omitempty"`
	History   []exHistoryStep `json:"history"`
}

type exAppsListResponse struct {
	Now  string         `json:"now"`
	Apps []exAppSummary `json:"apps"`
	// Queue: le richieste aperte di tutte le app (pending = attende il socio,
	// approved = attende il ritiro del partner), dalla piu` vicina a scadere.
	Queue []exRequestView `json:"queue"`
	// OrphanKeys: chiavi senza app (ex_app vuoto), che non autorizzano niente
	// di utile ma restano nel DB.
	OrphanKeys int `json:"orphan_keys"`
}

type exAppDetailResponse struct {
	Now           string          `json:"now"`
	App           exAppSummary    `json:"app"`
	Image         string          `json:"image,omitempty"`
	Keys          []exKeyView     `json:"keys"`
	Grants        []exGrantView   `json:"grants"`
	GrantsTotal   int             `json:"grants_total"`
	Requests      []exRequestView `json:"requests"`
	RequestsTotal int             `json:"requests_total"`
}

func listExApps(e *core.RequestEvent) error {
	now := exappsNow()

	apps, err := e.App.FindAllRecords("ex_apps")
	if err != nil {
		return e.InternalServerError("Lettura delle app non riuscita.", err)
	}
	keys, err := e.App.FindAllRecords("ex_keys")
	if err != nil {
		return e.InternalServerError("Lettura delle chiavi non riuscita.", err)
	}
	grants, err := grantCounts(e.App, "")
	if err != nil {
		return e.InternalServerError("Lettura dei consensi non riuscita.", err)
	}
	requests, err := requestCounts(e.App, "", now)
	if err != nil {
		return e.InternalServerError("Lettura delle richieste non riuscita.", err)
	}

	keysByApp := map[string][]*core.Record{}
	resp := exAppsListResponse{Now: dbTimeOf(now), Apps: []exAppSummary{}, Queue: []exRequestView{}}
	for _, k := range keys {
		appID := k.GetString("ex_app")
		if appID == "" {
			resp.OrphanKeys++
			continue
		}
		keysByApp[appID] = append(keysByApp[appID], k)
	}

	for _, a := range apps {
		resp.Apps = append(resp.Apps, summarize(a, keysByApp[a.Id], grants[a.Id], requests[a.Id]))
	}
	sort.SliceStable(resp.Apps, func(i, j int) bool {
		return strings.ToLower(resp.Apps[i].Name) < strings.ToLower(resp.Apps[j].Name)
	})

	queue, err := e.App.FindRecordsByFilter(
		"ex_export_requests",
		"(status = {:pending} || status = {:approved}) && expires_at > {:now}",
		"expires_at",
		exQueueLimit, 0,
		dbx.Params{"pending": exStatusPending, "approved": exStatusApproved, "now": dbTimeOf(now)},
	)
	if err != nil {
		return e.InternalServerError("Lettura della coda non riuscita.", err)
	}
	resp.Queue = requestViews(e.App, queue, now)

	return e.JSON(http.StatusOK, resp)
}

func getExApp(e *core.RequestEvent) error {
	now := exappsNow()

	a, err := e.App.FindRecordById("ex_apps", e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("App esterna non trovata.", err)
	}

	keys, err := e.App.FindAllRecords("ex_keys", dbx.NewExp("ex_app = {:app}", dbx.Params{"app": a.Id}))
	if err != nil {
		return e.InternalServerError("Lettura delle chiavi non riuscita.", err)
	}
	grantsByApp, err := grantCounts(e.App, a.Id)
	if err != nil {
		return e.InternalServerError("Lettura dei consensi non riuscita.", err)
	}
	requestsByApp, err := requestCounts(e.App, a.Id, now)
	if err != nil {
		return e.InternalServerError("Lettura delle richieste non riuscita.", err)
	}

	resp := exAppDetailResponse{
		Now:      dbTimeOf(now),
		App:      summarize(a, keys, grantsByApp[a.Id], requestsByApp[a.Id]),
		Keys:     []exKeyView{},
		Grants:   []exGrantView{},
		Requests: []exRequestView{},
	}

	sort.SliceStable(keys, func(i, j int) bool {
		return keys[i].GetDateTime("created").Time().After(keys[j].GetDateTime("created").Time())
	})
	for _, k := range keys {
		resp.Keys = append(resp.Keys, exKeyView{
			ID:          k.Id,
			Description: k.GetString("description"),
			Masked:      maskKey(k.GetString("key")),
			Permissions: nonNil(k.GetStringSlice("permissions")),
			Created:     k.GetDateTime("created").String(),
			Updated:     k.GetDateTime("updated").String(),
		})
	}

	byApp := dbx.Params{"app": a.Id}
	grants, err := e.App.FindRecordsByFilter("ex_granted_permissions", "ex_app = {:app}", "-updated", exDetailLimit, 0, byApp)
	if err != nil {
		return e.InternalServerError("Lettura dei consensi non riuscita.", err)
	}
	total, err := e.App.CountRecords("ex_granted_permissions", dbx.NewExp("ex_app = {:app}", byApp))
	if err != nil {
		return e.InternalServerError("Lettura dei consensi non riuscita.", err)
	}
	resp.GrantsTotal = int(total)
	// gli errori di expand (socio cancellato) lasciano solo l'id
	e.App.ExpandRecords(grants, []string{"user"}, nil)
	for _, g := range grants {
		resp.Grants = append(resp.Grants, exGrantView{
			ID:          g.Id,
			User:        userRef(g),
			Permissions: nonNil(g.GetStringSlice("permissions")),
			Created:     g.GetDateTime("created").String(),
			Updated:     g.GetDateTime("updated").String(),
		})
	}

	requests, err := e.App.FindRecordsByFilter("ex_export_requests", "ex_app = {:app}", "-created", exDetailLimit, 0, byApp)
	if err != nil {
		return e.InternalServerError("Lettura delle richieste non riuscita.", err)
	}
	total, err = e.App.CountRecords("ex_export_requests", dbx.NewExp("ex_app = {:app}", byApp))
	if err != nil {
		return e.InternalServerError("Lettura delle richieste non riuscita.", err)
	}
	resp.RequestsTotal = int(total)
	resp.Requests = requestViews(e.App, requests, now)

	if image := readAppImage(e.App, a); len(image) > 0 {
		resp.Image = dataURL(image)
	}

	return e.JSON(http.StatusOK, resp)
}

func summarize(a *core.Record, keys []*core.Record, grants int, requests map[string]int) exAppSummary {
	s := exAppSummary{
		ID:          a.Id,
		Name:        a.GetString("name"),
		Description: a.GetString("description"),
		Created:     a.GetDateTime("created").String(),
		Updated:     a.GetDateTime("updated").String(),
		Keys:        len(keys),
		Permissions: []string{},
		Grants:      grants,
		Requests:    requests,
	}
	if s.Requests == nil {
		s.Requests = map[string]int{}
	}
	seen := map[string]bool{}
	for _, k := range keys {
		for _, p := range k.GetStringSlice("permissions") {
			if !seen[p] {
				seen[p] = true
				s.Permissions = append(s.Permissions, p)
			}
		}
	}
	sort.Strings(s.Permissions)
	return s
}

// grantCounts: soci distinti con un consenso, per app. appID vuoto = tutte.
func grantCounts(app core.App, appID string) (map[string]int, error) {
	var rows []struct {
		ExApp string `db:"ex_app"`
		N     int    `db:"n"`
	}
	q := app.DB().Select("ex_app", "COUNT(DISTINCT user) AS n").
		From("ex_granted_permissions").
		Where(dbx.NewExp("ex_app != '' AND user != ''")).
		GroupBy("ex_app")
	if appID != "" {
		q.AndWhere(dbx.HashExp{"ex_app": appID})
	}
	if err := q.All(&rows); err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, r := range rows {
		out[r.ExApp] = r.N
	}
	return out, nil
}

// requestCounts: richieste di export per app e per stato effettivo (la
// scadenza pigra e` applicata nella query). appID vuoto = tutte.
func requestCounts(app core.App, appID string, now time.Time) (map[string]map[string]int, error) {
	var rows []struct {
		ExApp string `db:"ex_app"`
		State string `db:"state"`
		N     int    `db:"n"`
	}
	q := app.DB().Select(
		"ex_app",
		"CASE WHEN status IN ({:pending}, {:approved}) AND expires_at <= {:now} THEN {:expired} ELSE status END AS state",
		"COUNT(*) AS n",
	).
		From("ex_export_requests").
		GroupBy("ex_app", "state").
		Bind(dbx.Params{
			"pending": exStatusPending, "approved": exStatusApproved, "expired": exStatusExpired, "now": dbTimeOf(now),
		})
	if appID != "" {
		q.Where(dbx.HashExp{"ex_app": appID})
	}
	if err := q.All(&rows); err != nil {
		return nil, err
	}
	out := map[string]map[string]int{}
	for _, r := range rows {
		if out[r.ExApp] == nil {
			out[r.ExApp] = map[string]int{}
		}
		out[r.ExApp][r.State] += r.N
	}
	return out, nil
}

// requestViews converte le richieste, con app e socio espansi in una query.
func requestViews(app core.App, records []*core.Record, now time.Time) []exRequestView {
	out := make([]exRequestView, 0, len(records))
	if len(records) == 0 {
		return out
	}
	app.ExpandRecords(records, []string{"ex_app", "user"}, nil)
	for _, r := range records {
		out = append(out, requestView(r, now))
	}
	return out
}

func requestView(r *core.Record, now time.Time) exRequestView {
	v := exRequestView{
		ID:         r.Id,
		App:        exAppRef{ID: r.GetString("ex_app")},
		User:       userRef(r),
		Scope:      r.GetString("scope"),
		Status:     r.GetString("status"),
		Callback:   callbackWithoutQuery(r.GetString("callme_url")),
		Created:    r.GetDateTime("created").String(),
		ExpiresAt:  r.GetDateTime("expires_at").String(),
		DecidedAt:  r.GetDateTime("decided_at").String(),
		ConsumedAt: r.GetDateTime("consumed_at").String(),
		Updated:    r.GetDateTime("updated").String(),
	}
	if a := r.ExpandedOne("ex_app"); a != nil {
		v.App.Name = a.GetString("name")
	}
	v.State, v.Unclosed = effectiveState(r, now)
	if v.State == exStatusPending || v.State == exStatusApproved {
		v.ExpiresIn = int(r.GetDateTime("expires_at").Time().Sub(now).Seconds())
	}
	v.History = history(r, v.State, v.Unclosed)
	return v
}

// effectiveState: lo stato salvato, salvo una pending/approved gia` oltre la
// scadenza, che e` expired anche se non ancora chiusa (unclosed = true).
func effectiveState(r *core.Record, now time.Time) (state string, unclosed bool) {
	status := r.GetString("status")
	if (status == exStatusPending || status == exStatusApproved) && !r.GetDateTime("expires_at").Time().After(now) {
		return exStatusExpired, true
	}
	return status, false
}

// history ricostruisce i passaggi dalle date:
//
//	created                      -> creata, push al socio
//	decided_at + approved/...    -> approvata dal socio
//	decided_at + denied          -> rifiutata dal socio
//	consumed_at                  -> dati ritirati dal partner
//	expired, updated < expires   -> sostituita da una nuova richiesta della
//	                                stessa app per lo stesso socio e scope
//	                                (createExportRequest la chiude subito)
//	expired, altrimenti          -> scaduta a expires_at
//	pending/approved aperta      -> scadenza futura (expires)
func history(r *core.Record, state string, unclosed bool) []exHistoryStep {
	steps := []exHistoryStep{{Kind: "created", At: r.GetDateTime("created").String()}}

	status := r.GetString("status")
	decided := r.GetDateTime("decided_at")
	if !decided.IsZero() {
		kind := exStatusApproved
		if status == exStatusDenied {
			kind = exStatusDenied
		}
		steps = append(steps, exHistoryStep{Kind: kind, At: decided.String()})
	}
	if consumed := r.GetDateTime("consumed_at"); !consumed.IsZero() {
		steps = append(steps, exHistoryStep{Kind: exStatusConsumed, At: consumed.String()})
	}

	expires := r.GetDateTime("expires_at")
	switch {
	case state == exStatusExpired && !unclosed && decided.IsZero() &&
		r.GetDateTime("updated").Time().Before(expires.Time()):
		steps = append(steps, exHistoryStep{Kind: "superseded", At: r.GetDateTime("updated").String()})
	case state == exStatusExpired:
		steps = append(steps, exHistoryStep{Kind: exStatusExpired, At: expires.String()})
	case state == exStatusPending || state == exStatusApproved:
		steps = append(steps, exHistoryStep{Kind: "expires", At: expires.String()})
	}
	return steps
}

// userRef legge il socio espanso del record (campo user); se manca (socio
// cancellato o expand fallito) resta solo l'id.
func userRef(r *core.Record) exUserRef {
	u := exUserRef{ID: r.GetString("user")}
	if user := r.ExpandedOne("user"); user != nil {
		u.Name = user.GetString("name")
		u.Username = user.GetString("username")
	}
	return u
}

// maskKey: le chiavi sono "sk_" + sha256 esadecimale (hooks.OnKeyCreated); se
// ne mostrano solo il prefisso e le ultime 4 cifre, abbastanza per
// riconoscerle e troppo poco per usarle. Formati diversi: niente.
func maskKey(key string) string {
	key = strings.TrimSpace(key)
	switch {
	case key == "":
		return ""
	case strings.HasPrefix(key, "sk_") && len(key) >= 3+32:
		return "sk_…" + key[len(key)-4:]
	case strings.HasPrefix(key, "sk_"):
		return "sk_…"
	}
	return "…"
}

// callbackWithoutQuery: l'URL di callback del partner senza query e
// frammento, dove potrebbero esserci token o stato suo.
func callbackWithoutQuery(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + u.EscapedPath()
}

// readAppImage legge l'icona dell'app, per mandarla come data URL (la CSP
// della dashboard accetta solo immagini same-origin). nil se manca, se non si
// legge o se e` troppo grande.
func readAppImage(app core.App, a *core.Record) []byte {
	name := a.GetString("image")
	if name == "" {
		return nil
	}
	fsys, err := app.NewFilesystem()
	if err != nil {
		return nil
	}
	defer func() { _ = fsys.Close() }()

	attrs, err := fsys.Attributes(a.BaseFilesPath() + "/" + name)
	if err != nil || attrs.Size > exImageMaxBytes {
		return nil
	}
	r, err := fsys.GetReader(a.BaseFilesPath() + "/" + name)
	if err != nil {
		app.Logger().Warn("icona app esterna non leggibile", "ex_app", a.Id, "err", err)
		return nil
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(io.LimitReader(r, exImageMaxBytes+1))
	if err != nil || len(b) > exImageMaxBytes {
		return nil
	}
	return b
}

// dbTimeOf formatta un istante come i campi date di PocketBase, cosi` i
// confronti fra stringhe nelle query sono cronologici.
func dbTimeOf(t time.Time) string {
	dt, _ := types.ParseDateTime(t.UTC())
	return dt.String()
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
