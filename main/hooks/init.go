package hooks

import (
	"mensadb/tools/stamps"
	"strings"

	"github.com/pocketbase/pocketbase/core"
)

func Load(app core.App) {

	app.OnRecordAfterUpdateSuccess("users").BindFunc(LogUserChart)
	app.OnRecordAfterCreateSuccess("addons").BindFunc(GeneratePublicPrivateKeys)
	app.OnRecordCreate("positions").BindFunc(PositionSetState)
	app.OnRecordCreate("ex_keys").BindFunc(OnKeyCreated)
	app.OnRecordAfterCreateSuccess("calendar_link").BindFunc(CalendarSetHash)

	// Auto-assegnazione local_office in base all'owner. Gira PRIMA del save
	// cosi` il campo viene committato insieme al resto della create.
	app.OnRecordCreate("events").BindFunc(EventsAssignLocalOffice)

	// Chiave di regione della sede (tools/regionkey), derivata da region.
	app.OnRecordCreate("local_offices").BindFunc(LocalOfficeSetRegionKey)
	app.OnRecordUpdate("local_offices").BindFunc(LocalOfficeSetRegionKey)

	// Notify users when an event is created
	app.OnRecordAfterCreateSuccess("events").BindFunc(EventsNotifyUsersAsync)
	app.OnRecordAfterUpdateSuccess("events").BindFunc(EventsUpdateNotifyUsersAsync)

	// Notify users when a deal is created or updated
	app.OnRecordAfterCreateSuccess("deals").BindFunc(DealsNotifyUsersAsync)
	app.OnRecordAfterUpdateSuccess("deals").BindFunc(DealsUpdateNotifyUsersAsync)

	app.OnRecordAfterUpdateSuccess("stamp").BindFunc(StampUpdateImageAsync)

	app.OnRecordAfterCreateSuccess("configs").BindFunc(DeveloperMessageCreateNotifyAsync)
	app.OnRecordAfterUpdateSuccess("configs").BindFunc(DeveloperMessageUpdateNotifyAsync)

	// search index — live updates
	app.OnRecordAfterCreateSuccess("events").BindFunc(indexEventAsync)
	app.OnRecordAfterUpdateSuccess("events").BindFunc(indexEventAsync)
	app.OnRecordAfterDeleteSuccess("events").BindFunc(unindexAsync)

	app.OnRecordAfterCreateSuccess("sigs").BindFunc(indexSigAsync)
	app.OnRecordAfterUpdateSuccess("sigs").BindFunc(indexSigAsync)
	app.OnRecordAfterDeleteSuccess("sigs").BindFunc(unindexAsync)

	app.OnRecordAfterCreateSuccess("deals").BindFunc(indexDealAsync)
	app.OnRecordAfterUpdateSuccess("deals").BindFunc(indexDealAsync)
	app.OnRecordAfterDeleteSuccess("deals").BindFunc(unindexAsync)

	app.OnRecordAfterCreateSuccess("documents").BindFunc(indexDocumentAsync)
	app.OnRecordAfterUpdateSuccess("documents").BindFunc(indexDocumentAsync)
	app.OnRecordAfterDeleteSuccess("documents").BindFunc(unindexAsync)

	// Soci indicizzati: members_registry (sync Area32), NON users.
	// users e` la collection di auth PocketBase e contiene anche record
	// "ombra" / non-soci. Inoltre l'hook su members_registry esclude i
	// record con is_active=false dall'indice.
	app.OnRecordAfterCreateSuccess("members_registry").BindFunc(indexMemberAsync)
	app.OnRecordAfterUpdateSuccess("members_registry").BindFunc(indexMemberAsync)
	app.OnRecordAfterDeleteSuccess("members_registry").BindFunc(unindexAsync)

	// Org chart: indicizza ogni membro come "org_role" e ogni gruppo come
	// "org_group" in Bleve.
	app.OnRecordAfterCreateSuccess("org_chart_members").BindFunc(indexOrgRoleAsync)
	app.OnRecordAfterUpdateSuccess("org_chart_members").BindFunc(indexOrgRoleAsync)
	app.OnRecordAfterDeleteSuccess("org_chart_members").BindFunc(unindexOrgRoleAsync)

	app.OnRecordAfterCreateSuccess("org_chart_groups").BindFunc(indexOrgGroupAsync)
	app.OnRecordAfterUpdateSuccess("org_chart_groups").BindFunc(indexOrgGroupAsync)
	app.OnRecordAfterDeleteSuccess("org_chart_groups").BindFunc(unindexAsync)

	// quid_articles: cache locale degli articoli WordPress sincronizzati dal
	// cron quidsync. Hook li riflette nell'indice Bleve.
	app.OnRecordAfterCreateSuccess("quid_articles").BindFunc(indexQuidArticleAsync)
	app.OnRecordAfterUpdateSuccess("quid_articles").BindFunc(indexQuidArticleAsync)
	app.OnRecordAfterDeleteSuccess("quid_articles").BindFunc(unindexAsync)

	// quid_issues: cache locale dei numeri Quid (categorie WP). Indicizzati
	// come risultato di search distinto dai singoli articoli.
	app.OnRecordAfterCreateSuccess("quid_issues").BindFunc(indexQuidIssueAsync)
	app.OnRecordAfterUpdateSuccess("quid_issues").BindFunc(indexQuidIssueAsync)
	app.OnRecordAfterDeleteSuccess("quid_issues").BindFunc(unindexAsync)

	// linktree links: solo le foglie (kind=link, active=true) vengono
	// effettivamente indicizzate; il filtro e` dentro indexLinktreeLinkAsync.
	app.OnRecordAfterCreateSuccess("local_offices_links").BindFunc(indexLinktreeLinkAsync)
	app.OnRecordAfterUpdateSuccess("local_offices_links").BindFunc(indexLinktreeLinkAsync)
	app.OnRecordAfterDeleteSuccess("local_offices_links").BindFunc(unindexAsync)

	// Gruppi locali e referenti: indicizzati come 3 tipi distinti
	// (local_office, local_office_admin, local_office_test_assistant).
	// Cercando il nome di un segretario/cosegretario/assistente trova la
	// riga di ruolo + l'ufficio di appartenenza nel titolo.
	app.OnRecordAfterCreateSuccess("local_offices").BindFunc(indexLocalOfficeAsync)
	app.OnRecordAfterUpdateSuccess("local_offices").BindFunc(indexLocalOfficeAsync)
	app.OnRecordAfterDeleteSuccess("local_offices").BindFunc(unindexAsync)

	// Opt-out dalla classifica: effetto immediato, poi ricalcolo.
	app.OnRecordAfterCreateSuccess("users_metadata").BindFunc(LeaderboardHiddenChanged)
	app.OnRecordAfterUpdateSuccess("users_metadata").BindFunc(LeaderboardHiddenChanged)

	app.OnRecordAfterCreateSuccess("local_offices_admins").BindFunc(indexLocalOfficeAdminAsync)
	app.OnRecordAfterUpdateSuccess("local_offices_admins").BindFunc(indexLocalOfficeAdminAsync)
	app.OnRecordAfterDeleteSuccess("local_offices_admins").BindFunc(unindexAsync)

	app.OnRecordAfterCreateSuccess("local_offices_test_assistants").BindFunc(indexLocalOfficeTestAssistantAsync)
	app.OnRecordAfterUpdateSuccess("local_offices_test_assistants").BindFunc(indexLocalOfficeTestAssistantAsync)
	app.OnRecordAfterDeleteSuccess("local_offices_test_assistants").BindFunc(unindexAsync)

	// podcasts: quando l'admin crea una serie, hook async popola metadata
	// + scarica tutti gli episodi via yt-dlp.
	app.OnRecordAfterCreateSuccess("podcasts").BindFunc(PodcastAfterCreateAsync)
	app.OnRecordAfterCreateSuccess("podcasts").BindFunc(indexPodcastAsync)
	app.OnRecordAfterUpdateSuccess("podcasts").BindFunc(indexPodcastAsync)
	app.OnRecordAfterDeleteSuccess("podcasts").BindFunc(unindexAsync)

	// podcast_episodes: scritti dal sync, indicizzati live. La trascrizione
	// arriva GRATIS da YouTube auto-subs (vedi tools/podcastsync.ParseVTT)
	// e viene salvata sincronicamente dentro a SyncEpisodes prima del
	// ritorno; il record podcast_episodes_transcript scatena poi
	// reindexParentEpisode per arricchire il body Bleve.
	app.OnRecordAfterCreateSuccess("podcast_episodes").BindFunc(indexPodcastEpisodeAsync)
	app.OnRecordAfterUpdateSuccess("podcast_episodes").BindFunc(indexPodcastEpisodeAsync)
	app.OnRecordAfterDeleteSuccess("podcast_episodes").BindFunc(unindexAsync)

	// podcast_episodes_transcript: quando viene salvato (VTT parser
	// inline o eventuale futuro path STT) re-indicizza l'episodio padre.
	app.OnRecordAfterCreateSuccess("podcast_episodes_transcript").BindFunc(reindexParentEpisode)
	app.OnRecordAfterUpdateSuccess("podcast_episodes_transcript").BindFunc(reindexParentEpisode)
}

// StampUpdateImageAsync rigenera l'immagine di un timbro quando nella
// descrizione compare il tag [UPDATE] (il tag viene tolto). Stessa logica del
// tasto "Rigenera immagine" della dashboard: vedi stamps.Regenerate.
func StampUpdateImageAsync(e *core.RecordEvent) error {
	record := e.Record

	if !strings.Contains(record.GetString("description"), "[UPDATE]") {
		return e.Next()
	}

	go func(e *core.RecordEvent) {
		defer recoverAsyncHook(e.App, "StampUpdateImageAsync")
		record.Set("description", strings.TrimSpace(strings.ReplaceAll(record.GetString("description"), "[UPDATE]", "")))
		if _, err := stamps.Regenerate(e.App, record, ""); err != nil {
			e.App.Logger().Error("rigenerazione timbro fallita", "id", record.Id, "err", err)
		}
	}(e)

	return e.Next()
}
