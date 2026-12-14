package migrations

import (
	"strings"
	"testing"

	wrap "mensadb/tools/wrap/wraptable"

	"github.com/pocketbase/pocketbase/core"
)

// wraps: regole tutte chiuse, html che regge centinaia di KB, assets
// multipli, preview_users verso users; la seconda up non cambia niente.
func TestWrapsSchema(t *testing.T) {
	app := newMigratedApp(t)

	c, err := app.FindCollectionByNameOrId(wrap.Table)
	if err != nil {
		t.Fatal(err)
	}
	for name, rule := range map[string]*string{"list": c.ListRule, "view": c.ViewRule, "create": c.CreateRule, "update": c.UpdateRule, "delete": c.DeleteRule} {
		if rule != nil {
			t.Errorf("regola %s aperta: %q", name, *rule)
		}
	}

	html, ok := c.Fields.GetByName(wrap.FieldHTML).(*core.TextField)
	if !ok || html.Max < 1<<20 {
		t.Errorf("html deve reggere testi lunghi: %#v", c.Fields.GetByName(wrap.FieldHTML))
	}
	assets, ok := c.Fields.GetByName(wrap.FieldAssets).(*core.FileField)
	if !ok || assets.MaxSelect < 20 || assets.MaxSize < 5<<20 {
		t.Errorf("assets: %#v", c.Fields.GetByName(wrap.FieldAssets))
	}
	users, _ := app.FindCollectionByNameOrId("users")
	preview, ok := c.Fields.GetByName(wrap.FieldPreviewUsers).(*core.RelationField)
	if !ok || preview.CollectionId != users.Id || preview.MaxSelect < 2 {
		t.Errorf("preview_users: %#v", c.Fields.GetByName(wrap.FieldPreviewUsers))
	}
	for _, name := range []string{wrap.FieldStart, wrap.FieldEnd, wrap.FieldNotified} {
		if _, ok := c.Fields.GetByName(name).(*core.DateField); !ok {
			t.Errorf("%s deve essere una data: %#v", name, c.Fields.GetByName(name))
		}
	}
	if _, ok := c.Fields.GetByName(wrap.FieldYear).(*core.NumberField); !ok {
		t.Errorf("year deve essere un numero")
	}

	// una pagina da 600 KB si salva
	r := core.NewRecord(c)
	r.Set(wrap.FieldYear, 2026)
	r.Set(wrap.FieldHTML, strings.Repeat("<p>wrap</p>", 60<<10))
	if err := app.Save(r); err != nil {
		t.Fatalf("html lungo: %v", err)
	}

	if err := wrap.EnsureCollection(app); err != nil {
		t.Fatalf("seconda up: %v", err)
	}
}

// wrap_opens: regole chiuse, una riga sola per socio e per wrap; la seconda
// up non cambia niente.
func TestWrapOpensSchema(t *testing.T) {
	app := newMigratedApp(t)

	c, err := app.FindCollectionByNameOrId(wrap.OpensTable)
	if err != nil {
		t.Fatal(err)
	}
	for name, rule := range map[string]*string{"list": c.ListRule, "view": c.ViewRule, "create": c.CreateRule, "update": c.UpdateRule, "delete": c.DeleteRule} {
		if rule != nil {
			t.Errorf("regola %s aperta: %q", name, *rule)
		}
	}
	wraps, _ := app.FindCollectionByNameOrId(wrap.Table)
	users, _ := app.FindCollectionByNameOrId("users")
	if f, ok := c.Fields.GetByName(wrap.OpensFieldWrap).(*core.RelationField); !ok || f.CollectionId != wraps.Id || !f.CascadeDelete {
		t.Errorf("wrap: %#v", c.Fields.GetByName(wrap.OpensFieldWrap))
	}
	if f, ok := c.Fields.GetByName(wrap.OpensFieldUser).(*core.RelationField); !ok || f.CollectionId != users.Id {
		t.Errorf("user: %#v", c.Fields.GetByName(wrap.OpensFieldUser))
	}
	unique := false
	for _, idx := range c.Indexes {
		if strings.Contains(idx, "UNIQUE") && strings.Contains(idx, wrap.OpensFieldWrap) && strings.Contains(idx, wrap.OpensFieldUser) {
			unique = true
		}
	}
	if !unique {
		t.Errorf("manca l'indice unico su wrap e user: %v", c.Indexes)
	}

	if err := wrap.EnsureOpensCollection(app); err != nil {
		t.Fatalf("seconda up: %v", err)
	}
}
