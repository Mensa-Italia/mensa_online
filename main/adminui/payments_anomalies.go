package adminui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/tools/types"
)

// Anomalie della vista Pagamenti. Le regole seguono il ciclo di vita che si
// ricava dal codice (main/api/payment, main/api/cs/webhook, exapp):
//
//   - payments nasce in createPayment quando il socio avvia una donazione o
//     un checkout boutique, con lo stato del PaymentIntent appena creato
//     (di solito requires_confirmation: il metodo di pagamento e` gia` quello
//     di default del customer). Da li` lo stato cambia SOLO col webhook
//     Stripe payment_intent.*, che cerca il pagamento per stripe_code.
//   - boutique_orders nasce insieme al pagamento, in "processing", con
//     total = somma dei prezzi. Nessun codice lo fa avanzare: ordered,
//     shipping, shipped e delivered si impostano a mano. Il backend non salva
//     l'id dell'ordine Printful e ignora i webhook Printful sugli ordini.
//   - processed_webhook_events registra (provider, event_id) PRIMA di
//     elaborare l'evento e senza dire a cosa si riferisce: un evento
//     registrato non e` per forza un evento andato a buon fine.
//   - tickets arriva dall'app esterna (store-user-ticket) con user_id
//     risolto per id, email o nome; l'app li elenca con la regola
//     user_id = socio && deadline > adesso.

const (
	paySevDanger  = "danger"
	paySevWarning = "warning"
	paySevInfo    = "info"
)

// Soglie, in un posto solo: sono quelle mostrate anche nella pagina.
const (
	// processing: con carta si chiude in pochi minuti, con SEPA puo`
	// restarci un paio di settimane.
	payProcessingStaleAfter = 5 * 24 * time.Hour
	// requires_capture: il codice non fa mai capture manuale.
	payRequiresCaptureAfter = time.Hour
	// requires_*: checkout lasciato a meta`.
	payNotCompletedAfter = 24 * time.Hour
	// ordine pagato ancora in processing.
	payPaidOrderStuckAfter = 3 * 24 * time.Hour
	payOrderedStuckAfter   = 7 * 24 * time.Hour
	payShippingStuckAfter  = 14 * 24 * time.Hour
	// nessun webhook Stripe da tanto, con pagamenti creati nel frattempo.
	payStripeSilenceAfter = 14 * 24 * time.Hour
)

// payNowFunc e` sostituita nei test.
var payNowFunc = time.Now

type payAnomaly struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

func paySeverityRank(s string) int {
	switch s {
	case paySevDanger:
		return 0
	case paySevWarning:
		return 1
	default:
		return 2
	}
}

func paySortAnomalies(list []payAnomaly) {
	sort.SliceStable(list, func(i, j int) bool {
		return paySeverityRank(list[i].Severity) < paySeverityRank(list[j].Severity)
	})
}

// payHasProblems: almeno un'anomalia che non sia solo informativa.
func payHasProblems(list []payAnomaly) bool {
	for _, a := range list {
		if a.Severity != paySevInfo {
			return true
		}
	}
	return false
}

func payParseDT(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	d, err := types.ParseDateTime(s)
	if err != nil {
		return time.Time{}
	}
	return d.Time()
}

// payAge e` 0 se la data manca: meglio non segnalare che segnalare a caso.
func payAge(now time.Time, s string) time.Duration {
	t := payParseDT(s)
	if t.IsZero() {
		return 0
	}
	return now.Sub(t)
}

func payDays(d time.Duration) int {
	return int(d.Hours() / 24)
}

func payDaysTxt(d time.Duration) string {
	n := payDays(d)
	if n == 1 {
		return "1 giorno"
	}
	return fmt.Sprintf("%d giorni", n)
}

func payEuro(cents float64) string {
	s := fmt.Sprintf("%.2f", cents/100)
	return strings.Replace(s, ".", ",", 1) + " €"
}

var payStatusLabels = map[string]string{
	"canceled":                "annullato",
	"processing":              "in elaborazione",
	"requires_action":         "richiede azione (3DS)",
	"requires_capture":        "da incassare",
	"requires_confirmation":   "da confermare",
	"requires_payment_method": "senza metodo di pagamento",
	"succeeded":               "riuscito",
}

var payOrderStatusLabels = map[string]string{
	"processing": "in lavorazione",
	"ordered":    "ordinato",
	"shipping":   "in spedizione",
	"shipped":    "spedito",
	"delivered":  "consegnato",
}

func payStatusLabel(m map[string]string, s string) string {
	if s == "" {
		return "vuoto"
	}
	if l, ok := m[s]; ok {
		return l
	}
	return s
}

func payAnomalies(p *payRow, now time.Time) []payAnomaly {
	var out []payAnomaly
	add := func(sev, code, msg string) {
		out = append(out, payAnomaly{Code: code, Severity: sev, Message: msg})
	}

	if p.StripeCode == "" {
		add(paySevDanger, "no_stripe_code", "Senza id Stripe: nessun webhook potrà aggiornarlo.")
	} else if p.SameCode > 1 {
		add(paySevDanger, "duplicate_stripe_code", fmt.Sprintf("%d pagamenti con lo stesso id Stripe: il webhook aggiorna solo il primo che trova.", p.SameCode))
	}
	if p.UserID == "" {
		add(paySevWarning, "no_user", "Senza socio collegato.")
	} else if !p.UserExists {
		add(paySevWarning, "missing_user", "Il socio collegato non esiste più tra gli utenti.")
	}
	if p.OrderCount > 1 {
		add(paySevDanger, "multiple_orders", fmt.Sprintf("Collegato a %d ordini boutique.", p.OrderCount))
	}

	switch p.Status {
	case "":
		add(paySevWarning, "no_status", "Stato vuoto.")
	case "processing":
		if d := payAge(now, p.Updated); d > payProcessingStaleAfter {
			add(paySevWarning, "stale_processing", "In elaborazione da "+payDaysTxt(d)+": con carta Stripe chiude in pochi minuti, con SEPA entro un paio di settimane. Webhook perso o non elaborato?")
		}
	case "requires_capture":
		if payAge(now, p.Updated) > payRequiresCaptureAfter {
			add(paySevDanger, "requires_capture", "Autorizzato ma mai incassato: il backend non fa capture manuale e l'autorizzazione scade dopo 7 giorni.")
		}
	case "requires_payment_method", "requires_confirmation", "requires_action":
		if d := payAge(now, p.Created); d > payNotCompletedAfter {
			add(paySevInfo, "not_completed", "Mai completato (da "+payDaysTxt(d)+" "+payStatusLabel(payStatusLabels, p.Status)+"): checkout abbandonato, oppure il webhook di Stripe non è arrivato.")
		}
	}

	paySortAnomalies(out)
	return out
}

var payAdvancedOrderStatuses = map[string]bool{
	"ordered":   true,
	"shipping":  true,
	"shipped":   true,
	"delivered": true,
}

// missingProducts e` il numero di prodotti dell'ordine non piu` in catalogo.
func payOrderAnomalies(o *payOrderRow, missingProducts int, now time.Time) []payAnomaly {
	var out []payAnomaly
	add := func(sev, code, msg string) {
		out = append(out, payAnomaly{Code: code, Severity: sev, Message: msg})
	}

	if o.UserID == "" {
		add(paySevWarning, "no_user", "Senza socio collegato.")
	} else if !o.UserExists {
		add(paySevWarning, "missing_user", "Il socio collegato non esiste più tra gli utenti.")
	}
	if o.Status == "" {
		add(paySevWarning, "no_status", "Stato vuoto.")
	}
	if missingProducts > 0 {
		add(paySevWarning, "missing_products", fmt.Sprintf("%d prodotti dell'ordine non esistono più nel catalogo.", missingProducts))
	}

	switch {
	case o.PaymentID == "":
		add(paySevDanger, "order_no_payment", "Ordine senza pagamento collegato.")
		paySortAnomalies(out)
		return out
	case !o.PaymentExists:
		add(paySevDanger, "order_payment_missing", "Il pagamento collegato non esiste più.")
		paySortAnomalies(out)
		return out
	}

	if o.SamePayment > 1 {
		add(paySevWarning, "shared_payment", fmt.Sprintf("Lo stesso pagamento è collegato a %d ordini.", o.SamePayment))
	}
	if o.PaymentUser != "" && o.UserID != "" && o.PaymentUser != o.UserID {
		add(paySevWarning, "user_mismatch", "Il socio dell'ordine e quello del pagamento sono diversi.")
	}
	if math.Abs(o.Total-o.PaymentAmount) >= 0.5 {
		add(paySevWarning, "total_mismatch", "Totale dell'ordine ("+payEuro(o.Total)+") diverso dall'importo del pagamento ("+payEuro(o.PaymentAmount)+").")
	}

	paid := o.PaymentStatus == "succeeded"
	switch {
	case payAdvancedOrderStatuses[o.Status] && !paid:
		add(paySevDanger, "unpaid_advanced", "Ordine \""+payStatusLabel(payOrderStatusLabels, o.Status)+"\" ma il pagamento è "+payStatusLabel(payStatusLabels, o.PaymentStatus)+".")
	case paid && (o.Status == "processing" || o.Status == ""):
		// il pagamento diventa succeeded col webhook: updated ~ momento dell'incasso
		if d := payAge(now, o.PaymentUpdated); d > payPaidOrderStuckAfter {
			add(paySevWarning, "paid_order_stuck", "Pagato da "+payDaysTxt(d)+" ma l'ordine è ancora \"in lavorazione\": nessuno l'ha inoltrato a Printful?")
		} else {
			add(paySevInfo, "paid_order_waiting", "Pagato: in attesa di essere inoltrato a Printful (nessun automatismo, si fa a mano).")
		}
	case o.Status == "ordered":
		if d := payAge(now, o.Updated); d > payOrderedStuckAfter {
			add(paySevWarning, "order_stuck", "Fermo in \"ordinato\" da "+payDaysTxt(d)+".")
		}
	case o.Status == "shipping":
		if d := payAge(now, o.Updated); d > payShippingStuckAfter {
			add(paySevWarning, "order_stuck", "Fermo in \"in spedizione\" da "+payDaysTxt(d)+".")
		}
	case !paid && o.Status == "processing":
		if d := payAge(now, o.Created); d > payNotCompletedAfter {
			add(paySevInfo, "order_not_paid", "Checkout mai completato: pagamento "+payStatusLabel(payStatusLabels, o.PaymentStatus)+" da "+payDaysTxt(d)+".")
		}
	}

	paySortAnomalies(out)
	return out
}

func payTicketAnomalies(tk *payTicketRow, now time.Time) []payAnomaly {
	var out []payAnomaly
	add := func(sev, code, msg string) {
		out = append(out, payAnomaly{Code: code, Severity: sev, Message: msg})
	}

	switch {
	case tk.UserID == "":
		add(paySevDanger, "ticket_no_user", "Biglietto senza socio: l'abbinamento automatico (id, email, nome) non ha trovato nessuno o ha trovato più omonimi. In app non lo vede nessuno.")
	case !tk.UserExists:
		add(paySevWarning, "ticket_unknown_user", "L'id socio del biglietto non corrisponde a nessun utente dell'app: il socio non lo vede.")
	}

	// stessa condizione della listRule di tickets: deadline > @now
	deadline := payParseDT(tk.Deadline)
	switch {
	case tk.Deadline == "" || deadline.IsZero():
		add(paySevWarning, "ticket_no_deadline", "Senza scadenza: per la regola dell'API non compare mai nell'elenco dell'app.")
	case !deadline.After(now):
		add(paySevInfo, "ticket_expired", "Scaduto: non compare più nell'elenco dell'app (resta apribile dal dettaglio).")
	}

	paySortAnomalies(out)
	return out
}
