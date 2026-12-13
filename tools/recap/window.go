package recap

import (
	"time"

	"mensadb/tools/season"
)

// rome e' il fuso di Roma come lo carica tools/season (con tzdata nel
// binario): l'anno, i mesi e le ore del recap si contano li'.
var rome = season.Local(time.Time{}).Location()

// localLayout e' il formato degli istanti in ora di Roma nel recap.
const localLayout = "2006-01-02T15:04"

// sqlLayout e' il formato dei parametri delle query: PocketBase salva le date
// come "2026-01-01 00:00:00.000Z", quindi il confronto come testo con questo
// prefisso da' la finestra semiaperta giusta (vedi tools/season).
const sqlLayout = "2006-01-02 15:04:05"

// window e' l'anno solare in ora di Roma, come istanti UTC: inizio compreso,
// fine esclusa. Il 31 dicembre alle 23:30 UTC e' gia' l'anno dopo.
type window struct {
	start, end time.Time
}

func yearWindow(year int) window {
	return window{
		start: time.Date(year, time.January, 1, 0, 0, 0, 0, rome).UTC(),
		end:   time.Date(year+1, time.January, 1, 0, 0, 0, 0, rome).UTC(),
	}
}

func (w window) params() map[string]any {
	return map[string]any{"start": w.start.Format(sqlLayout), "end": w.end.Format(sqlLayout)}
}
