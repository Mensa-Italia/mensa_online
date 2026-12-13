package adminui

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mensadb/tools/recap"
	"mensadb/tools/recapvideo"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Video del recap: dalla pagina "Recap" il super amministratore genera come
// MP4 il recap di un socio (o di un socio di prova) e lo scarica. Il video lo
// fa tools/recapvideo, con Chromium e ffmpeg; qui ci sono il lavoratore e le
// route.
//
// Un render dura minuti (in produzione, con poca CPU, anche dieci) e non puo`
// dipendere dalla pagina aperta: la POST scrive il lavoro nella collection
// recap_videos (migrations/1794100006_recap_videos.go) e risponde subito, un
// lavoratore in sottofondo fa i render uno alla volta, nell'ordine di
// richiesta, e salva il file nella riga attraverso il filesystem di
// PocketBase (S3 in produzione). Chi l'ha chiesto puo` chiudere la pagina e
// tornare a scaricarlo quando vuole. Gira un solo render alla volta in tutto
// il server, perche` lo stesso server risponde all'app dei soci.
//
// Riavvio (un deploy): alla chiusura il render in corso si ferma e la sua
// riga torna in coda; all'avvio le righe rimaste "in corso" (server morto
// senza chiudersi) tornano in coda anche loro, e il lavoratore riprende tutto
// da capo nell'ordine di richiesta. Un render non si riprende a meta`: e`
// un'unica pipe da Chromium a ffmpeg.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		for _, fixture := range []bool{false, true} {
			base := "/recap/{id}/video"
			if fixture {
				base = "/recap-fixtures/{id}/video"
			}
			g.POST(base, recapVideoStart(fixture))
			g.GET(base, recapVideoSubjectStatus(fixture))
		}
		g.GET("/recap-videos", recapVideoList)
		g.DELETE("/recap-videos/{vid}", recapVideoCancel)
		// Il download e` una navigazione del browser (vedi recapVideoFile):
		// non porta l'header Authorization, quindi il controllo del
		// superuser lo fa la route, che accetta anche un file token.
		g.GET("/recap-videos/{vid}/file", recapVideoFile).Unbind(apis.DefaultRequireSuperuserAuthMiddlewareId)
	})
}

// recapVideosTable e` la collection dei video (migrations/1794100006).
const recapVideosTable = "recap_videos"

// Limiti del lavoratore.
const (
	// recapVideoMaxQueued sono i lavori che possono aspettare dietro a quello
	// in corso. Chi chiede un video non resta piu` sulla pagina, quindi la
	// coda puo` essere piu` lunga di prima; dieci render in produzione sono
	// comunque un'ora e piu` di CPU, e oltre vuol dire che qualcuno clicca a
	// raffica.
	recapVideoMaxQueued = 10
	// recapVideoProgressEvery e` ogni quanto si scrive l'avanzamento nella
	// riga: un fotogramma e` qualche decimo di secondo, e scriverlo ogni volta
	// farebbe migliaia di scritture a render su un database che serve anche
	// l'app dei soci.
	recapVideoProgressEvery = 2 * time.Second
	// recapVideoShutdownWait e` quanto si aspetta, alla chiusura del server,
	// che il render in corso si fermi e la riga torni in coda. Se non basta,
	// la riga resta "in corso" e la rimette in coda l'avvio successivo.
	recapVideoShutdownWait = 15 * time.Second
	// recapVideoRetry e` dopo quanto il lavoratore riprova se non riesce a
	// leggere la coda dal database.
	recapVideoRetry = 30 * time.Second
	// recapVideoListLimit e` quante righe mostra l'elenco "Video generati".
	recapVideoListLimit = 200
)

// Stati di un lavoro, gli stessi valori del campo status.
const (
	videoQueued    = "queued"
	videoRunning   = "running"
	videoReady     = "ready"
	videoFailed    = "failed"
	videoCancelled = "cancelled"
)

// recapVideoUnavailableMsg e` il messaggio per i server senza Chromium o
// ffmpeg: la pagina lo mostra cosi` com'e`.
const recapVideoUnavailableMsg = "Su questo server non si possono generare video"

// recapFixtureSubject precede il nome del socio di prova nel soggetto della
// riga: lo stesso prefisso della route della pagina (#/recap/prova-completo).
const recapFixtureSubject = "prova-"

var recapVideoIDRe = regexp.MustCompile(`^[a-z0-9]{1,30}$`)

// recapPlayerFS sono i file del lettore della pagina (ext/recap): il video li
// usa cosi` come sono, per disegnare lo stesso recap che si vede nella pagina.
func recapPlayerFS() fs.FS {
	sub, err := fs.Sub(extFS, "ext/recap")
	if err != nil {
		// solo se manca la directory embeddata: errore di build
		panic(err)
	}
	return sub
}

// renderFunc e` recapvideo.Render; i test la sostituiscono.
type renderFunc func(ctx context.Context, app core.App, r *recap.Recap, opts recapvideo.Options) (*recapvideo.Result, error)

// videoWorker fa i render in coda nella collection, uno alla volta. Lo stato
// vero e` nel database: in memoria c'e` solo quale riga e` in corso, per
// poterla annullare.
type videoWorker struct {
	render        renderFunc
	check         func() error // recapvideo.Check
	player        fs.FS
	maxQueued     int
	progressEvery time.Duration
	shutdownWait  time.Duration

	// progressWrites conta le scritture dell'avanzamento: i test controllano
	// che non siano una per fotogramma.
	progressWrites atomic.Int64

	mu         sync.Mutex
	app        core.App      // l'app per cui gira il lavoratore; nil se fermo
	wake       chan struct{} // c'e` un lavoro nuovo in coda
	stop       chan struct{} // chiuso alla chiusura del server
	done       chan struct{} // chiuso quando il lavoratore e` uscito
	running    string        // id della riga in corso, "" se nessuna
	cancelRun  context.CancelFunc
	userCancel bool // il render in corso e` stato annullato dalla pagina
}

func newVideoWorker(render renderFunc, check func() error, player fs.FS) *videoWorker {
	return &videoWorker{
		render: render, check: check, player: player,
		maxQueued: recapVideoMaxQueued, progressEvery: recapVideoProgressEvery,
		shutdownWait: recapVideoShutdownWait,
	}
}

// recapVideos e` il lavoratore del server.
var recapVideos = newVideoWorker(recapvideo.Render, recapvideo.Check, recapPlayerFS())

// errVideoQueueFull: la coda e` piena.
var errVideoQueueFull = errors.New("coda dei video piena")

// start avvia il lavoratore per app: rimette in coda le righe rimaste "in
// corso" (il server si e` fermato a meta` render senza chiudersi) e parte con
// la prima in coda. Se gira gia` per un'altra app la ferma prima: succede
// solo nei test, che aprono un server dopo l'altro.
func (w *videoWorker) start(app core.App) {
	w.shutdown()

	if _, err := app.DB().NewQuery(
		"UPDATE " + recapVideosTable + " SET status = {:queued}, frames_done = 0, started_at = '' WHERE status = {:running}",
	).Bind(dbx.Params{"queued": videoQueued, "running": videoRunning}).Execute(); err != nil {
		app.Logger().Error("video del recap: righe in corso non rimesse in coda", "err", err)
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.app = app
	w.wake = make(chan struct{}, 1)
	w.stop = make(chan struct{})
	w.done = make(chan struct{})
	go w.loop(app, w.wake, w.stop, w.done)
}

// shutdown ferma il lavoratore, alla chiusura del server: il render in corso
// si ferma (Chromium e ffmpeg chiusi) e la sua riga torna in coda. Aspetta al
// massimo shutdownWait.
func (w *videoWorker) shutdown() {
	w.mu.Lock()
	if w.app == nil {
		w.mu.Unlock()
		return
	}
	close(w.stop)
	if w.cancelRun != nil {
		w.cancelRun()
	}
	done := w.done
	w.app = nil
	w.mu.Unlock()

	select {
	case <-done:
	case <-time.After(w.shutdownWait):
	}
}

// stoppingLocked dice se il lavoratore e` stato fermato. Va chiamata con
// w.mu.
func (w *videoWorker) stoppingLocked(stop chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

func (w *videoWorker) loop(app core.App, wake, stop, done chan struct{}) {
	defer close(done)
	for {
		rec, ctx, err := w.next(app, stop)
		if err != nil {
			app.Logger().Error("video del recap: coda illeggibile", "err", err)
		}
		if rec == nil {
			retry := (<-chan time.Time)(nil)
			if err != nil {
				retry = time.After(recapVideoRetry)
			}
			select {
			case <-stop:
				return
			case <-wake:
			case <-retry:
			}
			continue
		}
		w.run(app, rec, ctx, stop)
	}
}

// next prende la prima riga in coda e la segna "in corso". Con w.mu, cosi`
// un annullamento non la cambia nel frattempo.
func (w *videoWorker) next(app core.App, stop chan struct{}) (*core.Record, context.Context, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stoppingLocked(stop) {
		return nil, nil, nil
	}
	recs, err := app.FindRecordsByFilter(recapVideosTable, "status = {:s}", "requested_at,created", 1, 0, dbx.Params{"s": videoQueued})
	if err != nil || len(recs) == 0 {
		return nil, nil, err
	}
	rec := recs[0]
	rec.Set("status", videoRunning)
	rec.Set("started_at", types.NowDateTime())
	rec.Set("frames_done", 0)
	rec.Set("frames_total", 0)
	if err := app.Save(rec); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.running, w.cancelRun, w.userCancel = rec.Id, cancel, false
	return rec, ctx, nil
}

// run fa il render di una riga e ne scrive l'esito.
func (w *videoWorker) run(app core.App, rec *core.Record, ctx context.Context, stop chan struct{}) {
	id := rec.Id
	started := time.Now()
	var (
		res *recapvideo.Result
		out string
	)
	dir, err := os.MkdirTemp("", "mensa-recap-video-")
	if err == nil {
		defer func() { _ = os.RemoveAll(dir) }()
		out = filepath.Join(dir, "recap.mp4")
		var r recap.Recap
		if err = rec.UnmarshalJSONField("recap", &r); err == nil {
			last := started
			res, err = w.render(ctx, app, &r, recapvideo.Options{
				Player:  w.player,
				Output:  out,
				Music:   rec.GetBool("music"),
				TempDir: dir,
				Progress: func(done, total int) {
					if time.Since(last) < w.progressEvery {
						return
					}
					last = time.Now()
					w.writeProgress(app, id, done, total)
				},
			})
		}
	}

	w.mu.Lock()
	cancelled := ctx.Err() != nil
	userCancel := w.userCancel
	shutdown := w.stoppingLocked(stop)
	w.cancelRun()
	w.running, w.cancelRun, w.userCancel = "", nil, false
	w.mu.Unlock()

	// la riga si rilegge: dalla dashboard qualcuno potrebbe averla toccata
	rec, findErr := app.FindRecordById(recapVideosTable, id)
	if findErr != nil {
		app.Logger().Warn("video del recap: riga sparita durante il render", "id", id, "err", findErr)
		return
	}
	switch {
	case cancelled && shutdown && !userCancel:
		// chiusura del server: si ricomincia da capo al prossimo avvio
		rec.Set("status", videoQueued)
		rec.Set("frames_done", 0)
		rec.Set("started_at", "")
	case cancelled:
		rec.Set("status", videoCancelled)
		rec.Set("finished_at", types.NowDateTime())
	case err != nil:
		rec.Set("status", videoFailed)
		rec.Set("finished_at", types.NowDateTime())
		if errors.Is(err, recapvideo.ErrUnavailable) {
			rec.Set("error", recapVideoUnavailableMsg+": "+err.Error())
		} else {
			rec.Set("error", "Generazione del video non riuscita: "+err.Error())
		}
		app.Logger().Error("video del recap non riuscito", "err", err, "subject", rec.GetString("subject"), "id", id)
	default:
		if saveErr := setVideoFile(rec, out, res); saveErr != nil {
			rec.Set("status", videoFailed)
			rec.Set("error", "Il video è stato generato ma non si è potuto salvare: "+saveErr.Error())
		}
		rec.Set("render_seconds", time.Since(started).Round(time.Second).Seconds())
		rec.Set("finished_at", types.NowDateTime())
	}
	if err := app.Save(rec); err != nil {
		app.Logger().Error("video del recap: esito non salvato", "err", err, "id", id)
		if rec.GetString("status") != videoReady {
			return
		}
		// il file non e` entrato nello storage (S3 irraggiungibile, file
		// troppo grande): la riga non deve restare "in corso"
		rec.Set("video", nil)
		rec.Set("status", videoFailed)
		rec.Set("error", "Il video è stato generato ma non si è potuto salvare: "+err.Error())
		if err := app.Save(rec); err != nil {
			app.Logger().Error("video del recap: esito non salvato", "err", err, "id", id)
		}
	}
}

// setVideoFile mette il video appena fatto nella riga, come pronto. Il file
// lo carica PocketBase nel suo filesystem al salvataggio della riga, e
// cancella quello vecchio se c'era.
func setVideoFile(rec *core.Record, out string, res *recapvideo.Result) error {
	f, err := filesystem.NewFileFromPath(out)
	if err != nil {
		return err
	}
	rec.Set("video", f)
	rec.Set("size", f.Size)
	rec.Set("status", videoReady)
	rec.Set("error", "")
	if res != nil {
		rec.Set("frames_done", res.Frames)
		rec.Set("frames_total", res.Frames)
		rec.Set("duration", res.Seconds)
	}
	return nil
}

// writeProgress scrive l'avanzamento con un UPDATE secco: niente hook e
// niente validazione per due numeri.
func (w *videoWorker) writeProgress(app core.App, id string, done, total int) {
	w.progressWrites.Add(1)
	if _, err := app.DB().NewQuery(
		"UPDATE " + recapVideosTable + " SET frames_done = {:done}, frames_total = {:total} WHERE id = {:id}",
	).Bind(dbx.Params{"done": done, "total": total, "id": id}).Execute(); err != nil {
		app.Logger().Warn("video del recap: avanzamento non scritto", "err", err, "id", id)
	}
}

// enqueue mette in coda il video di subject per l'anno e la musica date. Se
// per lo stesso video c'e` gia` un lavoro in coda o in corso restituisce
// quello (un doppio clic non fa due render); se c'e` un video finito, la
// riga torna in coda e il file vecchio sparisce: rigenerare sostituisce.
func (w *videoWorker) enqueue(app core.App, subject, name string, rec *recap.Recap, music bool) (*core.Record, error) {
	recapJSON, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	row, err := app.FindFirstRecordByFilter(recapVideosTable, "subject = {:s} && year = {:y} && music = {:m}",
		dbx.Params{"s": subject, "y": rec.Year, "m": music})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if row != nil {
		if st := row.GetString("status"); st == videoQueued || st == videoRunning {
			return row, nil
		}
	}
	queued, err := app.CountRecords(recapVideosTable, dbx.HashExp{"status": videoQueued})
	if err != nil {
		return nil, err
	}
	if int(queued) >= w.maxQueued {
		return nil, errVideoQueueFull
	}
	if row == nil {
		c, err := app.FindCollectionByNameOrId(recapVideosTable)
		if err != nil {
			return nil, err
		}
		row = core.NewRecord(c)
		row.Set("subject", subject)
		row.Set("year", rec.Year)
		row.Set("music", music)
	}
	row.Set("name", name)
	row.Set("status", videoQueued)
	row.Set("recap", types.JSONRaw(recapJSON))
	row.Set("requested_at", types.NowDateTime())
	row.Set("started_at", "")
	row.Set("finished_at", "")
	row.Set("frames_done", 0)
	row.Set("frames_total", 0)
	row.Set("error", "")
	row.Set("video", nil)
	row.Set("size", 0)
	row.Set("duration", 0)
	row.Set("render_seconds", 0)
	if err := app.Save(row); err != nil {
		return nil, err
	}
	if w.app == app {
		select {
		case w.wake <- struct{}{}:
		default:
		}
	}
	return row, nil
}

// cancel annulla il lavoro id: in coda diventa subito annullato, in corso si
// ferma il render (Chromium e ffmpeg) e la riga diventa annullata quando si
// e` fermato davvero. Un lavoro finito resta com'e`.
func (w *videoWorker) cancel(app core.App, id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.running == id && w.cancelRun != nil {
		w.userCancel = true
		w.cancelRun()
		return nil
	}
	_, err := app.DB().NewQuery(
		"UPDATE " + recapVideosTable + " SET status = {:cancelled}, finished_at = {:now} WHERE id = {:id} AND status = {:queued}",
	).Bind(dbx.Params{"cancelled": videoCancelled, "now": types.NowDateTime().String(), "id": id, "queued": videoQueued}).Execute()
	return err
}

// recapVideoFileName e` il nome del file scaricato: recap-2026-<socio>.mp4.
func recapVideoFileName(year int, id string, fixture bool) string {
	if fixture {
		id = "prova-" + id
	}
	return fmt.Sprintf("recap-%d-%s.mp4", year, id)
}

// recapVideoSubject legge e controlla il socio (o il socio di prova) della
// route: restituisce il soggetto della riga e l'id della route.
func recapVideoSubject(e *core.RequestEvent, fixture bool) (string, string, error) {
	id := strings.TrimSpace(e.Request.PathValue("id"))
	if fixture {
		if recap.Fixture(id) == nil {
			return "", "", e.NotFoundError("Socio di prova inesistente.", nil)
		}
		return recapFixtureSubject + id, id, nil
	}
	if !usersIDRe.MatchString(id) {
		return "", "", e.BadRequestError("Numero di socio non valido.", nil)
	}
	return id, id, nil
}

// recapVideoStart mette in coda il video (o lo rigenera). Parametri in
// query: year (solo per i soci veri: quello di prova ha il suo) e music (0
// per un video muto, di serie con la musica).
func recapVideoStart(fixture bool) func(e *core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		subject, id, err := recapVideoSubject(e, fixture)
		if err != nil {
			return err
		}
		q := e.Request.URL.Query()
		music := true
		switch strings.TrimSpace(q.Get("music")) {
		case "", "1", "true":
		case "0", "false":
			music = false
		default:
			return e.BadRequestError("Parametro music non valido.", nil)
		}
		// prima si guarda se il video si puo` fare: senza Chromium o ffmpeg
		// non serve nemmeno calcolare il recap
		if err := recapVideos.check(); err != nil {
			e.App.Logger().Warn("video del recap non disponibile", "err", err)
			return e.Error(http.StatusServiceUnavailable, recapVideoUnavailableMsg+".", nil)
		}

		var rec *recap.Recap
		if fixture {
			rec = recap.Fixture(id)
		} else {
			year, err := recapParseYear(e, q.Get("year"))
			if err != nil {
				return err
			}
			if rec, err = recapLoad(e, id, year); err != nil {
				return err
			}
		}
		name := rec.Member.Name
		if fixture {
			name = "Socio di prova (" + id + ")"
		}
		row, err := recapVideos.enqueue(e.App, subject, name, rec, music)
		if errors.Is(err, errVideoQueueFull) {
			return e.TooManyRequestsError("Ci sono già troppi video in coda: riprova fra qualche minuto.", nil)
		}
		if err != nil {
			return e.InternalServerError("Video non messo in coda.", err)
		}
		views, err := recapVideoViews(e.App, []*core.Record{row})
		if err != nil {
			return e.InternalServerError("Stato del video non disponibile.", err)
		}
		return e.JSON(http.StatusAccepted, views[0])
	}
}

// recapVideoView e` una riga per la pagina.
type recapVideoView struct {
	ID      string `json:"id"`
	Subject string `json:"subject"` // numero del socio, o "prova-<nome>"
	Name    string `json:"name"`
	Year    int    `json:"year"`
	Music   bool   `json:"music"`
	Status  string `json:"status"`
	// Position, per un lavoro in coda, e` il suo posto (1 = il prossimo).
	Position int `json:"position"`
	Done     int `json:"done"`
	Total    int `json:"total"`
	Percent  int `json:"percent"`
	// ETASeconds e` la stima del tempo che manca a un lavoro in corso, dalla
	// velocita` del render fin qui; 0 finche' non e` attendibile.
	ETASeconds int `json:"eta_seconds"`
	// Error per un lavoro fallito; Unavailable vuol dire che su questo
	// server mancano Chromium o ffmpeg.
	Error         string  `json:"error"`
	Unavailable   bool    `json:"unavailable"`
	FileName      string  `json:"file_name"`
	Size          int64   `json:"size"`
	Duration      float64 `json:"duration"`
	RenderSeconds float64 `json:"render_seconds"`
	RequestedAt   string  `json:"requested_at"`
	StartedAt     string  `json:"started_at"`
	FinishedAt    string  `json:"finished_at"`
}

// recapVideoETA stima i secondi che mancano alla fine del render, dalla
// velocita` media fin qui. Le prime slide e l'avvio di Chromium falsano la
// media: la stima c'e` solo dopo il 5% dei fotogrammi e almeno 15 secondi.
func recapVideoETA(done, total int, elapsed time.Duration) int {
	if done <= 0 || total <= done || done*20 < total || elapsed < 15*time.Second {
		return 0
	}
	eta := elapsed.Seconds() * float64(total-done) / float64(done)
	return max(1, int(eta+0.5))
}

// recapVideoViews prepara le righe per la pagina, con il posto in coda.
func recapVideoViews(app core.App, rows []*core.Record) ([]recapVideoView, error) {
	queued, err := app.FindRecordsByFilter(recapVideosTable, "status = {:s}", "requested_at,created", 0, 0, dbx.Params{"s": videoQueued})
	if err != nil {
		return nil, err
	}
	position := map[string]int{}
	for i, q := range queued {
		position[q.Id] = i + 1
	}
	now := time.Now()
	out := make([]recapVideoView, 0, len(rows))
	for _, r := range rows {
		subject := r.GetString("subject")
		fixture := strings.HasPrefix(subject, recapFixtureSubject)
		v := recapVideoView{
			ID: r.Id, Subject: subject, Name: r.GetString("name"), Year: r.GetInt("year"),
			Music: r.GetBool("music"), Status: r.GetString("status"), Position: position[r.Id],
			Done: r.GetInt("frames_done"), Total: r.GetInt("frames_total"),
			Error:         r.GetString("error"),
			FileName:      recapVideoFileName(r.GetInt("year"), strings.TrimPrefix(subject, recapFixtureSubject), fixture),
			Size:          int64(r.GetInt("size")),
			Duration:      r.GetFloat("duration"),
			RenderSeconds: r.GetFloat("render_seconds"),
			RequestedAt:   r.GetDateTime("requested_at").String(),
			StartedAt:     r.GetDateTime("started_at").String(),
			FinishedAt:    r.GetDateTime("finished_at").String(),
		}
		v.Unavailable = v.Status == videoFailed && strings.HasPrefix(v.Error, recapVideoUnavailableMsg)
		if v.Total > 0 {
			v.Percent = min(100, v.Done*100/v.Total)
		}
		if v.Status == videoRunning && !r.GetDateTime("started_at").IsZero() {
			v.ETASeconds = recapVideoETA(v.Done, v.Total, now.Sub(r.GetDateTime("started_at").Time()))
		}
		out = append(out, v)
	}
	return out, nil
}

// recapVideoSubjectStatus sono i video di un socio per l'anno (con e senza
// musica, il piu` recente prima): la pagina li chiede appena si apre il socio,
// anche se non c'e` nessun lavoro in corso, per sapere se un video pronto
// c'e` gia`.
func recapVideoSubjectStatus(fixture bool) func(e *core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		subject, id, err := recapVideoSubject(e, fixture)
		if err != nil {
			return err
		}
		year := recapDefaultYear
		if fixture {
			year = recap.Fixture(id).Year
		} else if year, err = recapParseYear(e, e.Request.URL.Query().Get("year")); err != nil {
			return err
		}
		rows, err := e.App.FindRecordsByFilter(recapVideosTable, "subject = {:s} && year = {:y}", "-requested_at", 0, 0,
			dbx.Params{"s": subject, "y": year})
		if err != nil {
			return e.InternalServerError("Video non leggibili.", err)
		}
		views, err := recapVideoViews(e.App, rows)
		if err != nil {
			return e.InternalServerError("Video non leggibili.", err)
		}
		return e.JSON(http.StatusOK, map[string]any{"videos": views})
	}
}

// recapVideoList e` l'elenco "Video generati": tutti, il piu` recente prima.
func recapVideoList(e *core.RequestEvent) error {
	rows, err := e.App.FindRecordsByFilter(recapVideosTable, "", "-requested_at", recapVideoListLimit, 0)
	if err != nil {
		return e.InternalServerError("Video non leggibili.", err)
	}
	views, err := recapVideoViews(e.App, rows)
	if err != nil {
		return e.InternalServerError("Video non leggibili.", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"items": views})
}

// recapVideoRow legge la riga della route.
func recapVideoRow(e *core.RequestEvent) (*core.Record, error) {
	id := e.Request.PathValue("vid")
	if !recapVideoIDRe.MatchString(id) {
		return nil, e.NotFoundError("Video non trovato.", nil)
	}
	row, err := e.App.FindRecordById(recapVideosTable, id)
	if err != nil {
		return nil, e.NotFoundError("Video non trovato.", nil)
	}
	return row, nil
}

func recapVideoCancel(e *core.RequestEvent) error {
	row, err := recapVideoRow(e)
	if err != nil {
		return err
	}
	if err := recapVideos.cancel(e.App, row.Id); err != nil {
		return e.InternalServerError("Annullamento non riuscito.", err)
	}
	if row, err = e.App.FindRecordById(recapVideosTable, row.Id); err != nil {
		return e.NotFoundError("Video non trovato.", nil)
	}
	views, err := recapVideoViews(e.App, []*core.Record{row})
	if err != nil {
		return e.InternalServerError("Stato del video non disponibile.", err)
	}
	return e.JSON(http.StatusOK, views[0])
}

// recapVideoFile scarica il video pronto, come allegato, leggendolo dal
// filesystem di PocketBase: con S3 attivo /api/files risponderebbe con un
// redirect al bucket, senza il nome giusto del file.
//
// La pagina non scarica il file con fetch: lo apre come una navigazione
// normale (location.href), con un file token di PocketBase in ?token= al
// posto dell'header Authorization, che una navigazione non porta. Con
// Content-Disposition: attachment il browser lo salva senza lasciare la
// pagina; e` il modo che Safari su iPhone gestisce sempre (chiede se
// scaricare e mette il file in Download), mentre il click finto su un link a
// un blob, dopo un fetch lungo, su iOS non e` affidabile e tiene in memoria
// tutto il video. Il token e` quello che PocketBase stesso usa per i file
// protetti: dura pochi minuti e vale solo per i file.
func recapVideoFile(e *core.RequestEvent) error {
	if !recapVideoDownloadAllowed(e) {
		if e.Auth != nil {
			return e.ForbiddenError("Solo i superuser possono scaricare i video.", nil)
		}
		return e.UnauthorizedError("Serve l'accesso da superuser.", nil)
	}
	row, err := recapVideoRow(e)
	if err != nil {
		return err
	}
	file := row.GetString("video")
	if row.GetString("status") != videoReady || file == "" {
		return e.NotFoundError("Video non pronto.", nil)
	}
	fsys, err := e.App.NewFilesystem()
	if err != nil {
		return e.InternalServerError("Storage dei file non disponibile.", err)
	}
	defer func() { _ = fsys.Close() }()

	subject := row.GetString("subject")
	name := recapVideoFileName(row.GetInt("year"), strings.TrimPrefix(subject, recapFixtureSubject), strings.HasPrefix(subject, recapFixtureSubject))
	h := e.Response.Header()
	h.Set("Content-Type", "video/mp4")
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	// il link porta un token: niente cache, ne' del browser ne' dei proxy
	h.Set("Cache-Control", "no-store")
	if err := fsys.Serve(e.Response, e.Request, row.BaseFilesPath()+"/"+file, name); err != nil {
		return e.NotFoundError("Video non trovato nello storage.", err)
	}
	return nil
}

// recapVideoDownloadAllowed: superuser con l'header Authorization, oppure con
// un file token di un superuser in ?token=. Come fa PocketBase con i file
// token dei superuser, vale anche la whitelist degli IP (Settings ->
// Superuser IPs) quando e` impostata.
func recapVideoDownloadAllowed(e *core.RequestEvent) bool {
	if e.HasSuperuserAuth() {
		return true
	}
	token := e.Request.URL.Query().Get("token")
	if token == "" {
		return false
	}
	rec, err := e.App.FindAuthRecordByToken(token, core.TokenTypeFile)
	if err != nil || rec == nil || !rec.IsSuperuser() {
		return false
	}
	allowed := e.App.Settings().SuperuserIPs
	if len(allowed) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(e.RealIP())
	if err != nil {
		return false
	}
	for _, item := range allowed {
		if p, err := netip.ParsePrefix(item); err == nil && p.Contains(addr) {
			return true
		}
		if a, err := netip.ParseAddr(item); err == nil && a == addr {
			return true
		}
	}
	return false
}

// recapVideoTerminate e` legata alla chiusura del server da Register: il
// render in corso si ferma e la sua riga torna in coda.
func recapVideoTerminate(e *core.TerminateEvent) error {
	recapVideos.mu.Lock()
	mine := recapVideos.app == e.App
	recapVideos.mu.Unlock()
	if mine {
		recapVideos.shutdown()
	}
	return e.Next()
}
