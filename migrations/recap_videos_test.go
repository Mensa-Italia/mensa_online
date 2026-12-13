package migrations

import (
	"slices"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/dbutils"
)

// recap_videos: solo superuser, i campi che usa main/adminui/recap_video.go,
// il file protetto, il JSON nascosto e l'indice unico su soggetto, anno e
// musica; up idempotente, down e di nuovo up.
func TestRecapVideosMigration(t *testing.T) {
	app := newMigratedApp(t)

	c, err := app.FindCollectionByNameOrId(recapVideosTable)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*string{c.ListRule, c.ViewRule, c.CreateRule, c.UpdateRule, c.DeleteRule} {
		if r != nil {
			t.Error("recap_videos deve essere solo superuser")
		}
	}
	for _, name := range []string{"subject", "name", "year", "music", "status", "frames_done", "frames_total", "error", "video", "size", "duration", "render_seconds", "recap", "requested_at", "started_at", "finished_at", "created", "updated"} {
		if c.Fields.GetByName(name) == nil {
			t.Errorf("campo %s mancante", name)
		}
	}
	status, ok := c.Fields.GetByName("status").(*core.SelectField)
	if !ok || !slices.Equal(status.Values, []string{"queued", "running", "ready", "failed", "cancelled"}) || !status.Required {
		t.Errorf("status: %#v", c.Fields.GetByName("status"))
	}
	video, ok := c.Fields.GetByName("video").(*core.FileField)
	if !ok || !video.Protected || video.MaxSelect != 1 || video.MaxSize < 18<<20 {
		t.Errorf("video: %#v", c.Fields.GetByName("video"))
	}
	if js, ok := c.Fields.GetByName("recap").(*core.JSONField); !ok || !js.Hidden {
		t.Errorf("recap deve essere un JSON nascosto: %#v", c.Fields.GetByName("recap"))
	}

	unique := false
	for _, raw := range c.Indexes {
		idx := dbutils.ParseIndex(raw)
		if !idx.Unique {
			continue
		}
		var cols []string
		for _, col := range idx.Columns {
			cols = append(cols, col.Name)
		}
		if slices.Equal(cols, []string{"subject", "year", "music"}) {
			unique = true
		}
	}
	if !unique {
		t.Errorf("manca l'indice unico su subject, year, music: %v", c.Indexes)
	}

	// l'indice unico vale davvero: due righe per lo stesso video no
	newRow := func(music bool) *core.Record {
		r := core.NewRecord(c)
		r.Set("subject", "2001")
		r.Set("year", 2026)
		r.Set("music", music)
		r.Set("status", "queued")
		return r
	}
	if err := app.Save(newRow(true)); err != nil {
		t.Fatal(err)
	}
	if err := app.Save(newRow(false)); err != nil {
		t.Fatalf("lo stesso socio senza musica e` un'altra riga: %v", err)
	}
	if err := app.Save(newRow(true)); err == nil {
		t.Error("salvata una seconda riga per lo stesso soggetto, anno e musica")
	}

	if err := upRecapVideos(app); err != nil {
		t.Fatalf("seconda up: %v", err)
	}
	if n, _ := app.CountRecords(recapVideosTable); n != 2 {
		t.Errorf("la seconda up ha toccato le righe: %d", n)
	}
	if err := downRecapVideos(app); err != nil {
		t.Fatalf("down: %v", err)
	}
	if x, _ := app.FindCollectionByNameOrId(recapVideosTable); x != nil {
		t.Error("down incompleta")
	}
	if err := upRecapVideos(app); err != nil {
		t.Fatalf("up dopo down: %v", err)
	}
}
