package adminui

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	_ "mensadb/migrations"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Dati di prova per la vista Eventi, su un DB vero con lo schema di
// produzione (migrazioni comprese). Gli hook dell'app (notifiche, timbro
// automatico) qui non sono registrati: nessuna mail, push o chiamata AI.
type eventsFixture struct {
	app                 *tests.TestApp
	now                 time.Time
	mario, anna         *core.Record
	puglia, lombardia   *core.Record
	evPast, evFuture    *core.Record
	evHomonym           *core.Record
	stampPast, stampFut *core.Record
	stampFree           *core.Record
	sched, schedAlt     *core.Record
}

func tdt(t time.Time) string {
	d, _ := types.ParseDateTime(t)
	return d.String()
}

func pngImage(w, h int, c color.NRGBA, opaque bool) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if opaque || (x > w/4 && x < 3*w/4 && y > h/4 && y < 3*h/4) {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func mustSave(t *testing.T, app core.App, collection string, values map[string]any) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	for k, v := range values {
		r.Set(k, v)
	}
	if err := app.Save(r); err != nil {
		t.Fatalf("%s: %v", collection, err)
	}
	return r
}

func newEventsFixture(t *testing.T) *eventsFixture {
	t.Helper()
	app, err := tests.NewTestApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)

	f := &eventsFixture{app: app, now: time.Date(2026, time.June, 1, 10, 0, 0, 0, time.UTC)}
	march := time.Date(2026, time.March, 1, 18, 0, 0, 0, time.UTC)

	f.mario = mustSave(t, app, "users", map[string]any{
		"email": "mario@example.com", "password": "Password12345", "name": "Mario Rossi",
	})
	f.anna = mustSave(t, app, "users", map[string]any{
		"email": "anna@example.com", "password": "Password12345", "name": "Anna Bianchi",
	})
	f.puglia = mustSave(t, app, "local_offices", map[string]any{"name": "Puglia", "region": "Basilicata e Puglia"})
	f.lombardia = mustSave(t, app, "local_offices", map[string]any{"name": "Milano", "region": "Lombardia"})
	matera := mustSave(t, app, "positions", map[string]any{"name": "Sassi", "address": "Via Roma 1, Matera", "state": "Basilicata", "lat": 40.66, "lon": 16.6})

	cover, _ := filesystem.NewFileFromBytes(pngImage(1600, 800, color.NRGBA{200, 30, 30, 255}, true), "cover.png")
	f.evPast = mustSave(t, app, "events", map[string]any{
		"name": "Cena di primavera", "description": "Una cena", "when_start": tdt(march), "when_end": tdt(march.Add(4 * time.Hour)),
		"owner": f.mario.Id, "local_office": f.puglia.Id, "is_national": true, "is_public": true,
		"info_link": "https://example.com/info", "image": cover,
	})
	f.evFuture = mustSave(t, app, "events", map[string]any{
		"name": "Gita al lago", "when_start": tdt(f.now.AddDate(0, 1, 0)), "when_end": tdt(f.now.AddDate(0, 1, 1)),
		"owner": f.anna.Id, "local_office": f.lombardia.Id, "is_spot": true,
	})
	// omonimo dell'anno prima, senza sezione: la regione viene dall'indirizzo
	f.evHomonym = mustSave(t, app, "events", map[string]any{
		"name": "Cena di primavera", "when_start": tdt(march.AddDate(-1, 0, 0)),
		"owner": f.mario.Id, "position": matera.Id,
	})

	stampImg, _ := filesystem.NewFileFromBytes(pngImage(64, 64, color.NRGBA{255, 0, 0, 255}, false), "stamp.png")
	f.stampPast = mustSave(t, app, "stamp", map[string]any{"description": "Cena di primavera", "event": f.evPast.Id, "ink": "red", "image": stampImg})
	f.stampFut = mustSave(t, app, "stamp", map[string]any{"description": "Gita al lago", "event": f.evFuture.Id})
	// timbro omonimo non collegato: lo contano solo le statistiche per nome
	f.stampFree = mustSave(t, app, "stamp", map[string]any{"description": "Cena di primavera"})
	mustSave(t, app, "stamp_secret", map[string]any{"stamp": f.stampPast.Id, "code": "SEGRETISSIMO123"})

	for _, u := range []*core.Record{f.mario, f.anna} {
		mustSave(t, app, "stamp_users", map[string]any{"stamp": f.stampPast.Id, "user": u.Id})
	}
	mustSave(t, app, "stamp_users", map[string]any{"stamp": f.stampFree.Id, "user": f.anna.Id})
	mustSave(t, app, "stamp_users", map[string]any{"stamp": f.stampFut.Id, "user": f.mario.Id})

	f.sched = mustSave(t, app, "events_schedule", map[string]any{
		"title": "Cena", "event": f.evPast.Id, "when_start": tdt(march), "price": 35, "is_subscriptable": true,
	})
	f.schedAlt = mustSave(t, app, "events_schedule", map[string]any{
		"title": "Cena vegana", "event": f.evPast.Id, "when_start": tdt(march), "alternative_of": f.sched.Id,
	})
	pay := mustSave(t, app, "payments", map[string]any{"user": f.mario.Id, "description": "Cena", "amount": 35, "status": "succeeded"})
	mustSave(t, app, "events_schedule_subscribers", map[string]any{
		"event_schedule": f.sched.Id, "user": f.mario.Id, "qt": 2, "paid": true, "payment": pay.Id,
	})
	mustSave(t, app, "events_schedule_subscribers", map[string]any{"event_schedule": f.sched.Id, "user": f.anna.Id, "qt": 1})
	mustSave(t, app, "events_schedule_subscribers", map[string]any{
		"event_schedule": f.schedAlt.Id, "user": f.anna.Id, "qt": 1, "partecipation_data": map[string]any{"ospiti": 1},
	})

	mustSave(t, app, "tickets", map[string]any{
		"name": "Biglietto", "user_id": f.mario.Id, "internal_ref_id": "event:" + f.evPast.Id, "qr": "QR-SEGRETO",
	})
	mustSave(t, app, "tickets", map[string]any{"name": "Altro", "user_id": f.anna.Id, "internal_ref_id": "event:altro"})

	return f
}

func (f *eventsFixture) list(t *testing.T, query string) *eventsPage {
	t.Helper()
	v, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	page, err := queryEvents(f.app, parseEventsQuery(v), f.now)
	if err != nil {
		t.Fatalf("%q: %v", query, err)
	}
	return page
}

func ids(page *eventsPage) []string {
	out := make([]string, 0, len(page.Items))
	for _, it := range page.Items {
		out = append(out, it.ID)
	}
	return out
}

func sameIDs(t *testing.T, label string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("%s: %v, voluti %v", label, got, want)
	}
}

func TestQueryEvents(t *testing.T) {
	f := newEventsFixture(t)
	past, fut, hom := f.evPast.Id, f.evFuture.Id, f.evHomonym.Id

	all := f.list(t, "")
	if all.TotalItems != 3 || all.TotalPages != 1 {
		t.Fatalf("totale %d, pagine %d", all.TotalItems, all.TotalPages)
	}
	sameIDs(t, "default (-when_start)", ids(all), fut, past, hom)
	sameIDs(t, "when_start", ids(f.list(t, "sort=when_start")), hom, past, fut)
	sameIDs(t, "-redemptions", ids(f.list(t, "sort=-redemptions")), past, fut, hom)

	// conteggi e campi uniti
	var it eventListItem
	for _, x := range all.Items {
		if x.ID == past {
			it = x
		}
	}
	if it.Stamps != 1 || it.Redemptions != 2 || it.Subscriptions != 3 || it.Tickets != 1 {
		t.Errorf("conteggi: %+v", it)
	}
	if it.OwnerName != "Mario Rossi" || it.LocalOfficeName != "Puglia" || it.Region != "Puglia" || !it.IsNational || !it.IsPublic || it.IsSpot || !it.HasImage {
		t.Errorf("campi: %+v", it)
	}

	sameIDs(t, "q", ids(f.list(t, "q=primavera")), past, hom)
	sameIDs(t, "q per id", ids(f.list(t, "q="+fut)), fut)
	sameIDs(t, "q con %", ids(f.list(t, "q=%25")))
	sameIDs(t, "future", ids(f.list(t, "period=future")), fut)
	sameIDs(t, "past", ids(f.list(t, "period=past")), past, hom)
	sameIDs(t, "range", ids(f.list(t, "period=range&from=2026-03-01&to=2026-03-01")), past)
	sameIDs(t, "range solo da", ids(f.list(t, "period=range&from=2026-03-02")), fut)
	sameIDs(t, "nazionale", ids(f.list(t, "national=true")), past)
	sameIDs(t, "non nazionale", ids(f.list(t, "national=false")), fut, hom)
	sameIDs(t, "spot", ids(f.list(t, "spot=1")), fut)
	sameIDs(t, "pubblico", ids(f.list(t, "public=true")), past)
	sameIDs(t, "sezione", ids(f.list(t, "local_office="+f.lombardia.Id)), fut)
	// Puglia: la sezione "Basilicata e Puglia" e l'indirizzo in Basilicata
	sameIDs(t, "regione", ids(f.list(t, "region=Puglia")), past, hom)
	sameIDs(t, "organizzatore per nome", ids(f.list(t, "owner=rossi")), past, hom)
	sameIDs(t, "organizzatore per id", ids(f.list(t, "owner="+f.anna.Id)), fut)

	p2 := f.list(t, "perPage=2&page=2")
	if p2.TotalItems != 3 || p2.TotalPages != 2 {
		t.Errorf("paginazione: %+v", p2)
	}
	sameIDs(t, "pagina 2", ids(p2), hom)

	_, err := queryEvents(f.app, parseEventsQuery(url.Values{"period": {"range"}, "from": {"01/03/2026"}}), f.now)
	if !errors.Is(err, errBadDate) {
		t.Errorf("data non valida: %v", err)
	}

	filters, err := loadEventFilters(f.app)
	if err != nil {
		t.Fatal(err)
	}
	if len(filters.LocalOffices) != 2 || strings.Join(filters.Regions, ",") != "Lombardia,Puglia" {
		t.Errorf("filtri: %+v", filters)
	}
}

func TestLoadEventDetail(t *testing.T) {
	f := newEventsFixture(t)

	d, err := loadEventDetail(f.app, f.evPast.Id)
	if err != nil {
		t.Fatal(err)
	}

	if d.Event.Name != "Cena di primavera" || d.Event.InfoLink != "https://example.com/info" || !d.Event.IsNational {
		t.Errorf("evento: %+v", d.Event)
	}
	// copertina 1600x800: ridotta e in JPEG (opaca)
	if !strings.HasPrefix(d.Event.Image, "data:image/jpeg;base64,") {
		t.Errorf("copertina: %.40q (%s)", d.Event.Image, d.Event.ImageError)
	}
	if d.PublicURL != "https://svc.mensa.it/links/event/"+f.evPast.Id || d.Region != "Puglia" {
		t.Errorf("link/regione: %s %s", d.PublicURL, d.Region)
	}
	if d.Owner == nil || d.Owner.ID != f.mario.Id || d.Owner.EventsCount != 2 || !d.Owner.CanCreateEvents {
		t.Errorf("organizzatore: %+v", d.Owner)
	}
	if d.LocalOffice == nil || d.LocalOffice.ID != f.puglia.Id || d.Position != nil {
		t.Errorf("sezione/posizione: %+v %+v", d.LocalOffice, d.Position)
	}

	if len(d.Stamps) != 1 {
		t.Fatalf("timbri: %+v", d.Stamps)
	}
	s := d.Stamps[0]
	if s.ID != f.stampPast.Id || !s.HasCode || s.Redemptions != 2 || s.Ink != "red" || s.FirstRedeemed == "" {
		t.Errorf("timbro: %+v", s)
	}
	// PNG piccolo con trasparenza: passa com'e`
	if !strings.HasPrefix(s.Image, "data:image/png;base64,") {
		t.Errorf("immagine timbro: %.40q", s.Image)
	}
	if d.RedemptionsTotal != 2 || d.DistinctUsers != 2 || len(d.Redemptions) != 2 {
		t.Errorf("riscatti: %d %d %+v", d.RedemptionsTotal, d.DistinctUsers, d.Redemptions)
	}
	names := map[string]bool{}
	for _, r := range d.Redemptions {
		names[r.UserName] = true
		if r.StampID != f.stampPast.Id || r.Created == "" {
			t.Errorf("riscatto: %+v", r)
		}
	}
	if !names["Mario Rossi"] || !names["Anna Bianchi"] {
		t.Errorf("chi ha riscattato: %v", names)
	}

	// per nome: i due riscatti del timbro collegato piu` quello del timbro libero
	if d.RedemptionsByName != 3 {
		t.Errorf("riscatti per nome: %d", d.RedemptionsByName)
	}
	if len(d.UnlinkedStamps) != 1 || d.UnlinkedStamps[0].ID != f.stampFree.Id {
		t.Errorf("timbri omonimi: %+v", d.UnlinkedStamps)
	}
	if len(d.SameNameEvents) != 1 || d.SameNameEvents[0].ID != f.evHomonym.Id {
		t.Errorf("eventi omonimi: %+v", d.SameNameEvents)
	}

	if len(d.Schedule) != 2 || d.SubscriptionsTotal != 3 || d.PlacesTotal != 4 {
		t.Fatalf("programma: %d voci, %d iscrizioni, %v posti", len(d.Schedule), d.SubscriptionsTotal, d.PlacesTotal)
	}
	var main, alt eventScheduleItem
	for _, it := range d.Schedule {
		if it.ID == f.sched.Id {
			main = it
		} else {
			alt = it
		}
	}
	if len(main.Subscribers) != 2 || main.Paid != 1 || main.Places != 3 || main.Price != 35 || !main.IsSubscriptable {
		t.Errorf("voce principale: %+v", main)
	}
	for _, sub := range main.Subscribers {
		if sub.Paid && (sub.PaymentStatus != "succeeded" || sub.PaymentAmount != 35) {
			t.Errorf("pagamento: %+v", sub)
		}
	}
	if alt.AlternativeOf != f.sched.Id || alt.AlternativeOfTitle != "Cena" || len(alt.Subscribers) != 1 ||
		string(alt.Subscribers[0].PartecipationData) != `{"ospiti":1}` {
		t.Errorf("alternativa: %+v", alt)
	}

	if len(d.Tickets) != 1 || d.Tickets[0].UserName != "Mario Rossi" {
		t.Errorf("tickets: %+v", d.Tickets)
	}

	// niente segreti nella risposta
	raw, _ := json.Marshal(d)
	for _, secret := range []string{"SEGRETISSIMO123", "QR-SEGRETO", "password"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Errorf("la risposta contiene %q", secret)
		}
	}

	// evento senza niente collegato
	empty, err := loadEventDetail(f.app, f.evHomonym.Id)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Position == nil || empty.Position.State != "Basilicata" || empty.Region != "Puglia" ||
		len(empty.Stamps) != 0 || len(empty.Schedule) != 0 || len(empty.Tickets) != 0 || empty.Event.Image != "" {
		t.Errorf("evento vuoto: %+v", empty)
	}

	if _, err := loadEventDetail(f.app, "inesistente1234"); !errors.Is(err, errEventNotFound) {
		t.Errorf("evento inesistente: %v", err)
	}
}

// Le route rispondono solo ai superuser, attraverso il router vero di
// PocketBase. Un solo router per tutte le richieste: apis.NewRouter aggiunge
// hook all'app, e rifarlo sulla stessa app registrerebbe due volte le route.
func TestEventsRoutes(t *testing.T) {
	f := newEventsFixture(t)

	su := mustSave(t, f.app, core.CollectionNameSuperusers, map[string]any{
		"email": "admin@example.com", "password": "Password12345",
	})
	suToken, err := su.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	userToken, err := f.mario.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}

	r, err := apis.NewRouter(f.app)
	if err != nil {
		t.Fatal(err)
	}
	var mux http.Handler
	se := &core.ServeEvent{App: f.app, Router: r}
	if err := f.app.OnServe().Trigger(se, func(e *core.ServeEvent) error {
		Register(e)
		var err error
		mux, err = e.Router.BuildMux()
		return err
	}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, url, token string
		status           int
		want, notWant    []string
	}{
		{"elenco senza auth", "/api/admin/events", "", 401, nil, nil},
		{"elenco da utente normale", "/api/admin/events", userToken, 403, nil, nil},
		{
			"elenco da superuser", "/api/admin/events?q=primavera&sort=when_start", suToken, 200,
			[]string{`"totalItems":2`, `"id":"` + f.evHomonym.Id + `"`, `"id":"` + f.evPast.Id + `"`, `"redemptions":2`}, nil,
		},
		{"data non valida", "/api/admin/events?period=range&from=ieri", suToken, 400, []string{"Data non valida"}, nil},
		{"filtri", "/api/admin/events/filters", suToken, 200, []string{`"regions":["Lombardia","Puglia"]`}, nil},
		{
			"scheda", "/api/admin/events/" + f.evPast.Id, suToken, 200,
			[]string{`"name":"Cena di primavera"`, `"redemptions_total":2`, `"public_url":"https://svc.mensa.it/links/event/`},
			[]string{"SEGRETISSIMO123", "QR-SEGRETO"},
		},
		{"scheda inesistente", "/api/admin/events/inesistente1234", suToken, 404, []string{"Evento non trovato."}, nil},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, c.url, nil)
		if c.token != "" {
			req.Header.Set("Authorization", c.token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != c.status {
			t.Errorf("%s: stato %d, voluto %d: %s", c.name, rec.Code, c.status, body)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: manca %s in %.300s", c.name, w, body)
			}
		}
		for _, w := range c.notWant {
			if strings.Contains(body, w) {
				t.Errorf("%s: non doveva esserci %s", c.name, w)
			}
		}
	}
}
