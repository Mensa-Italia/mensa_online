package adminui

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	_ "mensadb/migrations"
	"mensadb/tools/recap"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

const (
	recapTestStamp = "strecap00000001"
	recapTestImage = "timbro_prova.png"
)

// recapTestApp: DB vero con le migrazioni, un timbro con immagine, un
// superuser e un socio con l'app. Ritorna l'app, i due token e il nome del
// file del timbro (PocketBase aggiunge un suffisso casuale).
func recapTestApp(t testing.TB) (*tests.TestApp, string, string, string) {
	t.Helper()
	app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 600, 600))); err != nil {
		t.Fatal(err)
	}
	file, err := filesystem.NewFileFromBytes(buf.Bytes(), recapTestImage)
	if err != nil {
		t.Fatal(err)
	}
	stamps, err := app.FindCollectionByNameOrId("stamp")
	if err != nil {
		t.Fatal(err)
	}
	stamp := core.NewRecord(stamps)
	stamp.Id = recapTestStamp
	stamp.Set("description", "Timbro di prova")
	stamp.Set("image", file)
	if err := app.Save(stamp); err != nil {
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
	u.Set("name", "Anna Socia")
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
	return app, superToken, userToken, stamp.GetString("image")
}

// recapMux e` il router vero di PocketBase con le route della dashboard.
func recapMux(t testing.TB, app core.App) http.Handler {
	t.Helper()
	r, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	Register(&core.ServeEvent{App: app, Router: r})
	mux, err := r.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	return mux
}

// recapFake sostituisce recap.Build per la durata del test e registra con
// quali argomenti e` stata chiamata.
type recapFakeCall struct {
	userID string
	year   int
}

func recapFake(t testing.TB, rec *recap.Recap, err error) *[]recapFakeCall {
	t.Helper()
	calls := &[]recapFakeCall{}
	old := recapBuild
	recapBuild = func(app core.App, userID string, year int) (*recap.Recap, error) {
		*calls = append(*calls, recapFakeCall{userID, year})
		return rec, err
	}
	t.Cleanup(func() { recapBuild = old })
	return calls
}

func TestRecapRoutes(t *testing.T) {
	first, superToken, userToken, imageName := recapTestApp(t)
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
	superH := map[string]string{"Authorization": superToken}
	imagePath := "/api/admin/recap-image?path=/api/files/stamp/" + recapTestStamp + "/"

	scenarios := []tests.ApiScenario{
		{
			Name:            "recap senza login",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap/4001",
			ExpectedStatus:  http.StatusUnauthorized,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:            "recap con un super dell'app (non superuser)",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap/4001",
			Headers:         map[string]string{"Authorization": userToken},
			ExpectedStatus:  http.StatusForbidden,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:            "socio di prova senza login",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap-fixtures/completo",
			ExpectedStatus:  http.StatusUnauthorized,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:            "socio di prova con un super dell'app",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap-fixtures/completo",
			Headers:         map[string]string{"Authorization": userToken},
			ExpectedStatus:  http.StatusForbidden,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:            "immagine con un super dell'app",
			Method:          http.MethodGet,
			URL:             imagePath + imageName,
			Headers:         map[string]string{"Authorization": userToken},
			ExpectedStatus:  http.StatusForbidden,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:           "socio di prova completo",
			Method:         http.MethodGet,
			URL:            "/api/admin/recap-fixtures/completo",
			Headers:        superH,
			ExpectedStatus: http.StatusOK,
			ExpectedContent: []string{
				`"year":2026`, `"slides":["apertura","timbri","mappa","mese","profilo","compagnia","organizza","gruppo_locale","mensa_italia","card"]`,
				`"name":"Giulia Ferri"`, `"hidden_from_leaderboard":false`, `"redeemed_at":"2026-01-17T21:40"`,
				`"farthest":{"label":"Mensa al mare"`, `"counts":[1,1,1,0,3,0,1,0,0,1,0,1]`, `"key":"giramondo"`,
				`"busiest_people":96`, `"top_percent":5`, `"top_region":"Lombardia"`, `"next_event":null`,
			},
		},
		{
			Name:           "socio di prova senza timbri",
			Method:         http.MethodGet,
			URL:            "/api/admin/recap-fixtures/senza_timbri",
			Headers:        superH,
			ExpectedStatus: http.StatusOK,
			ExpectedContent: []string{
				`"slides":["apertura","mensa_italia","gruppo_locale","invito"]`, `"stamps":[]`, `"map":null`,
				`"month":null`, `"profile":null`, `"next_event":{"id":"prova-evento"`,
			},
		},
		{
			Name:            "socio di prova inesistente",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap-fixtures/nessuno",
			Headers:         superH,
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:            "numero di socio non valido",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap/ABC%20DEF",
			Headers:         superH,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:            "anno non numerico",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap/4001?year=duemila",
			Headers:         superH,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{`Anno non valido`},
		},
		{
			Name:            "anno prima del primo recap",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap/4001?year=2025",
			Headers:         superH,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{`Anno non valido`},
		},
		{
			Name:            "immagine del timbro (miniatura)",
			Method:          http.MethodGet,
			URL:             imagePath + imageName,
			Headers:         superH,
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{"\x89PNG"},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if ct := res.Header.Get("Content-Type"); ct != "image/png" {
					t.Errorf("Content-Type %q", ct)
				}
				// servita la miniatura, generata al primo uso
				fsys, err := app.NewFilesystem()
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = fsys.Close() }()
				stamp, err := app.FindRecordById("stamp", recapTestStamp)
				if err != nil {
					t.Fatal(err)
				}
				thumb := stamp.BaseFilesPath() + "/thumbs_" + imageName + "/" + recapImageThumb + "_" + imageName
				if ok, _ := fsys.Exists(thumb); !ok {
					t.Errorf("miniatura %s non generata", thumb)
				}
			},
		},
		{
			Name:            "immagine: file che il record non ha",
			Method:          http.MethodGet,
			URL:             imagePath + "altro.png",
			Headers:         superH,
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:            "immagine: record inesistente",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap-image?path=/api/files/stamp/nonesiste000000/" + imageName,
			Headers:         superH,
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:            "immagine: path fuori dall'API dei file",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap-image?path=/etc/passwd",
			Headers:         superH,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:            "immagine: risalita di directory",
			Method:          http.MethodGet,
			URL:             "/api/admin/recap-image?path=/api/files/stamp/" + recapTestStamp + "/..",
			Headers:         superH,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{`"status":400`},
		},
	}
	for _, s := range scenarios {
		s.TestAppFactory = factory
		s.BeforeTestFunc = register
		s.Test(t)
	}
}

// Come risponde la route a ogni esito di recap.Build, con un Build finto.
func TestRecapBuildOutcomes(t *testing.T) {
	app, superToken, _, _ := recapTestApp(t)
	defer app.Cleanup()

	// un solo router per tutto il test: apis.NewRouter aggiunge hook all'app
	router := recapMux(t, app)
	get := func(t *testing.T, url string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Authorization", superToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("recap", func(t *testing.T) {
		calls := recapFake(t, recap.Fixture(recap.FixtureFull), nil)
		res := get(t, "/api/admin/recap/4001")
		if res.Code != http.StatusOK {
			t.Fatalf("status %d: %s", res.Code, res.Body)
		}
		var got recap.Recap
		if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Member.Name != "Giulia Ferri" || len(got.Stamps) != 9 || got.Profile == nil {
			t.Errorf("recap passato male: %+v", got.Member)
		}
		if len(*calls) != 1 || (*calls)[0] != (recapFakeCall{"4001", recapDefaultYear}) {
			t.Errorf("chiamate %v, attesa una con 4001 e l'anno predefinito", *calls)
		}
	})

	t.Run("anno esplicito", func(t *testing.T) {
		calls := recapFake(t, recap.Fixture(recap.FixtureNoStamps), nil)
		if res := get(t, "/api/admin/recap/4001?year=2027"); res.Code != http.StatusOK {
			t.Fatalf("status %d: %s", res.Code, res.Body)
		}
		if len(*calls) != 1 || (*calls)[0].year != 2027 {
			t.Errorf("chiamate %v, atteso l'anno 2027", *calls)
		}
	})

	t.Run("socio non trovato", func(t *testing.T) {
		recapFake(t, nil, recap.ErrUserNotFound)
		if res := get(t, "/api/admin/recap/4001"); res.Code != http.StatusNotFound {
			t.Errorf("status %d, atteso 404: %s", res.Code, res.Body)
		}
	})

	t.Run("calcolo non disponibile", func(t *testing.T) {
		// anche avvolto: la route usa errors.Is
		recapFake(t, nil, errors.Join(errors.New("contesto"), recap.ErrNotImplemented))
		res := get(t, "/api/admin/recap/4001")
		if res.Code != http.StatusNotImplemented {
			t.Errorf("status %d, atteso 501: %s", res.Code, res.Body)
		}
		if !bytes.Contains(res.Body.Bytes(), []byte("non è ancora disponibile")) {
			t.Errorf("messaggio poco chiaro: %s", res.Body)
		}
	})

	t.Run("errore qualunque", func(t *testing.T) {
		recapFake(t, nil, errors.New("database chiuso"))
		res := get(t, "/api/admin/recap/4001")
		if res.Code != http.StatusInternalServerError {
			t.Errorf("status %d, atteso 500: %s", res.Code, res.Body)
		}
		if bytes.Contains(res.Body.Bytes(), []byte("database chiuso")) {
			t.Errorf("il dettaglio dell'errore non deve uscire: %s", res.Body)
		}
	})

	t.Run("recap nil senza errore", func(t *testing.T) {
		recapFake(t, nil, nil)
		if res := get(t, "/api/admin/recap/4001"); res.Code != http.StatusInternalServerError {
			t.Errorf("status %d, atteso 500: %s", res.Code, res.Body)
		}
	})
}

// Con il recap.Build vero: oggi e` lo stub (501); quando arriva il calcolo,
// un socio che non esiste deve dare 404. Qualunque altra risposta e` un
// errore della route.
func TestRecapRealBuild(t *testing.T) {
	app, superToken, _, _ := recapTestApp(t)
	defer app.Cleanup()

	router := recapMux(t, app)
	req := httptest.NewRequest(http.MethodGet, "/api/admin/recap/nonesiste", nil)
	req.Header.Set("Authorization", superToken)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusNotImplemented && res.Code != http.StatusNotFound {
		t.Errorf("status %d, atteso 501 (stub) o 404 (calcolo vero): %s", res.Code, res.Body)
	}
}
