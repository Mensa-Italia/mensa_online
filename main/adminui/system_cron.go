package adminui

import (
	"time"

	"github.com/pocketbase/pocketbase/tools/cron"
)

// Il cron di PocketBase conta in UTC (cron.New, e il repo non chiama
// SetTimezone): le pianificazioni di crontasks.go sono orari UTC.
var sysCronLocation = time.UTC

// sysNextRuns calcola le prossime n esecuzioni di un'espressione cron dopo
// from, con la stessa semantica di cron.Schedule.IsDue (giorno del mese E
// giorno della settimana, non OR come nel cron classico). Cerca al massimo
// un anno avanti: "0 0 31 2 *" (i cron "manuali") non ne ha nessuna.
func sysNextRuns(expr string, from time.Time, n int) ([]time.Time, error) {
	s, err := cron.NewSchedule(expr)
	if err != nil {
		return nil, err
	}
	t := from.In(sysCronLocation).Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(1, 0, 1)
	out := make([]time.Time, 0, n)
	for len(out) < n && t.Before(limit) {
		y, mo, d := t.Date()
		switch {
		case !sysHas(s.Months, int(mo)):
			t = time.Date(y, mo+1, 1, 0, 0, 0, 0, sysCronLocation)
		case !sysHas(s.Days, d) || !sysHas(s.DaysOfWeek, int(t.Weekday())):
			t = time.Date(y, mo, d+1, 0, 0, 0, 0, sysCronLocation)
		case !sysHas(s.Hours, t.Hour()):
			t = time.Date(y, mo, d, t.Hour()+1, 0, 0, 0, sysCronLocation)
		case !sysHas(s.Minutes, t.Minute()):
			t = t.Add(time.Minute)
		default:
			out = append(out, t)
			t = t.Add(time.Minute)
		}
	}
	return out, nil
}

func sysHas(m map[int]struct{}, v int) bool {
	_, ok := m[v]
	return ok
}

// sysCronPeriod e` il buco piu` lungo fra due esecuzioni consecutive nella
// prossima settimana abbondante: per "0 6-20 * * *" sono le 10 ore della
// notte, non l'ora di giorno. Zero se il cron non gira mai da solo.
func sysCronPeriod(expr string, from time.Time) time.Duration {
	runs, err := sysNextRuns(expr, from, 500)
	if err != nil || len(runs) == 0 {
		return 0
	}
	if len(runs) == 1 {
		// una volta l'anno o giu` di li`
		return 366 * 24 * time.Hour
	}
	var maxGap time.Duration
	for i := 1; i < len(runs); i++ {
		if g := runs[i].Sub(runs[i-1]); g > maxGap {
			maxGap = g
		}
		if runs[i].Sub(runs[0]) > 8*24*time.Hour {
			break
		}
	}
	return maxGap
}
