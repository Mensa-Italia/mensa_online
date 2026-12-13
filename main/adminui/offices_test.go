package adminui

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	_ "mensadb/migrations"
	"mensadb/tools/leaderboard"
	"mensadb/tools/memberchanges"
	"mensadb/tools/officestats"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Con Go 1.27 serve GOEXPERIMENT=nojsonv2 (vedi migrations).

const (
	officePU = "lopuglia0000001"
	officeLA = "lolazio00000001"
	officeL2 = "lolazio20000002" // seconda sede del Lazio: avviso di chiave doppia
)

func officeDtOf(t time.Time) string {
	d, _ := types.ParseDateTime(t)
	return d.String()
}

// officeTestApp: DB vero con tutte le migrazioni e due sezioni, Puglia
// (accorpata con la Basilicata) e Lazio, piu` una seconda sede del Lazio.
// Le date sono relative ad adesso, come le leggono gli endpoint. Ritorna
// l'app e i token di un superuser e di un socio qualunque; segreti e
// tokenKey fissi, cosi` i token valgono per ogni app della factory.
func officeTestApp(t testing.TB) (*tests.TestApp, string, string) {
	t.Helper()
	app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	save := func(collection, id string, values map[string]any) *core.Record {
		t.Helper()
		c, err := app.FindCollectionByNameOrId(collection)
		if err != nil {
			t.Fatal(err)
		}
		r := core.NewRecord(c)
		if id != "" {
			r.Id = id
		}
		for k, v := range values {
			r.Set(k, v)
		}
		if err := app.SaveNoValidate(r); err != nil {
			t.Fatalf("%s/%s: %v", collection, id, err)
		}
		return r
	}

	save("local_offices", officePU, map[string]any{"name": "Puglia", "region": "Basilicata e Puglia", "region_key": "Puglia", "slug": "puglia", "bio": "La sezione pugliese"})
	save("local_offices", officeLA, map[string]any{"name": "Lazio", "region": "Lazio", "region_key": "Lazio", "slug": "lazio"})
	save("local_offices", officeL2, map[string]any{"name": "Lazio bis", "region": "Lazio", "region_key": "Lazio", "slug": "lazio-bis"})

	save("members_registry", "4001", map[string]any{"name": "Anna Segretaria", "area": "Basilicata", "is_active": true, "alias_mail": "anna@mensa.it", "original_mail": "privata@example.com"})
	save("members_registry", "4002", map[string]any{"name": "Bruno Uscito", "area": "Puglia", "is_active": false})
	save("members_registry", "4005", map[string]any{"name": "Carla Assistente", "area": "Puglia", "is_active": true})
	save("members_registry", "4006", map[string]any{"name": "Dario Nuovo", "area": "Puglia", "is_active": true})
	save("members_registry", "5001", map[string]any{"name": "Elena Laziale", "area": "Lazio", "is_active": true})

	// Puglia: segretaria con l'app, un co-segretario non piu` attivo; Lazio:
	// solo un co-segretario, nessun segretario.
	save("local_offices_admins", "", map[string]any{"local_office": officePU, "user": "4001", "is_the_officer": true})
	save("local_offices_admins", "", map[string]any{"local_office": officePU, "user": "4002", "is_the_officer": false})
	save("local_offices_admins", "", map[string]any{"local_office": officeLA, "user": "5001", "is_the_officer": false})
	save("local_offices_test_assistants", "", map[string]any{"local_office": officePU, "user": "4005"})

	sec := save("local_offices_links", "", map[string]any{"local_office": officePU, "kind": "section", "title": "Social", "sort_order": 1, "active": true})
	save("local_offices_links", "", map[string]any{"local_office": officePU, "kind": "link", "title": "Instagram", "url": "https://instagram.com/x", "parent": sec.Id, "sort_order": 2, "active": true})
	save("local_offices_links", "", map[string]any{"local_office": officePU, "kind": "link", "title": "Vecchio", "url": "https://example.com", "sort_order": 3, "active": false})

	save("local_offices_test_dates", "tdfuture0000001", map[string]any{"local_office": officePU, "date": officeDtOf(now.AddDate(0, 0, 20)), "location": "Bari", "max_participants": 12, "assistants": []string{"4005", "9999"}})
	save("local_offices_test_dates", "tdfuture0000002", map[string]any{"local_office": officePU, "date": officeDtOf(now.AddDate(0, 0, 5)), "location": "Lecce"})
	save("local_offices_test_dates", "tdpast000000001", map[string]any{"local_office": officePU, "date": officeDtOf(now.AddDate(0, 0, -30)), "location": "Matera"})
	save("local_offices_test_dates", "tdold0000000001", map[string]any{"local_office": officePU, "date": officeDtOf(now.AddDate(-2, 0, 0)), "location": "Foggia"})

	save("local_offices_welcomes_new_members", "", map[string]any{"local_office": officePU, "subject": "Benvenuto!", "plain_text": "Ciao", "html_text": "<p>Ciao</p>", "region": "Basilicata e Puglia"})

	record := func(member, name, kind, key string, d time.Time) {
		t.Helper()
		if err := memberchanges.Record(app, []memberchanges.Change{{Member: member, Name: name, Kind: kind, RegionKey: key}}, d); err != nil {
			t.Fatal(err)
		}
	}
	record("4006", "Dario Nuovo", memberchanges.Joined, "Puglia", now.AddDate(0, 0, -2))
	record("4002", "Bruno Uscito", memberchanges.Left, "Puglia", now.AddDate(0, 0, -10))
	record("4009", "Vecchio Movimento", memberchanges.Joined, "Puglia", now.AddDate(0, 0, -200))

	save("positions", "posbasilicata01", map[string]any{"state": "Basilicata", "name": "Matera centro"})
	save("positions", "poslazio0000001", map[string]any{"state": "Lazio"})
	save("events", "evown0000000001", map[string]any{"name": "Cena della sezione", "owner": "4001", "local_office": officePU, "when_start": officeDtOf(now.AddDate(0, 0, 3))})
	save("events", "evregion0000001", map[string]any{"name": "Gita a Matera", "owner": "4001", "position": "posbasilicata01", "when_start": officeDtOf(now.AddDate(0, 0, -10))})
	save("events", "evlazio00000001", map[string]any{"name": "Roma", "owner": "5001", "position": "poslazio0000001", "when_start": officeDtOf(now.AddDate(0, 0, -5))})
	save("events", "evold0000000001", map[string]any{"name": "Vecchio", "owner": "4001", "local_office": officePU, "when_start": officeDtOf(now.AddDate(-1, 0, 0))})
	save("stamp", "stmatera0000001", map[string]any{"description": "Gita a Matera", "event": "evregion0000001"})
	save("stamp_users", "", map[string]any{"stamp": "stmatera0000001", "user": "4005"})
	save("stamp_users", "", map[string]any{"stamp": "stmatera0000001", "user": "4006"})

	if err := officestats.Refresh(app); err != nil {
		t.Fatal(err)
	}
	if err := leaderboard.Refresh(app); err != nil {
		t.Fatal(err)
	}

	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	users.AuthToken.Secret = "segreto-dei-token-di-prova-0123456789"
	if err := app.Save(users); err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Id = "4001"
	u.SetEmail("u4001@example.com")
	u.SetPassword("password-di-prova")
	u.Set("username", "user_4001")
	u.Set("name", "Anna Segretaria")
	u.Set("powers", []string{"super"}) // super dell'app, non superuser: /api/admin resta chiuso
	u.SetTokenKey("tokenkey-di-prova-0123456789-4001")
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	userToken, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}

	supers, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		t.Fatal(err)
	}
	supers.AuthToken.Secret = "segreto-dei-superuser-di-prova-0123456789"
	if err := app.Save(supers); err != nil {
		t.Fatal(err)
	}
	su := core.NewRecord(supers)
	su.Id = "superuser000001"
	su.SetEmail("admin@example.com")
	su.SetPassword("password-di-prova")
	su.SetTokenKey("tokenkey-superuser-di-prova-0123456789")
	if err := app.Save(su); err != nil {
		t.Fatal(err)
	}
	superToken, err := su.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return app, superToken, userToken
}

func TestOfficeRoutes(t *testing.T) {
	// Il fixture si prepara una volta sola (le migrazioni sono lente): ogni
	// scenario parte da una copia della sua directory.
	first, superToken, userToken := officeTestApp(t)
	template := first.DataDir()
	if err := first.ResetBootstrapState(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	factory := func(t testing.TB) *tests.TestApp {
		app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: template})
		if err != nil {
			t.Fatal(err)
		}
		return app
	}
	register := func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
		Register(e)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "elenco senza login",
			Method:          http.MethodGet,
			URL:             "/api/admin/offices",
			ExpectedStatus:  http.StatusUnauthorized,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:            "elenco con un super dell'app (non superuser)",
			Method:          http.MethodGet,
			URL:             "/api/admin/offices",
			Headers:         map[string]string{"Authorization": userToken},
			ExpectedStatus:  http.StatusForbidden,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:           "elenco",
			Method:         http.MethodGet,
			URL:            "/api/admin/offices",
			Headers:        map[string]string{"Authorization": superToken},
			ExpectedStatus: http.StatusOK,
			ExpectedContent: []string{
				`"id":"` + officePU + `"`, `"id":"` + officeLA + `"`,
				`"ranking_total":3`, `"stats_season":"`,
				`"name":"Anna Segretaria"`,
			},
			NotExpectedContent: []string{"privata@example.com", `"warnings":null`, `"officers":null`},
		},
		{
			// una sezione senza niente: liste vuote, mai null (la pagina fa .length)
			Name:           "scheda vuota",
			Method:         http.MethodGet,
			URL:            "/api/admin/offices/" + officeL2,
			Headers:        map[string]string{"Authorization": superToken},
			ExpectedStatus: http.StatusOK,
			ExpectedContent: []string{
				`"linktree":[]`, `"admin_list":[]`, `"assistant_list":[]`, `"test_dates":[]`, `"welcomes":[]`,
				`"changes":[]`, `"monthly":[`, `"secretaries":[]`, `"officers":[]`, `"warnings":[`,
			},
			NotExpectedContent: []string{":null"},
		},
		{
			Name:           "scheda",
			Method:         http.MethodGet,
			URL:            "/api/admin/offices/" + officePU,
			Headers:        map[string]string{"Authorization": superToken},
			ExpectedStatus: http.StatusOK,
			ExpectedContent: []string{
				`"bio":"La sezione pugliese"`, `"title":"Instagram"`, `"subject":"Benvenuto!"`,
				`"name":"Gita a Matera"`, `"stamps":2`, `"leaderboard":{`,
			},
			NotExpectedContent: []string{"privata@example.com", "Vecchio Movimento"},
		},
		{
			Name:            "scheda inesistente",
			Method:          http.MethodGet,
			URL:             "/api/admin/offices/nonesiste00000",
			Headers:         map[string]string{"Authorization": superToken},
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:            "ricalcolo statistiche con un super dell'app",
			Method:          http.MethodPost,
			URL:             "/api/admin/offices/refresh-stats",
			Headers:         map[string]string{"Authorization": userToken},
			ExpectedStatus:  http.StatusForbidden,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:            "ricalcolo statistiche",
			Method:          http.MethodPost,
			URL:             "/api/admin/offices/refresh-stats",
			Headers:         map[string]string{"Authorization": superToken},
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"computed_at":"20`, `"took":"`},
		},
	}
	for _, s := range scenarios {
		s.TestAppFactory = factory
		s.BeforeTestFunc = register
		s.Test(t)
	}
}

func TestOfficeList(t *testing.T) {
	app, _, _ := officeTestApp(t)
	defer app.Cleanup()

	resp, err := officeBuildList(app)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Offices) != 3 {
		t.Fatalf("sezioni: %d", len(resp.Offices))
	}
	byID := map[string]officeSummary{}
	for _, o := range resp.Offices {
		byID[o.ID] = o
	}

	pu := byID[officePU]
	// soci attivi della chiave Puglia: 4001 (Basilicata, accorpata), 4005, 4006
	if pu.MembersActive != 3 || pu.MembersNew7d != 1 || pu.MembersLeft30d != 1 {
		t.Errorf("cifre Puglia: %+v", pu)
	}
	if len(pu.Officers) != 1 || pu.Officers[0].ID != "4001" || !pu.Officers[0].HasApp || pu.Officers[0].Email != "anna@mensa.it" {
		t.Errorf("segretari Puglia: %+v", pu.Officers)
	}
	if pu.Admins != 2 || pu.Assistants != 1 || pu.Links != 2 || pu.UpcomingTests != 2 {
		t.Errorf("conteggi Puglia: admin %d assistenti %d link %d test %d", pu.Admins, pu.Assistants, pu.Links, pu.UpcomingTests)
	}
	if pu.LastChangeKind != memberchanges.Joined || pu.LastChange == "" {
		t.Errorf("ultimo movimento Puglia: %q %q", pu.LastChange, pu.LastChangeKind)
	}
	if pu.Ranking == nil || pu.Ranking.Position < 1 {
		t.Errorf("classifica Puglia: %+v", pu.Ranking)
	}
	if !officeHasWarning(pu.Warnings, "Bruno Uscito") || officeHasWarning(pu.Warnings, "Nessun segretario") {
		t.Errorf("avvisi Puglia: %v", pu.Warnings)
	}

	if la := byID[officeLA]; !officeHasWarning(la.Warnings, "Nessun segretario") || officeHasWarning(la.Warnings, "Stessa regione") {
		t.Errorf("avvisi Lazio: %v", la.Warnings)
	}
	// la seconda sede del Lazio perde i movimenti: va detto
	if l2 := byID[officeL2]; !officeHasWarning(l2.Warnings, "Stessa regione di «Lazio»") {
		t.Errorf("avvisi Lazio bis: %v", l2.Warnings)
	}
	if resp.StatsComputedAt == "" || resp.RankingTotal != 3 {
		t.Errorf("computed_at %q, classifica %d", resp.StatsComputedAt, resp.RankingTotal)
	}
}

func TestOfficeDetail(t *testing.T) {
	app, _, _ := officeTestApp(t)
	defer app.Cleanup()
	now := time.Now()

	d, err := officeBuildDetail(app, officePU, now)
	if err != nil {
		t.Fatal(err)
	}

	if len(d.AdminList) != 2 || !d.AdminList[0].IsOfficer || d.AdminList[1].IsActive {
		t.Errorf("admin: %+v", d.AdminList)
	}
	if len(d.AssistantList) != 1 || d.AssistantList[0].Name != "Carla Assistente" {
		t.Errorf("assistenti: %+v", d.AssistantList)
	}
	if len(d.Linktree) != 3 || d.Linktree[0].Kind != "section" || d.Linktree[1].Parent != d.Linktree[0].ID || d.Linktree[2].Active {
		t.Errorf("link: %+v", d.Linktree)
	}

	// future dalla piu` vicina, poi le passate dell'ultimo anno; Foggia (2
	// anni fa) fuori
	var places []string
	for _, td := range d.TestDates {
		places = append(places, td.Location)
	}
	if strings.Join(places, ",") != "Lecce,Bari,Matera" {
		t.Errorf("date dei test: %v", places)
	}
	bari := d.TestDates[1]
	if len(bari.Assistants) != 2 || bari.Assistants[0].Name != "Carla Assistente" || bari.Assistants[1].InRegistry {
		t.Errorf("assistenti del test di Bari: %+v", bari.Assistants)
	}

	if len(d.Welcomes) != 1 || !d.Welcomes[0].HasHTML || d.Welcomes[0].PlainText != "Ciao" {
		t.Errorf("accoglienza: %+v", d.Welcomes)
	}

	// movimenti degli ultimi 90 giorni, dal piu` recente
	if len(d.Changes) != 2 || d.Changes[0].Member != "4006" || d.Changes[0].Kind != memberchanges.Joined ||
		d.Changes[1].Kind != memberchanges.Left || d.Changes[1].IsActive {
		t.Errorf("movimenti: %+v", d.Changes)
	}

	// eventi: della sezione e in regione per indirizzo (Basilicata accorpata),
	// non quelli del Lazio ne` quelli piu` vecchi di 180 giorni
	var events []string
	for _, e := range d.Events {
		events = append(events, e.ID)
	}
	if strings.Join(events, ",") != "evown0000000001,evregion0000001" {
		t.Errorf("eventi: %v", events)
	}
	if !d.Events[0].Own || d.Events[1].Own || d.Events[1].Stamps != 2 || d.Events[1].Place != "Matera centro" || d.Events[0].OwnerName != "Anna Segretaria" {
		t.Errorf("dettagli eventi: %+v", d.Events)
	}

	if d.Stats == nil || d.Stats.MembersActive != 3 || d.Stats.EventsUpcoming != 1 {
		t.Errorf("statistiche: %+v", d.Stats)
	}
	if len(d.Monthly) == 0 {
		t.Error("statistiche mensili vuote")
	}
	if d.Leaderboard == nil || d.Leaderboard.Total != 3 || d.Leaderboard.MembersActive != 3 {
		t.Errorf("classifica: %+v", d.Leaderboard)
	}
	if len(d.Neighbours) != 3 {
		t.Errorf("vicini in classifica: %+v", d.Neighbours)
	}

	if d, err := officeBuildDetail(app, "nonesiste00000", now); d != nil || err != nil {
		t.Errorf("sezione inesistente: %v, %v", d, err)
	}
}

func officeHasWarning(warnings []string, sub string) bool {
	for _, w := range warnings {
		if strings.Contains(w, sub) {
			return true
		}
	}
	return false
}
