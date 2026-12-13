package adminui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	_ "mensadb/migrations"
	"mensadb/tools/dbtools"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// DB PocketBase vero con lo schema di produzione; i tre punti di invio sono
// sostituiti da registratori: nessuna chiamata a Firebase.

type notifFixture struct {
	app core.App

	mu      sync.Mutex
	toUser  []dbtools.PushNotification
	toUsers [][]dbtools.PushNotification
	toAll   []dbtools.PushNotification
}

const notifSecretToken = "token-segreto-da-non-esporre"

func notifNewFixture(t *testing.T) *notifFixture {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}

	f := &notifFixture{app: app}
	oldUser, oldUsers, oldAll, oldAsync := notifSendToUser, notifSendToUsers, notifSendToAll, notifRunAsync
	notifSendToUser = func(_ core.App, n dbtools.PushNotification) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.toUser = append(f.toUser, n)
	}
	notifSendToUsers = func(_ core.App, ns []dbtools.PushNotification) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.toUsers = append(f.toUsers, ns)
	}
	notifSendToAll = func(_ core.App, n dbtools.PushNotification) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.toAll = append(f.toAll, n)
	}
	notifRunAsync = func(fn func()) { fn() }
	t.Cleanup(func() {
		notifSendToUser, notifSendToUsers, notifSendToAll, notifRunAsync = oldUser, oldUsers, oldAll, oldAsync
		notifRecentSends.Lock()
		notifRecentSends.at = map[string]time.Time{}
		notifRecentSends.Unlock()
	})

	// u1, u2: soci attivi in Lombardia, con dispositivo (u1 due)
	// u3: socio del Lazio che segue gli eventi della Lombardia
	// u4: Lombardia, notifiche generali spente
	// 9999: nel registro in Lombardia, ma senza utente nell'app
	f.user(t, "u1aaaaaaaaaaaaa", "Mario Rossi", "mario@example.com")
	f.user(t, "u2aaaaaaaaaaaaa", "Anna Bianchi", "anna@example.com")
	f.user(t, "u3aaaaaaaaaaaaa", "Luca Verdi", "luca@example.com")
	f.user(t, "u4aaaaaaaaaaaaa", "Sara Neri", "sara@example.com")
	f.member(t, "u1aaaaaaaaaaaaa", "Lombardia", true)
	f.member(t, "u2aaaaaaaaaaaaa", "Lombardia", true)
	f.member(t, "u3aaaaaaaaaaaaa", "Lazio", true)
	f.member(t, "u4aaaaaaaaaaaaa", "Lombardia", true)
	f.member(t, "9999", "Lombardia", true)
	f.member(t, "8888", "Lombardia", false)
	f.device(t, "u1aaaaaaaaaaaaa", "Pixel 8", notifSecretToken)
	f.device(t, "u1aaaaaaaaaaaaa", "iPad", notifSecretToken+"-2")
	f.device(t, "u2aaaaaaaaaaaaa", "iPhone 15", "tok-u2")
	f.device(t, "u4aaaaaaaaaaaaa", "iPhone 12", "tok-u4")
	f.meta(t, "u3aaaaaaaaaaaaa", "notify_me_events", `["Lombardia","Lazio"]`)
	f.meta(t, "u4aaaaaaaaaaaaa", "notify_general", "false")
	return f
}

func (f *notifFixture) save(t *testing.T, collection string, fields map[string]any) *core.Record {
	t.Helper()
	c, err := f.app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	for k, v := range fields {
		if k == "id" {
			r.Id = v.(string)
			continue
		}
		r.Set(k, v)
	}
	if c.IsAuth() {
		r.SetPassword("Password12345")
	}
	if err := f.app.Save(r); err != nil {
		t.Fatalf("%s: %v", collection, err)
	}
	return r
}

func (f *notifFixture) user(t *testing.T, id, name, email string) {
	f.save(t, "users", map[string]any{"id": id, "name": name, "email": email, "username": id})
}

func (f *notifFixture) member(t *testing.T, id, area string, active bool) {
	f.save(t, "members_registry", map[string]any{"id": id, "name": id, "area": area, "is_active": active})
}

func (f *notifFixture) device(t *testing.T, user, name, token string) {
	f.save(t, "users_devices", map[string]any{"user": user, "device_name": name, "firebase_id": token, "language": "it"})
}

func (f *notifFixture) meta(t *testing.T, user, key, value string) {
	f.save(t, "users_metadata", map[string]any{"user": user, "key": key, "value": value})
}

// call esegue un handler con un RequestEvent costruito a mano. Gli errori
// API diventano il loro status, come farebbe il router.
func (f *notifFixture) call(t *testing.T, h func(*core.RequestEvent) error, method, target string, body any) (int, map[string]any, string) {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = strings.NewReader(string(raw))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e := new(core.RequestEvent)
	e.App = f.app
	e.Request = req
	e.Response = rec
	if err := h(e); err != nil {
		var apiErr *router.ApiError
		if errors.As(err, &apiErr) {
			return apiErr.Status, map[string]any{"message": apiErr.Message}, apiErr.Message
		}
		t.Fatalf("errore non API: %v", err)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func notifNum(m map[string]any, path ...string) int {
	var cur any = m
	for _, p := range path {
		mm, _ := cur.(map[string]any)
		cur = mm[p]
	}
	n, _ := cur.(float64)
	return int(n)
}

func TestNotificationsPreview(t *testing.T) {
	f := notifNewFixture(t)

	cases := []struct {
		name                        string
		target                      map[string]any
		people, withDevice, devices int
		notifyOff, notInApp         int
		excluded                    bool
	}{
		// u1, u2; u4 escluso (notifiche spente), 9999 non e` nell'app, 8888 non attivo
		{"regione", map[string]any{"kind": "region", "region": "Lombardia"}, 2, 2, 3, 1, 1, true},
		// chi segue gli eventi della Lombardia: u3, senza dispositivo
		{"preferenze", map[string]any{"kind": "interest", "region": "Lombardia"}, 1, 0, 0, 0, 0, true},
		// tutti gli utenti, notifiche spente comprese
		{"tutti", map[string]any{"kind": "all"}, 4, 3, 4, 1, 0, false},
		// un socio con le notifiche spente: si manda lo stesso
		{"socio", map[string]any{"kind": "user", "user": "u4aaaaaaaaaaaaa"}, 1, 1, 1, 1, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, raw := f.call(t, notificationsPreview, http.MethodPost, "/", map[string]any{"target": c.target})
			if code != http.StatusOK {
				t.Fatalf("status %d: %s", code, raw)
			}
			got := []int{notifNum(out, "audience", "people"), notifNum(out, "audience", "with_device"), notifNum(out, "audience", "devices"),
				notifNum(out, "audience", "notify_off"), notifNum(out, "audience", "not_in_app")}
			want := []int{c.people, c.withDevice, c.devices, c.notifyOff, c.notInApp}
			for i := range got {
				if got[i] != want[i] {
					t.Errorf("people/with_device/devices/notify_off/not_in_app = %v, attesi %v", got, want)
					break
				}
			}
			if ex, _ := out["audience"].(map[string]any)["notify_off_excluded"].(bool); ex != c.excluded {
				t.Errorf("notify_off_excluded = %v", ex)
			}
			if strings.Contains(raw, notifSecretToken) || strings.Contains(raw, "tok-u") {
				t.Errorf("token esposto: %s", raw)
			}
		})
	}

	// dettaglio del socio: dispositivi senza token
	_, out, raw := f.call(t, notificationsPreview, http.MethodPost, "/", map[string]any{"target": map[string]any{"kind": "user", "user": "u1aaaaaaaaaaaaa"}})
	user, _ := out["audience"].(map[string]any)["user"].(map[string]any)
	if devs, _ := user["devices"].([]any); len(devs) != 2 {
		t.Errorf("dispositivi di u1: %s", raw)
	}
	if strings.Contains(raw, notifSecretToken) {
		t.Errorf("token esposto: %s", raw)
	}

	for _, bad := range []map[string]any{
		{"kind": "user", "user": "nessuno"},
		{"kind": "region", "region": ""},
		{"kind": "interest", "region": "Atlantide"},
		{"kind": "interest", "region": "NaN"},
		{"kind": "boh"},
	} {
		if code, _, _ := f.call(t, notificationsPreview, http.MethodPost, "/", map[string]any{"target": bad}); code != http.StatusBadRequest {
			t.Errorf("%v: status %d, atteso 400", bad, code)
		}
	}
}

func TestNotificationsSendUser(t *testing.T) {
	f := notifNewFixture(t)
	code, out, raw := f.call(t, notificationsSend, http.MethodPost, "/", map[string]any{
		"target": map[string]any{"kind": "user", "user": "u1aaaaaaaaaaaaa"},
		"title":  "  Ciao  ",
		"body":   "Messaggio di prova",
	})
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, raw)
	}
	if len(f.toUser) != 1 || len(f.toUsers) != 0 || len(f.toAll) != 0 {
		t.Fatalf("invii: user %d, users %d, all %d", len(f.toUser), len(f.toUsers), len(f.toAll))
	}
	n := f.toUser[0]
	if n.UserId != "u1aaaaaaaaaaaaa" || n.Title != "Ciao" || n.Body != "Messaggio di prova" || n.TrTag != "" {
		t.Errorf("notifica: %+v", n)
	}
	if n.Data["type"] != notifManualType || n.Data["manual_id"] == "" || n.Data["manual_id"] != out["manual_id"] {
		t.Errorf("data: %v, risposta %v", n.Data, out)
	}
	if async, _ := out["async"].(bool); async {
		t.Error("l'invio a un socio non e` asincrono")
	}

	// lo stesso invio subito dopo: doppione
	code, _, _ = f.call(t, notificationsSend, http.MethodPost, "/", map[string]any{
		"target": map[string]any{"kind": "user", "user": "u1aaaaaaaaaaaaa"},
		"title":  "Ciao",
		"body":   "Messaggio di prova",
	})
	if code != http.StatusConflict || len(f.toUser) != 1 {
		t.Errorf("doppione: status %d, invii %d", code, len(f.toUser))
	}
}

func TestNotificationsSendRegionWithLink(t *testing.T) {
	f := notifNewFixture(t)
	event := f.save(t, "events", map[string]any{"name": "Cena sociale"})

	code, out, raw := f.call(t, notificationsPreview, http.MethodPost, "/", map[string]any{
		"target": map[string]any{"kind": "region", "region": "Lombardia"},
		"link":   map[string]any{"kind": "event", "id": event.Id},
	})
	if code != http.StatusOK || out["link_label"] != "Evento: Cena sociale" {
		t.Fatalf("anteprima: %d %s", code, raw)
	}

	code, out, raw = f.call(t, notificationsSend, http.MethodPost, "/", map[string]any{
		"target": map[string]any{"kind": "region", "region": "Lombardia"},
		"link":   map[string]any{"kind": "event", "id": event.Id},
		"title":  "Cena",
		"body":   "Ci vediamo sabato",
	})
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, raw)
	}
	if len(f.toUsers) != 1 || len(f.toUsers[0]) != 2 {
		t.Fatalf("invii di gruppo: %v", f.toUsers)
	}
	ns := f.toUsers[0]
	if ns[0].UserId != "u1aaaaaaaaaaaaa" || ns[1].UserId != "u2aaaaaaaaaaaaa" {
		t.Errorf("destinatari: %s, %s", ns[0].UserId, ns[1].UserId)
	}
	for _, n := range ns {
		if n.Data["type"] != "event" || n.Data["event_id"] != event.Id || n.Data["manual_id"] != out["manual_id"] {
			t.Errorf("data: %v", n.Data)
		}
	}
	// SendPushNotificationToUser scrive internal_id in Data: le mappe non
	// devono essere condivise
	ns[0].Data["internal_id"] = "x"
	if _, ok := ns[1].Data["internal_id"]; ok {
		t.Error("Data condivisa tra i destinatari")
	}
	if async, _ := out["async"].(bool); !async {
		t.Error("l'invio di gruppo e` asincrono")
	}
}

func TestNotificationsSendAll(t *testing.T) {
	f := notifNewFixture(t)
	req := map[string]any{
		"target": map[string]any{"kind": "all"},
		"title":  "Aggiornamento",
		"body":   "Nuova versione dell'app",
	}
	if code, _, _ := f.call(t, notificationsSend, http.MethodPost, "/", req); code != http.StatusBadRequest {
		t.Errorf("senza conferma: status %d", code)
	}
	req["confirm"] = "tutti"
	if code, _, _ := f.call(t, notificationsSend, http.MethodPost, "/", req); code != http.StatusBadRequest {
		t.Errorf("conferma sbagliata: status %d", code)
	}
	if len(f.toAll) != 0 {
		t.Fatal("inviato senza conferma")
	}
	req["confirm"] = notifConfirmAllWord
	code, out, raw := f.call(t, notificationsSend, http.MethodPost, "/", req)
	if code != http.StatusOK || len(f.toAll) != 1 {
		t.Fatalf("status %d, invii %d: %s", code, len(f.toAll), raw)
	}
	if n := f.toAll[0]; n.UserId != "" || n.Data["type"] != notifManualType || n.Title != "Aggiornamento" {
		t.Errorf("notifica: %+v", n)
	}
	if notifNum(out, "audience", "people") != 4 {
		t.Errorf("destinatari: %s", raw)
	}
}

func TestNotificationsSendValidation(t *testing.T) {
	f := notifNewFixture(t)
	target := map[string]any{"kind": "user", "user": "u1aaaaaaaaaaaaa"}
	cases := map[string]map[string]any{
		"senza titolo":       {"target": target, "title": " ", "body": "x"},
		"senza testo":        {"target": target, "title": "x", "body": ""},
		"titolo lungo":       {"target": target, "title": strings.Repeat("a", notifMaxTitleRunes+1), "body": "x"},
		"testo lungo":        {"target": target, "title": "x", "body": strings.Repeat("è", notifMaxBodyRunes+1)},
		"evento inesistente": {"target": target, "title": "x", "body": "x", "link": map[string]any{"kind": "event", "id": "nope"}},
		"link sconosciuto":   {"target": target, "title": "x", "body": "x", "link": map[string]any{"kind": "url", "id": "https://x"}},
		"sede senza slug":    {"target": target, "title": "x", "body": "x", "link": map[string]any{"kind": "local_office", "id": ""}},
		// nessuno segue gli eventi del Molise
		"nessun destinatario": {"target": map[string]any{"kind": "interest", "region": "Molise"}, "title": "x", "body": "x"},
	}
	for name, body := range cases {
		if code, _, raw := f.call(t, notificationsSend, http.MethodPost, "/", body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d (%s)", name, code, raw)
		}
	}
	if len(f.toUser)+len(f.toUsers)+len(f.toAll) != 0 {
		t.Error("partito un invio non valido")
	}
	// al limite si passa
	if code, _, raw := f.call(t, notificationsSend, http.MethodPost, "/", map[string]any{
		"target": target, "title": strings.Repeat("a", notifMaxTitleRunes), "body": strings.Repeat("è", notifMaxBodyRunes),
	}); code != http.StatusOK {
		t.Errorf("al limite: %d %s", code, raw)
	}
}

func TestNotificationsRegions(t *testing.T) {
	f := notifNewFixture(t)
	// region_key lo riempie un hook, che qui non gira
	f.save(t, "local_offices", map[string]any{"name": "Mensa Lombardia", "region": "Lombardia", "region_key": "Lombardia"})
	code, out, raw := f.call(t, notificationsRegions, http.MethodGet, "/", nil)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, raw)
	}
	find := func(list string, key string) map[string]any {
		items, _ := out[list].([]any)
		for _, it := range items {
			m := it.(map[string]any)
			if m["key"] == key {
				return m
			}
		}
		return nil
	}
	lom := find("region", "Lombardia")
	if lom == nil || notifNum(lom, "people") != 2 || notifNum(lom, "not_in_app") != 1 {
		t.Errorf("Lombardia: %v", lom)
	}
	if offices, _ := lom["offices"].([]any); len(offices) != 1 || offices[0] != "Mensa Lombardia" {
		t.Errorf("sedi della Lombardia: %v (%s)", lom["offices"], raw)
	}
	if lazio := find("region", "Lazio"); lazio == nil || notifNum(lazio, "people") != 1 {
		t.Errorf("Lazio: %v", lazio)
	}
	if in := find("interest", "Lombardia"); in == nil || notifNum(in, "people") != 1 {
		t.Errorf("preferenze Lombardia: %v", in)
	}
	if find("interest", "NaN") != nil {
		t.Error("NaN tra le regioni")
	}
	if notifNum(out, "all", "people") != 4 {
		t.Errorf("tutti: %v", out["all"])
	}
}

func TestNotificationsUsersSearch(t *testing.T) {
	f := notifNewFixture(t)
	code, out, raw := f.call(t, notificationsUsers, http.MethodGet, "/?q=ross", nil)
	items, _ := out["items"].([]any)
	if code != http.StatusOK || len(items) != 1 {
		t.Fatalf("status %d: %s", code, raw)
	}
	if u := items[0].(map[string]any); u["id"] != "u1aaaaaaaaaaaaa" || notifNum(u, "devices") != 2 {
		t.Errorf("socio: %v", u)
	}
	if strings.Contains(raw, notifSecretToken) {
		t.Errorf("token esposto: %s", raw)
	}
	// per mail, e i caratteri jolly di LIKE non valgono come jolly
	if _, out, _ := f.call(t, notificationsUsers, http.MethodGet, "/?q=anna%40example", nil); len(out["items"].([]any)) != 1 {
		t.Errorf("per mail: %v", out)
	}
	if _, out, _ := f.call(t, notificationsUsers, http.MethodGet, "/?q=%25", nil); len(out["items"].([]any)) != 0 {
		t.Errorf("%% come jolly: %v", out)
	}
}

func TestNotificationsHistory(t *testing.T) {
	f := notifNewFixture(t)
	notify := func(user, title, tr string, data map[string]any, seen bool) *core.Record {
		raw, _ := json.Marshal(data)
		fields := map[string]any{"user": user, "title": title, "description": "testo " + title, "tr": tr, "data": string(raw)}
		if seen {
			fields["seen"] = time.Now().UTC().Format("2006-01-02 15:04:05.000Z")
		}
		return f.save(t, "user_notifications", fields)
	}
	// un invio manuale a due soci, uno l'ha letto
	notify("u1aaaaaaaaaaaaa", "Manuale", "", map[string]any{"type": "admin_message", "manual_id": "abc"}, true)
	notify("u2aaaaaaaaaaaaa", "Manuale", "", map[string]any{"type": "admin_message", "manual_id": "abc"}, false)
	// una notifica d'evento a tre soci: un gruppo solo
	for _, u := range []string{"u1aaaaaaaaaaaaa", "u2aaaaaaaaaaaaa", "u3aaaaaaaaaaaaa"} {
		notify(u, "Nuovo evento", "push_notification.new_event", map[string]any{"type": "event", "event_id": "e1"}, false)
	}
	// una riga con data vuota non deve rompere json_extract
	f.save(t, "user_notifications", map[string]any{"user": "u4aaaaaaaaaaaaa", "title": "Vecchia"})
	// fuori dal periodo di default
	old := notify("u1aaaaaaaaaaaaa", "Antica", "", map[string]any{"type": "deal"}, false)
	if _, err := f.app.DB().NewQuery("UPDATE user_notifications SET created = {:c} WHERE id = {:id}").
		Bind(dbx.Params{"c": "2020-01-01 10:00:00.000Z", "id": old.Id}).Execute(); err != nil {
		t.Fatal(err)
	}

	code, out, raw := f.call(t, notificationsHistory, http.MethodGet, "/", nil)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, raw)
	}
	if notifNum(out, "notifications") != 6 || notifNum(out, "seen") != 1 || notifNum(out, "total_items") != 3 {
		t.Errorf("totali: notifiche %d, lette %d, invii %d (%s)", notifNum(out, "notifications"), notifNum(out, "seen"), notifNum(out, "total_items"), raw)
	}
	items, _ := out["items"].([]any)
	byTitle := map[string]map[string]any{}
	for _, it := range items {
		m := it.(map[string]any)
		byTitle[m["title"].(string)] = m
	}
	manual := byTitle["Manuale"]
	if manual == nil || notifNum(manual, "count") != 2 || notifNum(manual, "seen") != 1 || manual["manual"] != true || manual["key"] != "m:abc" {
		t.Errorf("invio manuale: %v", manual)
	}
	if ev := byTitle["Nuovo evento"]; ev == nil || notifNum(ev, "count") != 3 || ev["type"] != "event" || ev["user"] != nil {
		t.Errorf("evento: %v", ev)
	}
	if v := byTitle["Vecchia"]; v == nil || v["user"] != "u4aaaaaaaaaaaaa" || v["user_name"] != "Sara Neri" {
		t.Errorf("riga singola: %v", v)
	}
	types := map[string]int{}
	for _, it := range out["types"].([]any) {
		m := it.(map[string]any)
		types[m["type"].(string)] = notifNum(m, "count")
	}
	if types["event"] != 3 || types["admin_message"] != 2 || types[""] != 1 || types["deal"] != 0 {
		t.Errorf("conteggi per tipo: %v", types)
	}

	// filtri
	check := func(query string, wantRows, wantGroups int) {
		t.Helper()
		code, out, raw := f.call(t, notificationsHistory, http.MethodGet, "/?"+query, nil)
		if code != http.StatusOK || notifNum(out, "notifications") != wantRows || notifNum(out, "total_items") != wantGroups {
			t.Errorf("%s: status %d, righe %d, invii %d (%s)", query, code, notifNum(out, "notifications"), notifNum(out, "total_items"), raw)
		}
	}
	check("type=event", 3, 1)
	check("manual=1", 2, 1)
	check("user=u1aaaaaaaaaaaaa", 2, 2)
	check("q=evento", 3, 1)
	check("from=2019-12-01&to=2020-01-31", 1, 1)
	if code, _, _ := f.call(t, notificationsHistory, http.MethodGet, "/?from=2026-02-01&to=2026-01-01", nil); code != http.StatusBadRequest {
		t.Errorf("periodo rovesciato: %d", code)
	}

	// dettaglio dell'invio manuale
	code, out, raw = f.call(t, notificationsGroup, http.MethodGet, "/?key=m:abc", nil)
	if code != http.StatusOK || notifNum(out, "count") != 2 || notifNum(out, "seen") != 1 {
		t.Fatalf("dettaglio: %d %s", code, raw)
	}
	if recs, _ := out["recipients"].([]any); len(recs) != 2 {
		t.Errorf("destinatari: %s", raw)
	}
	if data, _ := out["data"].(map[string]any); data["manual_id"] != "abc" {
		t.Errorf("data: %v", out["data"])
	}
	// dettaglio di un gruppo automatico, con la chiave presa dalla lista
	evKey := byTitle["Nuovo evento"]["key"].(string)
	code, out, raw = f.call(t, notificationsGroup, http.MethodGet, "/?key="+url.QueryEscape(evKey), nil)
	if code != http.StatusOK || notifNum(out, "count") != 3 {
		t.Errorf("dettaglio evento: %d %s", code, raw)
	}
	if code, _, _ := f.call(t, notificationsGroup, http.MethodGet, "/?key=m:nope", nil); code != http.StatusNotFound {
		t.Errorf("gruppo inesistente: %d", code)
	}
}
