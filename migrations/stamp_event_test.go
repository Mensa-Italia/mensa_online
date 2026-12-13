package migrations

import (
	"slices"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

// stamp.event (relazione a events, senza cascata), stamp.ink e stamp.prompt
// (nascosto); la seconda up
// non cambia niente. Il collegamento dei timbri e` provato in tools/stamps.
func TestStampEventSchema(t *testing.T) {
	app := newMigratedApp(t)

	c, err := app.FindCollectionByNameOrId("stamp")
	if err != nil {
		t.Fatal(err)
	}
	events, _ := app.FindCollectionByNameOrId("events")

	ev, ok := c.Fields.GetByName("event").(*core.RelationField)
	if !ok {
		t.Fatalf("stamp.event mancante o di tipo sbagliato: %T", c.Fields.GetByName("event"))
	}
	if ev.CollectionId != events.Id || ev.MaxSelect != 1 || ev.CascadeDelete || ev.Required {
		t.Errorf("stamp.event: collection=%s max=%d cascade=%v required=%v", ev.CollectionId, ev.MaxSelect, ev.CascadeDelete, ev.Required)
	}

	ink, ok := c.Fields.GetByName("ink").(*core.SelectField)
	if !ok {
		t.Fatalf("stamp.ink mancante o di tipo sbagliato: %T", c.Fields.GetByName("ink"))
	}
	if !slices.Equal(ink.Values, []string{"black", "red", "gold", "blue"}) || ink.MaxSelect != 1 || ink.Required {
		t.Errorf("stamp.ink: values=%v max=%d required=%v", ink.Values, ink.MaxSelect, ink.Required)
	}

	prompt, ok := c.Fields.GetByName("prompt").(*core.TextField)
	if !ok || !prompt.Hidden {
		t.Errorf("stamp.prompt deve esistere ed essere nascosto: %#v", c.Fields.GetByName("prompt"))
	}

	if err := upStampEvent(app); err != nil {
		t.Fatalf("seconda up: %v", err)
	}
}
