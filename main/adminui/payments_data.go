package adminui

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // il fuso di Roma anche in un'immagine senza tzdata

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Lettura dei dati per la vista Pagamenti: SQL diretto perche` servono join
// e aggregati che l'SDK dal browser non fa. Tutto in sola lettura.

const payPerPage = 50

// ---------------------------------------------------------------------
// righe

type payRow struct {
	ID          string  `db:"id" json:"id"`
	Created     string  `db:"created" json:"created"`
	Updated     string  `db:"updated" json:"updated"`
	Status      string  `db:"status" json:"status"`
	Amount      float64 `db:"amount" json:"amount"`
	Description string  `db:"description" json:"description"`
	Link        string  `db:"link" json:"link"`
	StripeCode  string  `db:"stripe_code" json:"stripe_code"`
	UserID      string  `db:"user_id" json:"-"`
	UserName    string  `db:"user_name" json:"-"`
	UserEmail   string  `db:"user_email" json:"-"`
	UserExists  bool    `db:"user_exists" json:"-"`
	SameCode    int     `db:"same_code" json:"-"`
	OrderID     string  `db:"order_id" json:"-"`
	OrderStatus string  `db:"order_status" json:"-"`
	OrderCount  int     `db:"order_count" json:"-"`
}

type payOrderRow struct {
	ID             string  `db:"id"`
	Created        string  `db:"created"`
	Updated        string  `db:"updated"`
	Status         string  `db:"status"`
	Total          float64 `db:"total"`
	DeliveryData   string  `db:"delivery_data"`
	Products       string  `db:"products"`
	PaymentID      string  `db:"payment_id"`
	UserID         string  `db:"user_id"`
	UserName       string  `db:"user_name"`
	UserEmail      string  `db:"user_email"`
	UserExists     bool    `db:"user_exists"`
	PaymentExists  bool    `db:"payment_exists"`
	PaymentStatus  string  `db:"payment_status"`
	PaymentAmount  float64 `db:"payment_amount"`
	PaymentUpdated string  `db:"payment_updated"`
	PaymentCreated string  `db:"payment_created"`
	PaymentUser    string  `db:"payment_user"`
	StripeCode     string  `db:"stripe_code"`
	SamePayment    int     `db:"same_payment"`
}

type payTicketRow struct {
	ID            string `db:"id"`
	Created       string `db:"created"`
	Updated       string `db:"updated"`
	Name          string `db:"name"`
	Description   string `db:"description"`
	UserID        string `db:"user_id"`
	Link          string `db:"link"`
	InternalRefID string `db:"internal_ref_id"`
	StartDate     string `db:"start_date"`
	EndDate       string `db:"end_date"`
	Deadline      string `db:"deadline"`
	CustomerData  string `db:"customer_data"`
	UserName      string `db:"user_name"`
	UserEmail     string `db:"user_email"`
	UserExists    bool   `db:"user_exists"`
}

// ---------------------------------------------------------------------
// output JSON

type payUserSummary struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Exists bool   `json:"exists"`
}

type payOrderRef struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Count  int    `json:"count"`
}

type payItem struct {
	payRow
	// Type: "boutique" se un ordine punta al pagamento, altrimenti
	// "donazione" (il backend non salva altro per distinguerli).
	Type      string          `json:"type"`
	User      *payUserSummary `json:"user"`
	Order     *payOrderRef    `json:"order"`
	Anomalies []payAnomaly    `json:"anomalies"`
}

type payProductItem struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
	UID    string  `json:"uid"`
	Exists bool    `json:"exists"`
}

type payRef struct {
	ID         string  `json:"id"`
	Status     string  `json:"status"`
	Amount     float64 `json:"amount"`
	StripeCode string  `json:"stripe_code"`
	Created    string  `json:"created"`
	Updated    string  `json:"updated"`
	Exists     bool    `json:"exists"`
}

type payOrderItem struct {
	ID       string           `json:"id"`
	Created  string           `json:"created"`
	Updated  string           `json:"updated"`
	Status   string           `json:"status"`
	Total    float64          `json:"total"`
	User     *payUserSummary  `json:"user"`
	Payment  *payRef          `json:"payment"`
	Products []payProductItem `json:"products"`
	// Delivery: delivery_data se e` un oggetto JSON, DeliveryText altrimenti.
	// Nessun codice lo scrive: c'e` solo se inserito a mano.
	Delivery     map[string]any `json:"delivery,omitempty"`
	DeliveryText string         `json:"delivery_text,omitempty"`
	Anomalies    []payAnomaly   `json:"anomalies"`
}

type payTicketItem struct {
	ID            string          `json:"id"`
	Created       string          `json:"created"`
	Updated       string          `json:"updated"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	User          *payUserSummary `json:"user"`
	UserID        string          `json:"user_id"`
	Link          string          `json:"link,omitempty"`
	InternalRefID string          `json:"internal_ref_id"`
	StartDate     string          `json:"start_date"`
	EndDate       string          `json:"end_date"`
	Deadline      string          `json:"deadline"`
	CustomerData  map[string]any  `json:"customer_data,omitempty"`
	CustomerText  string          `json:"customer_text,omitempty"`
	Anomalies     []payAnomaly    `json:"anomalies"`
}

func payNewUser(id, name, email string, exists bool) *payUserSummary {
	if id == "" {
		return nil
	}
	return &payUserSummary{ID: id, Name: name, Email: email, Exists: exists}
}

func (p *payRow) item(now time.Time) payItem {
	it := payItem{
		payRow:    *p,
		Type:      "donazione",
		User:      payNewUser(p.UserID, p.UserName, p.UserEmail, p.UserExists),
		Anomalies: payAnomalies(p, now),
	}
	if p.OrderCount > 0 {
		it.Type = "boutique"
		it.Order = &payOrderRef{ID: p.OrderID, Status: p.OrderStatus, Count: p.OrderCount}
	}
	return it
}

// payParseJSONObject: l'oggetto se s e` un oggetto JSON, altrimenti nil.
func payParseJSONObject(s string) map[string]any {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(s), &m) != nil {
		return nil
	}
	return m
}

func payParseIDList(s string) []string {
	var ids []string
	if json.Unmarshal([]byte(s), &ids) == nil {
		return ids
	}
	if s = strings.TrimSpace(s); s != "" && s != "[]" {
		return []string{s}
	}
	return nil
}

func payOrdersToItems(app core.App, rows []payOrderRow, now time.Time) ([]payOrderItem, error) {
	var ids []any
	seen := map[string]bool{}
	for _, r := range rows {
		for _, id := range payParseIDList(r.Products) {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	products := map[string]payProductItem{}
	if len(ids) > 0 {
		var found []struct {
			ID     string  `db:"id"`
			Name   string  `db:"name"`
			Amount float64 `db:"amount"`
			UID    string  `db:"uid"`
		}
		err := app.DB().Select("id", "name", "amount", "uid").From("boutique").Where(dbx.In("id", ids...)).All(&found)
		if err != nil {
			return nil, err
		}
		for _, f := range found {
			products[f.ID] = payProductItem{ID: f.ID, Name: f.Name, Amount: f.Amount, UID: f.UID, Exists: true}
		}
	}

	out := make([]payOrderItem, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		it := payOrderItem{
			ID:       r.ID,
			Created:  r.Created,
			Updated:  r.Updated,
			Status:   r.Status,
			Total:    r.Total,
			User:     payNewUser(r.UserID, r.UserName, r.UserEmail, r.UserExists),
			Products: []payProductItem{},
		}
		if r.PaymentID != "" {
			it.Payment = &payRef{
				ID:         r.PaymentID,
				Status:     r.PaymentStatus,
				Amount:     r.PaymentAmount,
				StripeCode: r.StripeCode,
				Created:    r.PaymentCreated,
				Updated:    r.PaymentUpdated,
				Exists:     r.PaymentExists,
			}
		}
		missing := 0
		for _, id := range payParseIDList(r.Products) {
			p, ok := products[id]
			if !ok {
				p = payProductItem{ID: id}
				missing++
			}
			it.Products = append(it.Products, p)
		}
		if obj := payParseJSONObject(r.DeliveryData); obj != nil {
			it.Delivery = obj
		} else {
			it.DeliveryText = strings.TrimSpace(r.DeliveryData)
		}
		it.Anomalies = payOrderAnomalies(r, missing, now)
		out = append(out, it)
	}
	return out, nil
}

func payTicketsToItems(rows []payTicketRow, withCustomer bool, now time.Time) []payTicketItem {
	out := make([]payTicketItem, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		it := payTicketItem{
			ID:            r.ID,
			Created:       r.Created,
			Updated:       r.Updated,
			Name:          r.Name,
			Description:   r.Description,
			User:          payNewUser(r.UserID, r.UserName, r.UserEmail, r.UserExists),
			UserID:        r.UserID,
			InternalRefID: r.InternalRefID,
			StartDate:     r.StartDate,
			EndDate:       r.EndDate,
			Deadline:      r.Deadline,
			Anomalies:     payTicketAnomalies(r, now),
		}
		if withCustomer {
			it.Link = r.Link
			if obj := payParseJSONObject(r.CustomerData); obj != nil {
				it.CustomerData = obj
			} else {
				it.CustomerText = strings.TrimSpace(r.CustomerData)
			}
		}
		out = append(out, it)
	}
	return out
}

// ---------------------------------------------------------------------
// query

const paySelect = `
SELECT p.id, p.created, p.updated,
	COALESCE(p.status, '') AS status,
	COALESCE(p.amount, 0) AS amount,
	COALESCE(p.description, '') AS description,
	COALESCE(p.link, '') AS link,
	COALESCE(p.stripe_code, '') AS stripe_code,
	COALESCE(p.user, '') AS user_id,
	COALESCE(u.name, '') AS user_name,
	COALESCE(u.email, '') AS user_email,
	(u.id IS NOT NULL) AS user_exists,
	(SELECT COUNT(*) FROM payments p2 WHERE p2.stripe_code = p.stripe_code AND p.stripe_code != '') AS same_code,
	COALESCE((SELECT o.id FROM boutique_orders o WHERE o.payment = p.id ORDER BY o.created LIMIT 1), '') AS order_id,
	COALESCE((SELECT o.status FROM boutique_orders o WHERE o.payment = p.id ORDER BY o.created LIMIT 1), '') AS order_status,
	(SELECT COUNT(*) FROM boutique_orders o WHERE o.payment = p.id) AS order_count
FROM payments p
LEFT JOIN users u ON u.id = p.user`

const payOrderSelect = `
SELECT o.id, o.created, o.updated,
	COALESCE(o.status, '') AS status,
	COALESCE(o.total, 0) AS total,
	COALESCE(o.delivery_data, '') AS delivery_data,
	COALESCE(o.boutique_products, '[]') AS products,
	COALESCE(o.payment, '') AS payment_id,
	COALESCE(o.user, '') AS user_id,
	COALESCE(u.name, '') AS user_name,
	COALESCE(u.email, '') AS user_email,
	(u.id IS NOT NULL) AS user_exists,
	(p.id IS NOT NULL) AS payment_exists,
	COALESCE(p.status, '') AS payment_status,
	COALESCE(p.amount, 0) AS payment_amount,
	COALESCE(p.updated, '') AS payment_updated,
	COALESCE(p.created, '') AS payment_created,
	COALESCE(p.user, '') AS payment_user,
	COALESCE(p.stripe_code, '') AS stripe_code,
	(SELECT COUNT(*) FROM boutique_orders o2 WHERE o2.payment = o.payment AND o.payment != '') AS same_payment
FROM boutique_orders o
LEFT JOIN users u ON u.id = o.user
LEFT JOIN payments p ON p.id = o.payment`

func payTicketSelect(withCustomer bool) string {
	customer := "'' AS customer_data, '' AS link"
	if withCustomer {
		customer = "COALESCE(t.customer_data, '') AS customer_data, COALESCE(t.link, '') AS link"
	}
	return `
SELECT t.id, t.created, t.updated,
	COALESCE(t.name, '') AS name,
	COALESCE(t.description, '') AS description,
	COALESCE(t.user_id, '') AS user_id,
	COALESCE(t.internal_ref_id, '') AS internal_ref_id,
	COALESCE(t.start_date, '') AS start_date,
	COALESCE(t.end_date, '') AS end_date,
	COALESCE(t.deadline, '') AS deadline,
	` + customer + `,
	COALESCE(u.name, '') AS user_name,
	COALESCE(u.email, '') AS user_email,
	(u.id IS NOT NULL) AS user_exists
FROM tickets t
LEFT JOIN users u ON u.id = t.user_id`
}

// payWhere accumula condizioni SQL con parametri dbx ({:nome}).
type payWhere struct {
	conds  []string
	params dbx.Params
}

func payNewWhere() *payWhere {
	return &payWhere{params: dbx.Params{}}
}

func (w *payWhere) add(cond string, params dbx.Params) {
	w.conds = append(w.conds, "("+cond+")")
	for k, v := range params {
		w.params[k] = v
	}
}

func (w *payWhere) sql() string {
	if len(w.conds) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(w.conds, " AND ")
}

func payLikeArg(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

func payRomeLocation() *time.Location {
	if loc, err := time.LoadLocation("Europe/Rome"); err == nil {
		return loc
	}
	return time.UTC
}

// payDayBounds converte from/to (YYYY-MM-DD, giorni di calendario a Roma, to
// incluso) nei limiti UTC nel formato delle date di PocketBase.
func payDayBounds(from, to string) (string, string) {
	loc := payRomeLocation()
	var a, b string
	if t, err := time.ParseInLocation("2006-01-02", from, loc); err == nil {
		a = t.UTC().Format(types.DefaultDateLayout)
	}
	if t, err := time.ParseInLocation("2006-01-02", to, loc); err == nil {
		b = t.AddDate(0, 0, 1).UTC().Format(types.DefaultDateLayout)
	}
	return a, b
}

func payAddPeriod(w *payWhere, col string, q url.Values) {
	from, to := payDayBounds(q.Get("from"), q.Get("to"))
	if from != "" {
		w.add(col+" >= {:from}", dbx.Params{"from": from})
	}
	if to != "" {
		w.add(col+" < {:to}", dbx.Params{"to": to})
	}
}

func payPageParam(q url.Values) int {
	p, _ := strconv.Atoi(q.Get("page"))
	if p < 1 {
		p = 1
	}
	return p
}

func payFilters(q url.Values) *payWhere {
	w := payNewWhere()
	if s := q.Get("status"); s != "" {
		w.add("COALESCE(p.status, '') = {:status}", dbx.Params{"status": s})
	}
	switch q.Get("type") {
	case "boutique":
		w.add("EXISTS (SELECT 1 FROM boutique_orders o WHERE o.payment = p.id)", nil)
	case "donazione":
		w.add("NOT EXISTS (SELECT 1 FROM boutique_orders o WHERE o.payment = p.id)", nil)
	}
	payAddPeriod(w, "p.created", q)
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		w.add(`p.id = {:q} OR p.stripe_code = {:q} OR p.user = {:q}
			OR u.name LIKE {:like} ESCAPE '\' OR u.email LIKE {:like} ESCAPE '\'
			OR p.description LIKE {:like} ESCAPE '\'
			OR EXISTS (SELECT 1 FROM boutique_orders o WHERE o.payment = p.id AND o.id = {:q})`,
			dbx.Params{"q": s, "like": payLikeArg(s)})
	}
	return w
}

func payOrderFilters(q url.Values) *payWhere {
	w := payNewWhere()
	if s := q.Get("status"); s != "" {
		w.add("COALESCE(o.status, '') = {:status}", dbx.Params{"status": s})
	}
	if s := q.Get("payment_status"); s != "" {
		w.add("COALESCE(p.status, '') = {:pstatus}", dbx.Params{"pstatus": s})
	}
	payAddPeriod(w, "o.created", q)
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		w.add(`o.id = {:q} OR o.payment = {:q} OR o.user = {:q} OR p.stripe_code = {:q}
			OR u.name LIKE {:like} ESCAPE '\' OR u.email LIKE {:like} ESCAPE '\'
			OR o.delivery_data LIKE {:like} ESCAPE '\'`,
			dbx.Params{"q": s, "like": payLikeArg(s)})
	}
	return w
}

func payTicketFilters(q url.Values) *payWhere {
	w := payNewWhere()
	payAddPeriod(w, "t.created", q)
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		w.add(`t.id = {:q} OR t.user_id = {:q}
			OR t.name LIKE {:like} ESCAPE '\' OR t.description LIKE {:like} ESCAPE '\'
			OR u.name LIKE {:like} ESCAPE '\' OR u.email LIKE {:like} ESCAPE '\'
			OR t.customer_data LIKE {:like} ESCAPE '\'`,
			dbx.Params{"q": s, "like": payLikeArg(s)})
	}
	switch q.Get("problem") {
	case "no_user":
		w.add("COALESCE(t.user_id, '') = '' OR u.id IS NULL", nil)
	}
	return w
}

func payQueryPayments(app core.App, w *payWhere, tail string) ([]payRow, error) {
	rows := []payRow{}
	err := app.DB().NewQuery(paySelect + w.sql() + " " + tail).Bind(w.params).All(&rows)
	return rows, err
}

func payQueryOrders(app core.App, w *payWhere, tail string) ([]payOrderRow, error) {
	rows := []payOrderRow{}
	err := app.DB().NewQuery(payOrderSelect + w.sql() + " " + tail).Bind(w.params).All(&rows)
	return rows, err
}

func payQueryTickets(app core.App, w *payWhere, withCustomer bool, tail string) ([]payTicketRow, error) {
	rows := []payTicketRow{}
	err := app.DB().NewQuery(payTicketSelect(withCustomer) + w.sql() + " " + tail).Bind(w.params).All(&rows)
	return rows, err
}

func payItoa(n int) string {
	return strconv.Itoa(n)
}

func payTwoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func payLimitOffset(page, perPage int) string {
	return "LIMIT " + strconv.Itoa(perPage) + " OFFSET " + strconv.Itoa((page-1)*perPage)
}
