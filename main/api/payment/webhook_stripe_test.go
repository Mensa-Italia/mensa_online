package payment

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	_ "mensadb/migrations"
	"mensadb/tools/env"

	"github.com/pocketbase/pocketbase/core"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/webhook"
)

func newWebhookTestApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	return app
}

// callStripeWebhook manda a webhookStripe un evento payment_intent firmato
// con lo stesso segreto che legge il codice.
func callStripeWebhook(t *testing.T, app core.App, eventID, intentID, status string) int {
	t.Helper()
	payload := []byte(fmt.Sprintf(`{"id":%q,"object":"event","api_version":%q,"type":"payment_intent.succeeded","data":{"object":{"id":%q,"object":"payment_intent","status":%q}}}`,
		eventID, stripe.APIVersion, intentID, status))
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{
		Payload:   payload,
		Secret:    env.GetStripeWebhookSignature(),
		Timestamp: time.Now(),
	})

	req := httptest.NewRequest(http.MethodPost, "/api/payment/webhook", bytes.NewReader(payload))
	req.Header.Set("Stripe-Signature", signed.Header)
	rec := httptest.NewRecorder()

	e := &core.RequestEvent{App: app}
	e.Request = req
	e.Response = rec
	if err := webhookStripe(e); err != nil {
		return http.StatusInternalServerError
	}
	return rec.Code
}

// Se il salvataggio del pagamento fallisce, Stripe riprova: il nuovo
// tentativo non deve essere scartato come duplicato, altrimenti il
// pagamento resta fermo per sempre.
func TestStripeWebhookRetryAfterSaveFailure(t *testing.T) {
	app := newWebhookTestApp(t)

	payments, err := app.FindCollectionByNameOrId("payments")
	if err != nil {
		t.Fatal(err)
	}
	p := core.NewRecord(payments)
	p.Set("stripe_code", "pi_test_123")
	p.Set("status", "processing")
	p.Set("amount", 1000)
	if err := app.Save(p); err != nil {
		t.Fatal(err)
	}

	failNext := true
	app.OnRecordUpdate("payments").BindFunc(func(e *core.RecordEvent) error {
		if failNext {
			failNext = false
			return errors.New("salvataggio fallito per il test")
		}
		return e.Next()
	})

	if code := callStripeWebhook(t, app, "evt_test_1", "pi_test_123", "succeeded"); code != http.StatusInternalServerError {
		t.Fatalf("primo tentativo: status %d, atteso 500", code)
	}
	if r, _ := app.FindRecordById("payments", p.Id); r.GetString("status") != "processing" {
		t.Fatalf("dopo il fallimento lo stato non doveva cambiare: %q", r.GetString("status"))
	}

	if code := callStripeWebhook(t, app, "evt_test_1", "pi_test_123", "succeeded"); code != http.StatusOK {
		t.Fatalf("nuovo tentativo: status %d, atteso 200", code)
	}
	if r, _ := app.FindRecordById("payments", p.Id); r.GetString("status") != "succeeded" {
		t.Fatalf("il nuovo tentativo doveva aggiornare il pagamento: %q", r.GetString("status"))
	}

	// e un terzo invio dello stesso evento ora e` davvero un duplicato
	n, _ := app.CountRecords("processed_webhook_events")
	if code := callStripeWebhook(t, app, "evt_test_1", "pi_test_123", "succeeded"); code != http.StatusOK {
		t.Fatalf("duplicato: status %d", code)
	}
	if m, _ := app.CountRecords("processed_webhook_events"); m != n || n != 1 {
		t.Fatalf("eventi registrati: prima %d, dopo %d, atteso 1", n, m)
	}
}
