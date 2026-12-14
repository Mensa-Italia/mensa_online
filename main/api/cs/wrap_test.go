package cs

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	_ "mensadb/migrations"
	"mensadb/tools/recap"
	"mensadb/tools/wrap"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

// Id fissi: ogni scenario ricostruisce l'app, e le URL si scrivono prima.
const (
	wrapOpen    = "wrapaperto0001x" // finestra aperta adesso
	wrapClosed  = "wrapchiuso0001x" // finestra gia' finita
	wrapPreview = "wrapprova00001x" // senza date, 4001 tra i preview_users
	wrapStamp   = "timbrowrap0001x"
)

// wrapTestNow e' l'adesso dei dati di prova e, di norma, delle rotte.
var wrapTestNow = time.Date(2027, 1, 10, 10, 0, 0, 0, time.UTC)

// wrapTestPage usa tutte le maniglie.
const wrapTestPage = `<!DOCTYPE html><title>{{wrap:title}} {{wrap:year}}</title>` +
	`<script src="{{wrap:asset.recap.js}}"></script>` +
	`<script type="application/json" id="d">{{wrap:data}}</script>` +
	`<script type="application/json" id="i">{{wrap:images}}</script>` +
	`<p>{{wrap:data.member.name}}</p><p>{{wrap:id}}</p>`

// La cartella dati seminata una volta sola (migrazioni comprese, la parte
// lenta): ogni app di prova ne e' una copia (tests.NewTestAppWithConfig
// clona DataDir), con gli stessi nomi dei file salvati.
var (
	wrapSeedOnce   sync.Once
	wrapSeedDir    string
	wrapSeedTokens map[string]string
)

func TestMain(m *testing.M) {
	code := m.Run()
	if wrapSeedDir != "" {
		_ = os.RemoveAll(wrapSeedDir)
	}
	os.Exit(code)
}

// newWrapApp da' un'app con le migrazioni, i soci 4001 (di prova) e 4002,
// un timbro con immagine e tre wrap: aperto (2026), chiuso (2025) e una
// bozza del 2027 senza date visibile a 4001. Ritorna l'app e i token.
func newWrapApp(t testing.TB) (*tests.TestApp, map[string]string) {
	t.Helper()
	wrapSeedOnce.Do(func() {
		dir, err := os.MkdirTemp("", "wrap-cs-test-")
		if err != nil {
			t.Fatal(err)
		}
		base := core.NewBaseApp(core.BaseAppConfig{DataDir: dir})
		if err := base.Bootstrap(); err != nil {
			t.Fatal(err)
		}
		if err := base.RunAllMigrations(); err != nil {
			t.Fatal(err)
		}
		tokens := seedWrapApp(t, base)
		if err := base.ResetBootstrapState(); err != nil {
			t.Fatal(err)
		}
		wrapSeedDir, wrapSeedTokens = dir, tokens
	})
	if wrapSeedDir == "" {
		t.Fatal("semina dei dati di prova non riuscita")
	}
	app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: wrapSeedDir})
	if err != nil {
		t.Fatal(err)
	}
	return app, wrapSeedTokens
}

func seedWrapApp(t testing.TB, app core.App) map[string]string {
	t.Helper()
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
		if err := app.Save(r); err != nil {
			t.Fatalf("%s/%s: %v", collection, id, err)
		}
		return r
	}
	save("members_registry", "4001", map[string]any{"name": "Anna <Prova>", "area": "Lazio", "is_active": true})
	save("members_registry", "4002", map[string]any{"name": "Socio Qualunque", "area": "Lazio", "is_active": true})

	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	users.AuthToken.Secret = "segreto-dei-token-di-prova-0123456789"
	if err := app.Save(users); err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	for _, id := range []string{"4001", "4002"} {
		r := core.NewRecord(users)
		r.Id = id
		r.SetEmail("u" + id + "@example.com")
		r.SetPassword("password-di-prova")
		r.Set("username", "user_"+id)
		r.Set("name", "Utente "+id)
		r.SetTokenKey("tokenkey-di-prova-0123456789-" + id)
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
		token, err := r.NewAuthToken()
		if err != nil {
			t.Fatal(err)
		}
		tokens[id] = token
	}

	img, _ := filesystem.NewFileFromBytes([]byte("immagine-del-timbro"), "timbro.png")
	save("stamp", wrapStamp, map[string]any{"description": "Timbro", "image": img})

	asset, _ := filesystem.NewFileFromBytes([]byte("console.log('motore')"), "recap.js")
	css, _ := filesystem.NewFileFromBytes([]byte("body{}"), "player.css")
	base := map[string]any{"html": wrapTestPage, "assets": []*filesystem.File{asset, css}}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	save(wrap.Table, wrapOpen, with(map[string]any{"year": 2026, "title": "Il tuo 2026 in Mensa",
		"start": wrapTestNow.AddDate(0, 0, -4), "end": wrapTestNow.AddDate(0, 1, 0)}))
	save(wrap.Table, wrapClosed, with(map[string]any{"year": 2025, "title": "Vecchio",
		"start": wrapTestNow.AddDate(-1, 0, 0), "end": wrapTestNow.AddDate(0, -10, 0)}))
	save(wrap.Table, wrapPreview, with(map[string]any{"year": 2027, "title": "Bozza", "preview_users": []string{"4001"}}))
	return tokens
}

// runWrapScenarios fa girare gli scenari, ciascuno su un'app nuova, con
// l'orologio delle rotte fermo a now.
func runWrapScenarios(t *testing.T, now time.Time, scenarios []tests.ApiScenario) {
	t.Helper()
	prevNow := wrapNow
	wrapNow = func() time.Time { return now }
	t.Cleanup(func() { wrapNow = prevNow })

	factory := func(t testing.TB) *tests.TestApp {
		app, _ := newWrapApp(t)
		return app
	}
	for _, s := range scenarios {
		s.TestAppFactory = factory
		s.BeforeTestFunc = func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
			loadWrap(e.Router.Group("/api/cs"))
		}
		s.Test(t)
	}
}

func TestWrapCurrent(t *testing.T) {
	first, tokens := newWrapApp(t)
	first.Cleanup()
	runWrapScenarios(t, wrapTestNow, []tests.ApiScenario{
		{
			Name:            "senza login",
			Method:          http.MethodGet,
			URL:             "/api/cs/wrap",
			ExpectedStatus:  http.StatusUnauthorized,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:           "socio qualunque: il wrap aperto",
			Method:         http.MethodGet,
			URL:            "/api/cs/wrap",
			Headers:        map[string]string{"Authorization": tokens["4002"]},
			ExpectedStatus: http.StatusOK,
			ExpectedContent: []string{
				`"available":true`, `"id":"` + wrapOpen + `"`, `"year":2026`, `"title":"Il tuo 2026 in Mensa"`,
				`"start":"2027-01-06T10:00:00Z"`, `"end":"2027-02-10T10:00:00Z"`,
			},
		},
		{
			Name:            "socio di prova: la bozza del 2027, piu' recente",
			Method:          http.MethodGet,
			URL:             "/api/cs/wrap",
			Headers:         map[string]string{"Authorization": tokens["4001"]},
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"available":true`, `"id":"` + wrapPreview + `"`, `"year":2027`, `"start":""`},
		},
	})

	// fuori da ogni finestra: niente
	runWrapScenarios(t, wrapTestNow.AddDate(0, 2, 0), []tests.ApiScenario{{
		Name:               "fuori dalla finestra",
		Method:             http.MethodGet,
		URL:                "/api/cs/wrap",
		Headers:            map[string]string{"Authorization": tokens["4002"]},
		ExpectedStatus:     http.StatusOK,
		ExpectedContent:    []string{`{"available":false}`},
		NotExpectedContent: []string{`"wrap"`},
	}})
}

func TestWrapHTML(t *testing.T) {
	first, tokens := newWrapApp(t)
	first.Cleanup()
	htmlURL := func(id string) string { return "/api/cs/wrap/" + id + "/html" }
	runWrapScenarios(t, wrapTestNow, []tests.ApiScenario{
		{
			Name:            "senza login",
			Method:          http.MethodGet,
			URL:             htmlURL(wrapOpen),
			ExpectedStatus:  http.StatusUnauthorized,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:            "finestra chiusa",
			Method:          http.MethodGet,
			URL:             htmlURL(wrapClosed),
			Headers:         map[string]string{"Authorization": tokens["4002"]},
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
			// una pagina negata non e` un'apertura
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if opens, _ := app.FindAllRecords(wrap.OpensTable); len(opens) != 0 {
					t.Errorf("aperture dopo un 404: %d", len(opens))
				}
			},
		},
		{
			Name:            "bozza di un altro",
			Method:          http.MethodGet,
			URL:             htmlURL(wrapPreview),
			Headers:         map[string]string{"Authorization": tokens["4002"]},
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:            "id inesistente",
			Method:          http.MethodGet,
			URL:             htmlURL("inesistente0001"),
			Headers:         map[string]string{"Authorization": tokens["4001"]},
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:           "finestra aperta",
			Method:         http.MethodGet,
			URL:            htmlURL(wrapOpen),
			Headers:        map[string]string{"Authorization": tokens["4001"]},
			ExpectedStatus: http.StatusOK,
			ExpectedContent: []string{
				"<title>Il tuo 2026 in Mensa 2026</title>",
				`src="/api/cs/wrap/` + wrapOpen + `/assets/recap.js?v=recap_`,
				`"year":2026`,
				"<p>" + wrapOpen + "</p>",
			},
			NotExpectedContent: []string{"{{wrap:"},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if ct := res.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
					t.Errorf("Content-Type: %q", ct)
				}
				if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
					t.Errorf("Cache-Control: %q", cc)
				}
				// la pagina mandata e` un'apertura: una riga per quel socio
				opens, err := app.FindAllRecords(wrap.OpensTable)
				if err != nil {
					t.Fatal(err)
				}
				if len(opens) != 1 || opens[0].GetString(wrap.OpensFieldWrap) != wrapOpen ||
					opens[0].GetString(wrap.OpensFieldUser) != "4001" || opens[0].GetInt(wrap.OpensFieldCount) != 1 {
					t.Errorf("aperture dopo la pagina: %d righe %v", len(opens), opens)
				}
			},
		},
		{
			Name:            "bozza per il socio di prova",
			Method:          http.MethodGet,
			URL:             htmlURL(wrapPreview),
			Headers:         map[string]string{"Authorization": tokens["4001"]},
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{"<title>Bozza 2027</title>", `"year":2027`},
			// il nome del socio passa con escape HTML
			NotExpectedContent: []string{"{{wrap:", "<Prova>"},
		},
	})
}

func TestWrapAssets(t *testing.T) {
	first, _ := newWrapApp(t)
	first.Cleanup()
	runWrapScenarios(t, wrapTestNow, []tests.ApiScenario{
		{
			Name:            "asset senza login",
			Method:          http.MethodGet,
			URL:             "/api/cs/wrap/" + wrapOpen + "/assets/recap.js",
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{"console.log('motore')"},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
					t.Errorf("Content-Type: %q", ct)
				}
				if cc := res.Header.Get("Cache-Control"); cc != "no-cache" {
					t.Errorf("senza v si rivalida: %q", cc)
				}
			},
		},
		{
			Name:            "percorso relativo: conta l'ultimo pezzo",
			Method:          http.MethodGet,
			URL:             "/api/cs/wrap/" + wrapPreview + "/assets/css/player.css",
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{"body{}"},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
					t.Errorf("Content-Type: %q", ct)
				}
			},
		},
		{
			Name:            "asset inesistente",
			Method:          http.MethodGet,
			URL:             "/api/cs/wrap/" + wrapOpen + "/assets/manca.js",
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:            "wrap inesistente",
			Method:          http.MethodGet,
			URL:             "/api/cs/wrap/inesistente0001/assets/recap.js",
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
	})
}

// runOn fa girare lo scenario sull'app gia' pronta, quella da cui si e'
// ricavata la URL. L'app la chiude lo scenario.
func runOn(t *testing.T, app *tests.TestApp, now time.Time, s tests.ApiScenario) {
	t.Helper()
	prevNow := wrapNow
	wrapNow = func() time.Time { return now }
	defer func() { wrapNow = prevNow }()
	s.TestAppFactory = func(testing.TB) *tests.TestApp { return app }
	s.BeforeTestFunc = func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
		loadWrap(e.Router.Group("/api/cs"))
	}
	s.Test(t)
}

// L'URL con v e' quello che la pagina riceve: si tiene in cache.
func TestWrapAssetVersionedCache(t *testing.T) {
	app, _ := newWrapApp(t)
	rec, err := app.FindRecordById(wrap.Table, wrapOpen)
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := wrap.AssetFile(rec, "recap.js")
	if !ok {
		t.Fatal("asset mancante")
	}
	runOn(t, app, wrapTestNow, tests.ApiScenario{
		Name:            "con v giusto",
		Method:          http.MethodGet,
		URL:             wrap.AssetURL(wrapOpen, "recap.js", stored),
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{"console.log('motore')"},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "max-age=2592000") {
				t.Errorf("Cache-Control: %q", cc)
			}
		},
	})
}

// signedImage riempie la pagina con un recap che ha il timbro di prova e
// ritorna il link firmato della sua immagine e il suo path.
func signedImage(t *testing.T, app core.App) (string, string) {
	t.Helper()
	stamp, err := app.FindRecordById("stamp", wrapStamp)
	if err != nil {
		t.Fatal(err)
	}
	imgPath := "/api/files/stamp/" + wrapStamp + "/" + stamp.GetString("image")
	prevBuild := wrap.BuildRecap
	defer func() { wrap.BuildRecap = prevBuild }()
	wrap.BuildRecap = func(core.App, string, int) (*recap.Recap, error) {
		return &recap.Recap{Year: 2026, Stamps: []recap.Stamp{{Image: imgPath}}}, nil
	}
	rec, err := app.FindRecordById(wrap.Table, wrapOpen)
	if err != nil {
		t.Fatal(err)
	}
	rec.Set(wrap.FieldHTML, "{{wrap:images}}")
	page, err := wrap.Render(app, rec, "4001", wrapTestNow)
	if err != nil {
		t.Fatal(err)
	}
	var images map[string]string
	if err := json.Unmarshal([]byte(page), &images); err != nil {
		t.Fatal(err)
	}
	if images[imgPath] == "" {
		t.Fatalf("immagine non firmata: %s", page)
	}
	return images[imgPath], imgPath
}

func TestWrapImage(t *testing.T) {
	app, _ := newWrapApp(t)
	signed, _ := signedImage(t, app)
	runOn(t, app, wrapTestNow, tests.ApiScenario{
		Name:            "link firmato, senza login",
		Method:          http.MethodGet,
		URL:             signed,
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{"immagine-del-timbro"},
	})

	app, _ = newWrapApp(t)
	signed, _ = signedImage(t, app)
	u, _ := url.Parse(signed)
	tampered := u.Query()
	tampered.Set("path", "/api/files/stamp/"+wrapStamp+"/altro.png")
	runOn(t, app, wrapTestNow, tests.ApiScenario{
		Name:            "link alterato",
		Method:          http.MethodGet,
		URL:             u.Path + "?" + tampered.Encode(),
		ExpectedStatus:  http.StatusForbidden,
		ExpectedContent: []string{`"status":403`},
	})

	app, _ = newWrapApp(t)
	_, imgPath := signedImage(t, app)
	runOn(t, app, wrapTestNow, tests.ApiScenario{
		Name:            "senza firma",
		Method:          http.MethodGet,
		URL:             "/api/cs/wrap/" + wrapOpen + "/image?path=" + url.QueryEscape(imgPath),
		ExpectedStatus:  http.StatusForbidden,
		ExpectedContent: []string{`"status":403`},
	})

	app, _ = newWrapApp(t)
	signed, _ = signedImage(t, app)
	runOn(t, app, wrapTestNow.Add(wrap.ImageTTL+time.Minute), tests.ApiScenario{
		Name:            "link scaduto",
		Method:          http.MethodGet,
		URL:             signed,
		ExpectedStatus:  http.StatusForbidden,
		ExpectedContent: []string{`"status":403`},
	})
}

// Con il calcolo vero del recap la pagina si riempie e non lascia maniglie;
// le immagini puntano alla rotta firmata.
func TestWrapHTMLRealRecap(t *testing.T) {
	app, _ := newWrapApp(t)
	defer app.Cleanup()
	rec, err := app.FindRecordById(wrap.Table, wrapOpen)
	if err != nil {
		t.Fatal(err)
	}
	page, err := wrap.Render(app, rec, "4002", wrapTestNow)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page, "{{wrap:") {
		t.Fatalf("maniglie rimaste: %s", page)
	}
	m := regexp.MustCompile(`<script type="application/json" id="d">(.*?)</script>`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("dati mancanti: %s", page)
	}
	var data map[string]any
	if err := json.NewDecoder(io.LimitReader(strings.NewReader(m[1]), 1<<20)).Decode(&data); err != nil {
		t.Fatal(err)
	}
	if data["year"] != float64(2026) {
		t.Fatalf("dati: %v", data)
	}
}
