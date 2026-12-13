package migrations

import (
	"errors"

	"mensadb/tools/stamps"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// Timbri collegati all'evento con una relazione, non piu` per nome: ci sono
// eventi con lo stesso titolo, e alcuni timbri non sono di nessun evento
// (celebrazioni, riconoscimenti).
//
//   - stamp.event: l'evento, vuoto per i timbri liberi;
//   - stamp.ink: il colore (nero, rosso, oro, blu).
//
// I timbri esistenti vengono collegati qui da stamps.LinkEvents: nome uguale
// alla descrizione e, tra eventi omonimi, le date (creazione del timbro subito
// dopo l'evento, poi i riscatti). Quelli che restano ambigui finiscono nel
// log e si sistemano dalla dashboard. Il colore dei timbri esistenti non si
// riempie qui: va letta ogni immagine dallo storage, lo fa
// stamps.BackfillInk in background all'avvio.
//
// Le viste di classifiche e medaglie continuano a collegare per nome: si
// passano a stamp.event in un secondo momento.

func init() {
	m.Register(upStampEvent, func(app core.App) error {
		return errors.New("rollback di stamp.event non supportato: i collegamenti fatti a mano andrebbero persi")
	})
}

func upStampEvent(app core.App) error {
	if err := stamps.EnsureFields(app); err != nil {
		return err
	}

	report, err := stamps.LinkEvents(app)
	if err != nil {
		return err
	}
	app.Logger().Info("[stamps] timbri collegati agli eventi", "report", report.String())
	if len(report.Ambiguous) > 0 {
		app.Logger().Warn("[stamps] timbri non attribuiti (eventi omonimi): collegali dalla dashboard", "stamps", report.Ambiguous)
	}
	return nil
}
