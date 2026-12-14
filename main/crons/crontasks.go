package crons

import (
	"context"
	"time"

	"mensadb/importers"
	"mensadb/main/api/cs/exapp"
	"mensadb/main/cmd/searchcmd"
	"mensadb/main/crons/birthdaynotify"
	"mensadb/main/crons/eventslobackfill"
	"mensadb/main/crons/quidnotify"
	"mensadb/main/crons/searchrec"
	"mensadb/main/crons/wrapnotify"
	"mensadb/tolgee"
	"mensadb/tools/dbtools"
	"mensadb/tools/env"
	"mensadb/tools/leaderboard"
	"mensadb/tools/leaderboardnotify"
	"mensadb/tools/localofficesync"
	"mensadb/tools/medals"
	"mensadb/tools/memberchanges"
	"mensadb/tools/officestats"
	"mensadb/tools/podcastsync"
	"mensadb/tools/quidsync"
	"mensadb/tools/regionmedals"
	"mensadb/tools/rollover"
	"mensadb/tools/season"

	"github.com/pocketbase/pocketbase/core"
)

func CronTasks(app core.App) {
	app.Cron().MustAdd("Update remote addons", "1 3 * * *", func() {
		dbtools.RemoteUpdateAddons(app)
	})

	app.Cron().MustAdd("Update states managers powers", "1 3 * * *", func() {
		importers.GetFullMailList()
		dbtools.RefreshUserStatesManagersPowers(app)
		app.Logger().Info("[CRON] Updated the powers of all the users based on the segretari list")

		// Calcola il potere "super" dagli alias del consiglio
		// (consigliere, comunicazione, tesoriere, segretario, sviluppo).
		// Solo destinazioni univoche, fail-safe se l'alias e` shared.
		dbtools.RefreshUserSuperPowers(app)
		app.Logger().Info("[CRON] Updated super powers from board aliases")

		// Subito dopo: scrappa /gruppi-locali-referenti/ per linkare/slincare
		// segretari, co-segretari e assistenti al test ai rispettivi
		// local_offices. Stesso identity key (cloud32 uid) dei members_registry.
		localofficesync.Run(app)
	})

	// Export dati verso le app esterne: chiude le richieste di consenso scadute
	// che nessuno ha piu` letto e toglie quelle concluse da piu' di 30 giorni.
	// La scadenza vera e` pigra (si applica a ogni lettura), questa tiene
	// ordinata la tabella.
	app.Cron().MustAdd("Cleanup export requests", "*/10 * * * *", func() {
		expired, deleted, err := exapp.CleanupExportRequests(app)
		if err != nil {
			app.Logger().Error("[CRON] cleanup export requests", "err", err)
			return
		}
		if expired > 0 || deleted > 0 {
			app.Logger().Info("[CRON] cleanup export requests", "expired", expired, "deleted", deleted)
		}
	})

	app.Cron().MustAdd("Reload Tolgee Translations", "1 3 * * *", func() {
		tolgee.Load(env.GetTolgeeKey(), app)
	})

	app.Cron().MustAdd("Update documents data", "0 6-20 * * *", func() {
		dbtools.RemoteRetrieveDocumentsFromArea32(app)
	})

	app.Cron().MustAdd("Update registry data", "30 0,3,6,9,12,15,18,21 * * *", func() {
		importers.GetFullMailList()
		dbtools.RemoteRetrieveMembersFromArea32(app)
	})

	app.Cron().MustAdd("Force zitadel sync", "0 3 * * *", func() {
		dbtools.UpdateZitadel(app)
	})

	app.Cron().MustAdd("CheckUserStripeAccount", "0 */6 * * *", func() {
		dbtools.CheckUserStripeAccount(app)
	})

	app.Cron().MustAdd("Retry missing documents resume", "0 3 1 * *", func() {
		dbtools.RetryMissingDocumentsResume(app)
	})

	app.Cron().MustAdd("Snapshot Members Registry", "0 0 * * *", func() {
		dbtools.SnapshotArea32Members(app)
	})
	app.Cron().MustAdd("Give all stamps to Sipio", "0 0 * * *", func() {
		records, err := app.FindAllRecords("stamp_users")
		if err != nil {
			return
		}
		for _, record := range records {
			if record.GetString("user") == "5366" {
				if err := app.Delete(record); err != nil {
					app.Logger().Error("delete record failed", "collection", record.Collection().Name, "id", record.Id, "err", err)
				}
			}
		}

		records2, err := app.FindAllRecords("stamp")
		if err != nil {
			return
		}

		for _, record := range records2 {
			collection, err := app.FindCollectionByNameOrId("stamp_users")
			if err != nil || collection == nil {
				app.Logger().Error("find collection stamp_users failed", "err", err)
				continue
			}
			newRecord := core.NewRecord(collection)
			newRecord.Set("user", "5366")
			newRecord.Set("stamp", record.Id)
			if err := app.Save(newRecord); err != nil {
				app.Logger().Error("save record failed", "collection", newRecord.Collection().Name, "stamp", record.Id, "err", err)
			}
		}
	})

	// Dopo ogni ricalcolo (cron o opt-out) prima le medaglie di regione
	// (tools/regionmedals) e le statistiche delle sedi, poi le notifiche: quelle di soglia, "sei entrato
	// nei primi dieci" e simili, e quelle dei metalli appena sbloccati, vedi
	// tools/leaderboardnotify. Un errore delle medaglie finisce nel log e
	// non ferma niente, il ricalcolo delle classifiche e' gia' fatto.
	leaderboard.AfterRefresh = func(app core.App) {
		unlocks, err := regionmedals.RefreshUnlocks(app)
		if err != nil {
			app.Logger().Error("[regionmedals] ricalcolo dopo le classifiche", "err", err)
		}
		// Le statistiche dei gruppi locali (tools/officestats), stesso giro:
		// un errore finisce nel log e non ferma le notifiche.
		if err := officestats.Refresh(app); err != nil {
			app.Logger().Error("[officestats] ricalcolo dopo le classifiche", "err", err)
		}
		leaderboardnotify.Thresholds(app)
		for _, u := range unlocks {
			leaderboardnotify.RegionMedalUnlocked(app, u.LocalOffice, u.RegionKey, u.Medal, u.Tier)
		}
	}

	// Gli avanzamenti del medagliere (medaglia nuova, metallo piu' alto)
	// diventano push in tools/leaderboardnotify, con il suo interruttore.
	medals.AfterRefresh = func(app core.App, changes []medals.Change) {
		leaderboardnotify.MedalsChanged(app, changes)
	}

	// Il medagliere (view_medals) e le tre classifiche (soci, regioni,
	// segretari) sono tabelle riempite qui, non viste: vedi tools/medals e
	// tools/leaderboard. Contano la stagione in corso (dal 1 ottobre, vedi
	// tools/season). Prima di tutto il controllo del cambio di stagione: se
	// e' cambiata, si archivia quella chiusa (albo d'oro, annata delle
	// medaglie, Podio delle regioni, tools/rollover) e si avvisano le regioni
	// del Podio. Poi i contatori delle medaglie, perche' la classifica soci li
	// legge; se il loro ricalcolo fallisce si va avanti con i contatori di
	// prima. Un quarto d'ora di ritardo non si vede e il calcolo pesante gira
	// una volta, non a ogni apertura dell'app.
	app.Cron().MustAdd("Leaderboard refresh", "*/15 * * * *", func() {
		unlocks, err := rollover.Run(app, time.Now())
		if err != nil {
			app.Logger().Error("[CRON] season rollover", "err", err)
		}
		for _, u := range unlocks {
			leaderboardnotify.RegionMedalUnlocked(app, u.LocalOffice, u.RegionKey, u.Medal, u.Tier)
		}
		if err := medals.Refresh(app); err != nil {
			app.Logger().Error("[CRON] medals refresh", "err", err)
		}
		if err := leaderboard.Refresh(app); err != nil {
			app.Logger().Error("[CRON] leaderboard refresh", "err", err)
		}
	})
	// Fine giornata: posizione e punti di oggi nello storico, da cui il
	// ricalcolo successivo prende previous_position per le frecce. Il cron
	// gira ogni ora e agisce solo nell'ultima ora del giorno di Roma, qualunque
	// sia il fuso del server: lo snapshot del 30 settembre e' quello finale
	// della stagione e deve essere preso prima che cominci la nuova.
	app.Cron().MustAdd("Leaderboard snapshot", "55 * * * *", func() {
		if !season.LastHour(time.Now()) {
			return
		}
		if err := leaderboard.Snapshot(app); err != nil {
			app.Logger().Error("[CRON] leaderboard snapshot", "err", err)
		}
	})

	// Il messaggio quindicinale della classifica: ogni sera alle 18 tocca
	// ai soci con il giorno di iscrizione congruo a oggi modulo 15, posizione
	// e punti di oggi contro quelli di quindici giorni fa.
	app.Cron().MustAdd("Leaderboard fortnightly notify", "0 18 * * *", func() {
		if _, err := leaderboardnotify.Fortnightly(app, time.Now()); err != nil {
			app.Logger().Error("[CRON] leaderboard fortnightly notify", "err", err)
		}
	})

	// Gli auguri ai soci che compiono gli anni oggi, la mattina alle 9 (il
	// giorno lo decide il fuso di Roma). Spento finche` la config
	// notify_birthdays non vale "true".
	app.Cron().MustAdd("Birthday wishes notify", "0 9 * * *", func() {
		if _, err := birthdaynotify.Run(app, time.Now()); err != nil {
			app.Logger().Error("[CRON] birthday wishes notify", "err", err)
		}
	})

	// La notifica "il tuo wrap e` pronto": ogni minuto, cosi` parte appena
	// si apre la finestra del wrap (o appena si accende l'interruttore), una
	// volta sola per wrap (wraps.notified). Spenta finche` la config
	// notify_wrap non vale "true".
	app.Cron().MustAdd("Wrap available notify", "* * * * *", func() {
		if _, err := wrapnotify.Run(app, time.Now()); err != nil {
			app.Logger().Error("[CRON] wrap notify", "err", err)
		}
	})

	app.Cron().MustAdd("Search index reconciliation", "0 4 * * *", func() {
		searchrec.Run(app)
	})

	// Controlla quid.mensa.it ogni sera alle 18: se e` uscito un nuovo numero
	// (categoria WP `quid-N-...` con almeno un post) manda push a tutti.
	app.Cron().MustAdd("Quid new issue notify", "0 18 * * *", func() {
		quidnotify.Run(app)
	})

	// Sync giornaliero dei podcast (yt-dlp): scarica audio dei nuovi episodi
	// per ogni serie registrata. Lo svegliamo alle 5 di notte cosi` non
	// concorre con i sync di mattina (documenti, registry).
	app.Cron().MustAdd("Podcast sync", "0 5 * * *", func() {
		perPodcast, err := podcastsync.SyncAll(app)
		if err != nil {
			app.Logger().Error("[CRON] Podcast sync fallito", "err", err)
			return
		}
		added := 0
		for _, n := range perPodcast {
			added += n
		}
		app.Logger().Info("[CRON] Podcast sync ok", "podcasts", len(perPodcast), "new_episodes", added)
	})

	// Manual-only: il backfill dei movimenti del registro dagli snapshot S3
	// (tools/memberchanges). Gira gia' da solo all'avvio del server finche'
	// non e' riuscito una volta; per rifarlo da zero si cancellano le righe di
	// members_registry_changes e la config local_group_changes_backfilled.
	app.Cron().MustAdd("Member changes backfill (manual)", "0 0 31 2 *", func() {
		if err := memberchanges.Backfill(app); err != nil {
			app.Logger().Error("[CRON] member changes backfill", "err", err)
		}
	})

	// Manual-only: assegna local_office agli eventi storici basandosi
	// sull'owner. Lanciabile dal pannello PB con il bottone Run.
	app.Cron().MustAdd("Events local_office backfill (manual)", "0 0 31 2 *", func() {
		eventslobackfill.Run(app)
	})

	// Manual-only: schedule "Feb 31" never fires automatically. Trigger via la
	// PocketBase admin panel "Run" button al primo deploy e in disaster recovery.
	// Backfilla TUTTE le sorgenti dell'indice di ricerca:
	//   - collezioni PB (events/sigs/deals/documents/members/org_*)
	//   - articoli Quid (sync da WordPress, popola quid_articles -> hook -> Bleve)
	app.Cron().MustAdd("Search index backfill (manual)", "0 0 31 2 *", func() {
		app.Logger().Info("[CRON] Search index backfill started")
		if err := searchcmd.Run(context.Background(), app, searchcmd.DefaultCollections, false); err != nil {
			app.Logger().Error("[CRON] Search index backfill failed", "err", err)
			return
		}
		app.Logger().Info("[CRON] Quid full sync started")
		perIssue, err := quidsync.SyncAllIssues(app)
		if err != nil {
			app.Logger().Error("[CRON] Quid full sync failed", "err", err)
		} else {
			total := 0
			for _, n := range perIssue {
				total += n
			}
			app.Logger().Info("[CRON] Quid full sync completed", "issues", len(perIssue), "articles", total)
		}
		app.Logger().Info("[CRON] Podcast full sync started")
		perPodcast, err := podcastsync.SyncAll(app)
		if err != nil {
			app.Logger().Error("[CRON] Podcast full sync failed", "err", err)
		} else {
			added := 0
			for _, n := range perPodcast {
				added += n
			}
			app.Logger().Info("[CRON] Podcast full sync completed",
				"podcasts", len(perPodcast), "new_episodes", added)
		}
		app.Logger().Info("[CRON] Search index backfill completed")
	})
}
