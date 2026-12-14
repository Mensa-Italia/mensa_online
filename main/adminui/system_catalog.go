package adminui

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"mensadb/tools/memberchanges"
	"mensadb/tools/wrap"
)

// Catalogo dei componenti. I CronID sono gli id di main/crons/crontasks.go
// (TestSysCatalogMatchesCrons controlla che esistano tutti); i prefissi
// sono i messaggi che quei job scrivono con app.Logger(). Se un job cambia
// i suoi messaggi di log, qui va aggiornato il prefisso, altrimenti la sua
// scheda passa a "non tracciato" o a giallo.

const (
	sysCronRegistry      = "Update registry data"
	sysCronDocuments     = "Update documents data"
	sysCronSnapshot      = "Snapshot Members Registry"
	sysCronPowers        = "Update states managers powers"
	sysCronZitadel       = "Force zitadel sync"
	sysCronStripe        = "CheckUserStripeAccount"
	sysCronAddons        = "Update remote addons"
	sysCronTolgee        = "Reload Tolgee Translations"
	sysCronLeaderboard   = "Leaderboard refresh"
	sysCronLbSnapshot    = "Leaderboard snapshot"
	sysCronFortnightly   = "Leaderboard fortnightly notify"
	sysCronBirthday      = "Birthday wishes notify"
	sysCronWrap          = "Wrap available notify"
	sysCronSearchRec     = "Search index reconciliation"
	sysCronSearchBackf   = "Search index backfill (manual)"
	sysCronPodcast       = "Podcast sync"
	sysCronQuid          = "Quid new issue notify"
	sysCronExportCleanup = "Cleanup export requests"
	sysCronRetryResume   = "Retry missing documents resume"
	sysCronSipio         = "Give all stamps to Sipio"
	sysCronMemberBackf   = "Member changes backfill (manual)"
	sysCronEventsLoBackf = "Events local_office backfill (manual)"
	sysCronPBBackup      = "__pbAutoBackup__"
)

// prefissi condivisi fra piu` schede
var (
	sysOkDocuments   = []string{"[CRON] Found "}
	sysFailSnapshot  = []string{"upload snapshot members_registry", "gzip snapshot members_registry"}
	sysFailRegistry  = []string{"members sync:"}
	sysOkMovements   = []string{"[memberchanges] movimenti registrati"}
	sysPeriodAliases = 3 * time.Hour // GetFullMailList gira a ogni sync del registro
)

func (c *sysChecker) groups() []*sysGroup {
	known := map[string]bool{}
	mk := func(key, title string, comps ...*sysComponent) *sysGroup {
		for _, comp := range comps {
			if comp.CronID != "" {
				known[comp.CronID] = true
			}
		}
		return &sysGroup{Key: key, Title: title, Components: comps}
	}

	groups := []*sysGroup{
		mk("area32", "Area32 e anagrafiche",
			c.fromLogs(sysLogSpec{
				Key:    "registry",
				Title:  "Registro soci da Area32",
				About:  "Ogni 3 ore: aggiorna la cache degli alias email (Plesk), fotografa il registro su S3, poi scarica il registro soci da Area32 e aggiorna members_registry e users. Il sync non scrive nei log quando va a buon fine: lo stato si ricava da segnali indiretti.",
				CronID: sysCronRegistry,
				Fail:   append(append([]string{}, sysFailRegistry...), sysFailSnapshot...),
				Extra:  sysRegistryExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "documents",
				Title:  "Documenti da Area32",
				About:  "Ogni ora dalle 6 alle 20 (UTC) cerca nuovi documenti su Area32. Se il login ad Area32 fallisce esce senza scrivere niente: il segnale è la mancanza dell'esito. Usa le stesse credenziali del registro, quindi è anche la prova che il login funziona.",
				CronID: sysCronDocuments,
				OK:     sysOkDocuments,
				Extra:  sysDocumentsExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "snapshot",
				Title:  "Snapshot del registro su S3",
				About:  "A mezzanotte (UTC), e all'inizio di ogni sync del registro, salva una fotografia gzip di members_registry su S3 (snapshot_members/). Nei log finiscono solo gli errori; il caricamento riuscito non si vede.",
				CronID: sysCronSnapshot,
				Fail:   sysFailSnapshot,
				Extra:  sysSnapshotExtra,
			}),
			c.area32Passwords(),
			c.fromLogs(sysLogSpec{
				Key:    "powers",
				Title:  "Poteri, segretari e referenti",
				About:  "Alle 3:01 (UTC): ricarica gli alias email, aggiorna i poteri da segretari e consiglio e sincronizza i referenti dei gruppi locali dal sito (localofficesync).",
				CronID: sysCronPowers,
				OK:     []string{"[CRON] Updated super powers", "[localofficesync] done"},
				Fail:   []string{"[localofficesync]", "[super]"},
				Start:  []string{"Updating states managers permissions"},
				Extra:  sysAliasesExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "zitadel",
				Title:  "Sync verso Zitadel",
				About:  "Alle 3:00 (UTC) riallinea i profili su Zitadel. Scrive solo sul logger standard (stdout), non nei log di PocketBase: esito non tracciato.",
				CronID: sysCronZitadel,
			}),
		),

		mk("leaderboard", "Classifiche, medaglie e notifiche",
			c.season(),
			c.fromLogs(sysLogSpec{
				Key:    "leaderboard",
				Title:  "Ricalcolo classifiche",
				About:  "Ogni 15 minuti: controllo del cambio di stagione, poi medagliere e classifiche (soci, regioni, segretari).",
				CronID: sysCronLeaderboard,
				OK:     []string{"[leaderboard] classifiche ricalcolate"},
				Fail:   []string{"[CRON] leaderboard refresh", "[CRON] season rollover", "[leaderboard] refresh richiesto"},
			}),
			c.fromLogs(sysLogSpec{
				Key:    "medals",
				Title:  "Medagliere",
				About:  "Nello stesso giro delle classifiche, prima di loro: i contatori delle medaglie personali. Se fallisce le classifiche usano i contatori di prima.",
				CronID: sysCronLeaderboard,
				OK:     []string{"[medals] medagliere ricalcolato"},
				Fail:   []string{"[CRON] medals refresh"},
			}),
			c.fromLogs(sysLogSpec{
				Key:    "regionmedals",
				Title:  "Medaglie di regione e statistiche sedi",
				About:  "Dopo ogni ricalcolo delle classifiche: medaglie di regione (regionmedals) e statistiche dei gruppi locali (officestats).",
				CronID: sysCronLeaderboard,
				OK:     []string{"[regionmedals] medaglie ricalcolate", "[officestats] statistiche delle sedi ricalcolate"},
				Fail:   []string{"[regionmedals]", "[officestats]"},
			}),
			c.fromLogs(sysLogSpec{
				Key:    "lbsnapshot",
				Title:  "Snapshot giornaliero classifica",
				About:  "Il cron gira ogni ora ma agisce solo nell'ultima ora del giorno di Roma: salva posizione e punti di oggi in leaderboard_history (le frecce dell'app).",
				CronID: sysCronLbSnapshot,
				OK:     []string{"[leaderboard] snapshot salvato"},
				Fail:   []string{"[CRON] leaderboard snapshot"},
				Period: 24 * time.Hour,
			}),
			c.leaderboardNotify(),
			c.fromLogs(sysLogSpec{
				Key:    "fortnightly",
				Title:  "Messaggio quindicinale",
				About:  "Ogni sera alle 18 (UTC) il messaggio con posizione e punti ai soci a cui tocca. Scrive l'esito solo se ha mandato almeno un messaggio.",
				CronID: sysCronFortnightly,
				OK:     []string{"[leaderboardnotify] quindicinale"},
				Fail:   []string{"[CRON] leaderboard fortnightly notify"},
				Sparse: true,
				Switch: "leaderboard_notify_fortnightly_enabled",
				Extra:  sysFortnightlyExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "birthday",
				Title:  "Auguri di compleanno",
				About:  "Alle 9 (UTC) gli auguri ai soci che compiono gli anni (giorno di Roma). Il giorno già fatto è in configs birthday_notify_last_day.",
				CronID: sysCronBirthday,
				OK:     []string{"[CRON] birthdaynotify"},
				Fail:   []string{"[CRON] birthday wishes notify"},
				Switch: "notify_birthdays",
				Extra:  sysBirthdayExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "wrap",
				Title:  "Notifica del wrap",
				About:  "Ogni minuto: per ogni wrap con la finestra aperta e non ancora annunciato manda una volta sola la notifica ai soci attivi con l'app (notify_general non spento). La data dell'invio è in wraps.notified, scritta prima di cominciare.",
				CronID: sysCronWrap,
				OK:     []string{"[CRON] wrapnotify"},
				Fail:   []string{"[CRON] wrap notify"},
				Sparse: true,
				Switch: "notify_wrap",
				Extra:  sysWrapExtra,
			}),
		),

		mk("search", "Ricerca",
			c.searchIndex(),
			c.fromLogs(sysLogSpec{
				Key:    "searchrec",
				Title:  "Riconciliazione indice",
				About:  "Alle 4 (UTC) confronta per tipo i documenti dell'indice con i record delle collection; oltre il 2% di differenza scrive un avviso.",
				CronID: sysCronSearchRec,
				OK:     []string{"[CRON] Search index reconciliation OK"},
				Fail:   []string{"[CRON] Search index mismatch", "[CRON] Search index reconciliation failed"},
			}),
			c.fromLogs(sysLogSpec{
				Key:    "searchbackfill",
				Title:  "Ricostruzione indice (manuale)",
				About:  "Reindicizza tutte le collection, poi Quid e podcast completi. Si lancia a mano dalla pagina Crons al primo deploy o dopo un disastro.",
				CronID: sysCronSearchBackf,
				OK:     []string{"[CRON] Search index backfill completed"},
				Fail:   []string{"[CRON] Search index backfill failed", "[CRON] Quid full sync failed", "[CRON] Podcast full sync failed"},
				Start:  []string{"[CRON] Search index backfill started"},
			}),
		),

		mk("content", "Contenuti e servizi",
			c.fromLogs(sysLogSpec{
				Key:    "podcast",
				Title:  "Sync podcast",
				About:  "Alle 5 (UTC) scarica con yt-dlp gli episodi nuovi di ogni serie; senza sottotitoli YouTube trascrive in background (whisper).",
				CronID: sysCronPodcast,
				OK:     []string{"[CRON] Podcast sync ok"},
				Fail:   []string{"[CRON] Podcast sync fallito", "[podcastsync]", "[whisper-fallback]"},
				Extra:  sysPodcastExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "quid",
				Title:  "Quid: nuovo numero",
				About:  "Alle 18 (UTC) sincronizza il numero corrente di quid.mensa.it e, se ne è uscito uno nuovo, manda la push (se notify_quid_new vale \"true\").",
				CronID: sysCronQuid,
				OK:     []string{"[CRON] quidnotify"},
				Fail:   []string{"[CRON] quidnotify", "[quidsync]"},
				Extra:  sysQuidExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "tolgee",
				Title:  "Traduzioni Tolgee",
				About:  "Alle 3:01 (UTC) ricarica le traduzioni dalle URL in configs (i18n_flat_url). Scrive solo su stdout: esito non tracciato.",
				CronID: sysCronTolgee,
				Extra:  sysTolgeeExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "addons",
				Title:  "Addons remoti",
				About:  "Alle 3:01 (UTC) aggiorna i dati degli addons. Scrive l'avvio ma non la fine; gli errori di salvataggio hanno un messaggio generico, non attribuibile.",
				CronID: sysCronAddons,
				Start:  []string{"Starting to update addons data."},
			}),
			c.fromLogs(sysLogSpec{
				Key:    "exportcleanup",
				Title:  "Pulizia richieste export",
				About:  "Ogni 10 minuti chiude le richieste di consenso scadute e toglie quelle concluse da più di 30 giorni. Scrive solo quando ha toccato qualcosa.",
				CronID: sysCronExportCleanup,
				OK:     []string{"[CRON] cleanup export requests"},
				Fail:   []string{"[CRON] cleanup export requests"},
				Sparse: true,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "stripe",
				Title:  "Controllo account Stripe",
				About:  "Ogni 6 ore allinea gli account Stripe degli utenti. Esito non registrato; l'unico errore con un messaggio suo è quello sulla collection users_secrets.",
				CronID: sysCronStripe,
				Fail:   []string{"find collection users_secrets failed"},
			}),
			c.fromLogs(sysLogSpec{
				Key:    "retryresume",
				Title:  "Riassunti documenti mancanti",
				About:  "Il primo del mese alle 3 (UTC) rigenera con Gemini i riassunti mancanti. Scrive solo su stdout: esito non tracciato.",
				CronID: sysCronRetryResume,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "sipio",
				Title:  "Tutti i timbri a Sipio",
				About:  "A mezzanotte (UTC) riassegna tutti i timbri all'utente 5366. Esito non registrato; gli errori hanno messaggi generici.",
				CronID: sysCronSipio,
				Fail:   []string{"find collection stamp_users failed"},
			}),
		),

		mk("startup", "Avvio e backfill",
			c.fromLogs(sysLogSpec{
				Key:    "memberchanges",
				Title:  "Storia dei movimenti del registro",
				About:  "All'avvio (e dal cron manuale) ricostruisce una volta sola i movimenti dagli snapshot su S3. Finché non riesce riprova a ogni avvio; fatto, configs local_group_changes_backfilled vale \"true\".",
				CronID: sysCronMemberBackf,
				OK:     []string{"[memberchanges] backfill finito"},
				Fail:   []string{"[memberchanges] backfill", "[CRON] member changes backfill"},
				Start:  []string{"[memberchanges] backfill iniziato"},
				Extra:  sysMemberChangesExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:     "stampink",
				Title:   "Colore dei timbri",
				About:   "All'avvio, in background, stima dall'immagine il colore dei timbri creati prima del campo stamp.ink. Scrive l'esito solo se ha trovato qualcosa da fare.",
				OK:      []string{"[stamps] backfill colore"},
				Fail:    []string{"[stamps] backfill colore"},
				OneShot: true,
				Extra:   sysStampInkExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:     "stampevent",
				Title:   "Timbri collegati agli eventi",
				About:   "La migrazione di stamp.event ha collegato i timbri esistenti agli eventi per nome; quelli con più eventi omonimi restano da collegare a mano dalla pagina Timbri.",
				OK:      []string{"[stamps] timbri collegati agli eventi"},
				Fail:    []string{"[stamps] timbri non attribuiti"},
				OneShot: true,
				Extra:   sysStampEventExtra,
			}),
			c.fromLogs(sysLogSpec{
				Key:    "eventslo",
				Title:  "Sede degli eventi storici (manuale)",
				About:  "Assegna local_office agli eventi storici in base al proprietario. Si lancia a mano dalla pagina Crons.",
				CronID: sysCronEventsLoBackf,
				OK:     []string{"[CRON] events local_office backfill done"},
				Fail:   []string{"[CRON] backfill:"},
				Start:  []string{"[CRON] events local_office backfill start"},
			}),
		),

		mk("integrity", "Integrità dell'app", c.integrity()),

		mk("infra", "Infrastruttura",
			c.logsSettings(),
			c.backups(),
			c.storage(),
		),
	}

	// Cron registrati che il catalogo non conosce: almeno la pianificazione.
	var others []*sysComponent
	ids := make([]string, 0, len(c.jobs))
	for id := range c.jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if known[id] {
			continue
		}
		comp := &sysComponent{Key: "cron:" + id, Title: id, CronID: id, Schedule: c.jobs[id]}
		if runs, err := sysNextRuns(c.jobs[id], c.now, 1); err == nil && len(runs) > 0 {
			comp.NextRun = sysDtString(runs[0])
		}
		if strings.HasPrefix(id, "__pb") {
			comp.About = "Job interno di PocketBase."
			comp.Status, comp.Reason = sysStInfo, "Gestito da PocketBase."
		} else {
			comp.About = "Cron dell'app non ancora descritto in questa pagina."
			comp.Status, comp.Reason = sysStUnknown, "Non nel catalogo della pagina Sistema (system_catalog.go): esito non tracciato."
		}
		others = append(others, comp)
	}
	if len(others) > 0 {
		groups = append(groups, &sysGroup{Key: "othercrons", Title: "Altri cron", Components: others})
	}
	return groups
}

// ---------------------------------------------------------------------
// Extra dei componenti da log

func sysRegistryExtra(c *sysChecker, comp *sysComponent, period time.Duration) {
	active := c.count("members_registry attivi", "SELECT COUNT(*) FROM members_registry WHERE is_active = TRUE", nil)
	total := c.count("members_registry", "SELECT COUNT(*) FROM members_registry", nil)
	comp.fact("Soci attivi nel registro", fmt.Sprintf("%s su %s", sysNum(active), sysNum(total)))

	lastChange := c.maxTime("members_registry.updated", "SELECT MAX(updated) FROM members_registry", nil)
	if !lastChange.IsZero() {
		comp.fact("Ultima modifica scritta dal sync", sysAgo(c.now, lastChange))
	}
	lastMove := c.maxTime(memberchanges.Table+".day", "SELECT MAX(day) FROM "+memberchanges.Table, nil)
	if !lastMove.IsZero() {
		comp.fact("Giorno degli ultimi movimenti registrati", lastMove.Format("2006-01-02"))
	}
	// i movimenti si scrivono alla fine del sync riuscito, solo se ce ne sono
	if mv := c.logs.last(sysOkMovements, -100, sysLevelWarn-1); mv != nil {
		comp.fact("Ultima scrittura di movimenti (fine sync)", sysAgo(c.now, mv.at))
	}

	// Indizi indiretti del giro riuscito.
	threshold := 2*period + sysGrace
	if period == 0 {
		threshold = 2*sysPeriodAliases + sysGrace
	}
	aliases, aliasesOK := sysMailsJSONAge(c)
	docsOK := c.logs.last(sysOkDocuments, -100, sysLevelWarn-1)
	docsThreshold := 2*sysCronPeriodOr(c, sysCronDocuments, 10*time.Hour) + sysGrace
	if docsOK != nil {
		comp.fact("Login Area32 riuscito (dal sync documenti)", sysAgo(c.now, docsOK.at))
	}

	if comp.Status == sysStError || comp.Status == sysStWarn {
		return
	}
	switch {
	case c.infoTracked && c.window >= docsThreshold && (docsOK == nil || c.now.Sub(docsOK.at) > docsThreshold):
		comp.Status = sysStWarn
		comp.Reason = "Il sync dei documenti, che usa lo stesso login, non riesce da più di due cicli: probabile login Area32 non funzionante (credenziali o sito)."
	case aliasesOK && aliases > threshold:
		comp.Status = sysStWarn
		comp.Reason = fmt.Sprintf("La cache degli alias (mails.json), riscritta a ogni giro, è vecchia di %s: il cron non parte o Plesk non risponde (soglia %s).", sysDur(aliases), sysDur(threshold))
	case !lastChange.IsZero() && c.now.Sub(lastChange) > 7*24*time.Hour:
		comp.Status = sysStWarn
		comp.Reason = "Nessuna modifica al registro da più di 7 giorni: con migliaia di soci di solito cambia qualcosa ogni settimana, il sync potrebbe non scrivere."
	case docsOK != nil && aliasesOK:
		comp.Status = sysStOK
		comp.Reason = "Indiretto: nessun errore negli ultimi due cicli, login Area32 funzionante e cache alias aggiornata. L'esito del sync non è registrato."
	}
}

// sysMailsJSONAge e` l'eta` di mails.json, la cache degli alias che
// importers.GetFullMailList riscrive (nella cartella di lavoro del
// processo) all'avvio, alle 3:01 e a ogni sync del registro.
func sysMailsJSONAge(c *sysChecker) (time.Duration, bool) {
	st, err := os.Stat("mails.json")
	if err != nil {
		return 0, false
	}
	return c.now.Sub(st.ModTime()), true
}

func sysCronPeriodOr(c *sysChecker, id string, fallback time.Duration) time.Duration {
	if expr, ok := c.jobs[id]; ok {
		if p := sysCronPeriod(expr, c.now); p > 0 {
			return p
		}
	}
	return fallback
}

func sysAliasesExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	if age, ok := sysMailsJSONAge(c); ok {
		st := ""
		if age > 2*sysPeriodAliases+sysGrace {
			st = sysStWarn
		}
		comp.factS("Cache alias email (mails.json)", "aggiornata "+sysDur(age)+" fa", st)
	} else {
		comp.factS("Cache alias email (mails.json)", "assente nella cartella di lavoro", sysStWarn)
	}
}

func sysDocumentsExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	n := c.count("documents", "SELECT COUNT(*) FROM documents", nil)
	comp.fact("Documenti", sysNum(n))
	if last := c.maxTime("documents.created", "SELECT MAX(created) FROM documents", nil); !last.IsZero() {
		comp.fact("Ultimo documento arrivato", sysAgo(c.now, last))
	}
}

func sysSnapshotExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	s3 := c.app.Settings().S3
	if !s3.Enabled {
		comp.factS("Storage S3 di PocketBase", "spento: lo snapshot non ha dove andare", sysStWarn)
		comp.raise(sysStWarn, "Lo storage S3 di PocketBase è spento: gli snapshot del registro non si salvano.")
		return
	}
	comp.fact("Storage S3 di PocketBase", "acceso")
}

func sysFortnightlyExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	if last := c.maxTime("leaderboard_notify_state.fortnightly_sent", "SELECT MAX(fortnightly_sent) FROM leaderboard_notify_state", nil); !last.IsZero() {
		comp.fact("Ultimo messaggio mandato", sysAgo(c.now, last))
	}
}

func sysBirthdayExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	v, _, ok := c.config("birthday_notify_last_day")
	if !ok || v == "" {
		comp.fact("Ultimo giorno fatto", "mai")
		return
	}
	comp.fact("Ultimo giorno fatto", v)
	if comp.Status == sysStOff || comp.Status == sysStError {
		return
	}
	// il giorno di ieri, a Roma, deve essere fatto a qualunque ora
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		return
	}
	yesterday := c.now.In(rome).AddDate(0, 0, -1).Format("2006-01-02")
	if v < yesterday {
		comp.raise(sysStWarn, "L'ultimo giorno fatto è "+v+", prima di ieri: il cron delle 9 non ha completato.")
	}
}

// sysWrapExtra: il wrap piu' recente con la sua finestra e lo stato della
// notifica.
func sysWrapExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	if _, err := c.app.FindCollectionByNameOrId(wrap.Table); err != nil {
		comp.fact("Wrap", "tabella wraps assente")
		return
	}
	recs, err := c.app.FindRecordsByFilter(wrap.Table, "", "-year,-start", 1, 0)
	if err != nil {
		c.problem("wraps: " + err.Error())
		return
	}
	if len(recs) == 0 {
		comp.fact("Wrap", "nessuno")
		return
	}
	r := recs[0]
	comp.fact("Wrap più recente", fmt.Sprintf("%d, %s", r.GetInt(wrap.FieldYear), r.GetString(wrap.FieldTitle)))
	start, end := r.GetDateTime(wrap.FieldStart), r.GetDateTime(wrap.FieldEnd)
	switch {
	case start.IsZero() || end.IsZero():
		comp.fact("Finestra", "senza date: lo vedono solo i preview_users")
	default:
		comp.fact("Finestra", sysDtString(start.Time())+" → "+sysDtString(end.Time()))
	}
	if n := r.GetDateTime(wrap.FieldNotified); n.IsZero() {
		comp.fact("Notifica", "non ancora partita")
	} else {
		comp.fact("Notifica", "partita "+sysAgo(c.now, n.Time()))
	}
	if comp.Status != sysStOff && wrap.InWindow(r, c.now) && r.GetDateTime(wrap.FieldNotified).IsZero() &&
		c.now.Sub(start.Time()) > 10*time.Minute {
		comp.raise(sysStWarn, "La finestra è aperta da più di dieci minuti e la notifica non è partita.")
	}
}

func sysPodcastExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	n := c.count("podcast_episodes", "SELECT COUNT(*) FROM podcast_episodes", nil)
	comp.fact("Episodi", sysNum(n))
	if last := c.maxTime("podcast_episodes.created", "SELECT MAX(created) FROM podcast_episodes", nil); !last.IsZero() {
		comp.fact("Ultimo episodio arrivato", sysAgo(c.now, last))
	}
}

func sysQuidExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	if v, updated, ok := c.config("quid_last_issue_number"); ok {
		comp.fact("Ultimo numero visto", v+" (aggiornato "+sysAgo(c.now, updated)+")")
	}
	v, _, _ := c.config("notify_quid_new")
	comp.fact("Push nuovo numero (notify_quid_new)", sysOnOff(v == "true"))
	if last := c.maxTime("quid_articles.created", "SELECT MAX(created) FROM quid_articles", nil); !last.IsZero() {
		comp.fact("Ultimo articolo arrivato", sysAgo(c.now, last))
	}
}

func sysTolgeeExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	langs, _, _ := c.config("languages")
	comp.fact("Lingue (configs languages)", sysValueOr(langs, "nessuna"))
	url, _, _ := c.config("i18n_flat_url")
	comp.fact("URL traduzioni (configs i18n_flat_url)", sysHostOf(url))
	if url == "" {
		comp.raise(sysStWarn, "configs i18n_flat_url è vuota: le traduzioni lato server non si caricano.")
	}
}

func sysMemberChangesExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	v, updated, _ := c.config(memberchanges.BackfillConfigKey)
	if v == "true" {
		comp.fact("Backfill", "fatto ("+sysAgo(c.now, updated)+")")
		if comp.Status != sysStError {
			comp.Status, comp.Reason = sysStOK, "Fatto: configs "+memberchanges.BackfillConfigKey+" vale \"true\"."
		}
		return
	}
	comp.factS("Backfill", "non ancora riuscito", sysStWarn)
	if comp.Status == sysStError {
		return
	}
	comp.Status, comp.Reason = sysStWarn, "Non ancora riuscito: riprova a ogni avvio."
	if comp.LastWarn != nil {
		comp.Reason += " Ultimo avviso: " + comp.LastWarn.Message
		if comp.LastWarn.Error != "" {
			comp.Reason += " (" + comp.LastWarn.Error + ")"
		}
	}
}

func sysStampInkExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	pending := c.count("stamp senza colore", "SELECT COUNT(*) FROM stamp WHERE COALESCE(ink, '') = '' AND COALESCE(image, '') != ''", nil)
	comp.fact("Timbri con immagine e senza colore", sysNum(pending))
	if pending > 0 && comp.Status != sysStError && time.Since(sysProcessStart) > 15*time.Minute {
		comp.raise(sysStWarn, fmt.Sprintf("%d timbri con immagine sono ancora senza colore: il backfill all'avvio non riesce a stimarlo (immagine illeggibile o colore non riconosciuto). Si sistemano rigenerandoli dalla pagina Timbri.", pending))
	}
}

func sysStampEventExtra(c *sysChecker, comp *sysComponent, _ time.Duration) {
	// Ambigui oggi, non solo al momento della migrazione: timbri senza
	// evento la cui descrizione e` il nome di piu` eventi.
	ambiguous := c.count("timbri ambigui", `SELECT COUNT(*) FROM stamp s
		WHERE COALESCE(s.event, '') = ''
		  AND (SELECT COUNT(*) FROM events e WHERE e.name = s.description) >= 2`, nil)
	free := c.count("timbri liberi", "SELECT COUNT(*) FROM stamp WHERE COALESCE(event, '') = ''", nil)
	comp.fact("Timbri senza evento (liberi)", sysNum(free))
	comp.Facts = append(comp.Facts, sysFact{Label: "Senza evento ma con più eventi omonimi", Value: sysNum(ambiguous), Href: "#/timbri"})
	if comp.Status == sysStError {
		return
	}
	if ambiguous > 0 {
		comp.Status = sysStWarn
		comp.Reason = fmt.Sprintf("%d timbri senza evento hanno il nome di più eventi: vanno collegati a mano dalla pagina Timbri.", ambiguous)
		return
	}
	if ambiguous == 0 {
		comp.Status, comp.Reason = sysStOK, "Nessun timbro ambiguo da collegare."
	}
}

// ---------------------------------------------------------------------

func sysNum(n int64) string {
	if n < 0 {
		return "n/d"
	}
	s := fmt.Sprintf("%d", n)
	// separatore delle migliaia all'italiana
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func sysValueOr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
