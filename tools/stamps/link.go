package stamps

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Finestra entro cui un timbro creato dopo un evento omonimo e` quello
// generato in automatico alla sua creazione (createEventStamp gira subito
// dopo il salvataggio dell'evento; Gemini ci mette al massimo un paio di
// minuti). Il margine prima copre orologi e arrotondamenti.
const (
	autoStampMaxDelay = 30 * time.Minute
	autoStampSkew     = 2 * time.Minute
)

// LinkReport riassume cosa ha fatto LinkEvents.
type LinkReport struct {
	// Un solo evento con quel nome.
	OnlyCandidate int
	// Piu` eventi omonimi, scelto quello creato poco prima del timbro:
	// e` il timbro generato in automatico.
	ByCreation int
	// Piu` eventi omonimi, scelta l'edizione su cui cadono i riscatti
	// (data del riscatto piu` vicina a when_start), come fanno le viste di
	// classifiche e medaglie.
	ByRedemptions int
	// Piu` eventi omonimi, niente riscatti: l'ultimo creato prima del timbro.
	ByPrecedingEvent int
	// Nessun evento con quel nome: timbri liberi, restano senza evento.
	NoEvent int
	// Timbri con piu` eventi omonimi che non si e` riusciti ad attribuire.
	Ambiguous []string
}

// Linked e` il numero di timbri collegati.
func (r *LinkReport) Linked() int {
	return r.OnlyCandidate + r.ByCreation + r.ByRedemptions + r.ByPrecedingEvent
}

func (r *LinkReport) String() string {
	return fmt.Sprintf("collegati %d (unico %d, creazione %d, riscatti %d, precedente %d), senza evento %d, ambigui %d",
		r.Linked(), r.OnlyCandidate, r.ByCreation, r.ByRedemptions, r.ByPrecedingEvent, r.NoEvent, len(r.Ambiguous))
}

// normName rende confrontabili nome dell'evento e descrizione del timbro:
// maiuscole e spazi non contano.
func normName(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

type linkEvent struct {
	ID        string
	Created   time.Time
	WhenStart time.Time
}

func parseTime(s string) time.Time {
	dt, err := types.ParseDateTime(s)
	if err != nil {
		return time.Time{}
	}
	return dt.Time()
}

// LinkEvents collega all'evento i timbri che non ne hanno uno, riconoscendolo
// dal nome (la descrizione del timbro e` il nome dell'evento) e, quando ci
// sono eventi omonimi, dalle date. Non tocca i timbri gia` collegati, quindi si
// puo` rilanciare. Scrive con UPDATE diretti: nessun hook.
func LinkEvents(app core.App) (*LinkReport, error) {
	var stampRows []struct {
		ID          string `db:"id"`
		Description string `db:"description"`
		Created     string `db:"created"`
	}
	if err := app.DB().NewQuery(
		`SELECT id, COALESCE(description, '') AS description, created FROM stamp WHERE COALESCE(event, '') = ''`,
	).All(&stampRows); err != nil {
		return nil, fmt.Errorf("lettura timbri: %w", err)
	}

	var eventRows []struct {
		ID        string `db:"id"`
		Name      string `db:"name"`
		Created   string `db:"created"`
		WhenStart string `db:"when_start"`
	}
	if err := app.DB().NewQuery(
		`SELECT id, COALESCE(name, '') AS name, created, COALESCE(when_start, '') AS when_start FROM events`,
	).All(&eventRows); err != nil {
		return nil, fmt.Errorf("lettura eventi: %w", err)
	}
	byName := map[string][]linkEvent{}
	for _, e := range eventRows {
		key := normName(e.Name)
		if key == "" {
			continue
		}
		byName[key] = append(byName[key], linkEvent{ID: e.ID, Created: parseTime(e.Created), WhenStart: parseTime(e.WhenStart)})
	}

	var redemptionRows []struct {
		Stamp   string `db:"stamp"`
		Created string `db:"created"`
	}
	if err := app.DB().NewQuery(`SELECT stamp, created FROM stamp_users`).All(&redemptionRows); err != nil {
		return nil, fmt.Errorf("lettura riscatti: %w", err)
	}
	redemptions := map[string][]time.Time{}
	for _, r := range redemptionRows {
		redemptions[r.Stamp] = append(redemptions[r.Stamp], parseTime(r.Created))
	}

	report := &LinkReport{}
	for _, st := range stampRows {
		cands := byName[normName(st.Description)]
		created := parseTime(st.Created)

		var eventID string
		switch {
		case len(cands) == 0:
			report.NoEvent++
			continue
		case len(cands) == 1:
			eventID = cands[0].ID
			report.OnlyCandidate++
		default:
			if id := pickByCreation(cands, created); id != "" {
				eventID = id
				report.ByCreation++
			} else if id := pickByRedemptions(cands, redemptions[st.ID]); id != "" {
				eventID = id
				report.ByRedemptions++
			} else if id := pickPreceding(cands, created); id != "" {
				eventID = id
				report.ByPrecedingEvent++
			} else {
				report.Ambiguous = append(report.Ambiguous, st.ID)
				continue
			}
		}

		if _, err := app.DB().NewQuery(
			`UPDATE stamp SET event = {:event} WHERE id = {:id} AND COALESCE(event, '') = ''`,
		).Bind(dbx.Params{"event": eventID, "id": st.ID}).Execute(); err != nil {
			return report, fmt.Errorf("timbro %s: %w", st.ID, err)
		}
	}
	sort.Strings(report.Ambiguous)
	return report, nil
}

// pickByCreation: l'evento creato piu` di recente fino a pochi minuti prima
// del timbro.
func pickByCreation(cands []linkEvent, stampCreated time.Time) string {
	if stampCreated.IsZero() {
		return ""
	}
	best := ""
	var bestCreated time.Time
	for _, c := range cands {
		if c.Created.IsZero() {
			continue
		}
		delay := stampCreated.Sub(c.Created)
		if delay < -autoStampSkew || delay > autoStampMaxDelay {
			continue
		}
		if best == "" || c.Created.After(bestCreated) {
			best, bestCreated = c.ID, c.Created
		}
	}
	return best
}

// pickByRedemptions: per ogni riscatto l'edizione con when_start piu`
// vicino; vince quella con piu` riscatti, "" in caso di pareggio.
func pickByRedemptions(cands []linkEvent, times []time.Time) string {
	votes := map[string]int{}
	for _, t := range times {
		if t.IsZero() {
			continue
		}
		best := ""
		var bestDist time.Duration
		for _, c := range cands {
			if c.WhenStart.IsZero() {
				continue
			}
			d := t.Sub(c.WhenStart)
			if d < 0 {
				d = -d
			}
			if best == "" || d < bestDist {
				best, bestDist = c.ID, d
			}
		}
		if best != "" {
			votes[best]++
		}
	}

	winner, top, tie := "", 0, false
	for id, n := range votes {
		switch {
		case n > top:
			winner, top, tie = id, n, false
		case n == top:
			tie = true
		}
	}
	if tie {
		return ""
	}
	return winner
}

// pickPreceding: l'ultimo evento creato prima del timbro.
func pickPreceding(cands []linkEvent, stampCreated time.Time) string {
	if stampCreated.IsZero() {
		return ""
	}
	best := ""
	var bestCreated time.Time
	for _, c := range cands {
		if c.Created.IsZero() || c.Created.After(stampCreated) {
			continue
		}
		if best == "" || c.Created.After(bestCreated) {
			best, bestCreated = c.ID, c.Created
		}
	}
	return best
}

// BackfillInk riempie il campo ink dei timbri che non ce l'hanno stimando il
// colore dall'immagine. Legge un'immagine per timbro dallo storage (S3 in
// produzione): va lanciato in background, non in una migrazione.
func BackfillInk(app core.App) (filled, failed int, err error) {
	records, err := app.FindRecordsByFilter("stamp", "ink = '' && image != ''", "-created", 0, 0)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range records {
		img, err := ReadImage(app, r)
		if err != nil {
			failed++
			continue
		}
		ink := DetectInk(img)
		if ink == "" {
			failed++
			continue
		}
		if _, err := app.DB().NewQuery(`UPDATE stamp SET ink = {:ink} WHERE id = {:id} AND COALESCE(ink, '') = ''`).
			Bind(dbx.Params{"ink": string(ink), "id": r.Id}).Execute(); err != nil {
			return filled, failed, err
		}
		filled++
	}
	return filled, failed, nil
}
