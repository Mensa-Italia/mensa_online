package payment

import (
	"errors"
	"github.com/pocketbase/pocketbase/core"
	"github.com/stripe/stripe-go/v81"
	"mensadb/tools/dbtools"
	"mensadb/tools/payment"
	"strconv"
)

var errNoDefaultPaymentMethod = errors.New("il socio non ha un metodo di pagamento predefinito")

func donateHandler(e *core.RequestEvent) error {
	isLogged, authUser := dbtools.UserIsLoggedIn(e)
	if !isLogged {
		return e.String(401, "Unauthorized")
	}

	amount := e.Request.FormValue("amount")
	if amount == "" {
		return e.String(400, "Invalid amount")
	}

	intAmount, err := strconv.ParseInt(amount, 10, 64)
	if err != nil {
		return e.String(400, "Invalid amount")
	}

	_, paymentIntent, err := createPayment(e.App, authUser.Id, int(intAmount))
	if err != nil {
		// La risposta resta quella di sempre (200 con null) per non cambiare
		// il contratto con l'app, ma l'errore non sparisce piu` nel nulla.
		e.App.Logger().Error("donazione: creazione pagamento fallita", "user", authUser.Id, "err", err)
	}

	return e.JSON(200, paymentIntent)
}

func createPayment(app core.App, userId string, amount int) (*core.Record, *stripe.PaymentIntent, error) {
	collection, err := app.FindCollectionByNameOrId("payments")
	if err != nil {
		return nil, nil, err
	}

	paymentIntent, err := stripeCreatePaymentIntent(app, userId, int64(amount))
	if err != nil {
		return nil, nil, err
	}
	record := core.NewRecord(collection)
	record.Set("amount", amount)
	record.Set("user", userId)
	record.Set("stripe_code", paymentIntent.ID)
	record.Set("status", string(paymentIntent.Status))
	err = app.Save(record)
	if err != nil {
		return nil, nil, err
	}
	return record, paymentIntent, nil
}

func stripeCreatePaymentIntent(app core.App, userId string, amount int64) (*stripe.PaymentIntent, error) {
	customerId, err := payment.GetCustomerId(app, userId)
	if err != nil {
		return nil, err
	}
	customer, err := payment.GetClient().Customers.Get(customerId, nil)
	if err != nil {
		return nil, err
	}
	// Un socio senza metodo di pagamento predefinito mandava in panic la
	// richiesta: ora e` un errore normale.
	if customer.InvoiceSettings == nil || customer.InvoiceSettings.DefaultPaymentMethod == nil {
		return nil, errNoDefaultPaymentMethod
	}
	params := &stripe.PaymentIntentParams{
		Amount:      stripe.Int64(amount),
		Currency:    stripe.String(string(stripe.CurrencyEUR)),
		Customer:    stripe.String(customerId),
		Description: stripe.String("Donation"),
		AutomaticPaymentMethods: &stripe.PaymentIntentAutomaticPaymentMethodsParams{
			Enabled: stripe.Bool(true),
		},
		PaymentMethod: stripe.String(customer.InvoiceSettings.DefaultPaymentMethod.ID),
		Metadata: map[string]string{
			"userId":     userId,
			"created_by": "Mensa Online",
		},
	}
	clientStripe := payment.GetClient()
	intent, err := clientStripe.PaymentIntents.New(params)
	if err != nil {
		return nil, err
	}
	return intent, nil
}
