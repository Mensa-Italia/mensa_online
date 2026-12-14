// Package wraptable e' la collection wraps di tools/wrap, da sola: la
// migrazione la crea senza tirarsi dietro tools/recap (i cui test importano
// le migrazioni).
package wraptable

import (
	"fmt"

	"github.com/pocketbase/pocketbase/core"
)

// Table e' la collection dei wrap.
const Table = "wraps"

// Campi della collection.
const (
	FieldYear         = "year"
	FieldTitle        = "title"
	FieldHTML         = "html"
	FieldAssets       = "assets"
	FieldStart        = "start"
	FieldEnd          = "end"
	FieldNotified     = "notified"
	FieldPreviewUsers = "preview_users"
)

// Limiti della collection: la pagina vera e' di qualche centinaio di KB (il
// motore resta tra gli asset, ma la pagina puo' portarsi dietro stili e
// codice suoi), gli asset piu' grossi sono la musica e i caratteri.
const (
	htmlMaxChars  = 4 << 20
	assetsMax     = 99
	assetMaxBytes = 30 << 20
)

// EnsureCollection crea la collection wraps se manca. Regole API tutte
// chiuse (nil = solo superuser): i soci passano dalle rotte di main/api/cs.
// Idempotente: una collection gia' presente non si tocca.
func EnsureCollection(app core.App) error {
	if existing, _ := app.FindCollectionByNameOrId(Table); existing != nil {
		return nil
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return fmt.Errorf("wrap: collection users: %w", err)
	}

	c := core.NewBaseCollection(Table)
	c.ListRule, c.ViewRule, c.CreateRule, c.UpdateRule, c.DeleteRule = nil, nil, nil, nil, nil
	c.Fields.Add(
		&core.NumberField{Name: FieldYear, OnlyInt: true, Required: true},
		&core.TextField{Name: FieldTitle, Max: 200},
		&core.TextField{Name: FieldHTML, Max: htmlMaxChars},
		&core.FileField{Name: FieldAssets, MaxSelect: assetsMax, MaxSize: assetMaxBytes},
		&core.DateField{Name: FieldStart},
		&core.DateField{Name: FieldEnd},
		&core.DateField{Name: FieldNotified},
		&core.RelationField{Name: FieldPreviewUsers, CollectionId: users.Id, MaxSelect: 999},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	c.AddIndex("idx_wraps_year", false, FieldYear, "")
	if err := app.Save(c); err != nil {
		return fmt.Errorf("wrap: creazione %s: %w", Table, err)
	}
	return nil
}

// OpensTable e' la collection di chi ha aperto un wrap: una riga per socio e
// per wrap.
const OpensTable = "wrap_opens"

// Campi di wrap_opens.
const (
	OpensFieldWrap  = "wrap"
	OpensFieldUser  = "user"
	OpensFieldCount = "count"
	OpensFieldFirst = "first_opened"
	OpensFieldLast  = "last_opened"
)

// EnsureOpensCollection crea la collection wrap_opens se manca. Regole API
// chiuse (solo superuser): le righe le scrive il server quando manda la
// pagina al socio. Un wrap cancellato porta via le sue aperture. Idempotente.
func EnsureOpensCollection(app core.App) error {
	if existing, _ := app.FindCollectionByNameOrId(OpensTable); existing != nil {
		return nil
	}
	wraps, err := app.FindCollectionByNameOrId(Table)
	if err != nil {
		return fmt.Errorf("wrap: collection %s: %w", Table, err)
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return fmt.Errorf("wrap: collection users: %w", err)
	}

	c := core.NewBaseCollection(OpensTable)
	c.ListRule, c.ViewRule, c.CreateRule, c.UpdateRule, c.DeleteRule = nil, nil, nil, nil, nil
	c.Fields.Add(
		&core.RelationField{Name: OpensFieldWrap, CollectionId: wraps.Id, MaxSelect: 1, Required: true, CascadeDelete: true},
		&core.RelationField{Name: OpensFieldUser, CollectionId: users.Id, MaxSelect: 1, Required: true, CascadeDelete: true},
		&core.NumberField{Name: OpensFieldCount, OnlyInt: true},
		&core.DateField{Name: OpensFieldFirst},
		&core.DateField{Name: OpensFieldLast},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	c.AddIndex("idx_wrap_opens_wrap_user", true, OpensFieldWrap+", "+OpensFieldUser, "")
	if err := app.Save(c); err != nil {
		return fmt.Errorf("wrap: creazione %s: %w", OpensTable, err)
	}
	return nil
}
