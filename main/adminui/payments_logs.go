package adminui

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Webhook e log: processed_webhook_events dice solo che un evento e` arrivato
// (provider, id, quando), non a cosa si riferisce ne` se e` andato a buon
// fine. Per l'esito servono i log delle richieste di PocketBase (_logs nel DB
// ausiliario), che pero` durano Logs.MaxDays giorni e senza LogAuthId non
// dicono quale socio ha fatto la richiesta.

// Gruppi di richieste che interessano la vista, riconosciuti dall'URL.
const payLogGroupExpr = `CASE
	WHEN json_extract(data, '$.url') LIKE '/api/payment/webhook%' THEN 'stripe_webhook'
	WHEN json_extract(data, '$.url') LIKE '/api/cs/webhook/%' THEN 'printful_webhook'
	WHEN json_extract(data, '$.url') LIKE '/api/cs/exapp/%-user-ticket%' THEN 'tickets'
	WHEN json_extract(data, '$.url') LIKE '/api/payment/%' THEN 'payment_api'
	ELSE '' END`

const payLogRequestCond = `json_extract(data, '$.type') = 'request' AND (` + payLogGroupExpr + `) != ''`

// messaggi del logger dell'app scritti dagli handler dei webhook
const payLogAppCond = `json_extract(data, '$.type') IS NOT 'request' AND message LIKE '%webhook%'`

type payWebhookEvent struct {
	Provider string `db:"provider" json:"provider"`
	EventID  string `db:"event_id" json:"event_id"`
	Created  string `db:"created" json:"created"`
}

type payLogEntry struct {
	ID      string `json:"id"`
	Created string `json:"created"`
	Level   int    `json:"level"`
	Message string `json:"message"`
	Group   string `json:"group,omitempty"`
	Method  string `json:"method,omitempty"`
	URL     string `json:"url,omitempty"`
	Status  int    `json:"status,omitempty"`
	Error   string `json:"error,omitempty"`
	// Detail: attributi utili dei log dell'app (err, event_id), mai il body.
	Detail string `json:"detail,omitempty"`
	// Problem: richiesta con status >= 400 o log di livello warn/error.
	Problem bool `json:"problem"`
}

func payLogGroup(url string) string {
	switch {
	case strings.HasPrefix(url, "/api/payment/webhook"):
		return "stripe_webhook"
	case strings.HasPrefix(url, "/api/cs/webhook/"):
		return "printful_webhook"
	case strings.HasPrefix(url, "/api/cs/exapp/store-user-ticket"), strings.HasPrefix(url, "/api/cs/exapp/delete-user-ticket"):
		return "tickets"
	case strings.HasPrefix(url, "/api/payment/"):
		return "payment_api"
	}
	return ""
}

// payAnyStr e payAnyInt leggono i valori di Log.Data (JSON: stringhe e float64).
func payAnyStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func payAnyInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

func payToLogEntry(l *core.Log) payLogEntry {
	e := payLogEntry{
		ID:      l.Id,
		Created: l.Created.String(),
		Level:   l.Level,
		Message: l.Message,
	}
	if payAnyStr(l.Data["type"]) == "request" {
		e.URL = payAnyStr(l.Data["url"])
		e.Method = payAnyStr(l.Data["method"])
		e.Status = payAnyInt(l.Data["status"])
		e.Error = payAnyStr(l.Data["error"])
		e.Group = payLogGroup(e.URL)
		e.Problem = e.Status >= 400
	} else {
		detail := ""
		for _, k := range []string{"err", "event_id", "ip"} {
			if v := payAnyStr(l.Data[k]); v != "" {
				if detail != "" {
					detail += " · "
				}
				detail += k + ": " + v
			}
		}
		e.Detail = detail
		e.Problem = l.Level >= int(slog.LevelWarn)
	}
	return e
}

func payFindLogs(app core.App, expr dbx.Expression, limit int) ([]payLogEntry, error) {
	var logs []*core.Log
	err := app.LogQuery().AndWhere(expr).OrderBy("created DESC").Limit(int64(limit)).All(&logs)
	if err != nil {
		return nil, err
	}
	out := make([]payLogEntry, 0, len(logs))
	for _, l := range logs {
		out = append(out, payToLogEntry(l))
	}
	return out, nil
}

func payFmtDT(t time.Time) string {
	return t.UTC().Format(types.DefaultDateLayout)
}

// payLogsInWindow: richieste dei gruppi indicati tra from e to, piu` i
// messaggi dei webhook se c'e` un gruppo di webhook.
func payLogsInWindow(app core.App, from, to time.Time, groups []string, limit int) ([]payLogEntry, error) {
	params := dbx.Params{"from": payFmtDT(from), "to": payFmtDT(to)}
	in := make([]string, 0, len(groups))
	withApp := false
	for i, g := range groups {
		k := "g" + strconv.Itoa(i)
		params[k] = g
		in = append(in, "{:"+k+"}")
		withApp = withApp || strings.HasSuffix(g, "_webhook")
	}
	cond := "(json_extract(data, '$.type') = 'request' AND (" + payLogGroupExpr + ") IN (" + strings.Join(in, ", ") + "))"
	if withApp {
		cond += " OR (" + payLogAppCond + ")"
	}
	return payFindLogs(app, dbx.NewExp("("+cond+") AND created >= {:from} AND created <= {:to}", params), limit)
}

// payUserPaymentLogs: richieste del socio sotto /api/payment, solo se
// PocketBase salva l'id di chi fa la richiesta (Logs.LogAuthId).
func payUserPaymentLogs(app core.App, userID string, limit int) ([]payLogEntry, error) {
	return payFindLogs(app, dbx.NewExp(
		"json_extract(data, '$.type') = 'request' AND json_extract(data, '$.authId') = {:uid} AND (json_extract(data, '$.url') LIKE '/api/payment/%' OR json_extract(data, '$.url') LIKE '/api/cs/exapp/%')",
		dbx.Params{"uid": userID},
	), limit)
}

func payWebhookEventsInWindow(app core.App, provider string, from, to time.Time, limit int) ([]payWebhookEvent, error) {
	out := []payWebhookEvent{}
	q := app.DB().Select("provider", "event_id", "created").From("processed_webhook_events").
		Where(dbx.NewExp("created >= {:from} AND created <= {:to}", dbx.Params{"from": payFmtDT(from), "to": payFmtDT(to)})).
		OrderBy("created ASC").Limit(int64(limit))
	if provider != "" {
		q.AndWhere(dbx.HashExp{"provider": provider})
	}
	err := q.All(&out)
	return out, err
}

// ---------------------------------------------------------------------
// salute dei webhook (scheda Anomalie)

type payProviderHealth struct {
	Provider string `db:"provider" json:"provider"`
	Last     string `db:"last" json:"last"`
	Last7    int    `db:"last7" json:"last7"`
	Last30   int    `db:"last30" json:"last30"`
	Total    int    `db:"total" json:"total"`
}

type payLogGroupStats struct {
	Group  string `db:"grp" json:"group"`
	Total  int    `db:"total" json:"total"`
	Errors int    `db:"errors" json:"errors"`
	Last   string `db:"last" json:"last"`
}

type payLogsHealth struct {
	Enabled   bool               `json:"enabled"`
	MaxDays   int                `json:"max_days"`
	LogAuthID bool               `json:"log_auth_id"`
	Groups    []payLogGroupStats `json:"groups"`
	Problems  []payLogEntry      `json:"problems"`
	Error     string             `json:"error,omitempty"`
}

type payWebhookHealth struct {
	Providers []payProviderHealth `json:"providers"`
	// PendingAfterLastStripe: pagamenti creati dopo l'ultimo webhook Stripe
	// ancora in uno stato non finale.
	PendingAfterLastStripe int           `json:"pending_after_last_stripe"`
	Anomalies              []payAnomaly  `json:"anomalies"`
	Logs                   payLogsHealth `json:"logs"`
}

func payLoadWebhookHealth(app core.App, now time.Time) (payWebhookHealth, error) {
	h := payWebhookHealth{Providers: []payProviderHealth{}, Anomalies: []payAnomaly{}}

	err := app.DB().NewQuery(`
		SELECT provider, MAX(created) AS last,
			SUM(CASE WHEN created >= {:d7} THEN 1 ELSE 0 END) AS last7,
			SUM(CASE WHEN created >= {:d30} THEN 1 ELSE 0 END) AS last30,
			COUNT(*) AS total
		FROM processed_webhook_events GROUP BY provider ORDER BY provider`).
		Bind(dbx.Params{"d7": payFmtDT(now.AddDate(0, 0, -7)), "d30": payFmtDT(now.AddDate(0, 0, -30))}).
		All(&h.Providers)
	if err != nil {
		return h, err
	}

	lastStripe := ""
	for _, p := range h.Providers {
		if p.Provider == "stripe" {
			lastStripe = p.Last
		}
	}

	// pagamenti creati dopo l'ultimo webhook Stripe (o da sempre, se non ne
	// e` mai arrivato uno) e ancora aperti
	var pending struct {
		N      int    `db:"n"`
		Oldest string `db:"oldest"`
	}
	err = app.DB().NewQuery(`
		SELECT COUNT(*) AS n, COALESCE(MIN(created), '') AS oldest FROM payments
		WHERE created > {:last} AND COALESCE(status, '') NOT IN ('succeeded', 'canceled')`).
		Bind(dbx.Params{"last": lastStripe}).One(&pending)
	if err != nil {
		return h, err
	}
	h.PendingAfterLastStripe = pending.N

	var recent int
	err = app.DB().NewQuery(`SELECT COUNT(*) FROM payments WHERE created >= {:since}`).
		Bind(dbx.Params{"since": payFmtDT(now.Add(-payStripeSilenceAfter))}).Row(&recent)
	if err != nil {
		return h, err
	}
	switch {
	case lastStripe == "" && recent > 0:
		h.Anomalies = append(h.Anomalies, payAnomaly{
			Code: "stripe_never", Severity: paySevDanger,
			Message: "Nessun webhook Stripe mai registrato, ma ci sono pagamenti recenti: senza webhook gli stati non si aggiornano. Controlla l'endpoint su Stripe e STRIPE_WEBHOOK_SIGNATURE.",
		})
	case lastStripe != "" && payAge(now, lastStripe) > payStripeSilenceAfter && recent > 0:
		h.Anomalies = append(h.Anomalies, payAnomaly{
			Code: "stripe_silence", Severity: paySevWarning,
			Message: "Nessun webhook Stripe da " + payDaysTxt(payAge(now, lastStripe)) + ", ma nel frattempo sono stati creati pagamenti. Controlla l'endpoint su Stripe e STRIPE_WEBHOOK_SIGNATURE.",
		})
	}

	h.Logs = payLoadLogsHealth(app)
	for _, g := range h.Logs.Groups {
		if g.Errors == 0 {
			continue
		}
		switch g.Group {
		case "stripe_webhook":
			h.Anomalies = append(h.Anomalies, payAnomaly{
				Code: "stripe_webhook_errors", Severity: paySevDanger,
				Message: fmt.Sprintf("Webhook Stripe respinti negli ultimi %d giorni di log: %d. 400: firma non valida (STRIPE_WEBHOOK_SIGNATURE?), Stripe riprova ma lo stato non si aggiorna. 500: salvataggio fallito, e l'evento risulta già registrato, quindi i tentativi successivi vengono scartati come duplicati.", h.Logs.MaxDays, g.Errors),
			})
		case "printful_webhook":
			h.Anomalies = append(h.Anomalies, payAnomaly{
				Code: "printful_webhook_errors", Severity: paySevWarning,
				Message: fmt.Sprintf("Webhook Printful con errore negli ultimi %d giorni di log: %d.", h.Logs.MaxDays, g.Errors),
			})
		case "tickets":
			h.Anomalies = append(h.Anomalies, payAnomaly{
				Code: "ticket_push_errors", Severity: paySevDanger,
				Message: fmt.Sprintf("Biglietti inviati dall'app esterna e respinti negli ultimi %d giorni di log: %d. Quei biglietti non sono stati salvati.", h.Logs.MaxDays, g.Errors),
			})
		case "payment_api":
			h.Anomalies = append(h.Anomalies, payAnomaly{
				Code: "payment_api_errors", Severity: paySevWarning,
				Message: fmt.Sprintf("Richieste di pagamento dall'app finite in errore negli ultimi %d giorni di log: %d (es. socio senza metodo di pagamento predefinito).", h.Logs.MaxDays, g.Errors),
			})
		}
	}
	for _, p := range h.Logs.Problems {
		if p.URL == "" && strings.Contains(p.Message, "invalid signature") {
			h.Anomalies = append(h.Anomalies, payAnomaly{
				Code: "printful_bad_signature", Severity: paySevWarning,
				Message: "Webhook Printful scartati per firma non valida (rispondono 200, quindi Printful non riprova): controlla il segreto dei webhook Printful.",
			})
			break
		}
	}
	return h, nil
}

// payLoadLogsHealth non fallisce mai: se i log non si leggono lo dice in Error.
func payLoadLogsHealth(app core.App) payLogsHealth {
	s := app.Settings().Logs
	lh := payLogsHealth{
		Enabled:   s.MaxDays > 0,
		MaxDays:   s.MaxDays,
		LogAuthID: s.LogAuthId,
		Groups:    []payLogGroupStats{},
		Problems:  []payLogEntry{},
	}

	err := app.AuxDB().NewQuery(`
		SELECT ` + payLogGroupExpr + ` AS grp, COUNT(*) AS total,
			SUM(CASE WHEN CAST(json_extract(data, '$.status') AS INTEGER) >= 400 THEN 1 ELSE 0 END) AS errors,
			MAX(created) AS last
		FROM _logs WHERE ` + payLogRequestCond + ` GROUP BY grp ORDER BY grp`).All(&lh.Groups)
	if err != nil {
		lh.Error = "Log non leggibili: " + err.Error()
		return lh
	}

	problems, err := payFindLogs(app, dbx.NewExp(
		"(("+payLogRequestCond+") AND CAST(json_extract(data, '$.status') AS INTEGER) >= 400) OR (("+payLogAppCond+") AND level >= 4)",
		nil,
	), 50)
	if err != nil {
		lh.Error = "Log non leggibili: " + err.Error()
		return lh
	}
	lh.Problems = problems
	return lh
}
