package adminui

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "mensadb/migrations"
	"mensadb/tools/medals"
	"mensadb/tools/season"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/pocketbase/pocketbase/tools/router"
)

// usersAvatarFile e` un PNG minuscolo da mettere come avatar.
func usersAvatarFile(t *testing.T) *filesystem.File {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	f, err := filesystem.NewFileFromBytes(buf.Bytes(), "avatar.png")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// DB PocketBase vero con lo schema di produzione e le migrazioni.
func usersTestApp(t *testing.T) core.App {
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

func usersMk(t *testing.T, app core.App, collection string, values map[string]any) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	for k, v := range values {
		if k == "id" {
			r.Id = v.(string)
			continue
		}
		r.Set(k, v)
	}
	if err := app.Save(r); err != nil {
		t.Fatalf("%s: %v", collection, err)
	}
	return r
}

// Segreti scritti nel DB di prova: nessuno deve uscire dalla scheda.
const (
	usersSecretFirebase  = "firebase-token-segreto-123"
	usersSecretCalHash   = "hash-calendario-segreto-456"
	usersSecretAttestKey = "chiave-attest-segreta-789"
	usersSecretUserKey   = "valore-users-secrets-000"
	usersSecretSub       = "zitadel-sub-segreto-111"
	usersSecretPM        = "pm_segreto_222"
	usersSecretQR        = "qr-biglietto-segreto-333"
	usersSecretCallme    = "https://callme.example/segreto-444"
	usersSecretPassword  = "password-di-prova-555"
)

type usersFixture struct {
	app                  core.App
	member, regOnly, off *core.Record
	now                  time.Time
}

func usersNewFixture(t *testing.T) *usersFixture {
	t.Helper()
	app := usersTestApp(t)
	f := &usersFixture{app: app, now: time.Now()}

	office := usersMk(t, app, "local_offices", map[string]any{"name": "Mensa Lombardia", "region": "Lombardia", "region_key": "Lombardia"})
	f.off = office

	f.member = usersMk(t, app, "users", map[string]any{
		"id":                   "12345",
		"email":                "mario.rossi@example.com",
		"password":             usersSecretPassword,
		"username":             "mrossi",
		"name":                 "Mario Rossi",
		"verified":             true,
		"is_membership_active": true,
		"expire_membership":    f.now.AddDate(0, 0, -3),
		"powers":               []string{"events"},
		"access_level":         "watched",
		"avatar":               usersAvatarFile(t),
	})
	usersMk(t, app, "members_registry", map[string]any{
		"id":            "12345",
		"name":          "Mario Rossi",
		"city":          "Milano",
		"state":         "MI",
		"area":          "Lombardia",
		"is_active":     true,
		"original_mail": "mario.rossi@example.com",
		"full_data":     `{"Nome:":"Mario","Cognome:":"Rossi","Telefono:":"+39 000"}`,
	})
	f.regOnly = usersMk(t, app, "members_registry", map[string]any{
		"id":            "67890",
		"name":          "Giulia Bianchi",
		"area":          "Lazio",
		"is_active":     true,
		"original_mail": "giulia@example.com",
	})
	usersMk(t, app, "users", map[string]any{
		"id": "11111", "email": "altro@example.com", "password": usersSecretPassword,
		"username": "altro", "name": "Luca Verdi",
	})

	// dispositivi, preferenze, segreti
	usersMk(t, app, "users_devices", map[string]any{"user": "12345", "device_name": "Pixel 9", "firebase_id": usersSecretFirebase, "language": "it"})
	usersMk(t, app, "users_devices", map[string]any{"user": "12345", "device_name": "Vecchio iPad"})
	usersMk(t, app, "users_metadata", map[string]any{"user": "12345", "key": "leaderboard_hidden", "value": "true"})
	usersMk(t, app, "users_metadata", map[string]any{"user": "12345", "key": "notify_me_events", "value": `["Lombardia"]`})
	usersMk(t, app, "calendar_link", map[string]any{"user": "12345", "hash": usersSecretCalHash, "state": "Lombardia"})
	usersMk(t, app, "app_attest_keys", map[string]any{"user": "12345", "key_id": usersSecretAttestKey, "public_key": usersSecretAttestKey, "environment": "production"})
	usersMk(t, app, "users_secrets", map[string]any{"user": "12345", "key": "stripe_customer", "value": usersSecretUserKey})
	usersMk(t, app, "users_payment_method", map[string]any{"user": "12345", "payment_method_id": usersSecretPM, "data": usersSecretPM})
	usersMk(t, app, "user_zitadel_auth", map[string]any{"user": "12345", "zitadel_sub": usersSecretSub, "email": "mario.rossi@example.com"})

	// ruoli
	usersMk(t, app, "local_offices_admins", map[string]any{"local_office": office.Id, "user": "12345", "is_the_officer": true})
	group := usersMk(t, app, "org_chart_groups", map[string]any{"title": "Consiglio"})
	usersMk(t, app, "org_chart_members", map[string]any{"group": group.Id, "user": "12345", "role": "Tesoriere"})
	usersMk(t, app, "local_offices_test_dates", map[string]any{"local_office": office.Id, "date": f.now.AddDate(0, 1, 0), "location": "Milano", "assistants": []string{"12345", "67890"}})

	// timbri: 3 raccolti, uno legato a un evento organizzato da lui
	event := usersMk(t, app, "events", map[string]any{"name": "Cena sociale", "owner": "12345", "when_start": f.now, "when_end": f.now, "local_office": office.Id})
	for i, desc := range []string{"Timbro A", "Timbro B", "Cena sociale"} {
		vals := map[string]any{"description": desc}
		if i == 2 {
			vals["event"] = event.Id
		}
		stamp := usersMk(t, app, "stamp", vals)
		usersMk(t, app, "stamp_users", map[string]any{"stamp": stamp.Id, "user": "12345"})
	}
	otherStamp := usersMk(t, app, "stamp", map[string]any{"description": "Di un altro"})
	usersMk(t, app, "stamp_users", map[string]any{"stamp": otherStamp.Id, "user": "11111"})

	sched := usersMk(t, app, "events_schedule", map[string]any{"title": "Cena", "event": event.Id, "when_start": f.now})
	usersMk(t, app, "events_schedule_subscribers", map[string]any{"event_schedule": sched.Id, "user": "12345", "qt": 2, "paid": true})

	// soldi
	pay := usersMk(t, app, "payments", map[string]any{"user": "12345", "description": "Donazione", "status": "succeeded", "amount": 10, "stripe_code": "pi_123"})
	product := usersMk(t, app, "boutique", map[string]any{"name": "Maglietta", "amount": 20})
	usersMk(t, app, "boutique_orders", map[string]any{"user": "12345", "boutique_products": []string{product.Id}, "payment": pay.Id, "status": "shipped", "total": 20})
	usersMk(t, app, "tickets", map[string]any{"id": "tkt_1", "name": "Biglietto", "user_id": "12345", "qr": usersSecretQR, "link": usersSecretQR, "customer_data": usersSecretQR})

	// notifiche: 25, di cui 5 viste
	for i := 0; i < 25; i++ {
		vals := map[string]any{"user": "12345", "title": "Notifica"}
		if i < 5 {
			vals["seen"] = f.now
		}
		usersMk(t, app, "user_notifications", vals)
	}

	exApp := usersMk(t, app, "ex_apps", map[string]any{"name": "App Partner"})
	usersMk(t, app, "ex_granted_permissions", map[string]any{"user": "12345", "ex_app": exApp.Id, "permissions": []string{"CHECK_USER_NAME"}})
	usersMk(t, app, "ex_export_requests", map[string]any{"user": "12345", "ex_app": exApp.Id, "scope": "stamps", "status": "pending", "callme_url": usersSecretCallme, "expires_at": f.now.Add(time.Hour)})

	// medaglie: collezionista argento (stagione in corso), socio attivo
	// (permanente), e una riga di una stagione vecchia che non deve contare
	cur := season.Current(f.now)
	usersMk(t, app, medals.StateTable, map[string]any{"user": "12345", "medal": "collector", "season": cur, "tier": "silver"})
	usersMk(t, app, medals.StateTable, map[string]any{"user": "12345", "medal": "active_member", "season": 0, "tier": "platinum"})
	usersMk(t, app, medals.StateTable, map[string]any{"user": "12345", "medal": "steady", "season": cur - 1, "tier": "gold"})
	usersMk(t, app, medals.HistoryTable, map[string]any{"user": "12345", "medal": "steady", "season": cur - 1, "tier": "gold"})
	usersMk(t, app, "view_leaderboard", map[string]any{"id": "12345", "name": "Mario Rossi", "position": 3, "score": 42})

	return f
}

func usersCallOverview(t *testing.T, app core.App, id string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/users/"+id, nil)
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	e := &core.RequestEvent{App: app}
	e.Request = req
	e.Response = rec
	if err := usersGetOverview(e); err != nil {
		var apiErr *router.ApiError
		if errors.As(err, &apiErr) {
			return apiErr.Status, []byte(apiErr.Message)
		}
		t.Fatalf("errore inatteso: %v", err)
	}
	return rec.Code, rec.Body.Bytes()
}

func TestUsersOverview(t *testing.T) {
	f := usersNewFixture(t)

	code, body := usersCallOverview(t, f.app, "12345")
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}

	var hashes struct {
		Password string `db:"password"`
		TokenKey string `db:"tokenKey"`
	}
	if err := f.app.DB().NewQuery("SELECT password, tokenKey FROM users WHERE id = '12345'").One(&hashes); err != nil || hashes.Password == "" || hashes.TokenKey == "" {
		t.Fatalf("hash password/tokenKey: %v", err)
	}
	for _, secret := range []string{usersSecretFirebase, usersSecretCalHash, usersSecretAttestKey, usersSecretUserKey, usersSecretSub, usersSecretPM, usersSecretQR, usersSecretCallme, usersSecretPassword, hashes.Password, hashes.TokenKey, "tokenKey"} {
		if strings.Contains(string(body), secret) {
			t.Errorf("la scheda contiene un segreto: %q", secret)
		}
	}

	var out usersOverview
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(out.Avatar, "data:image/png;base64,") {
		t.Errorf("avatar non come data URL: %.40q", out.Avatar)
	}
	if out.Name != "Mario Rossi" || out.User == nil || out.Registry == nil {
		t.Fatalf("anagrafica: %+v", out)
	}
	if out.User["email"] != "mario.rossi@example.com" || out.User["effective_access_level"] != "watched" {
		t.Errorf("utente: %v", out.User)
	}
	if out.LocalOffice == nil || out.LocalOffice["name"] != "Mensa Lombardia" || out.RegionKey != "Lombardia" {
		t.Errorf("sede: %v %q", out.LocalOffice, out.RegionKey)
	}
	if len(out.RegistryData) != 3 || out.RegistryData[0] != [2]string{"Nome:", "Mario"} || out.RegistryData[2][0] != "Telefono:" {
		t.Errorf("full_data fuori ordine: %v", out.RegistryData)
	}

	sec := func(name string) *usersSection {
		s := out.Sections[name]
		if s == nil {
			t.Fatalf("sezione %s mancante", name)
		}
		if s.Error != "" {
			t.Fatalf("sezione %s: %s", name, s.Error)
		}
		return s
	}

	if s := sec("stamps"); s.Total != 3 || len(s.Items) != 3 {
		t.Errorf("timbri: %d %d", s.Total, len(s.Items))
	} else {
		var withEvent int
		for _, it := range s.Items {
			if it["description"] == "" {
				t.Errorf("timbro senza descrizione: %v", it)
			}
			if it["event_name"] == "Cena sociale" {
				withEvent++
			}
		}
		if withEvent != 1 {
			t.Errorf("timbri con evento: %d", withEvent)
		}
	}
	if s := sec("stamps"); s.Collection != "stamp_users" || s.Filter != `user = "12345"` {
		t.Errorf("link dashboard: %q %q", s.Collection, s.Filter)
	}

	if s := sec("notifications"); s.Total != 25 || len(s.Items) != usersListLimit {
		t.Errorf("notifiche: totale %d, righe %d", s.Total, len(s.Items))
	}
	if out.UnseenNotifications != 20 {
		t.Errorf("non lette: %d", out.UnseenNotifications)
	}

	devs := sec("devices")
	if devs.Total != 2 {
		t.Errorf("dispositivi: %d", devs.Total)
	}
	pushes := 0
	for _, it := range devs.Items {
		if p, _ := it["push"].(bool); p {
			pushes++
		}
		if _, ok := it["firebase_id"]; ok {
			t.Errorf("firebase_id nella scheda")
		}
	}
	if pushes != 1 {
		t.Errorf("dispositivi con push: %d", pushes)
	}

	if out.AppAttestKeys != 1 || out.PaymentMethods != 1 {
		t.Errorf("conteggi: attest %d, metodi %d", out.AppAttestKeys, out.PaymentMethods)
	}

	if s := sec("admin_of"); s.Total != 1 || s.Items[0]["local_office_name"] != "Mensa Lombardia" || s.Items[0]["is_the_officer"] != true {
		t.Errorf("admin sede: %+v", s.Items)
	}
	if s := sec("org_chart"); s.Total != 1 || s.Items[0]["group_title"] != "Consiglio" {
		t.Errorf("organigramma: %+v", s.Items)
	}
	if s := sec("test_dates"); s.Total != 1 || s.Filter != `assistants.id ?= "12345"` {
		t.Errorf("date test: %+v", s)
	}
	if s := sec("events"); s.Total != 1 || s.Items[0]["local_office_name"] != "Mensa Lombardia" {
		t.Errorf("eventi: %+v", s.Items)
	}
	if s := sec("registrations"); s.Total != 1 || s.Items[0]["event_name"] != "Cena sociale" || s.Items[0]["schedule_title"] != "Cena" {
		t.Errorf("iscrizioni: %+v", s.Items)
	}
	if s := sec("boutique"); s.Total != 1 {
		t.Errorf("boutique: %+v", s.Items)
	} else if p, _ := s.Items[0]["products"].([]any); len(p) != 1 || p[0].(map[string]any)["name"] != "Maglietta" {
		t.Errorf("prodotti: %v", s.Items[0]["products"])
	}
	if s := sec("tickets"); s.Total != 1 {
		t.Errorf("biglietti: %d", s.Total)
	}
	if s := sec("ex_permissions"); s.Total != 1 || s.Items[0]["ex_app_name"] != "App Partner" {
		t.Errorf("permessi: %+v", s.Items)
	}
	if s := sec("ex_exports"); s.Total != 1 || s.Items[0]["status"] != "pending" {
		t.Errorf("export: %+v", s.Items)
	}
	if s := sec("calendar"); s.Total != 1 {
		t.Errorf("calendario: %d", s.Total)
	}
	if s := sec("zitadel"); s.Total != 1 {
		t.Errorf("zitadel: %d", s.Total)
	}

	// medaglie: solo stagione in corso e permanenti, nell'ordine delle regole
	if len(out.Medals) != 2 || out.Medals[0].ID != "collector" || out.Medals[0].TierLabel != "Argento" || out.Medals[1].ID != "active_member" {
		t.Errorf("medaglie: %+v", out.Medals)
	}
	if s := sec("medals_history"); s.Total != 1 || s.Items[0]["title"] != "Costante" || s.Items[0]["tier_label"] != "Oro" {
		t.Errorf("storico medaglie: %+v", s.Items)
	}
	if m, _ := out.Leaderboard["members"].(map[string]any); m == nil || m["position"] != float64(3) {
		t.Errorf("classifica: %v", out.Leaderboard)
	}
	if out.Leaderboard["hidden"] != true {
		t.Errorf("classifica nascosta: %v", out.Leaderboard["hidden"])
	}

	wantAlerts := []string{"watched", "scaduta", "classifica"}
	for _, w := range wantAlerts {
		found := false
		for _, a := range out.Alerts {
			if strings.Contains(a.Text, w) {
				found = true
			}
		}
		if !found {
			t.Errorf("manca l'avviso %q: %+v", w, out.Alerts)
		}
	}
}

func TestUsersOverviewRegistryOnly(t *testing.T) {
	f := usersNewFixture(t)
	code, body := usersCallOverview(t, f.app, "67890")
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var out usersOverview
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if out.User != nil || out.Registry == nil || out.Name != "Giulia Bianchi" {
		t.Fatalf("solo registro: %+v", out)
	}
	if len(out.RegistryData) != 0 {
		t.Errorf("full_data vuoto letto come %v", out.RegistryData)
	}
	if s := out.Sections["test_dates"]; s == nil || s.Total != 1 {
		t.Errorf("date test del solo registro: %+v", s)
	}
	if len(out.Alerts) == 0 || !strings.Contains(out.Alerts[0].Text, "Non registrato in app") {
		t.Errorf("avvisi: %+v", out.Alerts)
	}
}

func TestUsersOverviewErrors(t *testing.T) {
	app := usersTestApp(t)
	if code, _ := usersCallOverview(t, app, "99999"); code != http.StatusNotFound {
		t.Errorf("inesistente: %d", code)
	}
	if code, _ := usersCallOverview(t, app, "../x"); code != http.StatusBadRequest {
		t.Errorf("id non valido: %d", code)
	}
}

func TestUsersFind(t *testing.T) {
	f := usersNewFixture(t)

	ids := func(q string) []string {
		t.Helper()
		res, err := usersFind(f.app, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range res {
			out = append(out, r.ID)
		}
		return out
	}
	eq := func(q string, want ...string) {
		t.Helper()
		got := ids(q)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%q: %v, voglio %v", q, got, want)
		}
	}

	eq("rossi mario", "12345")
	eq("ROSSI", "12345")
	eq("12345", "12345")
	eq("mrossi", "12345")
	eq("giulia@", "67890")
	eq("bianchi", "67890")
	eq("nessuno-cosi", []string{}...)

	res, _ := usersFind(f.app, "giulia")
	if len(res) != 1 || res[0].HasApp || !res[0].InRegistry {
		t.Errorf("solo registro: %+v", res)
	}
	res, _ = usersFind(f.app, "mario")
	if len(res) != 1 || !res[0].HasApp || !res[0].InRegistry || res[0].Area != "Lombardia" {
		t.Errorf("app e registro: %+v", res)
	}

	// senza testo: gli ultimi iscritti all'app
	if got := ids(""); len(got) != 2 {
		t.Errorf("recenti: %v", got)
	}
}
