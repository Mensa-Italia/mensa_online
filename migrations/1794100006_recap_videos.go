package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// recap_videos: i video MP4 del recap di fine anno chiesti dalla pagina
// "Recap" della dashboard (main/adminui/recap_video.go). Un render dura
// minuti, e in produzione molti: il lavoro gira in sottofondo e il risultato
// sta qui, cosi` chi l'ha chiesto puo` chiudere la pagina e tornare a
// scaricarlo. Una riga per (soggetto, anno, musica): rigenerare riscrive la
// stessa riga, e il file nuovo prende il posto del vecchio.
//
//   - subject: il numero del socio, o "prova-<nome>" per un socio di prova
//     (recap.Fixture). Il trattino non puo` stare in un numero di socio, quindi
//     i due non si confondono; name e` il nome da mostrare nell'elenco;
//   - status: queued -> running -> ready | failed | cancelled. Il lavoratore
//     rimette queued le righe running che trova all'avvio (server morto a
//     meta` render) e quella che sta facendo quando il server si chiude;
//   - frames_done / frames_total: l'avanzamento, scritto ogni paio di
//     secondi, non a ogni fotogramma;
//   - video: il file, protetto, attraverso il filesystem di PocketBase (S3 in
//     produzione); size e` il suo peso, per non chiedere a S3 gli attributi di
//     ogni file quando si mostra l'elenco;
//   - recap: il JSON del recap congelato alla richiesta, nascosto. Salvarlo e`
//     piu` semplice che ricalcolarlo all'inizio del render: gli errori del
//     calcolo (socio inesistente, calcolo fallito) arrivano subito a chi
//     preme il pulsante invece che minuti dopo nella riga, e dopo un riavvio
//     il lavoro riparte dagli stessi dati senza dipendere da nient'altro.
//
// Nessuna regola API: solo superuser. La riga si vede anche fra le
// Collections della dashboard.
//
// Idempotente: se la collection c'e` gia` non si tocca.

const recapVideosTable = "recap_videos"

// recapVideoMaxSize e` il limite del file: un recap completo con la musica
// pesa circa 18 MB, il margine copre recap piu` lunghi e un crf diverso.
const recapVideoMaxSize = 100 << 20

func init() {
	m.Register(upRecapVideos, downRecapVideos)
}

func upRecapVideos(app core.App) error {
	if existing, _ := app.FindCollectionByNameOrId(recapVideosTable); existing != nil {
		return nil
	}
	c := core.NewBaseCollection(recapVideosTable)
	// Nessuna regola API: solo superuser.
	c.Fields.Add(
		&core.TextField{Name: "subject", Required: true, Max: 64},
		&core.TextField{Name: "name", Max: 200},
		&core.NumberField{Name: "year", Required: true, OnlyInt: true},
		&core.BoolField{Name: "music"},
		&core.SelectField{
			Name:      "status",
			Values:    []string{"queued", "running", "ready", "failed", "cancelled"},
			MaxSelect: 1,
			Required:  true,
		},
		&core.NumberField{Name: "frames_done", OnlyInt: true},
		&core.NumberField{Name: "frames_total", OnlyInt: true},
		&core.TextField{Name: "error", Max: 2000},
		&core.FileField{Name: "video", MaxSelect: 1, MaxSize: recapVideoMaxSize, MimeTypes: []string{"video/mp4"}, Protected: true},
		&core.NumberField{Name: "size", OnlyInt: true},
		// secondi di video e secondi impiegati dal render
		&core.NumberField{Name: "duration"},
		&core.NumberField{Name: "render_seconds"},
		&core.JSONField{Name: "recap", Hidden: true, MaxSize: 2 << 20},
		&core.DateField{Name: "requested_at"},
		&core.DateField{Name: "started_at"},
		&core.DateField{Name: "finished_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	c.AddIndex("idx_recap_videos_subject_year_music", true, "subject, year, music", "")
	// il lavoratore cerca il prossimo lavoro per stato e ordine di richiesta
	c.AddIndex("idx_recap_videos_status_requested", false, "status, requested_at", "")
	return app.Save(c)
}

func downRecapVideos(app core.App) error {
	if c, _ := app.FindCollectionByNameOrId(recapVideosTable); c != nil {
		return app.Delete(c)
	}
	return nil
}
