package migrations

import (
	"mensadb/tools/wrap/wraptable"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// La tabella wrap_opens (tools/wrap): chi ha aperto un wrap, una riga per
// socio e per wrap con la prima apertura, l'ultima e quante volte. La
// riempie il server quando manda la pagina al socio (GET
// /api/cs/wrap/{id}/html). Regole API chiuse. Idempotente.

func init() {
	m.Register(wraptable.EnsureOpensCollection, func(app core.App) error {
		if c, _ := app.FindCollectionByNameOrId(wraptable.OpensTable); c != nil {
			return app.Delete(c)
		}
		return nil
	})
}
