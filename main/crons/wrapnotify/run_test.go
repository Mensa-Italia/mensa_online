package wrapnotify

import (
	"testing"
	"time"

	_ "mensadb/migrations"
	"mensadb/tools/dbtools"
	"mensadb/tools/wrap"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
)

var (
	start = time.Date(2027, 1, 6, 9, 0, 0, 0, time.UTC)
	end   = time.Date(2027, 2, 6, 9, 0, 0, 0, time.UTC)
)

// newApp: soci attivi 1 (con dispositivo), 2 (senza dispositivo) e 3 (ha
// spento notify_general), 4 non attivo, 5 attivo senza account nell'app; un
// wrap del 2026 con la finestra [start, end).
func newApp(t *testing.T) (*tests.TestApp, *core.Record) {
	t.Helper()
	app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)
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
	for id, active := range map[string]bool{"1": true, "2": true, "3": true, "4": false, "5": true} {
		save("members_registry", id, map[string]any{"name": "Socio " + id, "is_active": active})
		if id != "5" {
			save("users", id, map[string]any{"email": "u" + id + "@example.com", "username": "user_" + id})
		}
	}
	// un dispositivo senza token firebase: la notifica si salva, la push non
	// parte (nessuna chiamata di rete)
	save("users_devices", "", map[string]any{"user": "1", "firebase_id": "", "language": "it"})
	save("users_metadata", "", map[string]any{"user": "3", "key": "notify_general", "value": "false"})
	save("users_metadata", "", map[string]any{"user": "2", "key": "notify_general", "value": "true"})

	w := save(wrap.Table, "", map[string]any{"year": 2026, "title": "Il tuo 2026 in Mensa", "start": start, "end": end})
	return app, w
}

func enable(t *testing.T, app core.App) {
	t.Helper()
	if err := dbtools.SetInternalConfig(app, enabledKey, "true"); err != nil {
		t.Fatal(err)
	}
}

func notifications(t *testing.T, app core.App) map[string]*core.Record {
	t.Helper()
	recs, err := app.FindAllRecords("user_notifications")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*core.Record{}
	for _, r := range recs {
		if _, dup := out[r.GetString("user")]; dup {
			t.Errorf("notifica doppia per %s", r.GetString("user"))
		}
		out[r.GetString("user")] = r
	}
	return out
}

func notified(t *testing.T, app core.App, id string) string {
	t.Helper()
	r, err := app.FindRecordById(wrap.Table, id)
	if err != nil {
		t.Fatal(err)
	}
	return r.GetString(wrap.FieldNotified)
}

func run(t *testing.T, app core.App, now time.Time) int {
	t.Helper()
	n, err := Run(app, now)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSwitchOff(t *testing.T) {
	app, w := newApp(t)
	if n := run(t, app, start.Add(time.Hour)); n != 0 || len(notifications(t, app)) != 0 {
		t.Fatalf("interruttore assente: %d mandate", n)
	}
	if err := dbtools.SetInternalConfig(app, enabledKey, "TRUE"); err != nil {
		t.Fatal(err)
	}
	if n := run(t, app, start.Add(time.Hour)); n != 0 || notified(t, app, w.Id) != "" {
		t.Fatalf("interruttore non \"true\": %d mandate", n)
	}
	// acceso dopo lo start: parte allora
	enable(t, app)
	if n := run(t, app, start.Add(48*time.Hour)); n != 2 {
		t.Fatalf("acceso dopo lo start: %d mandate", n)
	}
}

func TestOutsideWindow(t *testing.T) {
	app, w := newApp(t)
	enable(t, app)
	for _, now := range []time.Time{start.Add(-time.Second), end, end.Add(time.Hour)} {
		if n := run(t, app, now); n != 0 {
			t.Errorf("%s: %d mandate", now, n)
		}
	}
	if notified(t, app, w.Id) != "" || len(notifications(t, app)) != 0 {
		t.Fatal("fuori dalla finestra non si segna e non si manda niente")
	}

	// senza date: mai
	w.Set(wrap.FieldStart, "")
	if err := app.Save(w); err != nil {
		t.Fatal(err)
	}
	if n := run(t, app, start.Add(time.Hour)); n != 0 {
		t.Fatalf("senza start: %d mandate", n)
	}
}

func TestSendsOnceToTheRightMembers(t *testing.T) {
	app, w := newApp(t)
	enable(t, app)

	// proprio allo start
	if n := run(t, app, start); n != 2 {
		t.Fatalf("mandate %d, attese 2", n)
	}
	got := notifications(t, app)
	for _, id := range []string{"1", "2"} {
		r, ok := got[id]
		if !ok {
			t.Errorf("socio %s senza notifica", id)
			continue
		}
		if r.GetString("tr") != trTag || r.GetString("title") != "Il tuo 2026 in Mensa è pronto" ||
			r.GetString("description") != "Timbri, luoghi e numeri del tuo anno: guardalo ora nell'app." {
			t.Errorf("socio %s: %q %q %q", id, r.GetString("tr"), r.GetString("title"), r.GetString("description"))
		}
		var data map[string]string
		if err := r.UnmarshalJSONField("data", &data); err != nil {
			t.Fatal(err)
		}
		if data["type"] != "wrap" || data["wrap_id"] != w.Id {
			t.Errorf("socio %s: data %v", id, data)
		}
	}
	for _, id := range []string{"3", "4", "5"} {
		if _, ok := got[id]; ok {
			t.Errorf("socio %s non doveva riceverla", id)
		}
	}
	if notified(t, app, w.Id) == "" {
		t.Fatal("notified non scritto")
	}

	// secondo giro, e il giorno dopo: niente
	if n := run(t, app, start.Add(time.Minute)); n != 0 {
		t.Fatalf("secondo giro: %d mandate", n)
	}
	if n := run(t, app, start.Add(24*time.Hour)); n != 0 {
		t.Fatalf("il giorno dopo: %d mandate", n)
	}
	if len(notifications(t, app)) != 2 {
		t.Fatalf("notifiche: %d", len(notifications(t, app)))
	}
}

func TestAlreadyNotified(t *testing.T) {
	app, w := newApp(t)
	enable(t, app)
	w.Set(wrap.FieldNotified, start.Add(-time.Hour))
	if err := app.Save(w); err != nil {
		t.Fatal(err)
	}
	if n := run(t, app, start.Add(time.Hour)); n != 0 || len(notifications(t, app)) != 0 {
		t.Fatalf("gia` notificato: %d mandate", n)
	}
}

// Il segno si prende prima di mandare e una volta sola: chi arriva secondo
// non manda.
func TestClaimOnce(t *testing.T) {
	app, w := newApp(t)
	ok, err := claim(app, w.Id, start)
	if err != nil || !ok {
		t.Fatalf("primo: %v %v", ok, err)
	}
	ok, err = claim(app, w.Id, start.Add(time.Second))
	if err != nil || ok {
		t.Fatalf("secondo: %v %v", ok, err)
	}
	var n int
	if err := app.DB().NewQuery("SELECT COUNT(*) FROM wraps WHERE notified != ''").Row(&n); err != nil || n != 1 {
		t.Fatalf("righe segnate: %d (%v)", n, err)
	}
	// il segno e` una data leggibile da PocketBase
	r, _ := app.FindRecordById(wrap.Table, w.Id)
	if !r.GetDateTime(wrap.FieldNotified).Time().Equal(start) {
		t.Fatalf("notified: %q", r.GetString(wrap.FieldNotified))
	}
}

// Un giro gia` in corso fa saltare quello dopo.
func TestOverlappingRunsSkip(t *testing.T) {
	app, w := newApp(t)
	enable(t, app)
	running.Lock()
	n, err := Run(app, start.Add(time.Hour))
	running.Unlock()
	if err != nil || n != 0 || notified(t, app, w.Id) != "" {
		t.Fatalf("giro sovrapposto: %d %v", n, err)
	}
	if n := run(t, app, start.Add(time.Hour)); n != 2 {
		t.Fatalf("giro successivo: %d", n)
	}
}
