package adminui

import (
	"fmt"
	"net/http"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Pagina "Sistema": un cruscotto in sola lettura per capire al volo se
// qualcosa si e` fermato. Tutto si ricava da dati locali (DB, log di
// PocketBase, file nella cartella dati, configurazione d'ambiente): nessuna
// chiamata a servizi esterni, nessuna scrittura. Delle variabili d'ambiente
// si dice solo se sono impostate, mai il valore.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/system", sysGetStatus)
	})
}

// sysProcessStart e` l'avvio del processo (piu` o meno: l'init del pacchetto).
var sysProcessStart = time.Now()

// Stati di un componente, dal piu` grave.
const (
	sysStError   = "error"   // rosso: l'ultimo esito e` un errore, o manca qualcosa di indispensabile
	sysStWarn    = "warn"    // giallo: in ritardo, avvisi, configurazione sospetta
	sysStOK      = "ok"      // verde
	sysStUnknown = "unknown" // grigio: l'esito non si puo` ricavare dai dati che abbiamo
	sysStOff     = "off"     // spento da configurazione
	sysStInfo    = "info"    // solo informativo (cron manuali, contatori)
)

var sysStatusRank = map[string]int{sysStError: 5, sysStWarn: 4, sysStOK: 1, sysStUnknown: 2, sysStOff: 0, sysStInfo: 0}

type sysFact struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Status string `json:"status,omitempty"`
	// Href, se c'e`, e` un link interno alla dashboard (#/...).
	Href string `json:"href,omitempty"`
}

type sysComponent struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	About  string `json:"about"`
	Status string `json:"status"`
	// Reason spiega il colore, con la soglia usata.
	Reason string `json:"reason"`

	// Cron, se il componente e` un job di app.Cron().
	CronID   string `json:"cron_id,omitempty"`
	Schedule string `json:"schedule,omitempty"`
	NextRun  string `json:"next_run,omitempty"`
	Manual   bool   `json:"manual,omitempty"`

	LastOK    *sysLog `json:"last_ok,omitempty"`
	LastWarn  *sysLog `json:"last_warn,omitempty"`
	LastError *sysLog `json:"last_error,omitempty"`
	LastStart *sysLog `json:"last_start,omitempty"`

	Facts []sysFact `json:"facts,omitempty"`
	// LogsFilter e` il filtro per la pagina Logs (#/logs?filter=...).
	LogsFilter string `json:"logs_filter,omitempty"`
}

// raise cambia lo stato solo verso uno piu` grave (o da sconosciuto a
// qualcosa di noto).
func (c *sysComponent) raise(status, reason string) {
	if sysStatusRank[status] > sysStatusRank[c.Status] || c.Status == "" {
		c.Status, c.Reason = status, reason
	}
}

func (c *sysComponent) fact(label, value string) {
	c.Facts = append(c.Facts, sysFact{Label: label, Value: value})
}

func (c *sysComponent) factS(label, value, status string) {
	c.Facts = append(c.Facts, sysFact{Label: label, Value: value, Status: status})
}

type sysGroup struct {
	Key        string          `json:"key"`
	Title      string          `json:"title"`
	Components []*sysComponent `json:"components"`
}

type sysCount struct {
	Label  string `json:"label"`
	Value  int64  `json:"value"`
	Of     int64  `json:"of,omitempty"`
	Hint   string `json:"hint,omitempty"`
	Status string `json:"status,omitempty"`
	Href   string `json:"href,omitempty"`
}

type sysService struct {
	Name       string `json:"name"`
	Configured bool   `json:"configured"`
	Required   bool   `json:"required,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Status     string `json:"status"`
}

type sysLogsInfo struct {
	MaxDays  int    `json:"max_days"`
	MinLevel int    `json:"min_level"`
	Oldest   string `json:"oldest,omitempty"`
	// WindowHours e` quanto indietro arrivano i log conservati.
	WindowHours float64 `json:"window_hours"`
	// InfoTracked e` false se il livello minimo scarta i messaggi info, che
	// sono quelli con cui i job dicono di essere andati a buon fine.
	InfoTracked bool `json:"info_tracked"`
}

type systemResponse struct {
	Generated     string          `json:"generated"`
	Build         sysBuildInfo    `json:"build"`
	Logs          sysLogsInfo     `json:"logs"`
	Summary       map[string]int  `json:"summary"`
	Groups        []*sysGroup     `json:"groups"`
	Counts        []sysCount      `json:"counts"`
	Services      []sysService    `json:"services"`
	Errors24h     []sysErrorGroup `json:"errors_24h"`
	RequestErrors int             `json:"request_errors_24h"`
	// Problems sono le letture non riuscite: meglio dirlo che mostrare
	// uno stato inventato.
	Problems []string `json:"problems,omitempty"`
}

func sysGetStatus(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, sysCollect(e.App, time.Now()))
}

// sysChecker raccoglie lo stato; un'istanza per richiesta.
type sysChecker struct {
	app  core.App
	now  time.Time
	logs *sysLogReader
	// jobs sono i cron registrati, id -> espressione.
	jobs map[string]string
	// window e` quanto indietro arrivano i log conservati.
	window      time.Duration
	infoTracked bool
	problems    []string
	// cache degli ultimi esiti, per i componenti che leggono quelli di altri
	lastCache map[string]*sysLog
}

func sysCollect(app core.App, now time.Time) systemResponse {
	c := &sysChecker{
		app:       app,
		now:       now,
		logs:      &sysLogReader{app: app},
		jobs:      map[string]string{},
		lastCache: map[string]*sysLog{},
	}
	for _, j := range app.Cron().Jobs() {
		c.jobs[j.Id()] = j.Expression()
	}

	ls := app.Settings().Logs
	c.infoTracked = ls.MinLevel <= sysLevelInfo && ls.MaxDays > 0
	li := sysLogsInfo{MaxDays: ls.MaxDays, MinLevel: ls.MinLevel, InfoTracked: c.infoTracked}
	if oldest := c.logs.oldest(); !oldest.IsZero() {
		li.Oldest = sysDtString(oldest)
		c.window = now.Sub(oldest)
	}
	if maxWin := time.Duration(ls.MaxDays) * 24 * time.Hour; c.window > maxWin {
		c.window = maxWin
	}
	li.WindowHours = c.window.Hours()

	resp := systemResponse{
		Generated: sysDtString(now),
		Build:     sysReadBuildInfo(app, now),
		Logs:      li,
		Groups:    c.groups(),
	}
	resp.Counts = c.counts()
	resp.Services = c.services()
	resp.Errors24h = c.logs.topErrors(now.Add(-24*time.Hour), 10)
	resp.RequestErrors = c.logs.requestErrors(now.Add(-24 * time.Hour))

	resp.Summary = map[string]int{}
	for _, g := range resp.Groups {
		for _, comp := range g.Components {
			resp.Summary[comp.Status]++
		}
	}
	resp.Problems = append(c.problems, c.logs.errs...)
	return resp
}

// ---------------------------------------------------------------------
// Componenti ricavati dai log

// sysLogSpec descrive un componente il cui stato viene dai log, di solito un
// job di app.Cron(). I prefissi sono quelli dei messaggi che scrive con
// app.Logger(); il livello dice che cosa significano: info = esito
// positivo, warn = avviso, error = errore.
type sysLogSpec struct {
	Key   string
	Title string
	About string
	// CronID e` l'id del job in main/crons/crontasks.go, se e` un cron.
	CronID string
	// OK sono i messaggi (a livello info) di esito positivo. Vuoto = il
	// job non registra quando va a buon fine.
	OK []string
	// Fail sono i messaggi di avviso e di errore (a livello warn/error;
	// anche OK e` cercato a quei livelli).
	Fail []string
	// Start sono i messaggi che segnano solo l'avvio.
	Start []string
	// Sparse: l'esito positivo si registra solo quando c'era qualcosa da
	// fare, quindi la sua assenza non vuol dire che il job sia fermo.
	Sparse bool
	// OneShot: gira all'avvio o a mano, non ha un ciclo.
	OneShot bool
	// Period sostituisce il ciclo ricavato dalla pianificazione (es. lo
	// snapshot della classifica: il cron e` orario, ma agisce una volta
	// al giorno).
	Period time.Duration
	// Switch e` la chiave di configs che lo accende ("true"); spento,
	// lo stato e` "off".
	Switch string
	// Extra aggiunge fatti e puo` alzare lo stato.
	Extra func(c *sysChecker, comp *sysComponent, period time.Duration)
}

// sysGrace e` il margine sopra i due cicli: un job che parte all'ora giusta
// e scrive l'esito alla fine.
const sysGrace = 15 * time.Minute

func (c *sysChecker) fromLogs(s sysLogSpec) *sysComponent {
	comp := &sysComponent{Key: s.Key, Title: s.Title, About: s.About, CronID: s.CronID}

	var period time.Duration
	manual := s.OneShot
	if s.CronID != "" {
		expr, ok := c.jobs[s.CronID]
		if !ok {
			comp.raise(sysStWarn, fmt.Sprintf("Il cron %q non è registrato: è stato rinominato o tolto da crontasks.go, va aggiornato anche il catalogo di questa pagina.", s.CronID))
		} else {
			comp.Schedule = expr
			if runs, err := sysNextRuns(expr, c.now, 1); err == nil && len(runs) > 0 {
				comp.NextRun = sysDtString(runs[0])
				period = sysCronPeriod(expr, c.now)
			} else {
				manual = true
			}
		}
	}
	if s.Period > 0 {
		period = s.Period
	}
	comp.Manual = manual && s.CronID != ""

	all := append(append([]string{}, s.OK...), s.Fail...)
	comp.LastOK = c.logs.last(s.OK, -100, sysLevelWarn-1)
	comp.LastWarn = c.logs.last(all, sysLevelWarn, sysLevelError-1)
	comp.LastError = c.logs.last(all, sysLevelError, 100)
	comp.LastStart = c.logs.last(s.Start, -100, 100)
	comp.LogsFilter = sysLogsFilter(append(all, s.Start...))
	c.lastCache[s.Key] = comp.LastOK

	if comp.Status == "" {
		c.judge(comp, s, period, manual)
	}

	if s.Switch != "" {
		v, _, _ := c.config(s.Switch)
		comp.fact("Interruttore "+s.Switch, sysOnOff(v == "true"))
		if v != "true" && comp.Status != sysStError {
			comp.Status = sysStOff
			comp.Reason = fmt.Sprintf("Spento: in configs %s non vale \"true\".", s.Switch)
		}
	}
	if s.Extra != nil {
		s.Extra(c, comp, period)
	}
	return comp
}

func (c *sysChecker) judge(comp *sysComponent, s sysLogSpec, period time.Duration, manual bool) {
	threshold := 2*period + sysGrace
	// Un avviso o un errore scritto poco prima dell'ultimo esito positivo
	// appartiene allo stesso giro (es. la riconciliazione dell'indice
	// scrive sette righe, alcune OK e altre no).
	sameRun := 10 * time.Minute
	if period > 0 && period/2 < sameRun {
		sameRun = period / 2
	}
	afterOK := func(l *sysLog) bool {
		return l != nil && (comp.LastOK == nil || l.at.After(comp.LastOK.at.Add(-sameRun)))
	}
	tracked := len(s.OK) > 0 && c.infoTracked

	switch {
	case manual:
		switch {
		case afterOK(comp.LastError):
			comp.raise(sysStError, "L'ultimo giro registrato è finito con un errore.")
		case tracked && comp.LastOK != nil:
			comp.raise(sysStOK, "L'ultimo giro registrato è andato a buon fine ("+sysAgo(c.now, comp.LastOK.at)+").")
		case afterOK(comp.LastWarn):
			comp.raise(sysStWarn, "L'ultimo giro registrato ha lasciato avvisi.")
		case s.CronID != "":
			comp.raise(sysStInfo, "Si lancia a mano dalla pagina Crons; nessun errore nei log conservati.")
		default:
			comp.raise(sysStInfo, "Gira all'avvio; nessun errore nei log conservati.")
		}

	case tracked:
		// un job "sparse" puo` non scrivere mai piu` un esito positivo: un
		// suo errore vecchio di due cicli non resta rosso per sempre
		staleSparseErr := s.Sparse && comp.LastError != nil && c.now.Sub(comp.LastError.at) > threshold
		switch {
		case afterOK(comp.LastError) && !staleSparseErr:
			comp.raise(sysStError, "L'ultimo esito registrato è un errore.")
		case comp.LastOK == nil && c.window < threshold:
			comp.raise(sysStUnknown, fmt.Sprintf("I log conservati coprono %s, meno di due cicli (%s): non si può dire.", sysDur(c.window), sysDur(threshold)))
		case comp.LastOK == nil && s.Sparse:
			comp.raise(sysStUnknown, "Registra un esito solo quando ha qualcosa da fare: nessuno nei log conservati ("+sysDur(c.window)+").")
		case comp.LastOK == nil:
			comp.raise(sysStWarn, fmt.Sprintf("Nessun esito positivo nei log conservati (%s, più di due cicli).", sysDur(c.window)))
		case c.now.Sub(comp.LastOK.at) > threshold && s.Sparse:
			comp.raise(sysStUnknown, "Ultimo esito positivo "+sysAgo(c.now, comp.LastOK.at)+"; registra un esito solo quando ha qualcosa da fare.")
		case c.now.Sub(comp.LastOK.at) > threshold:
			comp.raise(sysStWarn, fmt.Sprintf("Ultimo esito positivo %s: più di due cicli (soglia %s).", sysAgo(c.now, comp.LastOK.at), sysDur(threshold)))
		case afterOK(comp.LastWarn):
			comp.raise(sysStWarn, "Avvisi nell'ultimo giro.")
		default:
			comp.raise(sysStOK, fmt.Sprintf("Ultimo esito positivo %s (soglia: due cicli, %s).", sysAgo(c.now, comp.LastOK.at), sysDur(threshold)))
		}

	default:
		why := "Il job non registra quando va a buon fine"
		if len(s.OK) > 0 && !c.infoTracked {
			why = "Il livello minimo dei log scarta i messaggi info, quelli degli esiti positivi"
		}
		switch {
		case comp.LastError != nil && (period == 0 || c.now.Sub(comp.LastError.at) < threshold):
			comp.raise(sysStError, why+"; c'è un errore negli ultimi due cicli.")
		case len(s.Start) > 0 && comp.LastStart != nil && period > 0 && c.now.Sub(comp.LastStart.at) > threshold:
			comp.raise(sysStWarn, fmt.Sprintf("Ultimo avvio %s: più di due cicli (soglia %s).", sysAgo(c.now, comp.LastStart.at), sysDur(threshold)))
		case len(s.Start) > 0 && comp.LastStart == nil && period > 0 && c.window >= threshold:
			comp.raise(sysStWarn, "Nessun avvio nei log conservati ("+sysDur(c.window)+").")
		case len(s.Fail) > 0:
			comp.raise(sysStUnknown, why+" (solo gli errori finiscono nei log): nessun errore negli ultimi due cicli.")
		default:
			comp.raise(sysStUnknown, why+".")
		}
	}
}

// ---------------------------------------------------------------------
// Letture dal DB

// config legge una chiave di configs: valore, ultima modifica, se c'e`.
func (c *sysChecker) config(key string) (string, time.Time, bool) {
	var row struct {
		Value   string         `db:"value"`
		Updated types.DateTime `db:"updated"`
	}
	err := c.app.DB().
		Select("value", "updated").
		From("configs").
		Where(dbx.HashExp{"key": key}).
		Limit(1).
		One(&row)
	if err != nil {
		if !sysIsNoRows(err) {
			c.problem("configs." + key + ": " + err.Error())
		}
		return "", time.Time{}, false
	}
	return row.Value, row.Updated.Time(), true
}

// count esegue una SELECT COUNT(*) (o un altro intero) e ritorna -1 se
// fallisce, per esempio se la tabella non c'e`.
func (c *sysChecker) count(label, sql string, params dbx.Params) int64 {
	var n int64
	if err := c.app.DB().NewQuery(sql).Bind(params).Row(&n); err != nil {
		c.problem(label + ": " + err.Error())
		return -1
	}
	return n
}

// maxTime legge un MAX(colonna data); zero se non ci sono righe.
func (c *sysChecker) maxTime(label, sql string, params dbx.Params) time.Time {
	var v *string
	if err := c.app.DB().NewQuery(sql).Bind(params).Row(&v); err != nil {
		c.problem(label + ": " + err.Error())
		return time.Time{}
	}
	if v == nil || *v == "" {
		return time.Time{}
	}
	dt, err := types.ParseDateTime(*v)
	if err != nil {
		return time.Time{}
	}
	return dt.Time()
}

func (c *sysChecker) problem(s string) {
	c.problems = append(c.problems, s)
}

// ---------------------------------------------------------------------
// Formattazione

func sysDtString(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(types.DefaultDateLayout)
}

// sysDur scrive una durata in italiano, alla buona: "45 min", "6 h 15 min",
// "3 g 2 h".
func sysDur(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	switch {
	case d < time.Minute:
		return "meno di un minuto"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		h := int(d.Hours())
		if m := int(d.Minutes()) % 60; m > 0 && h < 10 {
			return fmt.Sprintf("%d h %d min", h, m)
		}
		return fmt.Sprintf("%d h", h)
	default:
		days := int(d.Hours()) / 24
		if h := int(d.Hours()) % 24; h > 0 && days < 10 {
			return fmt.Sprintf("%d g %d h", days, h)
		}
		return fmt.Sprintf("%d g", days)
	}
}

func sysAgo(now, t time.Time) string {
	return sysDur(now.Sub(t)) + " fa"
}

func sysOnOff(b bool) string {
	if b {
		return "acceso"
	}
	return "spento"
}

func sysYesNo(b bool) string {
	if b {
		return "sì"
	}
	return "no"
}
