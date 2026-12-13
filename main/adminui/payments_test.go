package adminui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "mensadb/migrations"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/pocketbase/pocketbase/tools/types"
)

// DB PocketBase vero con lo schema di produzione. Nessuna chiamata a Stripe
// o Printful: gli endpoint leggono solo DB e log.

var payNow = time.Date(2026, time.March, 10, 12, 0, 0, 0, time.UTC)

type payFixture struct {
	app core.App
	ids map[string]string
}

func payNewPaymentsApp(t *testing.T) *payFixture {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}

	prev := payNowFunc
	payNowFunc = func() time.Time { return payNow }
	t.Cleanup(func() { payNowFunc = prev })

	f := &payFixture{app: app, ids: map[string]string{}}
	f.seed(t)
	return f
}

func payAgo(d time.Duration) string {
	return payNow.Add(-d).UTC().Format(types.DefaultDateLayout)
}

const payDay = 24 * time.Hour

// save crea il record e poi forza created/updated (gli autodate non si
// impostano da Save).
func (f *payFixture) save(t *testing.T, key, collection string, fields map[string]any, created, updated string) string {
	t.Helper()
	col, err := f.app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	rec := core.NewRecord(col)
	for k, v := range fields {
		rec.Set(k, v)
	}
	if col.IsAuth() {
		rec.SetPassword("Password12345")
	}
	if err := f.app.Save(rec); err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	if updated == "" {
		updated = created
	}
	if created != "" {
		set := "created = {:c}"
		if col.Fields.GetByName("updated") != nil {
			set += ", updated = {:u}"
		}
		_, err = f.app.DB().NewQuery("UPDATE " + collection + " SET " + set + " WHERE id = {:id}").
			Bind(dbx.Params{"c": created, "u": updated, "id": rec.Id}).Execute()
		if err != nil {
			t.Fatal(err)
		}
	}
	f.ids[key] = rec.Id
	return rec.Id
}

func (f *payFixture) seed(t *testing.T) {
	mario := f.save(t, "mario", "users", map[string]any{"email": "mario@example.com", "name": "Mario Rossi"}, payAgo(400*payDay), "")
	anna := f.save(t, "anna", "users", map[string]any{"email": "anna@example.com", "name": "Anna Bianchi"}, payAgo(400*payDay), "")

	f.save(t, "secret", "users_secrets", map[string]any{"user": mario, "key": "stripe_customer_id", "value": "cus_TEST123"}, "", "")
	f.save(t, "otherSecret", "users_secrets", map[string]any{"user": mario, "key": "altro", "value": "NON-DEVE-USCIRE"}, "", "")
	f.save(t, "pm", "users_payment_method", map[string]any{
		"user":              mario,
		"payment_method_id": "pm_TEST",
		"data":              `{"card":{"brand":"visa","last4":"4242","exp_month":3,"exp_year":2029,"fingerprint":"FP-SEGRETO"}}`,
	}, "", "")

	maglia := f.save(t, "maglia", "boutique", map[string]any{"name": "Maglietta", "amount": 2000}, "", "")
	tazza := f.save(t, "tazza", "boutique", map[string]any{"name": "Tazza", "amount": 1000}, "", "")

	f.save(t, "pDon", "payments", map[string]any{"user": mario, "status": "succeeded", "amount": 500, "stripe_code": "pi_don"}, payAgo(10*payDay), payAgo(10*payDay-time.Minute))
	f.save(t, "pShop", "payments", map[string]any{"user": mario, "status": "succeeded", "amount": 3000, "stripe_code": "pi_shop"}, payAgo(6*payDay), payAgo(5*payDay))
	f.save(t, "pProc", "payments", map[string]any{"user": anna, "status": "processing", "amount": 1000, "stripe_code": "pi_proc"}, payAgo(9*payDay), payAgo(8*payDay))
	f.save(t, "pAband", "payments", map[string]any{"user": anna, "status": "requires_confirmation", "amount": 1000, "stripe_code": "pi_aband"}, payAgo(3*payDay), "")
	f.save(t, "pDup1", "payments", map[string]any{"user": anna, "status": "succeeded", "amount": 700, "stripe_code": "pi_dup"}, payAgo(20*payDay), "")
	f.save(t, "pDup2", "payments", map[string]any{"user": anna, "status": "requires_confirmation", "amount": 700, "stripe_code": "pi_dup"}, payAgo(20*payDay), "")
	f.save(t, "pNoCode", "payments", map[string]any{"user": anna, "status": "requires_payment_method", "amount": 100}, payAgo(1*payDay), "")

	f.save(t, "oShop", "boutique_orders", map[string]any{
		"user": mario, "payment": f.ids["pShop"], "boutique_products": []string{maglia, tazza},
		"total": 3000, "status": "processing", "delivery_data": `{"name":"Mario Rossi","city":"Roma"}`,
	}, payAgo(6*payDay), "")
	f.save(t, "oUnpaid", "boutique_orders", map[string]any{
		"user": anna, "payment": f.ids["pAband"], "boutique_products": []string{tazza},
		"total": 1000, "status": "shipped",
	}, payAgo(3*payDay), "")
	f.save(t, "oNoPay", "boutique_orders", map[string]any{
		"user": anna, "total": 500, "status": "processing",
	}, payAgo(2*payDay), "")
	// un prodotto tolto dal catalogo a mano (cancellandolo da PocketBase la
	// relazione verrebbe ripulita)
	_, err := f.app.DB().NewQuery(`UPDATE boutique_orders SET boutique_products = '["zzzzzzzzzzzzzzz"]' WHERE id = {:id}`).
		Bind(dbx.Params{"id": f.ids["oNoPay"]}).Execute()
	if err != nil {
		t.Fatal(err)
	}

	f.save(t, "tOk", "tickets", map[string]any{"id": "ext_ok_1", "name": "Cena sociale", "user_id": mario, "deadline": payAgo(-10 * payDay)}, payAgo(1*payDay), "")
	f.save(t, "tNoUser", "tickets", map[string]any{"id": "ext_nouser", "name": "Raduno", "user_id": "", "deadline": payAgo(-10 * payDay), "customer_data": `{"email":"chi@example.com"}`}, payAgo(1*payDay), "")
	f.save(t, "tNoDeadline", "tickets", map[string]any{"id": "ext_nodl", "name": "Gita", "user_id": mario}, payAgo(1*payDay), "")

	f.save(t, "evt", "processed_webhook_events", map[string]any{"provider": "stripe", "event_id": "evt_shop"}, payAgo(5*payDay), "")
	f.save(t, "evtOld", "processed_webhook_events", map[string]any{"provider": "stripe", "event_id": "evt_old"}, payAgo(40*payDay), "")
	f.save(t, "evtPf", "processed_webhook_events", map[string]any{"provider": "printful", "event_id": "pf_1"}, payAgo(2*payDay), "")

	f.log(t, payAgo(5*payDay), 0, "POST /api/payment/webhook", map[string]any{"type": "request", "url": "/api/payment/webhook", "method": "POST", "status": 200})
	f.log(t, payAgo(5*payDay-time.Minute), 8, "POST /api/payment/webhook", map[string]any{"type": "request", "url": "/api/payment/webhook", "method": "POST", "status": 500})
	f.log(t, payAgo(1*payDay), 4, "printful webhook: invalid signature, dropping", map[string]any{"ip": "1.2.3.4", "len": 10})
	f.log(t, payAgo(1*payDay), 0, "POST /api/cs/exapp/store-user-ticket", map[string]any{"type": "request", "url": "/api/cs/exapp/store-user-ticket", "method": "POST", "status": 200})
	f.log(t, payAgo(1*payDay), 0, "GET /api/collections/users/records", map[string]any{"type": "request", "url": "/api/collections/users/records", "method": "GET", "status": 500})
}

func (f *payFixture) log(t *testing.T, created string, level int, msg string, data map[string]any) {
	t.Helper()
	l := &core.Log{Message: msg, Level: level, Data: types.JSONMap[any](data)}
	l.Id = core.GenerateDefaultRandomId()
	l.Created, _ = types.ParseDateTime(created)
	if err := f.app.AuxSave(l); err != nil {
		t.Fatal(err)
	}
}

func payCallAdmin(t *testing.T, app core.App, h func(*core.RequestEvent) error, target, id string, out any) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if id != "" {
		req.SetPathValue("id", id)
	}
	rec := httptest.NewRecorder()
	e := &core.RequestEvent{App: app}
	e.Request = req
	e.Response = rec
	if err := h(e); err != nil {
		var apiErr *router.ApiError
		if errors.As(err, &apiErr) {
			return apiErr.Status
		}
		t.Fatalf("%s: %v", target, err)
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: %v\n%s", target, err, rec.Body.String())
		}
	}
	return rec.Code
}

func payCodes(list []payAnomaly) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.Code)
	}
	return out
}

func payHasCode(list []payAnomaly, code string) bool {
	for _, a := range list {
		if a.Code == code {
			return true
		}
	}
	return false
}

func TestPayListPayments(t *testing.T) {
	f := payNewPaymentsApp(t)

	var all payListResponse
	if code := payCallAdmin(t, f.app, payListPayments, "/payments", "", &all); code != 200 {
		t.Fatalf("status %d", code)
	}
	if all.TotalItems != 7 || len(all.Items) != 7 {
		t.Fatalf("attesi 7 pagamenti, avuti %d/%d", all.TotalItems, len(all.Items))
	}
	var succ payStatusTotal
	for _, s := range all.Totals {
		if s.Status == "succeeded" {
			succ = s
		}
	}
	if succ.Count != 3 || succ.Amount != 4200 || succ.BoutiqueCount != 1 || succ.BoutiqueAmount != 3000 {
		t.Errorf("totali riusciti sbagliati: %+v", succ)
	}

	byID := map[string]payItem{}
	for _, it := range all.Items {
		byID[it.ID] = it
	}
	shop := byID[f.ids["pShop"]]
	if shop.Type != "boutique" || shop.Order == nil || shop.Order.ID != f.ids["oShop"] || shop.User == nil || shop.User.Name != "Mario Rossi" {
		t.Errorf("pagamento boutique: %+v", shop)
	}
	if byID[f.ids["pDon"]].Type != "donazione" || len(byID[f.ids["pDon"]].Anomalies) != 0 {
		t.Errorf("donazione: %+v", byID[f.ids["pDon"]])
	}
	for key, code := range map[string]string{
		"pProc":   "stale_processing",
		"pAband":  "not_completed",
		"pDup1":   "duplicate_stripe_code",
		"pDup2":   "duplicate_stripe_code",
		"pNoCode": "no_stripe_code",
	} {
		if !payHasCode(byID[f.ids[key]].Anomalies, code) {
			t.Errorf("%s: manca %s in %v", key, code, payCodes(byID[f.ids[key]].Anomalies))
		}
	}

	cases := []struct {
		query string
		want  []string
	}{
		{"?type=donazione&status=succeeded", []string{"pDon", "pDup1"}},
		{"?type=boutique", []string{"pShop", "pAband"}},
		{"?q=mario", []string{"pDon", "pShop"}},
		{"?q=pi_shop", []string{"pShop"}},
		{"?q=" + f.ids["oShop"], []string{"pShop"}},
		// 6 giorni fa alle 13 di Roma: solo pShop
		{"?from=2026-03-04&to=2026-03-04", []string{"pShop"}},
		{"?q=100%25", nil}, // il % non fa da jolly
	}
	for _, c := range cases {
		var r payListResponse
		payCallAdmin(t, f.app, payListPayments, "/payments"+c.query, "", &r)
		got := map[string]bool{}
		for _, it := range r.Items {
			got[it.ID] = true
		}
		if len(got) != len(c.want) || r.TotalItems != len(c.want) {
			t.Errorf("%s: attesi %v, avuti %d elementi (%d totali)", c.query, c.want, len(got), r.TotalItems)
			continue
		}
		for _, k := range c.want {
			if !got[f.ids[k]] {
				t.Errorf("%s: manca %s", c.query, k)
			}
		}
	}
}

func TestPayListOrders(t *testing.T) {
	f := payNewPaymentsApp(t)

	var r payOrdersResponse
	if code := payCallAdmin(t, f.app, payListOrders, "/payments/orders", "", &r); code != 200 {
		t.Fatalf("status %d", code)
	}
	if r.TotalItems != 3 {
		t.Fatalf("attesi 3 ordini, avuti %d", r.TotalItems)
	}
	byID := map[string]payOrderItem{}
	for _, it := range r.Items {
		byID[it.ID] = it
	}

	shop := byID[f.ids["oShop"]]
	if len(shop.Products) != 2 || shop.Products[0].Name != "Maglietta" || !shop.Products[1].Exists {
		t.Errorf("prodotti: %+v", shop.Products)
	}
	if shop.Delivery["city"] != "Roma" {
		t.Errorf("indirizzo: %+v", shop.Delivery)
	}
	if shop.Payment == nil || shop.Payment.StripeCode != "pi_shop" || shop.Payment.Status != "succeeded" {
		t.Errorf("pagamento: %+v", shop.Payment)
	}
	if !payHasCode(shop.Anomalies, "paid_order_stuck") {
		t.Errorf("oShop: %v", payCodes(shop.Anomalies))
	}
	if a := byID[f.ids["oUnpaid"]].Anomalies; len(a) == 0 || a[0].Code != "unpaid_advanced" || a[0].Severity != paySevDanger {
		t.Errorf("oUnpaid: %v", payCodes(a))
	}
	noPay := byID[f.ids["oNoPay"]]
	if !payHasCode(noPay.Anomalies, "order_no_payment") || !payHasCode(noPay.Anomalies, "missing_products") {
		t.Errorf("oNoPay: %v", payCodes(noPay.Anomalies))
	}
	if noPay.Products[0].Exists {
		t.Errorf("prodotto inesistente segnato come esistente")
	}

	var filtered payOrdersResponse
	payCallAdmin(t, f.app, payListOrders, "/payments/orders?payment_status=succeeded", "", &filtered)
	if filtered.TotalItems != 1 || filtered.Items[0].ID != f.ids["oShop"] {
		t.Errorf("filtro per stato pagamento: %+v", filtered.payListMeta)
	}
	for _, s := range r.Totals {
		if s.Status == "processing" && (s.Count != 2 || s.Paid != 1 || s.PaidTotal != 3000) {
			t.Errorf("totali processing: %+v", s)
		}
	}
}

func TestPayListTickets(t *testing.T) {
	f := payNewPaymentsApp(t)

	var r payTicketsResponse
	payCallAdmin(t, f.app, payListTickets, "/payments/tickets", "", &r)
	if r.TotalItems != 3 || r.NoUser != 1 {
		t.Fatalf("biglietti: %d, senza socio %d", r.TotalItems, r.NoUser)
	}
	for _, it := range r.Items {
		if it.Link != "" || it.CustomerData != nil || it.CustomerText != "" {
			t.Errorf("nell'elenco non devono esserci link e dati cliente: %+v", it)
		}
		switch it.ID {
		case "ext_ok_1":
			if len(it.Anomalies) != 0 {
				t.Errorf("biglietto ok: %v", payCodes(it.Anomalies))
			}
		case "ext_nouser":
			if !payHasCode(it.Anomalies, "ticket_no_user") {
				t.Errorf("senza socio: %v", payCodes(it.Anomalies))
			}
		case "ext_nodl":
			if !payHasCode(it.Anomalies, "ticket_no_deadline") {
				t.Errorf("senza scadenza: %v", payCodes(it.Anomalies))
			}
		}
	}

	var byEmail payTicketsResponse
	payCallAdmin(t, f.app, payListTickets, "/payments/tickets?q=chi@example.com", "", &byEmail)
	if byEmail.TotalItems != 1 || byEmail.Items[0].ID != "ext_nouser" {
		t.Errorf("ricerca nei dati cliente: %+v", byEmail.payListMeta)
	}
}

func TestPayAnomaliesEndpoint(t *testing.T) {
	f := payNewPaymentsApp(t)

	var r payAnomaliesResponse
	if code := payCallAdmin(t, f.app, payListAnomalies, "/payments/anomalies", "", &r); code != 200 {
		t.Fatalf("status %d", code)
	}
	found := map[string]bool{}
	for i, it := range r.Items {
		found[it.Kind+":"+it.ID] = true
		if i > 0 && paySeverityRank(r.Items[i-1].Anomalies[0].Severity) > paySeverityRank(it.Anomalies[0].Severity) {
			t.Errorf("non ordinato per gravita` alla posizione %d", i)
		}
		if !payHasProblems(it.Anomalies) {
			t.Errorf("senza info=1 non devono esserci elementi solo informativi: %+v", it)
		}
	}
	for _, k := range []string{"payment:pProc", "payment:pDup1", "payment:pNoCode", "order:oShop", "order:oUnpaid", "order:oNoPay", "ticket:tNoUser", "ticket:tNoDeadline"} {
		kind, key, _ := strings.Cut(k, ":")
		if !found[kind+":"+f.ids[key]] {
			t.Errorf("manca %s", k)
		}
	}
	if found["payment:"+f.ids["pAband"]] || found["payment:"+f.ids["pDon"]] {
		t.Errorf("pAband (solo info) o pDon (ok) non devono comparire")
	}

	var withInfo payAnomaliesResponse
	payCallAdmin(t, f.app, payListAnomalies, "/payments/anomalies?info=1", "", &withInfo)
	if len(withInfo.Items) <= len(r.Items) {
		t.Errorf("con info=1 attesi piu` elementi: %d vs %d", len(withInfo.Items), len(r.Items))
	}

	h := r.Health
	var stripe payProviderHealth
	for _, p := range h.Providers {
		if p.Provider == "stripe" {
			stripe = p
		}
	}
	if stripe.Total != 2 || stripe.Last7 != 1 || stripe.Last30 != 1 || stripe.Last != payAgo(5*payDay) {
		t.Errorf("salute stripe: %+v", stripe)
	}
	// dopo l'ultimo webhook: pAband e pNoCode (pProc e` di prima)
	if h.PendingAfterLastStripe != 2 {
		t.Errorf("pagamenti aperti dopo l'ultimo webhook: %d", h.PendingAfterLastStripe)
	}
	if !h.Logs.Enabled || h.Logs.Error != "" {
		t.Fatalf("log: %+v", h.Logs)
	}
	var sawStripe500, sawPrintful, sawOther bool
	for _, p := range h.Logs.Problems {
		switch {
		case p.Group == "stripe_webhook" && p.Status == 500:
			sawStripe500 = true
		case strings.Contains(p.Message, "printful webhook"):
			sawPrintful = true
		case strings.Contains(p.URL, "/api/collections/"):
			sawOther = true
		}
	}
	if !sawStripe500 || !sawPrintful || sawOther {
		t.Errorf("problemi nei log: stripe500=%v printful=%v altro=%v (%+v)", sawStripe500, sawPrintful, sawOther, h.Logs.Problems)
	}
	if !payHasCode(h.Anomalies, "stripe_webhook_errors") || !payHasCode(h.Anomalies, "printful_bad_signature") {
		t.Errorf("anomalie dei webhook: %v", payCodes(h.Anomalies))
	}
	for _, g := range h.Logs.Groups {
		if g.Group == "stripe_webhook" && (g.Total != 2 || g.Errors != 1) {
			t.Errorf("gruppo stripe: %+v", g)
		}
	}
}

func TestPayStripeSilence(t *testing.T) {
	f := payNewPaymentsApp(t)
	// nessun webhook da 20 giorni, con pagamenti recenti
	_, err := f.app.DB().NewQuery("DELETE FROM processed_webhook_events WHERE event_id = 'evt_shop'").Execute()
	if err != nil {
		t.Fatal(err)
	}
	h, err := payLoadWebhookHealth(f.app, payNow)
	if err != nil {
		t.Fatal(err)
	}
	if !payHasCode(h.Anomalies, "stripe_silence") {
		t.Errorf("attesa stripe_silence: %v", payCodes(h.Anomalies))
	}

	_, err = f.app.DB().NewQuery("DELETE FROM processed_webhook_events").Execute()
	if err != nil {
		t.Fatal(err)
	}
	h, _ = payLoadWebhookHealth(f.app, payNow)
	if !payHasCode(h.Anomalies, "stripe_never") {
		t.Errorf("attesa stripe_never: %v", payCodes(h.Anomalies))
	}
}

func TestPayCase(t *testing.T) {
	f := payNewPaymentsApp(t)

	// stessa pratica da id pagamento, id Stripe e id ordine
	for _, id := range []string{f.ids["pShop"], "pi_shop", f.ids["oShop"]} {
		var c payCaseResponse
		code := payCallAdmin(t, f.app, payGetCase, "/payments/case/"+id, id, &c)
		if code != 200 {
			t.Fatalf("%s: status %d", id, code)
		}
		wantKind := "payment"
		if id == f.ids["oShop"] {
			wantKind = "order"
		}
		if c.Kind != wantKind || c.Payment == nil || c.Payment.ID != f.ids["pShop"] || len(c.Orders) != 1 || c.Orders[0].ID != f.ids["oShop"] {
			t.Fatalf("%s: pratica sbagliata: kind=%s payment=%v orders=%d", id, c.Kind, c.Payment, len(c.Orders))
		}
		if c.User == nil || !c.User.Exists || c.User.Name != "Mario Rossi" || c.User.StripeCustomerID != "cus_TEST123" {
			t.Errorf("%s: socio: %+v", id, c.User)
		}
		if len(c.User.PaymentMethods) != 1 {
			t.Fatalf("metodi salvati: %+v", c.User.PaymentMethods)
		}
		if pm := c.User.PaymentMethods[0]; pm.Brand != "visa" || pm.Last4 != "4242" || pm.Exp != "03/2029" || pm.PaymentMethodID != "pm_TEST" {
			t.Errorf("metodo salvato: %+v", pm)
		}
		if len(c.History.Payments) != 2 || len(c.History.Tickets) != 2 {
			t.Errorf("storico: %d pagamenti, %d biglietti", len(c.History.Payments), len(c.History.Tickets))
		}
		if c.Webhooks == nil || len(c.Webhooks.Events) != 1 || c.Webhooks.Events[0].EventID != "evt_shop" {
			t.Errorf("eventi webhook: %+v", c.Webhooks)
		}
		if len(c.Webhooks.Logs) != 2 {
			t.Errorf("log nella finestra: %+v", c.Webhooks.Logs)
		}
		if c.UserLogs.Enabled {
			t.Errorf("LogAuthId e` spento di default")
		}
	}

	// nessun segreto nella risposta
	req := httptest.NewRequest(http.MethodGet, "/payments/case/x", nil)
	req.SetPathValue("id", f.ids["pShop"])
	rec := httptest.NewRecorder()
	e := &core.RequestEvent{App: f.app}
	e.Request, e.Response = req, rec
	if err := payGetCase(e); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"FP-SEGRETO", "NON-DEVE-USCIRE", "fingerprint", "password", "tokenKey"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("la risposta contiene %q", secret)
		}
	}

	var tk payCaseResponse
	if code := payCallAdmin(t, f.app, payGetCase, "/payments/case/ext_nouser", "ext_nouser", &tk); code != 200 {
		t.Fatalf("biglietto: status %d", code)
	}
	if tk.Kind != "ticket" || tk.Ticket == nil || tk.Ticket.CustomerData["email"] != "chi@example.com" || tk.User != nil {
		t.Errorf("pratica biglietto: %+v", tk)
	}
	// nella pratica di un biglietto solo i log dei biglietti, non i webhook
	if tk.Webhooks == nil || len(tk.Webhooks.Logs) != 1 || tk.Webhooks.Logs[0].Group != "tickets" || len(tk.Webhooks.Events) != 0 {
		t.Errorf("log del biglietto: %+v", tk.Webhooks)
	}
	if !payHasCode(tk.Ticket.Anomalies, "ticket_no_user") {
		t.Errorf("biglietto senza socio: %v", payCodes(tk.Ticket.Anomalies))
	}

	var noPay payCaseResponse
	payCallAdmin(t, f.app, payGetCase, "/payments/case/"+f.ids["oNoPay"], f.ids["oNoPay"], &noPay)
	if noPay.Kind != "order" || noPay.Payment != nil || len(noPay.Orders) != 1 || noPay.User == nil || noPay.User.Name != "Anna Bianchi" {
		t.Errorf("ordine senza pagamento: %+v", noPay)
	}

	if code := payCallAdmin(t, f.app, payGetCase, "/payments/case/nope", "nope", nil); code != http.StatusNotFound {
		t.Errorf("id sconosciuto: status %d", code)
	}
}

func TestPayCardSummary(t *testing.T) {
	cases := []struct{ data, brand, last4, exp string }{
		{`{"card":{"brand":"visa","last4":"4242","exp_month":12,"exp_year":2030}}`, "visa", "4242", "12/2030"},
		{`{"brand":"mastercard","last4":"5555"}`, "mastercard", "5555", ""},
		{`{"last4":"4000000000000002"}`, "", "0002", ""},
		{`non json`, "", "", ""},
		{``, "", "", ""},
	}
	for _, c := range cases {
		b, l, e := payCardSummary(c.data)
		if b != c.brand || l != c.last4 || e != c.exp {
			t.Errorf("%q: %q %q %q", c.data, b, l, e)
		}
	}
}

func TestPayDayBoundsRome(t *testing.T) {
	// a marzo Roma e` UTC+1: il giorno inizia alle 23:00 UTC del giorno prima
	from, to := payDayBounds("2026-03-04", "2026-03-04")
	if from != "2026-03-03 23:00:00.000Z" || to != "2026-03-04 23:00:00.000Z" {
		t.Errorf("%s - %s", from, to)
	}
	if a, b := payDayBounds("", "boh"); a != "" || b != "" {
		t.Errorf("date non valide: %q %q", a, b)
	}
}
