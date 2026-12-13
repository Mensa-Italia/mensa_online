package adminui

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"mensadb/main/crons"
	_ "mensadb/migrations"
	"mensadb/tools/rollover"
	"mensadb/tools/search"
	"mensadb/tools/season"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/types"
)

// DB PocketBase vero, con lo schema di produzione (migrazioni incluse) e un
// indice Bleve vuoto in una cartella temporanea.
func sysTestApp(t testing.TB) *tests.TestApp {
	t.Helper()
	app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// l'app di test spegne i log (MaxDays 0): qui servono, come in
	// produzione
	app.Settings().Logs.MaxDays = 5
	return app
}

// sysWithSearchIndex apre un indice vuoto per la durata del test: search e`
// un singleton di pacchetto.
func sysWithSearchIndex(t *testing.T) {
	t.Helper()
	if err := search.Init(filepath.Join(t.TempDir(), "search_index")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = search.Shutdown() })
}

// sysAddLog scrive una riga di _logs come farebbe app.Logger().
func sysAddLog(t *testing.T, app core.App, at time.Time, level int, msg string, data map[string]any) {
	t.Helper()
	l := &core.Log{Message: msg, Level: level, Data: data}
	l.Id = core.GenerateDefaultRandomId()
	l.MarkAsNew()
	l.Created, _ = types.ParseDateTime(at)
	if err := app.AuxSave(l); err != nil {
		t.Fatal(err)
	}
}

func sysSetConfig(t *testing.T, app core.App, key, value string) {
	t.Helper()
	c, err := app.FindCollectionByNameOrId("configs")
	if err != nil {
		t.Fatal(err)
	}
	r, err := app.FindFirstRecordByData(c.Id, "key", key)
	if err != nil {
		r = core.NewRecord(c)
		r.Set("key", key)
	}
	r.Set("value", value)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
}

func sysFindComp(t *testing.T, resp systemResponse, key string) *sysComponent {
	t.Helper()
	for _, g := range resp.Groups {
		for _, c := range g.Components {
			if c.Key == key {
				return c
			}
		}
	}
	t.Fatalf("componente %q assente", key)
	return nil
}

func TestSysNextRuns(t *testing.T) {
	from := time.Date(2026, 12, 13, 1, 0, 0, 0, time.UTC)
	cases := []struct {
		expr string
		want string
	}{
		{"30 0,3,6,9,12,15,18,21 * * *", "2026-12-13 03:30"},
		{"0 6-20 * * *", "2026-12-13 06:00"},
		{"55 * * * *", "2026-12-13 01:55"},
		{"0 3 1 * *", "2027-01-01 03:00"},
		{"*/10 * * * *", "2026-12-13 01:10"},
	}
	for _, c := range cases {
		runs, err := sysNextRuns(c.expr, from, 1)
		if err != nil || len(runs) != 1 {
			t.Fatalf("%s: %v %v", c.expr, runs, err)
		}
		if got := runs[0].Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%s: prossima %s, attesa %s", c.expr, got, c.want)
		}
	}
	if runs, _ := sysNextRuns("0 0 31 2 *", from, 1); len(runs) != 0 {
		t.Errorf("il 31 febbraio non deve arrivare mai: %v", runs)
	}

	periods := map[string]time.Duration{
		"0 6-20 * * *":                 10 * time.Hour,
		"*/15 * * * *":                 15 * time.Minute,
		"30 0,3,6,9,12,15,18,21 * * *": 3 * time.Hour,
		"0 0 31 2 *":                   0,
	}
	for expr, want := range periods {
		if got := sysCronPeriod(expr, from); got != want {
			t.Errorf("ciclo di %s: %s, atteso %s", expr, got, want)
		}
	}
}

// Il catalogo e i cron veri devono coincidere: ogni CronID del catalogo
// esiste in crontasks.go e ogni cron dell'app ha la sua scheda.
func TestSysCatalogMatchesCrons(t *testing.T) {
	app := sysTestApp(t)
	defer app.Cleanup()
	crons.CronTasks(app)

	resp := sysCollect(app, time.Now())
	for _, g := range resp.Groups {
		for _, c := range g.Components {
			if strings.Contains(c.Reason, "non è registrato") {
				t.Errorf("%s: %s", c.Key, c.Reason)
			}
			if g.Key == "othercrons" && !strings.HasPrefix(c.CronID, "__pb") {
				t.Errorf("cron %q senza scheda nel catalogo", c.CronID)
			}
		}
	}
}

func TestSysStatusFromLogs(t *testing.T) {
	app := sysTestApp(t)
	defer app.Cleanup()
	sysWithSearchIndex(t)

	now := time.Now().UTC()
	for id, expr := range map[string]string{
		sysCronDocuments:     "0 6-20 * * *",
		sysCronSearchRec:     "0 4 * * *",
		sysCronLeaderboard:   "*/15 * * * *",
		sysCronLbSnapshot:    "55 * * * *",
		sysCronBirthday:      "0 9 * * *",
		sysCronSnapshot:      "0 0 * * *",
		sysCronAddons:        "1 3 * * *",
		sysCronExportCleanup: "*/10 * * * *",
		"Un cron nuovo":      "0 12 * * *",
	} {
		app.Cron().MustAdd(id, expr, func() {})
	}

	// log puliti, poi il piu` vecchio per primo: la copertura si misura
	// dalla prima riga per rowid
	if _, err := app.AuxDB().NewQuery("DELETE FROM _logs").Execute(); err != nil {
		t.Fatal(err)
	}
	sysAddLog(t, app, now.Add(-4*24*time.Hour), sysLevelInfo, "avvio", nil)

	// documenti: esito di un'ora fa -> verde
	sysAddLog(t, app, now.Add(-time.Hour), sysLevelInfo, "[CRON] Found 0 new documents from Area32, saved 0", nil)
	// riconciliazione: OK e mismatch nello stesso giro, tre giorni fa ->
	// giallo per vecchiaia (soglia due giorni)
	sysAddLog(t, app, now.Add(-72*time.Hour), sysLevelWarn, "[CRON] Search index mismatch for events (event)", nil)
	sysAddLog(t, app, now.Add(-72*time.Hour+time.Second), sysLevelInfo, "[CRON] Search index reconciliation OK for sigs (sig)", nil)
	// classifiche: esito di 5 minuti fa ma errore dopo -> rosso
	sysAddLog(t, app, now.Add(-5*time.Minute), sysLevelInfo, "[leaderboard] classifiche ricalcolate", nil)
	sysAddLog(t, app, now.Add(-time.Minute), sysLevelError, "[CRON] leaderboard refresh", map[string]any{"err": "database is locked"})
	// snapshot classifica: 30 ore fa, ciclo forzato a un giorno -> verde
	sysAddLog(t, app, now.Add(-30*time.Hour), sysLevelInfo, "[leaderboard] snapshot salvato", nil)
	// snapshot del registro: solo errori, uno di ieri -> rosso
	sysAddLog(t, app, now.Add(-20*time.Hour), sysLevelError, "upload snapshot members_registry", map[string]any{"error": "s3 down"})
	// pulizia export (scrive solo quando fa qualcosa): un errore di due ore
	// fa, oltre due cicli, non resta rosso
	sysAddLog(t, app, now.Add(-2*time.Hour), sysLevelError, "[CRON] cleanup export requests", map[string]any{"err": "x"})
	// addons: ultimo avvio 3 giorni fa -> giallo (cron fermo)
	sysAddLog(t, app, now.Add(-72*time.Hour), sysLevelInfo, "Starting to update addons data.", nil)
	// medaglie: nessun esito in 4 giorni con il cron registrato -> giallo
	// (il cron delle medaglie e` lo stesso delle classifiche)

	// due eventi omonimi e un timbro libero con quel nome -> ambiguo
	events, err := app.FindCollectionByNameOrId("events")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		ev := core.NewRecord(events)
		ev.Set("name", "Cena di Natale")
		ev.Set("when_start", now.Add(time.Duration(i)*24*time.Hour))
		if err := app.SaveNoValidate(ev); err != nil {
			t.Fatal(err)
		}
	}
	stampCol, err := app.FindCollectionByNameOrId("stamp")
	if err != nil {
		t.Fatal(err)
	}
	st := core.NewRecord(stampCol)
	st.Set("description", "Cena di Natale")
	if err := app.SaveNoValidate(st); err != nil {
		t.Fatal(err)
	}

	// stagione salvata indietro -> rosso
	sysSetConfig(t, app, rollover.ConfigKey, strconv.Itoa(season.Current(now)-1))

	resp := sysCollect(app, now)
	if len(resp.Problems) > 0 {
		t.Logf("letture non riuscite: %v", resp.Problems)
	}

	want := map[string]string{
		"documents":     sysStOK,
		"searchrec":     sysStWarn,
		"leaderboard":   sysStError,
		"lbsnapshot":    sysStOK,
		"snapshot":      sysStError,
		"addons":        sysStWarn,
		"exportcleanup": sysStUnknown,
		"medals":        sysStWarn,
		"birthday":      sysStOff,
		"stampevent":    sysStWarn,
		"season":        sysStError,
		"searchindex":   sysStWarn, // due eventi in DB, zero nell'indice
		"logs":          sysStOK,
		"zitadel":       sysStWarn, // cron non registrato in questo test
	}
	for key, status := range want {
		c := sysFindComp(t, resp, key)
		if c.Status != status {
			t.Errorf("%s: stato %q (%s), atteso %q", key, c.Status, c.Reason, status)
		}
	}

	lb := sysFindComp(t, resp, "leaderboard")
	if lb.LastError == nil || lb.LastError.Error != "database is locked" {
		t.Errorf("ultimo errore delle classifiche: %+v", lb.LastError)
	}
	if lb.NextRun == "" || lb.Schedule != "*/15 * * * *" {
		t.Errorf("pianificazione delle classifiche: %q %q", lb.Schedule, lb.NextRun)
	}
	if !strings.Contains(lb.LogsFilter, `message ~ "[CRON] leaderboard refresh"`) {
		t.Errorf("filtro dei log: %s", lb.LogsFilter)
	}

	other := sysFindComp(t, resp, "cron:Un cron nuovo")
	if other.Status != sysStUnknown {
		t.Errorf("cron fuori catalogo: %q", other.Status)
	}

	if resp.Summary[sysStError] < 3 {
		t.Errorf("riepilogo: %v", resp.Summary)
	}

	// copertura dei log: quattro giorni, non la retention teorica
	if resp.Logs.WindowHours < 95 || resp.Logs.WindowHours > 97 {
		t.Errorf("copertura dei log: %.1f ore", resp.Logs.WindowHours)
	}
}

// Con log troppo recenti per due cicli lo stato e` "non si puo` dire",
// non giallo.
func TestSysStatusShortLogWindow(t *testing.T) {
	app := sysTestApp(t)
	defer app.Cleanup()
	sysWithSearchIndex(t)
	app.Cron().MustAdd(sysCronSearchRec, "0 4 * * *", func() {})
	if _, err := app.AuxDB().NewQuery("DELETE FROM _logs").Execute(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sysAddLog(t, app, now.Add(-time.Hour), sysLevelInfo, "avvio", nil)

	c := sysFindComp(t, sysCollect(app, now), "searchrec")
	if c.Status != sysStUnknown {
		t.Errorf("stato %q (%s), atteso unknown", c.Status, c.Reason)
	}
}

func TestSysEndpoint(t *testing.T) {
	factory := func(t testing.TB) *tests.TestApp {
		return sysTestApp(t)
	}
	register := func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
		Register(e)
	}
	superuserToken := func(t testing.TB, app *tests.TestApp) string {
		su := core.NewRecord(sysMustCollection(t, app, core.CollectionNameSuperusers))
		su.SetEmail("admin@example.com")
		su.SetPassword("Password12345")
		if err := app.Save(su); err != nil {
			t.Fatal(err)
		}
		token, err := su.NewAuthToken()
		if err != nil {
			t.Fatal(err)
		}
		return token
	}

	(&tests.ApiScenario{
		Name:            "senza autenticazione",
		Method:          http.MethodGet,
		URL:             "/api/admin/system",
		TestAppFactory:  factory,
		BeforeTestFunc:  register,
		ExpectedStatus:  http.StatusUnauthorized,
		ExpectedContent: []string{`"data":{}`},
	}).Test(t)

	// gli header si leggono dopo la factory: il token lo mette lei nella
	// stessa mappa
	headers := map[string]string{}
	(&tests.ApiScenario{
		Name:   "superuser",
		Method: http.MethodGet,
		URL:    "/api/admin/system",
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := factory(t)
			headers["Authorization"] = superuserToken(t, app)
			return app
		},
		BeforeTestFunc:  register,
		Headers:         headers,
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"groups":`, `"services":`, `"build":`, `"pocketbase":`},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			var body systemResponse
			if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body.Groups) == 0 || len(body.Services) == 0 {
				t.Errorf("risposta vuota: %+v", body)
			}
		},
	}).Test(t)
}

func sysMustCollection(t testing.TB, app core.App, name string) *core.Collection {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(name)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSysHostOfAndStripeMode(t *testing.T) {
	if got := sysHostOf("https://user:secret@bucket.s3.example.com:9000/path?token=abc"); got != "bucket.s3.example.com" {
		t.Errorf("hostOf: %q", got)
	}
	if got := sysHostOf("zitadel.example.com"); got != "zitadel.example.com" {
		t.Errorf("hostOf host nudo: %q", got)
	}
	if got := sysStripeMode("sk_live_supersegreto"); got != "live" {
		t.Errorf("stripeMode: %q", got)
	}
	if got := sysStripeMode("chiave_strana"); strings.Contains(got, "chiave") {
		t.Errorf("stripeMode non deve ripetere la chiave: %q", got)
	}
}
