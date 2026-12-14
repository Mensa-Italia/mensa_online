package adminui

import (
	"net/http"
	"os"
	"testing"

	"mensadb/tools/recap"
	"mensadb/tools/wrap"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

const wrapsTestID = "wrapdashboard01"

func TestWrapsRoutes(t *testing.T) {
	first, superToken, userToken, _ := recapTestApp(t)
	c, err := first.FindCollectionByNameOrId(wrap.Table)
	if err != nil {
		t.Fatal(err)
	}
	w := core.NewRecord(c)
	w.Id = wrapsTestID
	w.Set(wrap.FieldYear, 2026)
	w.Set(wrap.FieldTitle, "Il tuo 2026 in Mensa")
	w.Set(wrap.FieldHTML, "<title>{{wrap:title}}</title><script>{{wrap:data}}</script>{{wrap:data.member.name}}")
	if err := first.Save(w); err != nil {
		t.Fatal(err)
	}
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

	// recap finto: 4001 esiste, gli altri no
	prevBuild := wrap.BuildRecap
	t.Cleanup(func() { wrap.BuildRecap = prevBuild })
	wrap.BuildRecap = func(_ core.App, userID string, year int) (*recap.Recap, error) {
		if userID != "4001" {
			return nil, recap.ErrUserNotFound
		}
		return &recap.Recap{Year: year, Member: recap.Member{Name: "Anna <Socia>"}}, nil
	}
	// modello finto: la pagina vera qui non conta
	prevModel := wrap.LoadModel
	t.Cleanup(func() { wrap.LoadModel = prevModel })
	wrap.LoadModel = func() (string, []*filesystem.File, error) {
		f, err := filesystem.NewFileFromBytes([]byte("motore"), "recap.js")
		return "modello {{wrap:asset.recap.js}}", []*filesystem.File{f}, err
	}

	superH := map[string]string{"Authorization": superToken}
	htmlURL := "/api/admin/wraps/" + wrapsTestID + "/html?user="
	syncURL := "/api/admin/wraps/" + wrapsTestID + "/sync-template"
	scenarios := []tests.ApiScenario{
		{
			Name:            "pagina senza login",
			Method:          http.MethodGet,
			URL:             htmlURL + "4001",
			ExpectedStatus:  http.StatusUnauthorized,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:            "pagina con un super dell'app (non superuser)",
			Method:          http.MethodGet,
			URL:             htmlURL + "4001",
			Headers:         map[string]string{"Authorization": userToken},
			ExpectedStatus:  http.StatusForbidden,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:            "pagina senza socio",
			Method:          http.MethodGet,
			URL:             htmlURL,
			Headers:         superH,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:            "pagina di un wrap inesistente",
			Method:          http.MethodGet,
			URL:             "/api/admin/wraps/inesistente0001/html?user=4001",
			Headers:         superH,
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:            "pagina per un socio inesistente",
			Method:          http.MethodGet,
			URL:             htmlURL + "9999",
			Headers:         superH,
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			// il wrap non ha date e 4001 non e' tra i preview_users: la rotta
			// dei superuser la mostra lo stesso
			Name:               "pagina fuori dalla finestra, per il superuser",
			Method:             http.MethodGet,
			URL:                htmlURL + "4001",
			Headers:            superH,
			ExpectedStatus:     http.StatusOK,
			ExpectedContent:    []string{"<title>Il tuo 2026 in Mensa</title>", `"year":2026`, "Anna &lt;Socia&gt;"},
			NotExpectedContent: []string{"{{wrap:"},
		},
		{
			Name:            "riallineamento senza login",
			Method:          http.MethodPost,
			URL:             syncURL,
			ExpectedStatus:  http.StatusUnauthorized,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:            "riallineamento di un wrap inesistente",
			Method:          http.MethodPost,
			URL:             "/api/admin/wraps/inesistente0001/sync-template",
			Headers:         superH,
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:            "riallineamento",
			Method:          http.MethodPost,
			URL:             syncURL,
			Headers:         superH,
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"id":"` + wrapsTestID + `"`, `"assets":["recap_`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				r, err := app.FindRecordById(wrap.Table, wrapsTestID)
				if err != nil {
					t.Fatal(err)
				}
				if r.GetString(wrap.FieldHTML) != "modello {{wrap:asset.recap.js}}" || r.GetString(wrap.FieldTitle) != "Il tuo 2026 in Mensa" {
					t.Errorf("html %q, titolo %q", r.GetString(wrap.FieldHTML), r.GetString(wrap.FieldTitle))
				}
				if _, ok := wrap.AssetFile(r, "recap.js"); !ok {
					t.Errorf("assets: %v", r.GetStringSlice(wrap.FieldAssets))
				}
			},
		},
	}
	for _, s := range scenarios {
		s.TestAppFactory = factory
		s.BeforeTestFunc = register
		s.Test(t)
	}
}
