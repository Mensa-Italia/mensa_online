package recap

import (
	"errors"

	"github.com/pocketbase/pocketbase/core"
)

// ErrNotImplemented: il calcolo vero non c'e' ancora.
var ErrNotImplemented = errors.New("recap: calcolo non ancora implementato")

// ErrUserNotFound: nessun socio con quell'id.
var ErrUserNotFound = errors.New("recap: socio non trovato")

// Build calcola il recap del socio userID per l'anno solare year.
func Build(app core.App, userID string, year int) (*Recap, error) {
	return nil, ErrNotImplemented
}
