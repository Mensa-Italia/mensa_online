package adminui

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Vista "Pagamenti e ordini" (ext/pagamenti): solo lettura. Niente chiamate
// a Stripe o Printful: si mostra quello che c'e` nel DB e nei log, e le
// anomalie che se ne ricavano (vedi payments_anomalies.go).

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/payments", payListPayments)
		g.GET("/payments/orders", payListOrders)
		g.GET("/payments/tickets", payListTickets)
		g.GET("/payments/anomalies", payListAnomalies)
		g.GET("/payments/case/{id}", payGetCase)
	})
}

type payStatusTotal struct {
	Status         string  `db:"status" json:"status"`
	Count          int     `db:"n" json:"count"`
	Amount         float64 `db:"amount" json:"amount"`
	BoutiqueCount  int     `db:"boutique_n" json:"boutique_count"`
	BoutiqueAmount float64 `db:"boutique_amount" json:"boutique_amount"`
}

type payListMeta struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	TotalItems int `json:"total_items"`
	TotalPages int `json:"total_pages"`
}

func payNewListMeta(page, total int) payListMeta {
	return payListMeta{
		Page:       page,
		PerPage:    payPerPage,
		TotalItems: total,
		TotalPages: (total + payPerPage - 1) / payPerPage,
	}
}

// ---------------------------------------------------------------------
// GET /payments

type payListResponse struct {
	payListMeta
	Items []payItem `json:"items"`
	// Totals: per stato, sull'intero filtro (non solo la pagina). Importi in
	// centesimi, come in payments.amount.
	Totals []payStatusTotal `json:"totals"`
}

func payListPayments(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	page := payPageParam(q)
	w := payFilters(q)

	totals := []payStatusTotal{}
	err := e.App.DB().NewQuery(`
		SELECT COALESCE(p.status, '') AS status, COUNT(*) AS n, COALESCE(SUM(p.amount), 0) AS amount,
			SUM(CASE WHEN EXISTS (SELECT 1 FROM boutique_orders o WHERE o.payment = p.id) THEN 1 ELSE 0 END) AS boutique_n,
			COALESCE(SUM(CASE WHEN EXISTS (SELECT 1 FROM boutique_orders o WHERE o.payment = p.id) THEN p.amount ELSE 0 END), 0) AS boutique_amount
		FROM payments p LEFT JOIN users u ON u.id = p.user` + w.sql() + `
		GROUP BY 1 ORDER BY 2 DESC`).Bind(w.params).All(&totals)
	if err != nil {
		return e.InternalServerError("Lettura dei pagamenti non riuscita.", err)
	}
	total := 0
	for _, t := range totals {
		total += t.Count
	}

	rows, err := payQueryPayments(e.App, w, "ORDER BY p.created DESC, p.id "+payLimitOffset(page, payPerPage))
	if err != nil {
		return e.InternalServerError("Lettura dei pagamenti non riuscita.", err)
	}
	now := payNowFunc()
	items := make([]payItem, 0, len(rows))
	for i := range rows {
		items = append(items, rows[i].item(now))
	}

	return e.JSON(http.StatusOK, payListResponse{payListMeta: payNewListMeta(page, total), Items: items, Totals: totals})
}

// ---------------------------------------------------------------------
// GET /payments/orders

type payOrderStatusTotal struct {
	Status string  `db:"status" json:"status"`
	Count  int     `db:"n" json:"count"`
	Total  float64 `db:"total" json:"total"`
	// Paid: ordini con pagamento riuscito, e loro totale.
	Paid      int     `db:"paid" json:"paid"`
	PaidTotal float64 `db:"paid_total" json:"paid_total"`
}

type payOrdersResponse struct {
	payListMeta
	Items  []payOrderItem        `json:"items"`
	Totals []payOrderStatusTotal `json:"totals"`
}

func payListOrders(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	page := payPageParam(q)
	w := payOrderFilters(q)

	totals := []payOrderStatusTotal{}
	err := e.App.DB().NewQuery(`
		SELECT COALESCE(o.status, '') AS status, COUNT(*) AS n, COALESCE(SUM(o.total), 0) AS total,
			SUM(CASE WHEN p.status = 'succeeded' THEN 1 ELSE 0 END) AS paid,
			COALESCE(SUM(CASE WHEN p.status = 'succeeded' THEN o.total ELSE 0 END), 0) AS paid_total
		FROM boutique_orders o
		LEFT JOIN users u ON u.id = o.user
		LEFT JOIN payments p ON p.id = o.payment` + w.sql() + `
		GROUP BY 1 ORDER BY 2 DESC`).Bind(w.params).All(&totals)
	if err != nil {
		return e.InternalServerError("Lettura degli ordini non riuscita.", err)
	}
	total := 0
	for _, t := range totals {
		total += t.Count
	}

	rows, err := payQueryOrders(e.App, w, "ORDER BY o.created DESC, o.id "+payLimitOffset(page, payPerPage))
	if err != nil {
		return e.InternalServerError("Lettura degli ordini non riuscita.", err)
	}
	items, err := payOrdersToItems(e.App, rows, payNowFunc())
	if err != nil {
		return e.InternalServerError("Lettura dei prodotti non riuscita.", err)
	}

	return e.JSON(http.StatusOK, payOrdersResponse{payListMeta: payNewListMeta(page, total), Items: items, Totals: totals})
}

// ---------------------------------------------------------------------
// GET /payments/tickets

type payTicketsResponse struct {
	payListMeta
	Items []payTicketItem `json:"items"`
	// NoUser: biglietti del filtro senza un utente valido.
	NoUser int `json:"no_user"`
}

func payListTickets(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	page := payPageParam(q)
	w := payTicketFilters(q)

	var counts struct {
		N      int `db:"n"`
		NoUser int `db:"no_user"`
	}
	err := e.App.DB().NewQuery(`
		SELECT COUNT(*) AS n, COALESCE(SUM(CASE WHEN u.id IS NULL THEN 1 ELSE 0 END), 0) AS no_user
		FROM tickets t LEFT JOIN users u ON u.id = t.user_id` + w.sql()).Bind(w.params).One(&counts)
	if err != nil {
		return e.InternalServerError("Lettura dei biglietti non riuscita.", err)
	}

	rows, err := payQueryTickets(e.App, w, false, "ORDER BY t.created DESC, t.id "+payLimitOffset(page, payPerPage))
	if err != nil {
		return e.InternalServerError("Lettura dei biglietti non riuscita.", err)
	}

	return e.JSON(http.StatusOK, payTicketsResponse{
		payListMeta: payNewListMeta(page, counts.N),
		Items:       payTicketsToItems(rows, false, payNowFunc()),
		NoUser:      counts.NoUser,
	})
}

// ---------------------------------------------------------------------
// GET /payments/anomalies

// limite di sicurezza sulle righe esaminate e su quelle restituite
const (
	payAnomalyScanLimit   = 20000
	payAnomalyResultLimit = 500
)

type payAnomalyItem struct {
	Kind      string          `json:"kind"` // payment | order | ticket
	ID        string          `json:"id"`
	Created   string          `json:"created"`
	Title     string          `json:"title"`
	Status    string          `json:"status"`
	Amount    float64         `json:"amount"`
	User      *payUserSummary `json:"user"`
	Anomalies []payAnomaly    `json:"anomalies"`
}

type payAnomaliesResponse struct {
	Items []payAnomalyItem `json:"items"`
	// Counts: per gravita` (la peggiore di ogni elemento), prima del limite.
	Counts     map[string]int   `json:"counts"`
	Truncated  bool             `json:"truncated"`
	Health     payWebhookHealth `json:"health"`
	Thresholds map[string]int   `json:"thresholds_hours"`
}

func payListAnomalies(e *core.RequestEvent) error {
	withInfo := e.Request.URL.Query().Get("info") == "1"
	now := payNowFunc()
	limit := " DESC LIMIT " + payItoa(payAnomalyScanLimit)

	keep := func(list []payAnomaly) bool {
		if withInfo {
			return len(list) > 0
		}
		return payHasProblems(list)
	}

	items := []payAnomalyItem{}

	payments, err := payQueryPayments(e.App, payNewWhere(), "ORDER BY p.created"+limit)
	if err != nil {
		return e.InternalServerError("Lettura dei pagamenti non riuscita.", err)
	}
	for i := range payments {
		it := payments[i].item(now)
		if !keep(it.Anomalies) {
			continue
		}
		title := "Donazione"
		if it.Type == "boutique" {
			title = "Pagamento boutique"
		}
		items = append(items, payAnomalyItem{
			Kind: "payment", ID: it.ID, Created: it.Created, Title: title,
			Status: it.Status, Amount: it.Amount, User: it.User, Anomalies: it.Anomalies,
		})
	}

	orderRows, err := payQueryOrders(e.App, payNewWhere(), "ORDER BY o.created"+limit)
	if err != nil {
		return e.InternalServerError("Lettura degli ordini non riuscita.", err)
	}
	orders, err := payOrdersToItems(e.App, orderRows, now)
	if err != nil {
		return e.InternalServerError("Lettura dei prodotti non riuscita.", err)
	}
	for _, o := range orders {
		if !keep(o.Anomalies) {
			continue
		}
		items = append(items, payAnomalyItem{
			Kind: "order", ID: o.ID, Created: o.Created, Title: "Ordine boutique",
			Status: o.Status, Amount: o.Total, User: o.User, Anomalies: o.Anomalies,
		})
	}

	ticketRows, err := payQueryTickets(e.App, payNewWhere(), false, "ORDER BY t.created"+limit)
	if err != nil {
		return e.InternalServerError("Lettura dei biglietti non riuscita.", err)
	}
	for _, tk := range payTicketsToItems(ticketRows, false, now) {
		if !keep(tk.Anomalies) {
			continue
		}
		title := tk.Name
		if title == "" {
			title = "Biglietto"
		}
		items = append(items, payAnomalyItem{
			Kind: "ticket", ID: tk.ID, Created: tk.Created, Title: title,
			User: tk.User, Anomalies: tk.Anomalies,
		})
	}

	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := paySeverityRank(items[i].Anomalies[0].Severity), paySeverityRank(items[j].Anomalies[0].Severity)
		if ri != rj {
			return ri < rj
		}
		return items[i].Created > items[j].Created
	})
	counts := map[string]int{paySevDanger: 0, paySevWarning: 0, paySevInfo: 0}
	for _, it := range items {
		counts[it.Anomalies[0].Severity]++
	}
	resp := payAnomaliesResponse{Counts: counts, Thresholds: payThresholdHours()}
	if len(items) > payAnomalyResultLimit {
		items = items[:payAnomalyResultLimit]
		resp.Truncated = true
	}
	resp.Items = items

	resp.Health, err = payLoadWebhookHealth(e.App, now)
	if err != nil {
		return e.InternalServerError("Lettura dei webhook non riuscita.", err)
	}
	for _, a := range resp.Health.Anomalies {
		counts[a.Severity]++
	}

	return e.JSON(http.StatusOK, resp)
}

func payThresholdHours() map[string]int {
	h := func(d time.Duration) int { return int(d.Hours()) }
	return map[string]int{
		"processing_stale": h(payProcessingStaleAfter),
		"requires_capture": h(payRequiresCaptureAfter),
		"not_completed":    h(payNotCompletedAfter),
		"paid_order_stuck": h(payPaidOrderStuckAfter),
		"ordered_stuck":    h(payOrderedStuckAfter),
		"shipping_stuck":   h(payShippingStuckAfter),
		"stripe_silence":   h(payStripeSilenceAfter),
	}
}

// ---------------------------------------------------------------------
// GET /payments/case/{id}

type paySavedMethod struct {
	ID              string `json:"id"`
	PaymentMethodID string `json:"payment_method_id"`
	Brand           string `json:"brand,omitempty"`
	Last4           string `json:"last4,omitempty"`
	Exp             string `json:"exp,omitempty"`
	Created         string `json:"created"`
}

type payUserDetail struct {
	payUserSummary
	IsMembershipActive bool             `json:"is_membership_active"`
	ExpireMembership   string           `json:"expire_membership"`
	StripeCustomerID   string           `json:"stripe_customer_id"`
	PaymentMethods     []paySavedMethod `json:"payment_methods"`
}

type payCaseHistory struct {
	Payments []payItem       `json:"payments"`
	Orders   []payOrderItem  `json:"orders"`
	Tickets  []payTicketItem `json:"tickets"`
}

type payCaseWebhooks struct {
	From   string            `json:"from"`
	To     string            `json:"to"`
	Events []payWebhookEvent `json:"events"`
	Logs   []payLogEntry     `json:"logs"`
	// LogsError: log non leggibili (il resto della risposta vale comunque).
	LogsError string `json:"logs_error,omitempty"`
}

type payCaseUserLogs struct {
	Enabled bool          `json:"enabled"`
	Entries []payLogEntry `json:"entries"`
}

type payCaseResponse struct {
	// Kind: cosa e` stato trovato con l'id cercato (payment, order, ticket).
	Kind     string           `json:"kind"`
	Payment  *payItem         `json:"payment"`
	Orders   []payOrderItem   `json:"orders"`
	Ticket   *payTicketItem   `json:"ticket"`
	User     *payUserDetail   `json:"user"`
	UserID   string           `json:"user_id"`
	History  payCaseHistory   `json:"history"`
	Webhooks *payCaseWebhooks `json:"webhooks"`
	UserLogs payCaseUserLogs  `json:"user_logs"`
}

const payHistoryLimit = 10

func payGetCase(e *core.RequestEvent) error {
	id := strings.TrimSpace(e.Request.PathValue("id"))
	if id == "" {
		return e.BadRequestError("Id mancante.", nil)
	}
	now := payNowFunc()
	resp := payCaseResponse{Orders: []payOrderItem{}}

	// 1) pagamento per id o per id Stripe, 2) ordine, 3) biglietto
	w := payNewWhere()
	w.add("p.id = {:id} OR (p.stripe_code = {:id} AND p.stripe_code != '')", dbx.Params{"id": id})
	payments, err := payQueryPayments(e.App, w, "ORDER BY (p.id = {:id}) DESC, p.created LIMIT 1")
	if err != nil {
		return e.InternalServerError("Lettura del pagamento non riuscita.", err)
	}

	var orderRows []payOrderRow
	switch {
	case len(payments) > 0:
		resp.Kind = "payment"
		ow := payNewWhere()
		ow.add("o.payment = {:pid}", dbx.Params{"pid": payments[0].ID})
		orderRows, err = payQueryOrders(e.App, ow, "ORDER BY o.created")
	default:
		ow := payNewWhere()
		ow.add("o.id = {:id}", dbx.Params{"id": id})
		orderRows, err = payQueryOrders(e.App, ow, "LIMIT 1")
		if err == nil && len(orderRows) > 0 {
			resp.Kind = "order"
			if pid := orderRows[0].PaymentID; pid != "" {
				pw := payNewWhere()
				pw.add("p.id = {:pid}", dbx.Params{"pid": pid})
				payments, err = payQueryPayments(e.App, pw, "LIMIT 1")
			}
		}
	}
	if err != nil {
		return e.InternalServerError("Lettura dell'ordine non riuscita.", err)
	}

	if len(payments) > 0 {
		it := payments[0].item(now)
		resp.Payment = &it
		resp.UserID = it.UserID
	}
	if len(orderRows) > 0 {
		resp.Orders, err = payOrdersToItems(e.App, orderRows, now)
		if err != nil {
			return e.InternalServerError("Lettura dei prodotti non riuscita.", err)
		}
		if resp.UserID == "" {
			resp.UserID = orderRows[0].UserID
		}
	}

	if resp.Kind == "" {
		tw := payNewWhere()
		tw.add("t.id = {:id}", dbx.Params{"id": id})
		tickets, err := payQueryTickets(e.App, tw, true, "LIMIT 1")
		if err != nil {
			return e.InternalServerError("Lettura del biglietto non riuscita.", err)
		}
		if len(tickets) == 0 {
			return e.NotFoundError("Nessun pagamento, ordine o biglietto con questo id.", nil)
		}
		resp.Kind = "ticket"
		tk := payTicketsToItems(tickets, true, now)[0]
		resp.Ticket = &tk
		resp.UserID = tk.UserID
	}

	if resp.UserID != "" {
		resp.User, err = payLoadUserDetail(e.App, resp.UserID)
		if err != nil {
			return e.InternalServerError("Lettura del socio non riuscita.", err)
		}
		resp.History, err = payLoadHistory(e.App, resp.UserID, now)
		if err != nil {
			return e.InternalServerError("Lettura dello storico del socio non riuscita.", err)
		}
		resp.UserLogs.Enabled = e.App.Settings().Logs.LogAuthId
		resp.UserLogs.Entries = []payLogEntry{}
		if resp.UserLogs.Enabled {
			if entries, err := payUserPaymentLogs(e.App, resp.UserID, 30); err == nil {
				resp.UserLogs.Entries = entries
			}
		}
	}

	resp.Webhooks = payLoadCaseWebhooks(e.App, &resp)
	return e.JSON(http.StatusOK, resp)
}

// payLoadCaseWebhooks: eventi e log nella finestra della pratica. Il DB non
// lega gli eventi ai pagamenti: si guarda tra la creazione e l'ultimo
// aggiornamento (che per un pagamento e` di solito il webhook stesso).
func payLoadCaseWebhooks(app core.App, c *payCaseResponse) *payCaseWebhooks {
	var from, to time.Time
	widen := func(created, updated string) {
		a, b := payParseDT(created), payParseDT(updated)
		if !a.IsZero() && (from.IsZero() || a.Before(from)) {
			from = a
		}
		if b.IsZero() {
			b = a
		}
		if !b.IsZero() && b.After(to) {
			to = b
		}
	}
	// per ogni tipo di pratica solo i log che la riguardano
	provider := "stripe"
	groups := []string{"stripe_webhook", "payment_api"}
	switch {
	case c.Payment != nil:
		widen(c.Payment.Created, c.Payment.Updated)
	case len(c.Orders) > 0:
		widen(c.Orders[0].Created, c.Orders[0].Updated)
		provider = ""
		groups = []string{"stripe_webhook", "printful_webhook", "payment_api"}
	case c.Ticket != nil:
		widen(c.Ticket.Created, c.Ticket.Updated)
		provider = "-" // i biglietti non passano da webhook
		groups = []string{"tickets"}
	}
	if from.IsZero() {
		return nil
	}
	from = from.Add(-2 * time.Minute)
	to = to.Add(5 * time.Minute)

	out := &payCaseWebhooks{From: payFmtDT(from), To: payFmtDT(to), Events: []payWebhookEvent{}, Logs: []payLogEntry{}}
	if provider != "-" {
		if events, err := payWebhookEventsInWindow(app, provider, from, to, 50); err == nil {
			out.Events = events
		}
	}
	if logs, err := payLogsInWindow(app, from, to, groups, 50); err == nil {
		out.Logs = logs
	} else {
		out.LogsError = "Log non leggibili: " + err.Error()
	}
	return out
}

func payLoadUserDetail(app core.App, userID string) (*payUserDetail, error) {
	d := &payUserDetail{payUserSummary: payUserSummary{ID: userID}, PaymentMethods: []paySavedMethod{}}

	user, err := app.FindRecordById("users", userID)
	switch {
	case err == nil:
		d.Exists = true
		d.Name = user.GetString("name")
		d.Email = user.Email()
		d.IsMembershipActive = user.GetBool("is_membership_active")
		d.ExpireMembership = user.GetDateTime("expire_membership").String()
	case errors.Is(err, sql.ErrNoRows):
		// socio cancellato o id non valido: si mostra comunque l'id
	default:
		return nil, err
	}

	// solo l'id del customer Stripe, nessun altro segreto
	var customer string
	err = app.DB().Select("value").From("users_secrets").
		Where(dbx.HashExp{"user": userID, "key": "stripe_customer_id"}).
		OrderBy("created DESC").Limit(1).Row(&customer)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	d.StripeCustomerID = customer

	var methods []struct {
		ID              string `db:"id"`
		PaymentMethodID string `db:"payment_method_id"`
		Data            string `db:"data"`
		Created         string `db:"created"`
	}
	err = app.DB().Select("id", "payment_method_id", "data", "created").From("users_payment_method").
		Where(dbx.HashExp{"user": userID}).OrderBy("created DESC").Limit(20).All(&methods)
	if err != nil {
		return nil, err
	}
	for _, m := range methods {
		sm := paySavedMethod{ID: m.ID, PaymentMethodID: m.PaymentMethodID, Created: m.Created}
		sm.Brand, sm.Last4, sm.Exp = payCardSummary(m.Data)
		d.PaymentMethods = append(d.PaymentMethods, sm)
	}
	return d, nil
}

// payCardSummary estrae da users_payment_method.data solo marca, ultime 4 cifre
// e scadenza (se ci sono, in forma PaymentMethod di Stripe o piatta). Il
// resto del JSON non esce mai dal server.
func payCardSummary(data string) (brand, last4, exp string) {
	obj := payParseJSONObject(data)
	if obj == nil {
		return "", "", ""
	}
	src := obj
	if card, ok := obj["card"].(map[string]any); ok {
		src = card
	}
	brand = payAnyStr(src["brand"])
	last4 = payAnyStr(src["last4"])
	if len(last4) > 4 {
		last4 = last4[len(last4)-4:]
	}
	if m, y := payAnyInt(src["exp_month"]), payAnyInt(src["exp_year"]); m > 0 && y > 0 {
		exp = payTwoDigits(m) + "/" + payItoa(y)
	}
	return brand, last4, exp
}

func payLoadHistory(app core.App, userID string, now time.Time) (payCaseHistory, error) {
	h := payCaseHistory{Payments: []payItem{}, Orders: []payOrderItem{}, Tickets: []payTicketItem{}}
	lim := "LIMIT " + payItoa(payHistoryLimit)

	pw := payNewWhere()
	pw.add("p.user = {:uid}", dbx.Params{"uid": userID})
	payments, err := payQueryPayments(app, pw, "ORDER BY p.created DESC "+lim)
	if err != nil {
		return h, err
	}
	for i := range payments {
		h.Payments = append(h.Payments, payments[i].item(now))
	}

	ow := payNewWhere()
	ow.add("o.user = {:uid}", dbx.Params{"uid": userID})
	orders, err := payQueryOrders(app, ow, "ORDER BY o.created DESC "+lim)
	if err != nil {
		return h, err
	}
	if h.Orders, err = payOrdersToItems(app, orders, now); err != nil {
		return h, err
	}

	tw := payNewWhere()
	tw.add("t.user_id = {:uid}", dbx.Params{"uid": userID})
	tickets, err := payQueryTickets(app, tw, false, "ORDER BY t.created DESC "+lim)
	if err != nil {
		return h, err
	}
	h.Tickets = payTicketsToItems(tickets, false, now)
	return h, nil
}
