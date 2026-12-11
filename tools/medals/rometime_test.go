package medals

import (
	"database/sql"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	_ "modernc.org/sqlite"
)

// TestExpandRomeTime confronta ROME_TIME, eseguita da SQLite, con
// l'ora di Europe/Rome di Go: ogni ora dal 2023 al 2030, piu' i minuti
// attorno ai cambi d'ora.
func TestExpandRomeTime(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := db.Prepare(expandRomeTime("WITH t(created) AS (SELECT ?) SELECT ROME_TIME(created) FROM t"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stmt.Close() }()

	check := func(u time.Time) {
		t.Helper()
		in := u.UTC().Format("2006-01-02 15:04:05.000Z")
		var got string
		if err := stmt.QueryRow(in).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := u.In(rome).Format("2006-01-02 15:04:05"); got != want {
			t.Fatalf("ROME_TIME(%s) = %s, voglio %s", in, got, want)
		}
	}
	start := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)
	for u := start; u.Before(end); u = u.Add(time.Hour) {
		check(u)
		// a cavallo dei cambi d'ora, al minuto e al millisecondo
		if u.Hour() == 0 && (u.Month() == time.March || u.Month() == time.October) && u.Day() >= 25 {
			for d := time.Duration(0); d <= 2*time.Hour; d += time.Minute {
				check(u.Add(d))
			}
			check(u.Add(time.Hour - time.Millisecond))
		}
	}
	if strings.Contains(medalsSQL, "ROME_TIME") {
		t.Fatal("medalsSQL contiene ancora ROME_TIME non espansa")
	}
}
