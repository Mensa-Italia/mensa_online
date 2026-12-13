package adminui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "mensadb/migrations"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// DB PocketBase vero con lo schema di produzione (migrazioni incluse, quindi
// anche ex_export_requests) e orologio fermo. Gli handler sono in sola
// lettura: nessuna push e nessuna chiamata ai partner da sostituire.

var exT0 = time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)

// chiavi nel formato vero (sk_ + sha256 esadecimale): non devono mai uscire
var (
	exKeyAStamps = "sk_" + strings.Repeat("a1", 30) + "c0de"
	exKeyACheck  = "sk_" + strings.Repeat("b2", 30) + "beef"
	exKeyBMedals = "sk_" + strings.Repeat("c3", 30) + "f00d"
	exKeyOrphan  = "sk_" + strings.Repeat("d4", 30) + "dead"
)

type exFixture struct {
	app          core.App
	userA, userB *core.Record
	appA, appB   *core.Record
	// richieste di appA per caso, e una di appB
	req map[string]string
}

func newExFixture(t *testing.T) *exFixture {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}

	oldNow := exappsNow
	exappsNow = func() time.Time { return exT0 }
	t.Cleanup(func() { exappsNow = oldNow })

	f := &exFixture{app: app, req: map[string]string{}}

	users, _ := app.FindCollectionByNameOrId("users")
	mkUser := func(id, name string) *core.Record {
		r := core.NewRecord(users)
		r.Id = id
		r.SetEmail(id + "@example.com")
		r.SetPassword("password-di-prova")
		r.Set("username", "user_"+id)
		r.Set("name", name)
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	f.userA = mkUser("usera0000000001", "Mario Rossi")
	f.userB = mkUser("userb0000000001", "Anna Bianchi")

	f.appA = exSave(t, app, "ex_apps", map[string]any{"id": "appa00000000001", "name": "Bot Telegram", "description": "Il bot"})
	f.appB = exSave(t, app, "ex_apps", map[string]any{"id": "appb00000000001", "name": "Alfa"})

	exSave(t, app, "ex_keys", map[string]any{"ex_app": f.appA.Id, "key": exKeyAStamps, "permissions": "EXPORT_STAMPS", "description": "export"})
	exSave(t, app, "ex_keys", map[string]any{"ex_app": f.appA.Id, "key": exKeyACheck, "permissions": "CHECK_USER_EXISTENCE"})
	exSave(t, app, "ex_keys", map[string]any{"ex_app": f.appB.Id, "key": exKeyBMedals, "permissions": "EXPORT_MEDALS"})
	exSave(t, app, "ex_keys", map[string]any{"key": exKeyOrphan, "permissions": "GET_EVENTS"})

	// un consenso per socio e app (indice unico su ex_app, user)
	exSave(t, app, "ex_granted_permissions", map[string]any{"ex_app": f.appA.Id, "user": f.userA.Id, "permissions": []string{"CHECK_USER_EXISTENCE"}})
	exSave(t, app, "ex_granted_permissions", map[string]any{"ex_app": f.appA.Id, "user": f.userB.Id, "permissions": []string{"CHECK_USER_EXISTENCE", "CHECK_USER_NAME"}})

	m := func(d int) time.Time { return exT0.Add(time.Duration(d) * time.Minute) }
	// nome -> app, utente, stato, created, expires, updated, decided, consumed
	f.req["pending"] = f.mkRequest(t, f.appA, f.userA, "stamps", "pending", m(-2), m(8), m(-2), time.Time{}, time.Time{})
	f.req["approved"] = f.mkRequest(t, f.appA, f.userB, "medals", "approved", m(-3), m(7), m(-1), m(-1), time.Time{})
	f.req["consumed"] = f.mkRequest(t, f.appA, f.userA, "stamps", "consumed", m(-60), m(-50), m(-55), m(-58), m(-55))
	f.req["denied"] = f.mkRequest(t, f.appA, f.userB, "stamps", "denied", m(-70), m(-60), m(-69), m(-69), time.Time{})
	f.req["superseded"] = f.mkRequest(t, f.appA, f.userA, "medals", "expired", m(-30), m(-20), m(-25), time.Time{}, time.Time{})
	f.req["expired"] = f.mkRequest(t, f.appA, f.userB, "medals", "expired", m(-120), m(-110), m(-100), time.Time{}, time.Time{})
	f.req["lazy"] = f.mkRequest(t, f.appA, f.userB, "stamps", "pending", m(-15), m(-5), m(-15), time.Time{}, time.Time{})
	f.req["b-pending"] = f.mkRequest(t, f.appB, f.userB, "medals", "pending", m(-1), m(9), m(-1), time.Time{}, time.Time{})

	return f
}

func exSave(t *testing.T, app core.App, collection string, values map[string]any) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	for k, v := range values {
		if k == "id" {
			r.Id = v.(string)
			continue
		}
		r.Set(k, v)
	}
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	return r
}

// mkRequest crea la richiesta e poi ne riscrive le date con un UPDATE: gli
// autodate le sovrascriverebbero al salvataggio.
func (f *exFixture) mkRequest(t *testing.T, a, u *core.Record, scope, status string, created, expires, updated, decided, consumed time.Time) string {
	t.Helper()
	r := exSave(t, f.app, "ex_export_requests", map[string]any{
		"ex_app": a.Id, "user": u.Id, "scope": scope, "status": status,
		"callme_url": "https://partner.example/cb/x?token=SEGRETO#frammento",
		"expires_at": dbTimeOf(expires),
	})
	opt := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return dbTimeOf(t)
	}
	_, err := f.app.DB().NewQuery(`
		UPDATE ex_export_requests
		SET created = {:created}, updated = {:updated}, decided_at = {:decided}, consumed_at = {:consumed}
		WHERE id = {:id}`,
	).Bind(dbx.Params{
		"created": dbTimeOf(created), "updated": dbTimeOf(updated),
		"decided": opt(decided), "consumed": opt(consumed), "id": r.Id,
	}).Execute()
	if err != nil {
		t.Fatal(err)
	}
	return r.Id
}

// call esegue un handler GET e ritorna codice e corpo grezzo.
func (f *exFixture) call(t *testing.T, h func(*core.RequestEvent) error, id string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/exapps/"+id, nil)
	if id != "" {
		req.SetPathValue("id", id)
	}
	rec := httptest.NewRecorder()
	e := new(core.RequestEvent)
	e.App = f.app
	e.Request = req
	e.Response = rec
	if err := h(e); err != nil {
		// gli errori API li scriverebbe il router: qui basta il codice
		var apiErr *router.ApiError
		if !errors.As(err, &apiErr) {
			t.Fatalf("errore inatteso: %v", err)
		}
		return apiErr.Status, []byte(apiErr.Message)
	}
	return rec.Code, rec.Body.Bytes()
}

// nessuna chiave intera, nessun token della callback
func assertNoSecrets(t *testing.T, body []byte) {
	t.Helper()
	s := string(body)
	for _, k := range []string{exKeyAStamps, exKeyACheck, exKeyBMedals, exKeyOrphan} {
		if strings.Contains(s, k) || strings.Contains(s, k[3:20]) {
			t.Errorf("la risposta contiene una chiave: %s", k)
		}
	}
	if strings.Contains(s, "SEGRETO") || strings.Contains(s, "frammento") {
		t.Error("la risposta contiene la query della callback")
	}
}

func TestListExApps(t *testing.T) {
	f := newExFixture(t)

	code, body := f.call(t, listExApps, "")
	if code != http.StatusOK {
		t.Fatalf("codice %d: %s", code, body)
	}
	assertNoSecrets(t, body)

	var resp exAppsListResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatal(err)
	}

	if resp.OrphanKeys != 1 {
		t.Errorf("chiavi senza app: %d, attese 1", resp.OrphanKeys)
	}
	if len(resp.Apps) != 2 || resp.Apps[0].Name != "Alfa" || resp.Apps[1].Name != "Bot Telegram" {
		t.Fatalf("app (in ordine di nome): %+v", resp.Apps)
	}

	a := resp.Apps[1]
	if a.Keys != 2 || !reflect.DeepEqual(a.Permissions, []string{"CHECK_USER_EXISTENCE", "EXPORT_STAMPS"}) {
		t.Errorf("chiavi di appA: %d %v", a.Keys, a.Permissions)
	}
	if a.Grants != 2 {
		t.Errorf("soci con consenso: %d, attesi 2", a.Grants)
	}
	// la pending scaduta ma non chiusa conta come expired
	wantA := map[string]int{"pending": 1, "approved": 1, "consumed": 1, "denied": 1, "expired": 3}
	if !reflect.DeepEqual(a.Requests, wantA) {
		t.Errorf("richieste di appA: %v, attese %v", a.Requests, wantA)
	}

	b := resp.Apps[0]
	if b.Keys != 1 || b.Grants != 0 || !reflect.DeepEqual(b.Requests, map[string]int{"pending": 1}) {
		t.Errorf("appB: %+v", b)
	}

	// coda: solo le aperte, dalla piu` vicina a scadere
	var ids []string
	for _, q := range resp.Queue {
		ids = append(ids, q.ID)
	}
	want := []string{f.req["approved"], f.req["pending"], f.req["b-pending"]}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("coda %v, attesa %v", ids, want)
	}
	q := resp.Queue[1]
	if q.App.Name != "Bot Telegram" || q.User.Name != "Mario Rossi" || q.State != "pending" || q.ExpiresIn != 8*60 {
		t.Errorf("riga della coda: %+v", q)
	}
	if q.Callback != "https://partner.example/cb/x" {
		t.Errorf("callback: %q", q.Callback)
	}
}

func TestGetExApp(t *testing.T) {
	f := newExFixture(t)

	code, body := f.call(t, getExApp, f.appA.Id)
	if code != http.StatusOK {
		t.Fatalf("codice %d: %s", code, body)
	}
	assertNoSecrets(t, body)

	var resp exAppDetailResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatal(err)
	}

	if resp.App.Name != "Bot Telegram" || resp.App.Description != "Il bot" {
		t.Errorf("app: %+v", resp.App)
	}

	masked := map[string]bool{}
	for _, k := range resp.Keys {
		masked[k.Masked] = true
		if len(k.Permissions) != 1 {
			t.Errorf("permessi della chiave %s: %v", k.ID, k.Permissions)
		}
	}
	if !masked["sk_…c0de"] || !masked["sk_…beef"] || len(resp.Keys) != 2 {
		t.Errorf("chiavi mascherate: %+v", resp.Keys)
	}

	if resp.GrantsTotal != 2 || len(resp.Grants) != 2 {
		t.Errorf("consensi: %d / %d", len(resp.Grants), resp.GrantsTotal)
	}
	for _, g := range resp.Grants {
		if g.User.Name == "" || g.User.ID == "" {
			t.Errorf("consenso senza socio: %+v", g)
		}
	}

	if resp.RequestsTotal != 7 || len(resp.Requests) != 7 {
		t.Fatalf("richieste: %d / %d", len(resp.Requests), resp.RequestsTotal)
	}
	byID := map[string]exRequestView{}
	for _, r := range resp.Requests {
		byID[r.ID] = r
	}

	cases := []struct {
		name, state string
		unclosed    bool
		kinds       []string
	}{
		{"pending", "pending", false, []string{"created", "expires"}},
		{"approved", "approved", false, []string{"created", "approved", "expires"}},
		{"consumed", "consumed", false, []string{"created", "approved", "consumed"}},
		{"denied", "denied", false, []string{"created", "denied"}},
		{"superseded", "expired", false, []string{"created", "superseded"}},
		{"expired", "expired", false, []string{"created", "expired"}},
		{"lazy", "expired", true, []string{"created", "expired"}},
	}
	for _, c := range cases {
		r, ok := byID[f.req[c.name]]
		if !ok {
			t.Errorf("%s: richiesta mancante", c.name)
			continue
		}
		var kinds []string
		for _, h := range r.History {
			kinds = append(kinds, h.Kind)
		}
		if r.State != c.state || r.Unclosed != c.unclosed || !reflect.DeepEqual(kinds, c.kinds) {
			t.Errorf("%s: stato %s unclosed %v storico %v; attesi %s %v %v",
				c.name, r.State, r.Unclosed, kinds, c.state, c.unclosed, c.kinds)
		}
	}

	// la vista non chiude niente: la pending scaduta resta pending nel DB
	lazy, err := f.app.FindRecordById("ex_export_requests", f.req["lazy"])
	if err != nil || lazy.GetString("status") != "pending" {
		t.Errorf("la vista ha modificato la richiesta: %v %v", lazy, err)
	}
}

func TestGetExAppNotFound(t *testing.T) {
	f := newExFixture(t)
	if code, _ := f.call(t, getExApp, "inesistente0000"); code != http.StatusNotFound {
		t.Errorf("codice %d, atteso 404", code)
	}
}

func TestMaskKey(t *testing.T) {
	cases := map[string]string{
		"":                  "",
		exKeyAStamps:        "sk_…c0de",
		"  " + exKeyACheck:  "sk_…beef",
		"sk_corta":          "sk_…",
		"altro-formato-123": "…",
	}
	for in, want := range cases {
		if got := maskKey(in); got != want {
			t.Errorf("maskKey(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestCallbackWithoutQuery(t *testing.T) {
	cases := map[string]string{
		"https://p.example/cb?token=x#y": "https://p.example/cb",
		"http://p.example:8080":          "http://p.example:8080",
		"":                               "",
		"non un url":                     "",
	}
	for in, want := range cases {
		if got := callbackWithoutQuery(in); got != want {
			t.Errorf("callbackWithoutQuery(%q) = %q, atteso %q", in, got, want)
		}
	}
}
