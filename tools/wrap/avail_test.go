package wrap

import (
	"errors"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
)

// newApp e' un'app con le sole migrazioni di sistema (che creano users) piu'
// la collection wraps.
func newApp(t *testing.T) *tests.TestApp {
	t.Helper()
	app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)
	if err := EnsureCollection(app); err != nil {
		t.Fatal(err)
	}
	return app
}

func newUser(t *testing.T, app core.App, id string) {
	t.Helper()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(users)
	r.Id = id
	r.SetEmail("u" + id + "@example.com")
	r.SetPassword("password-di-prova")
	// gli id dei soci sono i numeri di tessera, piu' corti di quelli di default
	if err := app.SaveNoValidate(r); err != nil {
		t.Fatal(err)
	}
}

// newWrap salva un wrap; start ed end vuoti se zero.
func newWrap(t *testing.T, app core.App, year int, start, end time.Time, preview ...string) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(Table)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	r.Set(FieldYear, year)
	r.Set(FieldTitle, "Wrap di prova")
	if !start.IsZero() {
		r.Set(FieldStart, start)
	}
	if !end.IsZero() {
		r.Set(FieldEnd, end)
	}
	if len(preview) > 0 {
		r.Set(FieldPreviewUsers, preview)
	}
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestInWindowEdges(t *testing.T) {
	app := newApp(t)
	start := mustTime(t, "2027-01-06T08:00:00Z")
	end := mustTime(t, "2027-02-01T00:00:00Z")
	w := newWrap(t, app, 2026, start, end)
	// riletto dal DB, come lo vedono le rotte
	w, err := app.FindRecordById(Table, w.Id)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		now  time.Time
		want bool
	}{
		{start.Add(-time.Millisecond), false},
		{start, true},
		{start.Add(time.Second), true},
		{end.Add(-time.Millisecond), true},
		{end, false},
		{end.Add(time.Hour), false},
	}
	for _, c := range cases {
		if got := InWindow(w, c.now); got != c.want {
			t.Errorf("%s: got %v, want %v", c.now.Format(time.RFC3339Nano), got, c.want)
		}
	}

	noStart := newWrap(t, app, 2026, time.Time{}, end)
	noEnd := newWrap(t, app, 2026, start, time.Time{})
	none := newWrap(t, app, 2026, time.Time{}, time.Time{})
	for _, r := range []*core.Record{noStart, noEnd, none} {
		if InWindow(r, start.Add(time.Hour)) {
			t.Errorf("start o end vuoti: finestra chiusa (%s)", r.Id)
		}
	}
}

func TestVisibleToPreviewUsers(t *testing.T) {
	app := newApp(t)
	newUser(t, app, "4001")
	newUser(t, app, "4002")
	now := mustTime(t, "2026-12-20T10:00:00Z")
	w := newWrap(t, app, 2026, time.Time{}, time.Time{}, "4001")

	if !VisibleTo(w, "4001", now) {
		t.Error("il socio in preview_users lo vede anche senza date")
	}
	if VisibleTo(w, "4002", now) || VisibleTo(w, "", now) {
		t.Error("gli altri non lo vedono")
	}
	// fuori dalla finestra, dopo la fine: il socio di prova lo vede ancora
	past := newWrap(t, app, 2025, now.AddDate(0, -2, 0), now.AddDate(0, -1, 0), "4001")
	if !VisibleTo(past, "4001", now) || VisibleTo(past, "4002", now) {
		t.Error("preview_users vale anche fuori dalla finestra, solo per lui")
	}
}

// L'account di sistema non ha un recap: non vede il wrap ne' in anteprima ne'
// a finestra aperta, cosi` l'app non gli mostra una scheda che poi da` 404.
func TestVisibleToWithoutRecap(t *testing.T) {
	app := newApp(t)
	newUser(t, app, "5366")
	newUser(t, app, "4003")
	now := mustTime(t, "2026-12-20T10:00:00Z")
	open := newWrap(t, app, 2026, now.AddDate(0, 0, -1), now.AddDate(0, 0, 1), "5366")

	if VisibleTo(open, "5366", now) {
		t.Error("l'account di sistema non deve vedere il wrap")
	}
	if !VisibleTo(open, "4003", now) {
		t.Error("gli altri soci, a finestra aperta, lo vedono")
	}
	if _, err := Current(app, "5366", now); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("Current per l'account di sistema: %v, atteso ErrNotAvailable", err)
	}
}

func TestCurrentPicksMostRecentVisible(t *testing.T) {
	app := newApp(t)
	newUser(t, app, "4001")
	newUser(t, app, "4002")
	now := mustTime(t, "2027-01-10T10:00:00Z")

	if _, err := Current(app, "4002", now); !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("nessun wrap: %v", err)
	}

	old := newWrap(t, app, 2025, now.AddDate(0, -1, 0), now.AddDate(0, 2, 0))
	cur := newWrap(t, app, 2026, now.AddDate(0, 0, -4), now.AddDate(0, 1, 0))
	draft := newWrap(t, app, 2027, time.Time{}, time.Time{}, "4001")

	got, err := Current(app, "4002", now)
	if err != nil || got.Id != cur.Id {
		t.Fatalf("socio qualunque: got %v (%v), want %s", got, err, cur.Id)
	}
	got, err = Current(app, "4001", now)
	if err != nil || got.Id != draft.Id {
		t.Fatalf("socio di prova: got %v (%v), want la bozza %s", got, err, draft.Id)
	}
	got, err = Current(app, "4002", now.AddDate(0, 0, 40))
	if err != nil || got.Id != old.Id {
		t.Fatalf("finita la finestra del 2026: got %v (%v), want %s", got, err, old.Id)
	}
	if got, err := Current(app, "4002", now.AddDate(0, 0, 70)); err == nil {
		t.Fatalf("dopo la fine di tutte le finestre: got %s", got.Id)
	}
	got, err = Current(app, "4002", now.AddDate(0, 0, 25))
	if err != nil || got.Id != cur.Id {
		t.Fatalf("got %v (%v)", got, err)
	}
}

func TestForUser(t *testing.T) {
	app := newApp(t)
	newUser(t, app, "4001")
	now := mustTime(t, "2027-01-10T10:00:00Z")
	open := newWrap(t, app, 2026, now.Add(-time.Hour), now.Add(time.Hour))
	closed := newWrap(t, app, 2026, now.Add(time.Hour), now.Add(2*time.Hour))
	preview := newWrap(t, app, 2026, time.Time{}, time.Time{}, "4001")

	if r, err := ForUser(app, open.Id, "4002", now); err != nil || r.Id != open.Id {
		t.Errorf("finestra aperta: %v", err)
	}
	if _, err := ForUser(app, closed.Id, "4002", now); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("finestra non ancora aperta: %v", err)
	}
	if _, err := ForUser(app, preview.Id, "4001", now); err != nil {
		t.Errorf("preview: %v", err)
	}
	if _, err := ForUser(app, preview.Id, "4002", now); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("preview di un altro: %v", err)
	}
	for _, id := range []string{"inesistente1234", "", "x' OR 1=1 --"} {
		if _, err := ForUser(app, id, "4001", now); !errors.Is(err, ErrNotAvailable) {
			t.Errorf("id %q: %v", id, err)
		}
	}
}
