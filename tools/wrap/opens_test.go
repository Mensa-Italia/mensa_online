package wrap

import (
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func opensOf(t *testing.T, app core.App) []*core.Record {
	t.Helper()
	recs, err := app.FindAllRecords(OpensTable, dbx.NewExp("1=1"))
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func openOf(t *testing.T, app core.App, wrapID, userID string) *core.Record {
	t.Helper()
	for _, r := range opensOf(t, app) {
		if r.GetString(OpensFieldWrap) == wrapID && r.GetString(OpensFieldUser) == userID {
			return r
		}
	}
	t.Fatalf("nessuna riga per wrap %s e socio %s", wrapID, userID)
	return nil
}

func TestRecordOpen(t *testing.T) {
	app := newApp(t)
	if err := EnsureOpensCollection(app); err != nil {
		t.Fatal(err)
	}
	newUser(t, app, "4001")
	newUser(t, app, "4002")
	first := mustTime(t, "2027-01-06T09:00:00Z")
	w := newWrap(t, app, 2026, first.AddDate(0, 0, -1), first.AddDate(0, 1, 0))
	other := newWrap(t, app, 2025, time.Time{}, time.Time{}, "4001")

	// Prima apertura: una riga, contata una volta.
	if err := RecordOpen(app, w.Id, "4001", first); err != nil {
		t.Fatal(err)
	}
	r := openOf(t, app, w.Id, "4001")
	if r.GetInt(OpensFieldCount) != 1 || !r.GetDateTime(OpensFieldFirst).Time().Equal(first) || !r.GetDateTime(OpensFieldLast).Time().Equal(first) {
		t.Fatalf("prima apertura: count=%d first=%v last=%v", r.GetInt(OpensFieldCount), r.GetDateTime(OpensFieldFirst), r.GetDateTime(OpensFieldLast))
	}

	// Riaperture: stessa riga, il conteggio sale, la prima data resta.
	later := first.Add(36 * time.Hour)
	for i := 0; i < 2; i++ {
		if err := RecordOpen(app, w.Id, "4001", later); err != nil {
			t.Fatal(err)
		}
	}
	r = openOf(t, app, w.Id, "4001")
	if r.GetInt(OpensFieldCount) != 3 || !r.GetDateTime(OpensFieldFirst).Time().Equal(first) || !r.GetDateTime(OpensFieldLast).Time().Equal(later) {
		t.Fatalf("riaperture: count=%d first=%v last=%v", r.GetInt(OpensFieldCount), r.GetDateTime(OpensFieldFirst), r.GetDateTime(OpensFieldLast))
	}

	// Un altro socio e un altro wrap hanno righe loro.
	if err := RecordOpen(app, w.Id, "4002", later); err != nil {
		t.Fatal(err)
	}
	if err := RecordOpen(app, other.Id, "4001", later); err != nil {
		t.Fatal(err)
	}
	if n := len(opensOf(t, app)); n != 3 {
		t.Fatalf("%d righe, attese 3", n)
	}

	// Senza socio o senza wrap non si scrive niente.
	if err := RecordOpen(app, "", "4001", later); err != nil {
		t.Fatal(err)
	}
	if err := RecordOpen(app, w.Id, "", later); err != nil {
		t.Fatal(err)
	}
	if n := len(opensOf(t, app)); n != 3 {
		t.Fatalf("%d righe dopo le chiamate vuote, attese 3", n)
	}

	// Cancellato il wrap, le sue aperture se ne vanno con lui.
	if err := app.Delete(w); err != nil {
		t.Fatal(err)
	}
	left := opensOf(t, app)
	if len(left) != 1 || left[0].GetString(OpensFieldWrap) != other.Id {
		t.Fatalf("dopo la cancellazione del wrap restano %d righe", len(left))
	}
}

// Tante aperture insieme dello stesso socio: una riga sola e nessuna persa.
func TestRecordOpenConcurrent(t *testing.T) {
	app := newApp(t)
	if err := EnsureOpensCollection(app); err != nil {
		t.Fatal(err)
	}
	newUser(t, app, "4001")
	now := mustTime(t, "2027-01-06T09:00:00Z")
	w := newWrap(t, app, 2026, now.AddDate(0, 0, -1), now.AddDate(0, 1, 0))

	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- RecordOpen(app, w.Id, "4001", now)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("apertura concorrente: %v", err)
		}
	}
	rows := opensOf(t, app)
	if len(rows) != 1 {
		t.Fatalf("%d righe, attesa una sola", len(rows))
	}
	if got := rows[0].GetInt(OpensFieldCount); got != n {
		t.Fatalf("contate %d aperture, attese %d", got, n)
	}
}
