package adminui

// Registro delle chiavi della collection `configs` lette dal backend, per la
// pagina Configurazione della dashboard.
//
// Chi aggiunge una chiave nel codice (GetInternalConfig, SetInternalConfig o
// un accesso diretto a configs) la deve aggiungere anche qui:
// TestConfigRegistryCoversCode scansiona i sorgenti e fallisce se ne trova
// una non registrata, o se qui ne resta una che il codice non usa piu`.
//
// Il registro descrive soltanto: il significato delle chiavi lo decide il
// codice che le legge. Le booleane sono tutte confrontate con == "true"
// (minuscolo, senza spazi): qualunque altro valore, chiave assente compresa,
// vale spento.

type configKind string

const (
	// configKindBool: "true" acceso, qualunque altra cosa spento.
	configKindBool configKind = "bool"
	// configKindInt: intero non negativo, scritto in base 10.
	configKindInt configKind = "int"
	// configKindDate: giorno AAAA-MM-GG.
	configKindDate configKind = "date"
	// configKindString: testo su una riga, senza spazi ai lati.
	configKindString configKind = "string"
	// configKindList: valori separati da virgola, senza spazi.
	configKindList configKind = "list"
	// configKindURL: indirizzo http(s).
	configKindURL configKind = "url"
	// configKindText: testo libero, anche su piu` righe.
	configKindText configKind = "text"
)

type configGroup struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type configKey struct {
	Key         string     `json:"key"`
	Label       string     `json:"label"`
	Description string     `json:"description"`
	Kind        configKind `json:"kind"`
	Group       string     `json:"group"`
	// DefaultNote dice cosa succede quando la chiave manca nel DB.
	DefaultNote string `json:"default_note"`
	// Internal: stato che il codice scrive da solo (cursori, date
	// dell'ultimo giro). Si puo` modificare, ma di solito non serve.
	Internal bool `json:"internal,omitempty"`
	// Messaggi di conferma, mostrati prima di salvare. Per le booleane
	// ConfirmOn/ConfirmOff valgono solo nel verso indicato; Confirm vale
	// sempre (per le non booleane).
	ConfirmOn  string `json:"confirm_on,omitempty"`
	ConfirmOff string `json:"confirm_off,omitempty"`
	Confirm    string `json:"confirm,omitempty"`
	// Usages sono i file che leggono o scrivono la chiave.
	Usages []string `json:"usages"`
}

var configGroups = []configGroup{
	{ID: "notifiche", Label: "Notifiche push", Description: "Interruttori delle push automatiche. Spente finché non valgono \"true\"."},
	{ID: "classifiche", Label: "Classifiche e medaglie", Description: "Visibilità delle classifiche e relative notifiche."},
	{ID: "messaggi", Label: "Messaggio urgente", Description: "Comunicazione manuale a tutti gli utenti dell'app."},
	{ID: "traduzioni", Label: "Traduzioni", Description: "Lingue e testi Tolgee usati dalle push. Lette all'avvio e ogni notte alle 3:01."},
	{ID: "stato", Label: "Stato interno", Description: "Valori scritti dai job automatici. Cambiarli a mano fa ripetere o saltare dei lavori."},
}

var configRegistry = []configKey{
	// --- notifiche ---------------------------------------------------
	{
		Key:         "notify_events_new",
		Label:       "Nuovi eventi",
		Description: "Alla creazione di un evento: push ai soci (a tutti se nazionale, a chi segue la zona se locale) e, per gli eventi non spot, timbro automatico con mail al creatore. Da spenta salta tutto, anche il timbro.",
		Kind:        configKindBool,
		Group:       "notifiche",
		DefaultNote: "Assente = spenta: niente push e niente timbro automatico.",
		ConfirmOff:  "Spegnendola i nuovi eventi non mandano la push e non ricevono più il timbro automatico (né la mail al creatore): i timbri andranno creati a mano dalla pagina Timbri.",
		Usages:      []string{"main/hooks/events_notify_users.go"},
	},
	{
		Key:         "notify_events_update",
		Label:       "Eventi modificati",
		Description: "Push ai soci quando un evento esistente viene modificato.",
		Kind:        configKindBool,
		Group:       "notifiche",
		DefaultNote: "Assente = spenta.",
		Usages:      []string{"main/hooks/events_notify_users.go"},
	},
	{
		Key:         "notify_deals_new",
		Label:       "Nuove convenzioni",
		Description: "Push a tutti gli utenti quando viene creata una convenzione.",
		Kind:        configKindBool,
		Group:       "notifiche",
		DefaultNote: "Assente = spenta.",
		Usages:      []string{"main/hooks/deals_notify_users.go"},
	},
	{
		Key:         "notify_deals_update",
		Label:       "Convenzioni modificate",
		Description: "Push a tutti gli utenti quando una convenzione viene modificata.",
		Kind:        configKindBool,
		Group:       "notifiche",
		DefaultNote: "Assente = spenta.",
		Usages:      []string{"main/hooks/deals_notify_users.go"},
	},
	{
		Key:         "notify_documents_new",
		Label:       "Nuovi documenti",
		Description: "Push a tutti gli utenti quando il sync da Area32 (ogni ora, 6-20) salva documenti nuovi.",
		Kind:        configKindBool,
		Group:       "notifiche",
		DefaultNote: "Assente = spenta: i documenti si salvano comunque.",
		Usages:      []string{"tools/dbtools/remote_retrieve_documents_from_area32.go"},
	},
	{
		Key:         "notify_podcast_new",
		Label:       "Nuove puntate podcast",
		Description: "Push a tutti gli utenti quando il sync YouTube trova puntate nuove (mai al primo import di un podcast).",
		Kind:        configKindBool,
		Group:       "notifiche",
		DefaultNote: "Assente = spenta: le puntate si importano comunque.",
		Usages:      []string{"tools/podcastsync/sync.go"},
	},
	{
		Key:         "notify_quid_new",
		Label:       "Nuovo numero di QUID",
		Description: "Push a tutti gli utenti quando esce un nuovo numero su quid.mensa.it. Da spenta il contatore avanza lo stesso: riaccenderla non manda push arretrate.",
		Kind:        configKindBool,
		Group:       "notifiche",
		DefaultNote: "Assente = spenta.",
		Usages:      []string{"main/crons/quidnotify/run.go"},
	},
	{
		Key:         "notify_birthdays",
		Label:       "Auguri di compleanno",
		Description: "Push di auguri ai soci attivi che compiono gli anni oggi (con l'app installata e notify_general non spento).",
		Kind:        configKindBool,
		Group:       "notifiche",
		DefaultNote: "Assente = spenta.",
		ConfirmOn:   "Accendila solo dopo aver caricato su Tolgee le chiavi push_notification.birthday: altrimenti i soci ricevono il nome della chiave al posto del testo.",
		Usages:      []string{"main/crons/birthdaynotify/run.go"},
	},
	{
		Key:         "notify_wrap",
		Label:       "Notifica del wrap",
		Description: "Notifica \"il tuo wrap è pronto\" ai soci attivi con l'account nell'app (notify_general non spento), una volta sola per wrap, appena si apre la sua finestra. Se è spenta all'inizio della finestra e la si accende dopo, parte allora.",
		Kind:        configKindBool,
		Group:       "notifiche",
		DefaultNote: "Assente = spenta.",
		ConfirmOn:   "Accendila solo dopo aver caricato su Tolgee le chiavi push_notification.wrap.title e push_notification.wrap.body: la notifica parte subito per ogni wrap con la finestra aperta, a tutti i soci, e non si ripete.",
		Usages:      []string{"main/crons/wrapnotify/run.go"},
	},

	// --- classifiche -------------------------------------------------
	{
		Key:         "leaderboard_members_enabled",
		Label:       "Classifica soci",
		Description: "Accende la classifica soci. Da spenta non partono le sue notifiche di soglia né il quindicinale. La collection configs è pubblica: l'app la legge per mostrare la classifica.",
		Kind:        configKindBool,
		Group:       "classifiche",
		DefaultNote: "Assente = spenta.",
		ConfirmOn:   "La classifica soci diventa visibile nell'app.",
		ConfirmOff:  "La classifica soci sparisce dall'app e le sue notifiche si fermano.",
		Usages:      []string{"tools/leaderboardnotify/leaderboardnotify.go", "tools/leaderboardnotify/thresholds.go", "tools/leaderboardnotify/fortnightly.go"},
	},
	{
		Key:         "leaderboard_regions_enabled",
		Label:       "Classifica regioni",
		Description: "Accende la classifica delle regioni. Da spenta non partono le notifiche di soglia ai segretari né quelle delle medaglie di regione. Letta anche dall'app.",
		Kind:        configKindBool,
		Group:       "classifiche",
		DefaultNote: "Assente = spenta.",
		ConfirmOn:   "La classifica regioni diventa visibile nell'app.",
		ConfirmOff:  "La classifica regioni sparisce dall'app e le sue notifiche si fermano.",
		Usages:      []string{"tools/leaderboardnotify/leaderboardnotify.go", "tools/leaderboardnotify/thresholds.go", "tools/leaderboardnotify/regionmedal.go"},
	},
	{
		Key:         "leaderboard_notify_thresholds_enabled",
		Label:       "Notifiche di soglia",
		Description: "Push a chi entra nei primi 10, nei primi 3 o in testa (soci), e ai segretari delle regioni che entrano nei primi 10 o 3. Serve accesa anche la classifica corrispondente. Da spenta lo stato si aggiorna: riaccenderla non manda arretrati.",
		Kind:        configKindBool,
		Group:       "classifiche",
		DefaultNote: "Assente = spenta.",
		Usages:      []string{"tools/leaderboardnotify/leaderboardnotify.go", "tools/leaderboardnotify/thresholds.go"},
	},
	{
		Key:         "leaderboard_notify_fortnightly_enabled",
		Label:       "Riepilogo quindicinale",
		Description: "Ogni 15 giorni (dal giorno di iscrizione) ogni socio riceve posizione e punti rispetto a 15 giorni prima. Serve accesa anche la classifica soci.",
		Kind:        configKindBool,
		Group:       "classifiche",
		DefaultNote: "Assente = spenta.",
		Usages:      []string{"tools/leaderboardnotify/leaderboardnotify.go", "tools/leaderboardnotify/fortnightly.go"},
	},
	{
		Key:         "leaderboard_notify_region_medals_enabled",
		Label:       "Medaglie di regione",
		Description: "Push a tutti i soci attivi di una regione quando la regione prende un metallo nuovo. Serve accesa anche la classifica regioni.",
		Kind:        configKindBool,
		Group:       "classifiche",
		DefaultNote: "Assente = spenta.",
		Usages:      []string{"tools/leaderboardnotify/leaderboardnotify.go", "tools/leaderboardnotify/regionmedal.go"},
	},
	{
		Key:         "medals_notify_enabled",
		Label:       "Medaglie personali",
		Description: "Push al socio quando prende una medaglia o sale di livello. Indipendente dalle classifiche. Da spenta lo stato si aggiorna lo stesso.",
		Kind:        configKindBool,
		Group:       "classifiche",
		DefaultNote: "Assente = spenta.",
		Usages:      []string{"tools/leaderboardnotify/leaderboardnotify.go", "tools/leaderboardnotify/medals.go"},
	},

	// --- messaggi ----------------------------------------------------
	{
		Key:         "developer_message",
		Label:       "Messaggio urgente",
		Description: "Ogni volta che riceve un testo nuovo (non vuoto) parte subito una push \"Messaggio urgente\" a TUTTI gli utenti, con il testo intero nella notifica salvata. Svuotarlo non manda niente.",
		Kind:        configKindText,
		Group:       "messaggi",
		DefaultNote: "Assente o vuoto = nessun messaggio.",
		Confirm:     "Salvando un testo nuovo parte SUBITO una push a TUTTI gli utenti dell'app. Non si annulla.",
		Usages:      []string{"main/hooks/developer_message.go", "main/hooks/init.go"},
	},

	// --- traduzioni --------------------------------------------------
	{
		Key:         "languages",
		Label:       "Lingue",
		Description: "Codici delle lingue da scaricare da Tolgee, separati da virgola (es. it,en). Applicate al prossimo caricamento delle traduzioni.",
		Kind:        configKindList,
		Group:       "traduzioni",
		DefaultNote: "Assente = nessuna lingua: le push mostrano i nomi delle chiavi invece dei testi.",
		Confirm:     "Cambia le lingue scaricate da Tolgee al prossimo caricamento (riavvio o 3:01). Una lista sbagliata lascia le push senza testi.",
		Usages:      []string{"tolgee/init.go"},
	},
	{
		Key:         "base_language",
		Label:       "Lingua di riserva",
		Description: "Lingua usata quando quella dell'utente manca. Deve essere una di quelle in Lingue.",
		Kind:        configKindString,
		Group:       "traduzioni",
		DefaultNote: "Assente = inglese (en).",
		Confirm:     "Cambia la lingua di riserva delle push al prossimo caricamento delle traduzioni.",
		Usages:      []string{"tolgee/init.go"},
	},
	{
		Key:         "i18n_flat_url",
		Label:       "URL delle traduzioni",
		Description: "Indirizzo del JSON piatto di una lingua; {locale} viene sostituito dal codice della lingua.",
		Kind:        configKindURL,
		Group:       "traduzioni",
		DefaultNote: "Assente = nessuna traduzione scaricata.",
		Confirm:     "Un indirizzo sbagliato lascia le push senza testi dal prossimo caricamento delle traduzioni.",
		Usages:      []string{"tolgee/init.go"},
	},

	// --- stato interno -----------------------------------------------
	{
		Key:         "leaderboard_season",
		Label:       "Ultima stagione archiviata",
		Description: "Anno di inizio dell'ultima stagione di cui il cron (ogni 15 minuti) ha già fatto i ricalcoli (2026 = 2026/27). Se è indietro rispetto alla stagione in corso, il cron archivia le stagioni mancanti.",
		Kind:        configKindInt,
		Group:       "stato",
		Internal:    true,
		DefaultNote: "Assente = al prossimo giro si archivia la stagione precedente a quella in corso.",
		Confirm:     "Un valore più basso fa riarchiviare le stagioni (albo d'oro, medaglie, Podio) e può rimandare le notifiche del Podio alle regioni. Cambialo solo se sai cosa stai facendo.",
		Usages:      []string{"tools/rollover/rollover.go"},
	},
	{
		Key:         "quid_last_issue_number",
		Label:       "Ultimo numero di QUID",
		Description: "Ultimo numero di QUID già visto dal cron. Se ne esce uno più alto parte la push (se accesa).",
		Kind:        configKindInt,
		Group:       "stato",
		Internal:    true,
		DefaultNote: "Assente = al prossimo giro salva il numero corrente senza mandare push.",
		Confirm:     "Un numero più basso dell'ultimo uscito fa ripartire la push del numero corrente a tutti gli utenti.",
		Usages:      []string{"main/crons/quidnotify/run.go"},
	},
	{
		Key:         "birthday_notify_last_day",
		Label:       "Ultimo giorno di auguri",
		Description: "Ultimo giorno (ora di Roma) in cui sono già partiti gli auguri: evita doppioni dopo un riavvio.",
		Kind:        configKindDate,
		Group:       "stato",
		Internal:    true,
		DefaultNote: "Assente = gli auguri di oggi partono al prossimo giro.",
		Confirm:     "Se metti un giorno diverso da oggi e gli auguri di oggi sono già partiti, al prossimo giro ripartono.",
		Usages:      []string{"main/crons/birthdaynotify/run.go"},
	},
	{
		Key:         "local_group_changes_backfilled",
		Label:       "Backfill movimenti fatto",
		Description: "Segna come fatto il backfill una tantum dei movimenti del registro soci dagli snapshot S3. Da spento il backfill riparte al prossimo avvio del server.",
		Kind:        configKindBool,
		Group:       "stato",
		Internal:    true,
		DefaultNote: "Assente = il backfill gira al prossimo avvio.",
		ConfirmOff:  "Al prossimo avvio il backfill rilegge tutti gli snapshot S3 (lavoro lungo). Le righe già presenti non si duplicano, ma per rifarlo da zero vanno cancellate a mano quelle di members_registry_changes.",
		Usages:      []string{"tools/memberchanges/backfill.go"},
	},
}

// configFindKey ritorna la chiave registrata, o nil.
func configFindKey(key string) *configKey {
	for i := range configRegistry {
		if configRegistry[i].Key == key {
			return &configRegistry[i]
		}
	}
	return nil
}
