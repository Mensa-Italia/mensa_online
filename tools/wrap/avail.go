package wrap

import (
	"database/sql"
	"errors"
	"slices"
	"time"

	"mensadb/tools/recap"

	"github.com/pocketbase/pocketbase/core"
)

// ErrNotAvailable: il wrap non esiste o quel socio adesso non lo vede.
var ErrNotAvailable = errors.New("wrap: non disponibile")

// InWindow dice se la finestra del wrap e' aperta adesso: start <= now < end.
// Con start o end vuoti la finestra e' chiusa.
func InWindow(rec *core.Record, now time.Time) bool {
	start, end := rec.GetDateTime(FieldStart), rec.GetDateTime(FieldEnd)
	if start.IsZero() || end.IsZero() {
		return false
	}
	return !now.Before(start.Time()) && now.Before(end.Time())
}

// VisibleTo dice se il socio userID vede il wrap adesso: finestra aperta,
// oppure socio tra i preview_users (che lo vedono sempre, per le prove).
//
// Chi non ha un recap (l'account di sistema) non lo vede mai: altrimenti
// l'app mostrerebbe la scheda e la pagina risponderebbe "non trovato".
func VisibleTo(rec *core.Record, userID string, now time.Time) bool {
	if !recap.HasRecap(userID) {
		return false
	}
	if userID != "" && slices.Contains(rec.GetStringSlice(FieldPreviewUsers), userID) {
		return true
	}
	return InWindow(rec, now)
}

// Current e' il wrap piu' recente che il socio vede adesso (anno piu' alto,
// poi inizio piu' recente); ErrNotAvailable se non ce n'e'.
func Current(app core.App, userID string, now time.Time) (*core.Record, error) {
	recs, err := app.FindRecordsByFilter(Table, "", "-"+FieldYear+",-"+FieldStart+",-created", 0, 0)
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		if VisibleTo(r, userID, now) {
			return r, nil
		}
	}
	return nil, ErrNotAvailable
}

// ForUser e' il wrap id, se il socio lo vede adesso; ErrNotAvailable se non
// esiste o se non lo vede.
func ForUser(app core.App, id, userID string, now time.Time) (*core.Record, error) {
	rec, err := app.FindRecordById(Table, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotAvailable
	}
	if err != nil {
		return nil, err
	}
	if !VisibleTo(rec, userID, now) {
		return nil, ErrNotAvailable
	}
	return rec, nil
}
