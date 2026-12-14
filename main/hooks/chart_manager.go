package hooks

import (
	"fmt"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

// La tabella chart conta i soci attivi: una riga per socio e per periodo
// (giorno, settimana, mese), con una chiave unica. A ogni modifica di un
// record users si prova a segnare i tre periodi di oggi.
//
// Prima si inseriva e basta: dalla seconda modifica dello stesso socio nello
// stesso periodo l'indice unico respingeva la riga, con tre scritture fallite
// e tre errori nel log ogni volta. Ora una riga che c'e` gia` non si riscrive.

type chartEntry struct {
	key, data, chart string
}

// chartEntries sono le tre righe di un socio per il momento now.
func chartEntries(userID string, now time.Time) []chartEntry {
	year, week := now.ISOWeek()
	return []chartEntry{
		{
			key:   fmt.Sprintf("%s_%s", userID, now.Format("2006-01-02")),
			data:  now.Format("2006-01-02"),
			chart: "users_login",
		},
		{
			key:   fmt.Sprintf("%s_%d-%d-week", userID, year, week),
			data:  fmt.Sprintf("%d-%d", year, week),
			chart: "users_login_week",
		},
		{
			key:   fmt.Sprintf("%s_%d-%d-month", userID, now.Year(), now.Month()),
			data:  fmt.Sprintf("%d-%d", now.Year(), now.Month()),
			chart: "users_login_month",
		},
	}
}

// chartSeen ricorda le chiavi gia` segnate in questo processo, cosi` le
// modifiche successive dello stesso socio non toccano nemmeno il database. Si
// svuota al cambio di giorno: le chiavi di ieri non servono piu`.
var chartSeen = struct {
	sync.Mutex
	day  string
	keys map[string]struct{}
}{keys: map[string]struct{}{}}

func chartIsSeen(key, day string) bool {
	chartSeen.Lock()
	defer chartSeen.Unlock()
	if chartSeen.day != day {
		chartSeen.day = day
		chartSeen.keys = map[string]struct{}{}
	}
	_, ok := chartSeen.keys[key]
	return ok
}

func chartMarkSeen(key, day string) {
	chartSeen.Lock()
	defer chartSeen.Unlock()
	if chartSeen.day == day {
		chartSeen.keys[key] = struct{}{}
	}
}

// addToChart segna la riga se manca. Ritorna true se l'ha scritta adesso.
func addToChart(app core.App, entry chartEntry) (bool, error) {
	collection, err := app.FindCollectionByNameOrId("chart")
	if err != nil {
		return false, fmt.Errorf("collection chart: %w", err)
	}
	if _, err := app.FindFirstRecordByData(collection, "key", entry.key); err == nil {
		return false, nil
	}
	record := core.NewRecord(collection)
	record.Set("key", entry.key)
	record.Set("data", entry.data)
	record.Set("chart", entry.chart)
	if err := app.Save(record); err != nil {
		// Due modifiche dello stesso socio nello stesso istante: l'altra
		// l'ha scritta per prima, e a noi resta l'indice unico. Va bene cosi`.
		if _, findErr := app.FindFirstRecordByData(collection, "key", entry.key); findErr == nil {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// logUserChart segna i periodi di now per il socio, saltando quelli gia`
// segnati.
func logUserChart(app core.App, userID string, now time.Time) {
	day := now.Format("2006-01-02")
	for _, entry := range chartEntries(userID, now) {
		if chartIsSeen(entry.key, day) {
			continue
		}
		if _, err := addToChart(app, entry); err != nil {
			app.Logger().Error("chart: riga non salvata", "key", entry.key, "err", err)
			continue
		}
		chartMarkSeen(entry.key, day)
	}
}

func LogUserChart(e *core.RecordEvent) error {
	app, userID, now := e.App, e.Record.Id, time.Now()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				app.Logger().Error("chart: panic", "panic", r)
			}
		}()
		logUserChart(app, userID, now)
	}()
	return nil
}
