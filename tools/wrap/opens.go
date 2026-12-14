package wrap

import (
	"fmt"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"mensadb/tools/wrap/wraptable"
)

// OpensTable e' la collection di chi ha aperto un wrap.
const OpensTable = wraptable.OpensTable

// Campi di wrap_opens.
const (
	OpensFieldWrap  = wraptable.OpensFieldWrap
	OpensFieldUser  = wraptable.OpensFieldUser
	OpensFieldCount = wraptable.OpensFieldCount
	OpensFieldFirst = wraptable.OpensFieldFirst
	OpensFieldLast  = wraptable.OpensFieldLast
)

// EnsureOpensCollection crea la collection wrap_opens se manca.
func EnsureOpensCollection(app core.App) error { return wraptable.EnsureOpensCollection(app) }

// RecordOpen segna che il socio userID ha aperto il wrap wrapID adesso: una
// riga per socio e per wrap, con la prima apertura, l'ultima e quante volte.
// "Aperto" vuol dire che il server gli ha mandato la pagina, cioe` che l'app
// ha aperto il lettore; quanto ne ha guardato non si sa.
func RecordOpen(app core.App, wrapID, userID string, now time.Time) error {
	if wrapID == "" || userID == "" {
		return nil
	}
	if bumped, err := bumpOpen(app, wrapID, userID, now); err != nil || bumped {
		return err
	}

	c, err := app.FindCollectionByNameOrId(OpensTable)
	if err != nil {
		return fmt.Errorf("wrap: collection %s: %w", OpensTable, err)
	}
	r := core.NewRecord(c)
	r.Set(OpensFieldWrap, wrapID)
	r.Set(OpensFieldUser, userID)
	r.Set(OpensFieldCount, 1)
	r.Set(OpensFieldFirst, now.UTC())
	r.Set(OpensFieldLast, now.UTC())
	if saveErr := app.Save(r); saveErr != nil {
		// Due aperture dello stesso socio nello stesso istante: l'altra ha
		// creato la riga per prima e a questa resta l'indice unico. Si conta
		// li`, senza errore.
		if bumped, err := bumpOpen(app, wrapID, userID, now); err == nil && bumped {
			return nil
		}
		return fmt.Errorf("wrap: apertura di %s per %s: %w", wrapID, userID, saveErr)
	}
	return nil
}

// bumpOpen aggiorna la riga di quel socio per quel wrap, se c'e`: una
// apertura in piu` e l'ultima data. Il conteggio sale in una sola istruzione,
// cosi` due aperture insieme non se ne mangiano una.
func bumpOpen(app core.App, wrapID, userID string, now time.Time) (bool, error) {
	res, err := app.DB().NewQuery(`
		UPDATE {{` + OpensTable + `}}
		SET [[` + OpensFieldCount + `]] = [[` + OpensFieldCount + `]] + 1,
		    [[` + OpensFieldLast + `]] = {:now}, [[updated]] = {:now}
		WHERE [[` + OpensFieldWrap + `]] = {:wrap} AND [[` + OpensFieldUser + `]] = {:user}`).
		Bind(dbx.Params{
			"wrap": wrapID,
			"user": userID,
			"now":  now.UTC().Format("2006-01-02 15:04:05.000Z"),
		}).Execute()
	if err != nil {
		return false, fmt.Errorf("wrap: aggiornamento di %s: %w", OpensTable, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
