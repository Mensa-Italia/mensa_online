package leaderboard

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// RegionScore e' una riga della classifica delle regioni calcolata su una
// finestra qualunque.
type RegionScore struct {
	ID        string // la sede (local_offices)
	Name      string
	Region    string // local_offices.region, come lo mostra la classifica
	RegionKey string // il nome accorpato, come positions.state
	Position  int
	Score     int
	// Participation ed Events servono solo a ordinare i pari merito.
	Participation int
	Events        int
}

// RegionsBetween calcola la classifica delle regioni sugli eventi e sui
// timbri tra start (compreso) ed end (escluso), istanti UTC nel formato delle
// query ("2006-01-02 15:04:05"). E` la stessa query della classifica
// stagionale (sql/regioni.sql), che ha la finestra come unico parametro: chi
// vuole la regione migliore di un periodo diverso dalla stagione (il recap
// la vuole sull'anno solare) ottiene lo stesso calcolo, non una sua
// approssimazione. Non tocca le tabelle delle classifiche.
//
// L'ordine e` quello con cui l'app mostra la classifica: punti, e dentro un
// pari merito partecipazione, poi eventi (poi il nome, perche' sia stabile).
func RegionsBetween(app core.App, start, end string) ([]RegionScore, error) {
	var rows []dbx.NullStringMap
	if err := app.DB().NewQuery(regionsSQL).Bind(dbx.Params{"start": start, "end": end}).All(&rows); err != nil {
		return nil, fmt.Errorf("classifica delle regioni: %w", err)
	}
	num := func(row dbx.NullStringMap, column string) int {
		n, _ := strconv.Atoi(row[column].String)
		return n
	}
	out := make([]RegionScore, 0, len(rows))
	for _, row := range rows {
		out = append(out, RegionScore{
			ID:            row["id"].String,
			Name:          row["name"].String,
			Region:        row["region"].String,
			RegionKey:     row["region_key"].String,
			Position:      num(row, "position"),
			Score:         num(row, "score"),
			Participation: num(row, "participation"),
			Events:        num(row, "events_total"),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.Score != b.Score:
			return a.Score > b.Score
		case a.Participation != b.Participation:
			return a.Participation > b.Participation
		case a.Events != b.Events:
			return a.Events > b.Events
		}
		return a.Name < b.Name
	})
	return out, nil
}
