package adminui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"mensadb/tools/recap"
	"mensadb/tools/recapvideo"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/pocketbase/pocketbase/tools/security"
)

// Video del recap: dalla pagina "Recap" il super amministratore scarica come
// MP4 il recap di un socio (o di un socio di prova). Il video lo fa
// tools/recapvideo, con Chromium e ffmpeg; qui c'e` solo la coda dei lavori.
//
// Un render dura minuti e usa parecchia CPU, quindi non puo` stare dentro
// una richiesta HTTP: la POST mette in coda un lavoro e risponde subito con
// il suo identificativo, la pagina chiede lo stato finche' il video e`
// pronto e poi lo scarica. Gira un solo render alla volta in tutto il
// server, perche` lo stesso server risponde all'app dei soci; gli altri
// aspettano in una coda corta.
//
// Lo stato dei lavori sta in memoria e i file in una cartella temporanea:
// un riavvio li perde, ed e` voluto (sono video che si rifanno in pochi
// minuti). Ogni file si cancella un'ora dopo essere stato fatto, e tutti
// alla chiusura del server.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		for _, fixture := range []bool{false, true} {
			base := "/recap/{id}/video"
			if fixture {
				base = "/recap-fixtures/{id}/video"
			}
			g.POST(base, recapVideoStart(fixture))
			g.GET(base+"/{job}", recapVideoStatus(fixture))
			g.GET(base+"/{job}/file", recapVideoFile(fixture))
			g.DELETE(base+"/{job}", recapVideoCancel(fixture))
		}
	})
}

// Limiti della coda.
const (
	// recapVideoMaxWaiting sono i lavori che possono aspettare dietro a
	// quello in corso: piu` di cosi` vuol dire che qualcuno clicca a raffica,
	// e la coda diventerebbe di mezz'ora.
	recapVideoMaxWaiting = 3
	// recapVideoTTL e` quanto restano un video pronto (e lo stato di un
	// lavoro finito) dopo la fine del render.
	recapVideoTTL = time.Hour
	// recapVideoShutdownWait e` quanto si aspetta, alla chiusura del server,
	// che il render in corso si fermi prima di cancellare i file.
	recapVideoShutdownWait = 15 * time.Second
)

// Stati di un lavoro.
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

var recapVideoJobRe = regexp.MustCompile(`^[a-z0-9]{20}$`)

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

// videoJob e` un video chiesto dalla pagina.
type videoJob struct {
	id       string
	subject  string // "socio:<id>" o "prova:<nome>": a chi appartiene
	fileName string
	year     int
	music    bool
	app      core.App
	rec      *recap.Recap // congelato alla richiesta; nil a lavoro finito

	state       string
	done, total int
	errMsg      string
	unavailable bool
	path        string
	size        int64
	cancel      context.CancelFunc
	expire      *time.Timer
}

// videoQueue e` la coda dei video: uno alla volta, gli altri in attesa.
type videoQueue struct {
	render     renderFunc
	check      func() error // recapvideo.Check
	player     fs.FS
	maxWaiting int
	ttl        time.Duration

	mu      sync.Mutex
	jobs    map[string]*videoJob
	waiting []*videoJob
	running *videoJob
	dir     string         // cartella dei video, creata al primo lavoro
	worker  sync.WaitGroup // la goroutine che fa i render
}

func newVideoQueue(render renderFunc, check func() error, player fs.FS) *videoQueue {
	return &videoQueue{
		render: render, check: check, player: player,
		maxWaiting: recapVideoMaxWaiting, ttl: recapVideoTTL,
		jobs: map[string]*videoJob{},
	}
}

// recapVideos e` la coda del server.
var recapVideos = newVideoQueue(recapvideo.Render, recapvideo.Check, recapPlayerFS())

// errVideoQueueFull: la coda e` piena.
var errVideoQueueFull = errors.New("coda dei video piena")

// enqueue mette in coda un video del recap rec. Se per lo stesso socio,
// anno e musica c'e` gia` un lavoro in coda o in corso restituisce quello:
// un doppio clic non fa due render.
func (q *videoQueue) enqueue(app core.App, subject, fileName string, rec *recap.Recap, music bool) (*videoJob, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.subject == subject && j.year == rec.Year && j.music == music && (j.state == videoQueued || j.state == videoRunning) {
			return j, nil
		}
	}
	if len(q.waiting) >= q.maxWaiting {
		return nil, errVideoQueueFull
	}
	j := &videoJob{
		id:       security.RandomStringWithAlphabet(20, "abcdefghijklmnopqrstuvwxyz0123456789"),
		subject:  subject,
		fileName: fileName,
		year:     rec.Year,
		music:    music,
		app:      app,
		rec:      rec,
		state:    videoQueued,
	}
	q.jobs[j.id] = j
	q.waiting = append(q.waiting, j)
	if q.running == nil && len(q.waiting) == 1 {
		q.worker.Add(1)
		go q.work()
	}
	return j, nil
}

// work fa i render in coda, uno dopo l'altro, finche' la coda e` vuota.
func (q *videoQueue) work() {
	defer q.worker.Done()
	for {
		q.mu.Lock()
		if len(q.waiting) == 0 {
			q.running = nil
			q.mu.Unlock()
			return
		}
		j := q.waiting[0]
		q.waiting = q.waiting[1:]
		ctx, cancel := context.WithCancel(context.Background())
		j.cancel = cancel
		j.state = videoRunning
		q.running = j
		dir, err := q.ensureDir()
		q.mu.Unlock()

		out := filepath.Join(dir, j.id+".mp4")
		if err == nil {
			_, err = q.render(ctx, j.app, j.rec, recapvideo.Options{
				Player:  q.player,
				Output:  out,
				Music:   j.music,
				TempDir: dir,
				Progress: func(done, total int) {
					q.mu.Lock()
					j.done, j.total = done, total
					q.mu.Unlock()
				},
			})
		}
		cancelled := ctx.Err() != nil
		cancel()

		q.mu.Lock()
		j.rec = nil // il recap congelato non serve piu`
		j.cancel = nil
		switch {
		case err == nil:
			if st, statErr := os.Stat(out); statErr == nil {
				j.state, j.path, j.size = videoReady, out, st.Size()
			} else {
				j.state, j.errMsg = videoFailed, "Il video è stato generato ma il file non si trova."
			}
		case cancelled:
			j.state = videoCancelled
		default:
			j.state = videoFailed
			j.unavailable = errors.Is(err, recapvideo.ErrUnavailable)
			if j.unavailable {
				j.errMsg = recapVideoUnavailableMsg + ": " + err.Error()
			} else {
				j.errMsg = "Generazione del video non riuscita: " + err.Error()
			}
			if j.app != nil {
				j.app.Logger().Error("video del recap non riuscito", "err", err, "subject", j.subject, "job", j.id)
			}
		}
		if j.state != videoReady {
			_ = os.Remove(out)
		}
		q.expireLocked(j)
		q.mu.Unlock()
	}
}

// ensureDir crea la cartella dei video, se manca. Va chiamata con q.mu.
func (q *videoQueue) ensureDir() (string, error) {
	if q.dir != "" {
		return q.dir, nil
	}
	dir, err := os.MkdirTemp("", "mensa-recap-video-")
	if err != nil {
		return "", err
	}
	q.dir = dir
	return dir, nil
}

// expireLocked fa dimenticare il lavoro (e cancellare il suo file) dopo ttl.
// Va chiamata con q.mu.
func (q *videoQueue) expireLocked(j *videoJob) {
	if j.expire != nil {
		j.expire.Stop()
	}
	j.expire = time.AfterFunc(q.ttl, func() { q.forget(j.id) })
}

// forget dimentica un lavoro finito e cancella il suo file.
func (q *videoQueue) forget(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.jobs[id]
	if j == nil || j.state == videoQueued || j.state == videoRunning {
		return
	}
	delete(q.jobs, id)
	if j.path != "" {
		_ = os.Remove(j.path)
	}
}

// get restituisce una copia dello stato del lavoro id, se appartiene a
// subject.
func (q *videoQueue) get(id, subject string) (videoJob, int, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.jobs[id]
	if j == nil || j.subject != subject {
		return videoJob{}, 0, false
	}
	pos := 0
	if j.state == videoQueued {
		for i, w := range q.waiting {
			if w == j {
				pos = i + 1
				break
			}
		}
	}
	return *j, pos, true
}

// cancelJob annulla un lavoro in coda o in corso; uno finito resta com'e`.
func (q *videoQueue) cancelJob(id, subject string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.jobs[id]
	if j == nil || j.subject != subject {
		return false
	}
	switch j.state {
	case videoQueued:
		for i, w := range q.waiting {
			if w == j {
				q.waiting = append(q.waiting[:i], q.waiting[i+1:]...)
				break
			}
		}
		j.state = videoCancelled
		j.rec = nil
		q.expireLocked(j)
	case videoRunning:
		// lo stato passa ad annullato quando il render si e` fermato davvero
		if j.cancel != nil {
			j.cancel()
		}
	}
	return true
}

// shutdown, alla chiusura del server: annulla tutto, aspetta che il render
// in corso si fermi (Chromium e ffmpeg chiusi) e cancella i video. La coda
// resta usabile: i test la riaprono con un'app nuova.
func (q *videoQueue) shutdown() {
	q.mu.Lock()
	for _, j := range q.waiting {
		j.state = videoCancelled
		j.rec = nil
	}
	q.waiting = nil
	if q.running != nil && q.running.cancel != nil {
		q.running.cancel()
	}
	q.mu.Unlock()

	done := make(chan struct{})
	go func() { q.worker.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(recapVideoShutdownWait):
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	for id, j := range q.jobs {
		if j.expire != nil {
			j.expire.Stop()
		}
		delete(q.jobs, id)
	}
	if q.dir != "" {
		_ = os.RemoveAll(q.dir)
		q.dir = ""
	}
}

// recapVideoFileName e` il nome del file scaricato: recap-2026-<socio>.mp4.
func recapVideoFileName(year int, id string, fixture bool) string {
	if fixture {
		id = "prova-" + id
	}
	return fmt.Sprintf("recap-%d-%s.mp4", year, id)
}

// recapVideoSubject legge e controlla il socio (o il socio di prova) della
// route.
func recapVideoSubject(e *core.RequestEvent, fixture bool) (string, string, error) {
	id := strings.TrimSpace(e.Request.PathValue("id"))
	if fixture {
		if recap.Fixture(id) == nil {
			return "", "", e.NotFoundError("Socio di prova inesistente.", nil)
		}
		return "prova:" + id, id, nil
	}
	if !usersIDRe.MatchString(id) {
		return "", "", e.BadRequestError("Numero di socio non valido.", nil)
	}
	return "socio:" + id, id, nil
}

// recapVideoStart mette in coda il video. Parametri in query: year (solo
// per i soci veri: quello di prova ha il suo) e music (0 per un video muto,
// di serie con la musica).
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
		j, err := recapVideos.enqueue(e.App, subject, recapVideoFileName(rec.Year, id, fixture), rec, music)
		if errors.Is(err, errVideoQueueFull) {
			return e.TooManyRequestsError("Ci sono già troppi video in coda: riprova fra qualche minuto.", nil)
		}
		if err != nil {
			return e.InternalServerError("Video non messo in coda.", err)
		}
		return recapVideoRespond(e, j.id, subject, http.StatusAccepted)
	}
}

// recapVideoView e` lo stato di un lavoro per la pagina.
type recapVideoView struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	// Position, per un lavoro in coda, e` il suo posto (1 = il prossimo).
	Position int  `json:"position"`
	Done     int  `json:"done"`
	Total    int  `json:"total"`
	Percent  int  `json:"percent"`
	Music    bool `json:"music"`
	// Error e Unavailable per un lavoro fallito; Unavailable vuol dire che
	// su questo server mancano Chromium o ffmpeg.
	Error       string `json:"error"`
	Unavailable bool   `json:"unavailable"`
	FileName    string `json:"file_name"`
	Size        int64  `json:"size"`
}

func recapVideoRespond(e *core.RequestEvent, id, subject string, status int) error {
	j, pos, ok := recapVideos.get(id, subject)
	if !ok {
		return e.NotFoundError("Video non trovato: forse è scaduto.", nil)
	}
	v := recapVideoView{
		ID: j.id, Status: j.state, Position: pos, Done: j.done, Total: j.total, Music: j.music,
		Error: j.errMsg, Unavailable: j.unavailable, FileName: j.fileName, Size: j.size,
	}
	if j.total > 0 {
		v.Percent = j.done * 100 / j.total
	}
	return e.JSON(status, v)
}

func recapVideoJob(e *core.RequestEvent, fixture bool) (string, string, error) {
	subject, _, err := recapVideoSubject(e, fixture)
	if err != nil {
		return "", "", err
	}
	job := e.Request.PathValue("job")
	if !recapVideoJobRe.MatchString(job) {
		return "", "", e.NotFoundError("Video non trovato.", nil)
	}
	return job, subject, nil
}

func recapVideoStatus(fixture bool) func(e *core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		job, subject, err := recapVideoJob(e, fixture)
		if err != nil {
			return err
		}
		return recapVideoRespond(e, job, subject, http.StatusOK)
	}
}

func recapVideoCancel(fixture bool) func(e *core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		job, subject, err := recapVideoJob(e, fixture)
		if err != nil {
			return err
		}
		if !recapVideos.cancelJob(job, subject) {
			return e.NotFoundError("Video non trovato: forse è scaduto.", nil)
		}
		return recapVideoRespond(e, job, subject, http.StatusOK)
	}
}

// recapVideoFile scarica il video pronto, come allegato.
func recapVideoFile(fixture bool) func(e *core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		job, subject, err := recapVideoJob(e, fixture)
		if err != nil {
			return err
		}
		j, _, ok := recapVideos.get(job, subject)
		if !ok || j.state != videoReady {
			return e.NotFoundError("Video non pronto o scaduto.", nil)
		}
		f, err := os.Open(j.path)
		if err != nil {
			// scaduto fra la lettura dello stato e l'apertura
			return e.NotFoundError("Video non pronto o scaduto.", nil)
		}
		defer func() { _ = f.Close() }()
		st, err := f.Stat()
		if err != nil {
			return e.InternalServerError("Video illeggibile.", err)
		}
		h := e.Response.Header()
		h.Set("Content-Type", "video/mp4")
		h.Set("Content-Disposition", `attachment; filename="`+j.fileName+`"`)
		h.Set("Cache-Control", "no-store")
		http.ServeContent(e.Response, e.Request, j.fileName, st.ModTime(), f)
		return nil
	}
}

// recapVideoTerminate e` legata alla chiusura del server da Register.
func recapVideoTerminate(e *core.TerminateEvent) error {
	recapVideos.shutdown()
	return e.Next()
}
