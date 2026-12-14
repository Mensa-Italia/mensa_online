package migrations

import (
	"errors"
	"fmt"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// Via le statistiche che non guardava nessuno.
//
// La tabella chart contava i soci attivi per giorno, settimana e mese: un
// hook provava a inserire tre righe a ogni modifica di un record users, con
// una chiave unica per socio e periodo. Dalla seconda modifica nello stesso
// periodo l'inserimento falliva sull'indice unico: tre scritture respinte e
// tre errori nel log ogni volta, per tutto il giorno. Le righe settimanali e
// mensili poi non le leggeva nessuna vista.
//
// Con la tabella se ne vanno le viste che la leggevano e le altre tre viste
// di statistica rimaste senza chi le usa (view_chart_state_stats_yearly aveva
// anche l'anno 2025 scritto nella query). L'hook e` tolto da main/hooks.
//
// Prima le viste, poi la tabella: PocketBase non cancella una tabella letta
// da una vista. Una collection che non c'e` (DB nuovo: non sta piu` in
// production_schema.json) si salta.
var droppedStats = []string{
	"view_chart_daily_users",
	"view_chart_weekly_users",
	"view_chart_monthly_users",
	"view_chart_state_stats_total",
	"view_chart_state_stats_yearly",
	"view_stats_events",
	"chart",
}

func init() {
	m.Register(upDropStats, func(app core.App) error {
		return errors.New("rollback non supportato: i dati di chart sono stati cancellati")
	})
}

func upDropStats(app core.App) error {
	for _, name := range droppedStats {
		c, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			continue
		}
		if err := app.Delete(c); err != nil {
			return fmt.Errorf("cancellazione di %s: %w", name, err)
		}
	}
	return nil
}
