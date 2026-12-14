// Package wrap e' il recap di fine anno come lo vede il socio nell'app: una
// riga della tabella wraps per anno, con la pagina (html con le maniglie
// {{wrap:...}}), i file che carica, la finestra in cui e' visibile e la
// notifica "disponibile".
//
// I dati sono quelli di tools/recap (recap.Build): qui si riempie la pagina,
// si decide chi la vede e quando, e si servono i suoi file e le immagini dei
// timbri senza intestazioni di autenticazione, perche' la vista web dell'app
// non le manda. La collection sta in tools/wrap/wraptable.
package wrap

import (
	"github.com/pocketbase/pocketbase/core"

	"mensadb/tools/wrap/wraptable"
)

// Table e' la collection dei wrap.
const Table = wraptable.Table

// Campi della collection.
const (
	FieldYear         = wraptable.FieldYear
	FieldTitle        = wraptable.FieldTitle
	FieldHTML         = wraptable.FieldHTML
	FieldAssets       = wraptable.FieldAssets
	FieldStart        = wraptable.FieldStart
	FieldEnd          = wraptable.FieldEnd
	FieldNotified     = wraptable.FieldNotified
	FieldPreviewUsers = wraptable.FieldPreviewUsers
)

// EnsureCollection crea la collection wraps se manca (wraptable.EnsureCollection).
func EnsureCollection(app core.App) error { return wraptable.EnsureCollection(app) }
