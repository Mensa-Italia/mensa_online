package hooks

import (
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
)

func chartTestApp(t *testing.T) *tests.TestApp {
	t.Helper()
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)

	// Come in produzione: chiave unica.
	chart := core.NewBaseCollection("chart")
	chart.Fields.Add(&core.TextField{Name: "key"}, &core.TextField{Name: "data"}, &core.TextField{Name: "chart"})
	chart.AddIndex("idx_chart_key", true, "key", "")
	if err := app.Save(chart); err != nil {
		t.Fatal(err)
	}

	// Ogni prova parte senza memoria delle chiavi.
	chartSeen.Lock()
	chartSeen.day, chartSeen.keys = "", map[string]struct{}{}
	chartSeen.Unlock()
	return app
}

func chartRows(t *testing.T, app core.App) []string {
	t.Helper()
	records, err := app.FindAllRecords("chart", dbx.NewExp("1=1"))
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(records))
	for _, r := range records {
		keys = append(keys, r.GetString("key"))
	}
	return keys
}

func TestChartEntries(t *testing.T) {
	// Il 29 dicembre 2025 e` gia` la settimana ISO 1 del 2026.
	now := time.Date(2025, 12, 29, 10, 0, 0, 0, time.UTC)
	got := chartEntries("1001", now)
	want := []chartEntry{
		{"1001_2025-12-29", "2025-12-29", "users_login"},
		{"1001_2026-1-week", "2026-1", "users_login_week"},
		{"1001_2025-12-month", "2025-12", "users_login_month"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d righe, attese %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("riga %d: %+v, attesa %+v", i, got[i], want[i])
		}
	}
}

// Il difetto: la seconda modifica dello stesso socio nello stesso giorno
// veniva respinta dall'indice unico. Ora non scrive e non da` errore.
func TestAddToChartIsIdempotent(t *testing.T) {
	app := chartTestApp(t)
	entry := chartEntry{"1001_2026-12-14", "2026-12-14", "users_login"}

	written, err := addToChart(app, entry)
	if err != nil || !written {
		t.Fatalf("prima scrittura: written=%v err=%v", written, err)
	}
	for i := 0; i < 3; i++ {
		written, err = addToChart(app, entry)
		if err != nil || written {
			t.Fatalf("scrittura ripetuta %d: written=%v err=%v", i, written, err)
		}
	}
	if rows := chartRows(t, app); len(rows) != 1 {
		t.Fatalf("righe: %v, attesa una sola", rows)
	}
}

func TestLogUserChart(t *testing.T) {
	app := chartTestApp(t)
	monday := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

	// Tante modifiche nello stesso giorno: tre righe, una per periodo.
	for i := 0; i < 5; i++ {
		logUserChart(app, "1001", monday.Add(time.Duration(i)*time.Hour))
	}
	if rows := chartRows(t, app); len(rows) != 3 {
		t.Fatalf("stesso giorno: %v, attese 3 righe", rows)
	}

	// Un altro socio ha le sue.
	logUserChart(app, "1002", monday)
	if rows := chartRows(t, app); len(rows) != 6 {
		t.Fatalf("due soci: %v, attese 6 righe", rows)
	}

	// Il giorno dopo, stessa settimana e stesso mese: solo il giorno e` nuovo.
	logUserChart(app, "1001", monday.AddDate(0, 0, 1))
	if rows := chartRows(t, app); len(rows) != 7 {
		t.Fatalf("giorno dopo: %v, attese 7 righe", rows)
	}

	// Dopo un riavvio la memoria e` vuota ma le righe ci sono: niente doppi.
	chartSeen.Lock()
	chartSeen.day, chartSeen.keys = "", map[string]struct{}{}
	chartSeen.Unlock()
	logUserChart(app, "1001", monday.AddDate(0, 0, 1))
	if rows := chartRows(t, app); len(rows) != 7 {
		t.Fatalf("dopo il riavvio: %v, attese 7 righe", rows)
	}
}
