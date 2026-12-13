package adminui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	_ "mensadb/migrations"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// configServer: DB vero con lo schema di produzione e il router con le
// route di Register, piu` il token di un superuser. Gli hook dell'app
// (push di developer_message comprese) non sono registrati: nessun invio.
func configServer(t *testing.T) (core.App, http.Handler, string) {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}

	r, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	Register(&core.ServeEvent{App: app, Router: r})
	mux, err := r.BuildMux()
	if err != nil {
		t.Fatal(err)
	}

	superusers, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		t.Fatal(err)
	}
	su := core.NewRecord(superusers)
	su.SetEmail("admin@example.com")
	su.SetPassword("Password12345")
	if err := app.Save(su); err != nil {
		t.Fatal(err)
	}
	token, err := su.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return app, mux, token
}

func configSetRaw(t *testing.T, app core.App, key, value string) {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(configsCollection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	r.Set("key", key)
	r.Set("value", value)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
}

func configRawOf(t *testing.T, app core.App, key string) (string, bool) {
	t.Helper()
	r, err := app.FindFirstRecordByData(configsCollection, "key", key)
	if err != nil || r == nil {
		return "", false
	}
	return r.GetString("value"), true
}

func configCall(t *testing.T, h http.Handler, token, method, path string, body any, out any) int {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if out != nil && rec.Code < 300 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v\n%s", method, path, err, rec.Body.String())
		}
	}
	return rec.Code
}

func configItemOf(t *testing.T, resp configResponse, key string) configItem {
	t.Helper()
	for _, it := range resp.Keys {
		if it.Key == key {
			return it
		}
	}
	t.Fatalf("chiave %s non nella risposta", key)
	return configItem{}
}

func TestConfigRequiresSuperuser(t *testing.T) {
	_, h, _ := configServer(t)
	if code := configCall(t, h, "", "GET", "/api/admin/config", nil, nil); code != http.StatusUnauthorized {
		t.Errorf("GET senza token: %d, atteso 401", code)
	}
	if code := configCall(t, h, "", "PUT", "/api/admin/config/notify_events_new", map[string]string{"value": "true"}, nil); code != http.StatusUnauthorized {
		t.Errorf("PUT senza token: %d, atteso 401", code)
	}
}

func TestConfigList(t *testing.T) {
	app, h, token := configServer(t)

	var empty configResponse
	if code := configCall(t, h, token, "GET", "/api/admin/config", nil, &empty); code != http.StatusOK {
		t.Fatalf("GET: %d", code)
	}
	if len(empty.Keys) != len(configRegistry) || len(empty.Groups) != len(configGroups) || len(empty.Unknown) != 0 {
		t.Fatalf("risposta vuota inattesa: %d chiavi, %d gruppi, %d sconosciute", len(empty.Keys), len(empty.Groups), len(empty.Unknown))
	}
	ev := configItemOf(t, empty, "notify_events_new")
	if ev.Present || ev.Active == nil || *ev.Active || ev.Value != "false" || ev.Warning != "" {
		t.Errorf("chiave assente: %+v", ev.configValue)
	}

	configSetRaw(t, app, "notify_events_new", " True")
	configSetRaw(t, app, "notify_deals_new", "true")
	configSetRaw(t, app, "notify_deals_update", "si")
	configSetRaw(t, app, "languages", "it, en,")
	configSetRaw(t, app, "base_language", "de")
	configSetRaw(t, app, "quid_last_issue_number", " 12")
	configSetRaw(t, app, "Notify_Podcast_New ", "true")
	configSetRaw(t, app, "old_key", "x")

	var resp configResponse
	if code := configCall(t, h, token, "GET", "/api/admin/config", nil, &resp); code != http.StatusOK {
		t.Fatalf("GET: %d", code)
	}

	// " True": l'intenzione era acceso, ma il codice la legge spenta
	ev = configItemOf(t, resp, "notify_events_new")
	if !ev.Present || *ev.Active || ev.Value != "true" || ev.Warning == "" || ev.Raw != " True" {
		t.Errorf("valore sporco: %+v", ev.configValue)
	}
	deals := configItemOf(t, resp, "notify_deals_new")
	if !*deals.Active || deals.Warning != "" {
		t.Errorf("valore pulito: %+v", deals.configValue)
	}
	upd := configItemOf(t, resp, "notify_deals_update")
	if *upd.Active || upd.Value != "false" || upd.Warning == "" {
		t.Errorf("valore non riconosciuto: %+v", upd.configValue)
	}
	langs := configItemOf(t, resp, "languages")
	if langs.Value != "it,en" || langs.Warning == "" {
		t.Errorf("lista sporca: %+v", langs.configValue)
	}
	if base := configItemOf(t, resp, "base_language"); base.Warning == "" {
		t.Errorf("lingua di riserva fuori dalle lingue senza avviso: %+v", base.configValue)
	}
	quid := configItemOf(t, resp, "quid_last_issue_number")
	if quid.Value != "12" || quid.Warning == "" {
		t.Errorf("intero con spazi: %+v", quid.configValue)
	}
	if podcast := configItemOf(t, resp, "notify_podcast_new"); podcast.Present {
		t.Errorf("notify_podcast_new risulta presente: la chiave nel DB e` un'altra")
	}

	// lette ma non riscritte
	if raw, _ := configRawOf(t, app, "notify_events_new"); raw != " True" {
		t.Errorf("la lettura ha riscritto il valore: %q", raw)
	}

	if len(resp.Unknown) != 2 {
		t.Fatalf("sconosciute: %+v", resp.Unknown)
	}
	// in ordine di chiave: "Notify_Podcast_New " < "old_key"
	if u := resp.Unknown[0]; u.Key != "Notify_Podcast_New " || u.SimilarTo != "notify_podcast_new" || u.Raw != "true" {
		t.Errorf("sconosciuta simile: %+v", u)
	}
	if u := resp.Unknown[1]; u.Key != "old_key" || u.SimilarTo != "" || u.RecordID == "" {
		t.Errorf("sconosciuta: %+v", u)
	}
}

func TestConfigUpdate(t *testing.T) {
	app, h, token := configServer(t)

	// i salvataggi passano dagli hook di configs (developer_message ci conta)
	hookCalls := 0
	app.OnRecordAfterCreateSuccess(configsCollection).BindFunc(func(e *core.RecordEvent) error {
		hookCalls++
		return e.Next()
	})
	app.OnRecordAfterUpdateSuccess(configsCollection).BindFunc(func(e *core.RecordEvent) error {
		hookCalls++
		return e.Next()
	})

	put := func(key string, body any) (int, configItem) {
		var it configItem
		code := configCall(t, h, token, "PUT", "/api/admin/config/"+url.PathEscape(key), body, &it)
		return code, it
	}

	// chiave registrata assente: si crea, nel formato del codice
	code, it := put("notify_podcast_new", map[string]string{"value": " TRUE "})
	if code != http.StatusOK || !it.Present || !*it.Active || it.Raw != "true" {
		t.Fatalf("creazione: %d %+v", code, it.configValue)
	}
	if raw, ok := configRawOf(t, app, "notify_podcast_new"); !ok || raw != "true" {
		t.Errorf("salvato %q", raw)
	}
	if hookCalls != 1 {
		t.Errorf("hook chiamati %d volte, atteso 1", hookCalls)
	}

	// correzione di un valore sporco
	configSetRaw(t, app, "notify_events_new", "True")
	code, it = put("notify_events_new", map[string]any{"value": "true", "previous": "True"})
	if code != http.StatusOK || it.Raw != "true" || it.Warning != "" || !*it.Active {
		t.Errorf("correzione: %d %+v", code, it.configValue)
	}

	// conflitto: il valore e` cambiato sotto
	code, _ = put("notify_events_new", map[string]any{"value": "false", "previous": "True"})
	if code != http.StatusConflict {
		t.Errorf("conflitto: %d, atteso 409", code)
	}
	if raw, _ := configRawOf(t, app, "notify_events_new"); raw != "true" {
		t.Errorf("dopo il conflitto vale %q", raw)
	}
	// previous vuoto = "mi aspetto la chiave assente o vuota"
	code, _ = put("notify_deals_new", map[string]any{"value": "true", "previous": ""})
	if code != http.StatusOK {
		t.Errorf("previous vuoto su chiave assente: %d", code)
	}

	cases := []struct {
		key, value string
		code       int
		want       string
	}{
		{"notify_quid_new", "yes", http.StatusBadRequest, ""},
		{"notify_quid_new", "", http.StatusBadRequest, ""},
		{"notify_quid_new", "False", http.StatusOK, "false"},
		{"quid_last_issue_number", " 12 ", http.StatusOK, "12"},
		{"quid_last_issue_number", "-1", http.StatusBadRequest, ""},
		{"quid_last_issue_number", "abc", http.StatusBadRequest, ""},
		{"leaderboard_season", "", http.StatusOK, ""},
		{"birthday_notify_last_day", "2026-12-13", http.StatusOK, "2026-12-13"},
		{"birthday_notify_last_day", "13/12/2026", http.StatusBadRequest, ""},
		{"languages", " it , en,, ", http.StatusOK, "it,en"},
		{"languages", "it,en us", http.StatusBadRequest, ""},
		{"base_language", " it ", http.StatusOK, "it"},
		{"i18n_flat_url", "https://cdn.example.com/i18n/{locale}.json", http.StatusOK, "https://cdn.example.com/i18n/{locale}.json"},
		{"i18n_flat_url", "https://cdn.example.com/i18n/it.json", http.StatusBadRequest, ""},
		{"i18n_flat_url", "ftp://cdn.example.com/{locale}.json", http.StatusBadRequest, ""},
		{"developer_message", "  Riga uno\nRiga due  ", http.StatusOK, "  Riga uno\nRiga due  "},
	}
	for _, c := range cases {
		code, it := put(c.key, map[string]string{"value": c.value})
		if code != c.code {
			t.Errorf("%s=%q: %d, atteso %d", c.key, c.value, code, c.code)
			continue
		}
		if code == http.StatusOK && it.Raw != c.want {
			t.Errorf("%s=%q: salvato %q, atteso %q", c.key, c.value, it.Raw, c.want)
		}
	}

	// chiave sconosciuta: modificabile se c'e`, mai creata
	configSetRaw(t, app, "old_key", "x")
	var u configUnknown
	if code := configCall(t, h, token, "PUT", "/api/admin/config/old_key", map[string]string{"value": " y "}, &u); code != http.StatusOK || u.Raw != " y " {
		t.Errorf("sconosciuta: %d %+v", code, u)
	}
	if code, _ := put("never_seen", map[string]string{"value": "1"}); code != http.StatusNotFound {
		t.Errorf("sconosciuta assente: %d, atteso 404", code)
	}
	if _, ok := configRawOf(t, app, "never_seen"); ok {
		t.Error("never_seen creata")
	}

	// chiavi con spazi e slash nel path
	configSetRaw(t, app, "strana / chiave", "a")
	if code := configCall(t, h, token, "PUT", "/api/admin/config/"+url.PathEscape("strana / chiave"), map[string]string{"value": "b"}, &u); code != http.StatusOK || u.Raw != "b" {
		t.Errorf("chiave con slash: %d %+v", code, u)
	}
}
