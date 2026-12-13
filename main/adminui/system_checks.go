package adminui

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mensadb/tools/dbtools"
	"mensadb/tools/env"
	"mensadb/tools/integrity"
	"mensadb/tools/leaderboardnotify"
	"mensadb/tools/rollover"
	"mensadb/tools/search"
	"mensadb/tools/season"

	"github.com/pocketbase/dbx"
)

// Componenti che non sono (solo) un job: stato ricavato dai dati.

func (c *sysChecker) area32Passwords() *sysComponent {
	comp := &sysComponent{
		Key:   "area32password",
		Title: "Password Area32 rifiutate",
		About: "Soci la cui password è stata rifiutata da Area32 mentre Zitadel l'accettava ancora (users." + dbtools.Area32PasswordRejectedField + "): finché non rientrano con quella giusta ricevono 401 su tutto. Molti segni in poco tempo possono voler dire che il login verso Area32 non funziona per tutti.",
	}
	field := dbtools.Area32PasswordRejectedField
	n := c.count("utenti con password Area32 rifiutata", "SELECT COUNT(*) FROM users WHERE COALESCE([["+field+"]], '') != ''", nil)
	since := sysDtString(c.now.Add(-24 * time.Hour))
	recent := c.count("password Area32 rifiutate nelle 24 ore",
		"SELECT COUNT(*) FROM users WHERE COALESCE([["+field+"]], '') >= {:since}", dbx.Params{"since": since})
	comp.fact("Soci segnati", sysNum(n))
	comp.fact("Segnati nelle ultime 24 ore", sysNum(recent))
	if last := c.maxTime("ultima password Area32 rifiutata", "SELECT MAX([["+field+"]]) FROM users WHERE COALESCE([["+field+"]], '') != ''", nil); !last.IsZero() {
		comp.fact("Ultimo segno", sysAgo(c.now, last))
	}
	switch {
	case n < 0:
		comp.Status, comp.Reason = sysStUnknown, "Lettura non riuscita."
	case recent >= 20:
		// soglia empirica: qualche socio al giorno cambia la password
		// sull'area soci, venti in un giorno no
		comp.Status, comp.Reason = sysStWarn, fmt.Sprintf("%d segni nelle ultime 24 ore (soglia 20): controllare che il login verso Area32 funzioni.", recent)
	default:
		comp.Status, comp.Reason = sysStInfo, "Informativo: è normale che qualche socio cambi la password sull'area soci."
	}
	return comp
}

func (c *sysChecker) season() *sysComponent {
	comp := &sysComponent{
		Key:   "season",
		Title: "Stagione",
		About: "Classifiche e medaglie contano dal 1 ottobre al 30 settembre, ora di Roma. Al cambio il cron delle classifiche archivia la stagione chiusa e salva la nuova in configs " + rollover.ConfigKey + ".",
	}
	current := season.Current(c.now)
	_, end := season.Bounds(current)
	comp.fact("In corso", season.Label(current))
	comp.fact("Finisce fra", sysDur(end.Sub(c.now)))
	stored, ok := rollover.Stored(c.app)
	switch {
	case !ok:
		comp.factS("Ultima stagione archiviata dal cron", "nessuna", sysStWarn)
		comp.Status, comp.Reason = sysStWarn, "configs "+rollover.ConfigKey+" è vuota: il cron delle classifiche non ha ancora fatto il controllo del cambio di stagione."
	case stored < current:
		comp.factS("Stagione salvata dal cron", season.Label(stored), sysStError)
		comp.Status, comp.Reason = sysStError, "La stagione salvata è indietro rispetto a quella in corso: l'archiviazione della stagione chiusa non è riuscita (vedi errori \"[CRON] season rollover\")."
	default:
		comp.fact("Stagione salvata dal cron", season.Label(stored))
		comp.Status, comp.Reason = sysStOK, "Il cambio di stagione è allineato."
	}
	comp.LastError = c.logs.last([]string{"[CRON] season rollover"}, sysLevelError, 100)
	comp.LastOK = c.logs.last([]string{"[rollover] stagione archiviata"}, -100, sysLevelWarn-1)
	comp.LogsFilter = sysLogsFilter([]string{"[rollover]", "[CRON] season rollover"})
	return comp
}

func (c *sysChecker) leaderboardNotify() *sysComponent {
	switches := []struct{ key, label string }{
		{"leaderboard_notify_thresholds_enabled", "Soglie (primi 10/3/1)"},
		{"leaderboard_notify_region_medals_enabled", "Medaglie di regione"},
		{"medals_notify_enabled", "Medaglie personali"},
		{"leaderboard_members_enabled", "Classifica soci (app)"},
		{"leaderboard_regions_enabled", "Classifica regioni (app)"},
	}
	comp := c.fromLogs(sysLogSpec{
		Key:    "lbnotify",
		Title:  "Notifiche classifiche e medaglie",
		About:  "Dopo ogni ricalcolo: push di soglia, medaglie di regione e medaglie personali, con lo stato in " + leaderboardnotify.StateTable + ". Da spente lo stato si aggiorna lo stesso. Scrivono l'esito solo quando mandano qualcosa.",
		CronID: sysCronLeaderboard,
		OK:     []string{"[leaderboardnotify] notifiche"},
		Fail:   []string{"[leaderboardnotify]"},
		Sparse: true,
	})
	anyOn := false
	for _, s := range switches[:3] {
		v, _, _ := c.config(s.key)
		on := v == "true"
		anyOn = anyOn || on
		comp.fact(s.label+" ("+s.key+")", sysOnOff(on))
	}
	for _, s := range switches[3:] {
		v, _, _ := c.config(s.key)
		comp.fact(s.label+" ("+s.key+")", sysOnOff(v == "true"))
	}
	rows := c.count(leaderboardnotify.StateTable, "SELECT COUNT(*) FROM "+leaderboardnotify.StateTable, nil)
	comp.fact("Righe di stato", sysNum(rows))
	if last := c.maxTime(leaderboardnotify.StateTable+".updated", "SELECT MAX(updated) FROM "+leaderboardnotify.StateTable, nil); !last.IsZero() {
		comp.fact("Stato aggiornato", sysAgo(c.now, last))
	}
	if last := c.maxTime("ultima soglia mandata", "SELECT MAX(MAX(COALESCE(sent_top10, '')), MAX(COALESCE(sent_top3, '')), MAX(COALESCE(sent_top1, ''))) FROM "+leaderboardnotify.StateTable, nil); !last.IsZero() {
		comp.fact("Ultima notifica di soglia", sysAgo(c.now, last))
	}
	if !anyOn && comp.Status != sysStError {
		comp.Status, comp.Reason = sysStOff, "Tutti e tre gli interruttori delle push sono spenti."
	}
	return comp
}

// sysSearchTypes sono le coppie collection -> tipo che confronta anche la
// riconciliazione notturna (main/crons/searchrec), con lo stesso filtro.
var sysSearchTypes = []struct{ collection, typ, where string }{
	{"events", "event", ""},
	{"sigs", "sig", ""},
	{"deals", "deal", ""},
	{"documents", "document", ""},
	{"members_registry", "member", "is_active = TRUE"},
	{"org_chart_groups", "org_group", ""},
	{"org_chart_members", "org_role", ""},
}

func (c *sysChecker) searchIndex() *sysComponent {
	comp := &sysComponent{
		Key:   "searchindex",
		Title: "Indice di ricerca (Bleve)",
		About: "Conteggi dal vivo: documenti nell'indice contro record nelle collection, per i tipi che confronta anche la riconciliazione notturna. Gli altri tipi (sedi, link, Quid, podcast) si contano solo nell'indice.",
	}
	total, err := search.CountByType("")
	if err != nil {
		comp.Status, comp.Reason = sysStError, "Indice non leggibile: "+err.Error()
		return comp
	}
	comp.fact("Documenti nell'indice (tutti i tipi)", sysNum(int64(total)))

	worst := 0.0
	var worstLabel string
	for _, st := range sysSearchTypes {
		sql := "SELECT COUNT(*) FROM " + st.collection
		if st.where != "" {
			sql += " WHERE " + st.where
		}
		pb := c.count(st.collection, sql, nil)
		idx, err := search.CountByType(st.typ)
		if err != nil || pb < 0 {
			comp.factS(st.collection, "n/d", sysStUnknown)
			continue
		}
		diff := float64(sysAbsInt(pb-int64(idx))) / float64(sysMaxInt(1, sysMaxInt(pb, int64(idx))))
		status := ""
		if diff > 0.02 {
			status = sysStWarn
		}
		comp.Facts = append(comp.Facts, sysFact{
			Label:  st.collection + " → " + st.typ,
			Value:  fmt.Sprintf("%s indicizzati su %s", sysNum(int64(idx)), sysNum(pb)),
			Status: status,
		})
		if diff > worst {
			worst, worstLabel = diff, st.collection
		}
	}
	if size, ok := sysDirSize(filepath.Join(c.app.DataDir(), "search_index")); ok {
		comp.fact("Spazio su disco", sysBytesStr(size))
	}
	comp.LastError = c.logs.last([]string{"search index upsert failed", "search index delete failed"}, sysLevelError, 100)
	comp.LogsFilter = sysLogsFilter([]string{"search index", "[CRON] Search index"})

	switch {
	case worst > 0.02:
		comp.Status, comp.Reason = sysStWarn, fmt.Sprintf("%s: differenza del %.1f%% fra indice e collection (soglia 2%%, la stessa della riconciliazione). Si sistema con la ricostruzione manuale.", worstLabel, worst*100)
	case comp.LastError != nil && c.now.Sub(comp.LastError.at) < 24*time.Hour:
		comp.Status, comp.Reason = sysStWarn, "Conteggi allineati, ma nelle ultime 24 ore un aggiornamento dell'indice è fallito."
	default:
		comp.Status, comp.Reason = sysStOK, "Indice e collection allineati (differenza entro il 2%)."
	}
	return comp
}

func (c *sysChecker) integrity() *sysComponent {
	comp := &sysComponent{
		Key:   "integrity",
		Title: "Verifica integrità (Play Integrity / App Attest)",
		About: "Gli utenti \"watched\" devono provare a ogni richiesta che arrivano dall'app ufficiale; i \"blocked\" sono respinti. Senza config la verifica fallisce chiusa: i watched della piattaforma non configurata vengono rifiutati.",
	}
	digests, bad := integrity.NormalizeCertDigests(env.GetPlayIntegrityCertSHA256())
	androidOK := env.GetPlayIntegrityCredentialsJSON() != "" && len(digests) > 0
	comp.fact("Android configurato", fmt.Sprintf("%s (credenziali %s, %d digest validi, %d non validi)",
		sysYesNo(androidOK), sysYesNo(env.GetPlayIntegrityCredentialsJSON() != ""), len(digests), len(bad)))
	comp.fact("App Attest (iOS)", fmt.Sprintf("App ID %s, ambiente %s", sysYesNo(env.GetAppAttestAppID() != ""), env.GetAppAttestEnvironment()))

	watched := c.count("utenti watched", "SELECT COUNT(*) FROM users WHERE access_level = 'watched'", nil)
	blocked := c.count("utenti blocked", "SELECT COUNT(*) FROM users WHERE access_level = 'blocked'", nil)
	// Disattivati su Area32 con la tessera ancora valida: valgono "blocked"
	// qualunque sia access_level (integrity.Deactivated).
	deactivated := c.count("utenti disattivati", "SELECT COUNT(*) FROM users WHERE is_membership_active = FALSE AND COALESCE(expire_membership, '') > {:now}",
		dbx.Params{"now": sysDtString(c.now)})
	keys := c.count("app_attest_keys", "SELECT COUNT(*) FROM app_attest_keys", nil)
	comp.fact("Utenti watched", sysNum(watched))
	comp.fact("Utenti blocked", sysNum(blocked))
	comp.fact("Bloccati perché disattivati su Area32 (tessera valida)", sysNum(deactivated))
	comp.fact("Chiavi App Attest registrate", sysNum(keys))

	rejPrefix := []string{"integrity: richiesta rifiutata"}
	rej := c.logs.count(rejPrefix, sysLevelWarn, c.now.Add(-24*time.Hour))
	comp.fact("Richieste rifiutate nelle 24 ore", sysNum(int64(rej)))
	comp.LastWarn = c.logs.last(rejPrefix, sysLevelWarn, sysLevelError-1)
	comp.LogsFilter = sysLogsFilter([]string{"integrity:"})

	switch {
	case watched > 0 && !androidOK:
		comp.Status, comp.Reason = sysStWarn, "Ci sono utenti watched ma Android non è configurato: su Android vengono tutti rifiutati."
	case env.GetAppAttestEnvironment() != "production":
		comp.Status, comp.Reason = sysStWarn, "APP_ATTEST_ENVIRONMENT è \"development\": passano anche le chiavi delle build di sviluppo."
	case len(bad) > 0:
		comp.Status, comp.Reason = sysStWarn, "PLAY_INTEGRITY_CERT_SHA256 contiene voci non valide, ignorate."
	default:
		comp.Status, comp.Reason = sysStOK, "Configurazione coerente con gli utenti sotto verifica."
	}
	return comp
}

func (c *sysChecker) logsSettings() *sysComponent {
	ls := c.app.Settings().Logs
	comp := &sysComponent{
		Key:   "logs",
		Title: "Log di PocketBase",
		About: "Quasi tutti gli stati di questa pagina vengono dai log: quanto indietro arrivano e quali livelli tengono decide che cosa si può sapere.",
	}
	comp.fact("Giorni conservati", fmt.Sprintf("%d", ls.MaxDays))
	comp.fact("Livello minimo", sysLevelName(ls.MinLevel))
	comp.fact("Copertura effettiva", sysDur(c.window))
	comp.Facts = append(comp.Facts, sysFact{Label: "Impostazioni", Value: "Logs → impostazioni", Href: "#/logs"})
	switch {
	case ls.MaxDays == 0:
		comp.Status, comp.Reason = sysStError, "I log sono spenti (0 giorni): nessuno stato si può ricavare."
	case !c.infoTracked:
		comp.Status, comp.Reason = sysStWarn, "Il livello minimo scarta i messaggi info: gli esiti positivi dei job non si vedono, solo gli errori."
	case ls.MaxDays < 3:
		comp.Status, comp.Reason = sysStWarn, "Meno di 3 giorni di log: per i job giornalieri non si vedono due cicli."
	default:
		comp.Status, comp.Reason = sysStOK, fmt.Sprintf("%d giorni di log, livello %s.", ls.MaxDays, sysLevelName(ls.MinLevel))
	}
	return comp
}

func (c *sysChecker) backups() *sysComponent {
	b := c.app.Settings().Backups
	comp := &sysComponent{
		Key:    "backups",
		Title:  "Backup automatici di PocketBase",
		About:  "Pianificati in Settings → Backups. Un fallimento finisce nei log (\"[Backup cron]\") e arriva per email ai superuser.",
		CronID: sysCronPBBackup,
	}
	comp.LastError = c.logs.last([]string{"[Backup cron]"}, sysLevelError, 100)
	comp.LogsFilter = sysLogsFilter([]string{"[Backup cron]"})
	comp.Facts = append(comp.Facts, sysFact{Label: "Impostazioni", Value: "Settings → Backups", Href: "#/settings/backups"})
	if b.Cron == "" {
		comp.Status, comp.Reason = sysStWarn, "Nessun backup automatico pianificato."
		return comp
	}
	comp.Schedule = b.Cron
	if runs, err := sysNextRuns(b.Cron, c.now, 1); err == nil && len(runs) > 0 {
		comp.NextRun = sysDtString(runs[0])
	}
	period := sysCronPeriod(b.Cron, c.now)
	threshold := 2*period + sysGrace
	comp.fact("Copie tenute", fmt.Sprintf("%d", b.CronMaxKeep))
	if b.S3.Enabled {
		comp.fact("Destinazione", "S3 ("+sysHostOf(b.S3.Endpoint)+")")
	} else {
		comp.fact("Destinazione", "disco locale (pb_data/backups)")
	}

	if comp.LastError != nil && c.now.Sub(comp.LastError.at) < threshold {
		comp.Status, comp.Reason = sysStError, "Un backup automatico è fallito negli ultimi due cicli."
		return comp
	}
	if b.S3.Enabled {
		// elencare il bucket sarebbe una chiamata esterna
		comp.Status, comp.Reason = sysStUnknown, "Backup su S3: la data dell'ultimo non si legge senza interrogare il bucket. Nessun errore negli ultimi due cicli."
		return comp
	}
	last := sysLatestFile(filepath.Join(c.app.DataDir(), "backups"), "@auto_pb_backup_")
	switch {
	case last.IsZero():
		comp.Status, comp.Reason = sysStWarn, "Nessun backup automatico in pb_data/backups."
	case c.now.Sub(last) > threshold:
		comp.fact("Ultimo backup", sysAgo(c.now, last))
		comp.Status, comp.Reason = sysStWarn, fmt.Sprintf("L'ultimo backup automatico è di %s: più di due cicli (soglia %s).", sysAgo(c.now, last), sysDur(threshold))
	default:
		comp.fact("Ultimo backup", sysAgo(c.now, last))
		comp.Status, comp.Reason = sysStOK, "Ultimo backup automatico "+sysAgo(c.now, last)+"."
	}
	return comp
}

func (c *sysChecker) storage() *sysComponent {
	comp := &sysComponent{
		Key:   "storage",
		Title: "Disco e database",
		About: "Spazio della cartella dati (pb_data) e dimensione dei database. Con il disco pieno SQLite smette di scrivere e si ferma tutto.",
	}
	dir := c.app.DataDir()
	for _, f := range []struct{ name, label string }{
		{"data.db", "data.db"},
		{"auxiliary.db", "auxiliary.db (log)"},
	} {
		size := sysFileSize(filepath.Join(dir, f.name)) + sysFileSize(filepath.Join(dir, f.name+"-wal"))
		comp.fact(f.label, sysBytesStr(size))
	}
	free, total, ok := sysDiskSpace(dir)
	if !ok {
		comp.Status, comp.Reason = sysStUnknown, "Spazio libero non disponibile su questo sistema."
		return comp
	}
	pct := float64(free) / float64(sysMaxInt(1, int64(total))) * 100
	comp.fact("Spazio libero", fmt.Sprintf("%s su %s (%.0f%%)", sysBytesStr(int64(free)), sysBytesStr(int64(total)), pct))
	switch {
	case pct < 3:
		comp.Status, comp.Reason = sysStError, fmt.Sprintf("Solo il %.1f%% del disco è libero (soglia rossa 3%%).", pct)
	case pct < 10:
		comp.Status, comp.Reason = sysStWarn, fmt.Sprintf("Solo il %.1f%% del disco è libero (soglia gialla 10%%).", pct)
	default:
		comp.Status, comp.Reason = sysStOK, fmt.Sprintf("%.0f%% del disco libero.", pct)
	}
	return comp
}

// ---------------------------------------------------------------------
// Conteggi

func (c *sysChecker) counts() []sysCount {
	since24 := sysDtString(c.now.Add(-24 * time.Hour))
	out := []sysCount{
		{
			Label: "Soci attivi nel registro",
			Value: c.count("soci attivi", "SELECT COUNT(*) FROM members_registry WHERE is_active = TRUE", nil),
			Of:    c.count("registro", "SELECT COUNT(*) FROM members_registry", nil),
			Hint:  "members_registry, su tutte le righe",
		},
		{
			Label: "Utenti con tessera attiva",
			Value: c.count("utenti attivi", "SELECT COUNT(*) FROM users WHERE is_membership_active = TRUE", nil),
			Of:    c.count("utenti", "SELECT COUNT(*) FROM users", nil),
			Hint:  "users, su tutti gli utenti dell'app",
		},
		{
			Label: "Nuovi utenti nelle 24 ore",
			Value: c.count("nuovi utenti", "SELECT COUNT(*) FROM users WHERE created >= {:since}", dbx.Params{"since": since24}),
		},
		{
			Label: "Dispositivi per le push",
			Value: c.count("dispositivi", "SELECT COUNT(*) FROM users_devices", nil),
			Hint:  "users_devices",
		},
		{
			Label: "Timbri",
			Value: c.count("timbri", "SELECT COUNT(*) FROM stamp", nil),
			Hint:  "riscatti: " + sysNum(c.count("riscatti", "SELECT COUNT(*) FROM stamp_users", nil)),
			Href:  "#/timbri",
		},
		{
			Label: "Timbri senza colore",
			Value: c.count("timbri senza colore", "SELECT COUNT(*) FROM stamp WHERE COALESCE(ink, '') = ''", nil),
			Hint:  "senza immagine: " + sysNum(c.count("timbri senza immagine", "SELECT COUNT(*) FROM stamp WHERE COALESCE(image, '') = ''", nil)),
			Href:  "#/timbri",
		},
		{
			Label: "Eventi in programma",
			Value: c.count("eventi futuri", "SELECT COUNT(*) FROM events WHERE COALESCE(when_end, when_start) >= {:now}", dbx.Params{"now": sysDtString(c.now)}),
		},
		{
			Label: "Documenti",
			Value: c.count("documenti", "SELECT COUNT(*) FROM documents", nil),
		},
	}
	if total, err := search.CountByType(""); err == nil {
		out = append(out, sysCount{Label: "Documenti nell'indice di ricerca", Value: int64(total), Hint: "tutti i tipi"})
	}
	for i := range out {
		if out[i].Value < 0 {
			out[i].Status = sysStUnknown
		}
	}
	return out
}

// ---------------------------------------------------------------------
// Servizi esterni: solo se sono configurati, mai i valori.

func (c *sysChecker) services() []sysService {
	set := func(v ...string) bool {
		for _, s := range v {
			if strings.TrimSpace(s) == "" {
				return false
			}
		}
		return true
	}
	var out []sysService
	add := func(name string, configured, required bool, detail string) {
		st := sysStOK
		if !configured {
			st = sysStOff
			if required {
				st = sysStError
			}
		}
		out = append(out, sysService{Name: name, Configured: configured, Required: required, Detail: detail, Status: st})
	}

	add("Area32 (utente interno)", set(env.GetArea32InternalEmail(), env.GetArea32InternalPassword()), true,
		"AREA32_INTERNAL_EMAIL, AREA32_INTERNAL_PASSWORD")
	add("Zitadel", set(env.GetZitadelPAT(), env.GetZitadelHost(), env.GetZitadelOrganizationID(), env.GetZitadelOIDCClientID(), env.GetZitadelOIDCRedirectURI(), env.GetZitadelLoginClientUserID()), true,
		"host "+sysValueOr(sysHostOf(env.GetZitadelHost()), "—")+"; client secret OIDC "+sysYesNo(env.GetZitadelOIDCClientSecret() != ""))
	add("Stripe", set(env.GetStripeSecret()), true,
		"modalità "+sysStripeMode(env.GetStripeSecret())+"; firma webhook "+sysYesNo(env.GetStripeWebhookSignature() != ""))
	add("Firebase (push)", set(env.GetFireBaseAuthKey()), true, "FIREBASE_AUTH_KEY")
	ttsOwn := env.GetGeminiTTSKey() != env.GetGeminiKey()
	add("Gemini", set(env.GetGeminiKey()), true,
		fmt.Sprintf("testo %s, immagini %s, TTS %s (chiave TTS dedicata: %s)", env.GetGeminiTextModel(), env.GetGeminiImageModel(), env.GetGeminiTTSModel(), sysYesNo(ttsOwn)))
	add("Google Speech-to-Text", set(env.GetGoogleSTTCredentialsJSON(), env.GetGoogleSTTProject()), false,
		"modello "+env.GetGoogleSTTModel()+", regione "+env.GetGoogleSTTLocation())
	add("Plesk (alias email)", set(env.GetEmailProviderPassword()), false, "EMAIL_PROVIDER_PASSWORD; senza, la cache degli alias resta vuota")
	add("Tolgee", set(env.GetTolgeeKey()), false, "TOLGEE_KEY: oggi il caricamento non la usa, legge configs i18n_flat_url")
	add("Printful", set(env.GetPrintfulKey()), false,
		"webhook "+sysValueOr(sysHostOf(env.GetPrintfulWebhookURL()), "non impostato")+"; segreto webhook "+sysYesNo(env.GetPrintfulWebhookSecret() != ""))
	add("Unsplash", set(env.GetUnsplashKey()), false, "UNSPLASH_KEY")
	add("ImageRouter", set(env.GetImageRouterKey()), false, "IMAGE_ROUTER_KEY")
	add("MCP (client OAuth)", set(env.GetMCPClientID()), false, "MCP_CLIENT_ID")

	s3 := c.app.Settings().S3
	add("Storage S3 di PocketBase", s3.Enabled, false, sysValueOr(sysHostOf(s3.Endpoint), "—")+"; link firmati validi "+sysDur(env.GetS3PresignTTL()))
	smtp := c.app.Settings().SMTP
	add("SMTP di PocketBase", smtp.Enabled, false, sysValueOr(smtp.Host, "—"))

	fileAuth := "download dei file solo autenticati"
	if !env.GetFileLinkRequireAuth() {
		fileAuth = "download dei file aperti a chiunque (FILE_LINK_REQUIRE_AUTH=false)"
	}
	out = append(out, sysService{Name: "Policy file", Configured: true, Detail: fileAuth, Status: map[bool]string{true: sysStOK, false: sysStWarn}[env.GetFileLinkRequireAuth()]})

	if dbg := env.GetAndroidDebugSHA256(); len(dbg) > 0 {
		out = append(out, sysService{
			Name: "Fingerprint Android di debug", Configured: true, Status: sysStWarn,
			Detail: fmt.Sprintf("%d in ANDROID_DEBUG_SHA256: in produzione va lasciata vuota (possono chiedere le passkey)", len(dbg)),
		})
	}
	return out
}

// sysStripeMode dice solo se la chiave e` di test o live, dal prefisso
// documentato da Stripe; il resto della chiave non esce.
func sysStripeMode(key string) string {
	switch {
	case strings.HasPrefix(key, "sk_live_"), strings.HasPrefix(key, "rk_live_"):
		return "live"
	case strings.HasPrefix(key, "sk_test_"), strings.HasPrefix(key, "rk_test_"):
		return "test"
	case key == "":
		return "—"
	default:
		return "non riconosciuta"
	}
}

// sysHostOf ritorna solo l'host di un URL (o di un host nudo), mai path,
// query o credenziali.
func sysHostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "non leggibile"
	}
	return u.Hostname()
}

func sysLevelName(l int) string {
	switch {
	case l <= -4:
		return "debug"
	case l <= sysLevelInfo:
		return "info"
	case l <= sysLevelWarn:
		return "warn"
	default:
		return "error"
	}
}

// ---------------------------------------------------------------------
// File e disco

func sysFileSize(p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return st.Size()
}

func sysDirSize(dir string) (int64, bool) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, err == nil
}

// sysLatestFile e` la data di modifica del file piu` recente con quel
// prefisso nella cartella; zero se non ce ne sono.
func sysLatestFile(dir, prefix string) time.Time {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return time.Time{}
	}
	var last time.Time
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

func sysBytesStr(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func sysAbsInt(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func sysMaxInt(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
