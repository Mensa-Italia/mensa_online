package migrations

import (
	"mensadb/tools/wrap/wraptable"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// La tabella wraps (tools/wrap): il recap di fine anno come lo vede il socio
// nell'app, una riga per anno con pagina, file, finestra di visibilita' e
// stato della notifica. Regole API chiuse: i soci passano da /api/cs/wrap.
//
// Qui si crea solo la collection. La riga del 2026 con la pagina e i suoi
// file la crea wrap.EnsureInitial all'avvio del server: salvare file da una
// migrazione vorrebbe lo storage (S3 in produzione) gia' pronto, e un errore
// li' fermerebbe l'avvio. Idempotente.

func init() {
	m.Register(wraptable.EnsureCollection, func(app core.App) error {
		if c, _ := app.FindCollectionByNameOrId(wraptable.Table); c != nil {
			return app.Delete(c)
		}
		return nil
	})
}
