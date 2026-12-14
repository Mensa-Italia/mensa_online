package migrations

import (
	"encoding/json"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

// oldStatsSchema ricrea chart e due delle sue viste com'erano in produzione,
// per provare la cancellazione su un DB che le ha ancora.
const oldStatsSchema = `[
  {"name":"chart","type":"base","fields":[
    {"name":"key","type":"text"},{"name":"data","type":"text"},{"name":"chart","type":"text"}],
   "indexes":["CREATE UNIQUE INDEX idx_chart_key ON chart (key)"]},
  {"name":"view_chart_daily_users","type":"view",
   "viewQuery":"SELECT chart.data as id, date(chart.data) as day, COUNT(*) as users FROM chart WHERE chart.chart = \"users_login\" GROUP BY chart.data"},
  {"name":"view_stats_events","type":"view",
   "viewQuery":"SELECT events.id, events.name FROM events"}
]`

func TestDropStats(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.ResetBootstrapState(); err != nil {
			t.Error(err)
		}
	}()
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}

	// DB nuovo: lo schema non le crea piu`, e la migrazione e` passata lo
	// stesso senza trovarle.
	for _, name := range droppedStats {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Errorf("%s esiste su un DB nuovo", name)
		}
	}

	// DB di produzione: le collection ci sono, con dentro delle righe.
	var old []map[string]any
	if err := json.Unmarshal([]byte(oldStatsSchema), &old); err != nil {
		t.Fatal(err)
	}
	if err := app.ImportCollections(old, false); err != nil {
		t.Fatal(err)
	}
	chart, err := app.FindCollectionByNameOrId("chart")
	if err != nil {
		t.Fatal(err)
	}
	row := core.NewRecord(chart)
	row.Set("key", "1001_2026-12-14")
	row.Set("data", "2026-12-14")
	row.Set("chart", "users_login")
	if err := app.Save(row); err != nil {
		t.Fatal(err)
	}

	if err := upDropStats(app); err != nil {
		t.Fatal(err)
	}
	for _, name := range droppedStats {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Errorf("%s esiste ancora dopo la migrazione", name)
		}
	}
	if app.HasTable("chart") {
		t.Error("la tabella chart esiste ancora")
	}
	// Le collection attorno restano.
	for _, name := range []string{"users", "events", "stamp", "view_leaderboard"} {
		if _, err := app.FindCollectionByNameOrId(name); err != nil {
			t.Errorf("%s non c'e` piu`: %v", name, err)
		}
	}
	// Una seconda passata non trova niente e non fallisce.
	if err := upDropStats(app); err != nil {
		t.Fatalf("seconda passata: %v", err)
	}
}
