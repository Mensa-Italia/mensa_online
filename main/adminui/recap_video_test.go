package adminui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"mensadb/tools/recap"
	"mensadb/tools/recapvideo"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// fakeMP4 e` l'inizio di un MP4 vero (box ftyp): basta perche' PocketBase
// riconosca il file come video/mp4, l'unico tipo che il campo accetta.
var fakeMP4 = []byte("\x00\x00\x00\x20ftypisom\x00\x00\x02\x00isomiso2avc1mp41\x00\x00\x00\x08free")

// fakeRender e` un render finto: segna l'avanzamento come farebbe quello vero
// (tanti fotogrammi di fila, poi una pausa), aspetta il via dal test (o
// l'annullamento), poi scrive un file piccolo. Conta i render in corso per
// verificare che non siano mai piu` di uno, e ricorda le cartelle di lavoro
// per verificare che spariscano.
type fakeRender struct {
	mu      sync.Mutex
	started chan string // il nome del socio di ogni render che parte
	release chan error  // il risultato da dare al render in corso
	pause   time.Duration
	active  int
	maxSeen int
	dirs    []string
}

func newFakeRender() *fakeRender {
	return &fakeRender{started: make(chan string, 20), release: make(chan error), pause: 80 * time.Millisecond}
}

func (f *fakeRender) render(ctx context.Context, _ core.App, r *recap.Recap, opts recapvideo.Options) (*recapvideo.Result, error) {
	f.mu.Lock()
	f.active++
	f.maxSeen = max(f.maxSeen, f.active)
	f.dirs = append(f.dirs, opts.TempDir)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	if r == nil || opts.Player == nil || opts.TempDir == "" || opts.Output == "" {
		return nil, errors.New("opzioni mancanti")
	}
	// 200 fotogrammi subito: non devono diventare 200 scritture
	for i := 1; i <= 200; i++ {
		opts.Progress(i, 1000)
	}
	time.Sleep(f.pause)
	opts.Progress(250, 1000)
	f.started <- r.Member.Name
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-f.release:
		if err != nil {
			return nil, err
		}
	}
	content := append(append([]byte{}, fakeMP4...), []byte("video finto di "+r.Member.Name)...)
	if err := os.WriteFile(opts.Output, content, 0o600); err != nil {
		return nil, err
	}
	return &recapvideo.Result{Frames: 1000, Seconds: 33.3}, nil
}

func (f *fakeRender) waitStart(t *testing.T) string {
	t.Helper()
	select {
	case name := <-f.started:
		return name
	case <-time.After(5 * time.Second):
		t.Fatal("il render non e` partito")
	}
	return ""
}

func (f *fakeRender) noStart(t *testing.T) {
	t.Helper()
	select {
	case name := <-f.started:
		t.Errorf("partito un render che non doveva: %s", name)
	case <-time.After(150 * time.Millisecond):
	}
}

func (f *fakeRender) checkDirsGone(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, d := range f.dirs {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("cartella di lavoro rimasta: %s (%v)", d, err)
		}
	}
}

// recapFor e` il recap completo di prova con un altro nome: il render finto
// lo usa per dire quale lavoro e` partito.
func recapFor(name string) *recap.Recap {
	r := recap.Fixture(recap.FixtureFull)
	r.Member.Name = name
	return r
}

func testWorker(t *testing.T, app core.App, f *fakeRender) *videoWorker {
	t.Helper()
	w := newVideoWorker(f.render, func() error { return nil }, fstest.MapFS{})
	w.progressEvery = 50 * time.Millisecond
	w.shutdownWait = 5 * time.Second
	t.Cleanup(w.shutdown)
	w.start(app)
	return w
}

// waitRow aspetta che la riga arrivi allo stato voluto.
func waitRow(t *testing.T, app core.App, id, status string) *core.Record {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		r, err := app.FindRecordById(recapVideosTable, id)
		if err == nil && r.GetString("status") == status {
			return r
		}
		if time.Now().After(deadline) {
			got := ""
			if r != nil {
				got = r.GetString("status")
			}
			t.Fatalf("riga %s: stato %q (%v), voluto %q", id, got, err, status)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func mustEnqueue(t *testing.T, w *videoWorker, app core.App, subject string, music bool) *core.Record {
	t.Helper()
	row, err := w.enqueue(app, subject, subject, recapFor(subject), music)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func readVideo(t *testing.T, app core.App, row *core.Record) string {
	t.Helper()
	fsys, err := app.NewFilesystem()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fsys.Close() }()
	r, err := fsys.GetReader(row.BaseFilesPath() + "/" + row.GetString("video"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestVideoWorkerOrderAndFile(t *testing.T) {
	app, _, _, _ := recapTestApp(t)
	defer app.Cleanup()
	f := newFakeRender()
	w := testWorker(t, app, f)

	a := mustEnqueue(t, w, app, "1001", true)
	if got := f.waitStart(t); got != "1001" {
		t.Fatalf("partito %s", got)
	}
	b := mustEnqueue(t, w, app, "1002", true)
	c := mustEnqueue(t, w, app, "1003", false)

	// in corso: l'avanzamento c'e`, ma non una scrittura per fotogramma
	ra := waitRow(t, app, a.Id, videoRunning)
	if ra.GetInt("frames_done") != 250 || ra.GetInt("frames_total") != 1000 {
		t.Errorf("avanzamento %d/%d", ra.GetInt("frames_done"), ra.GetInt("frames_total"))
	}
	if n := w.progressWrites.Load(); n < 1 || n > 2 {
		t.Errorf("%d scritture dell'avanzamento per 201 fotogrammi", n)
	}
	views, err := recapVideoViews(app, []*core.Record{ra, b, c})
	if err != nil {
		t.Fatal(err)
	}
	if views[0].Status != videoRunning || views[0].Percent != 25 || views[0].StartedAt == "" {
		t.Errorf("in corso: %+v", views[0])
	}
	if views[1].Position != 1 || views[2].Position != 2 || views[1].Status != videoQueued {
		t.Errorf("posti in coda: %+v %+v", views[1], views[2])
	}

	// doppio clic mentre aspetta: la stessa riga
	if again := mustEnqueue(t, w, app, "1002", true); again.Id != b.Id {
		t.Error("doppio clic: due righe")
	}
	if n, _ := app.CountRecords(recapVideosTable); n != 3 {
		t.Errorf("%d righe", n)
	}

	f.release <- nil
	ra = waitRow(t, app, a.Id, videoReady)
	if got := readVideo(t, app, ra); !strings.HasSuffix(got, "video finto di 1001") {
		t.Errorf("file nella riga: %q", got)
	}
	if ra.GetInt("size") == 0 || ra.GetInt("frames_done") != 1000 || ra.GetFloat("duration") != 33.3 ||
		ra.GetDateTime("finished_at").IsZero() || ra.GetString("error") != "" {
		t.Errorf("riga pronta: %v", ra.FieldsData())
	}
	// poi gli altri, nell'ordine di richiesta
	if got := f.waitStart(t); got != "1002" {
		t.Errorf("secondo: %s", got)
	}
	f.release <- nil
	if got := f.waitStart(t); got != "1003" {
		t.Errorf("terzo: %s", got)
	}
	f.release <- nil
	waitRow(t, app, c.Id, videoReady)
	if f.maxSeen != 1 {
		t.Errorf("render in parallelo: %d", f.maxSeen)
	}
	f.checkDirsGone(t)
}

func TestVideoWorkerRegenerate(t *testing.T) {
	app, _, _, _ := recapTestApp(t)
	defer app.Cleanup()
	f := newFakeRender()
	w := testWorker(t, app, f)

	a := mustEnqueue(t, w, app, "1001", true)
	f.waitStart(t)
	f.release <- nil
	ra := waitRow(t, app, a.Id, videoReady)
	oldFile := ra.GetString("video")

	// rigenerare: la stessa riga torna in coda, senza il file vecchio
	again := mustEnqueue(t, w, app, "1001", true)
	if again.Id != a.Id {
		t.Fatal("rigenerare ha fatto una riga nuova")
	}
	f.waitStart(t)
	r := waitRow(t, app, a.Id, videoRunning)
	if r.GetString("video") != "" || r.GetInt("size") != 0 || !r.GetDateTime("finished_at").IsZero() {
		t.Errorf("riga rigenerata con i dati vecchi: %v", r.FieldsData())
	}
	fsys, _ := app.NewFilesystem()
	defer func() { _ = fsys.Close() }()
	if ok, _ := fsys.Exists(r.BaseFilesPath() + "/" + oldFile); ok {
		t.Error("file vecchio rimasto nello storage")
	}
	f.release <- nil
	r = waitRow(t, app, a.Id, videoReady)
	if r.GetString("video") == "" || r.GetString("video") == oldFile {
		t.Errorf("file dopo la rigenerazione: %q (prima %q)", r.GetString("video"), oldFile)
	}
	if n, _ := app.CountRecords(recapVideosTable); n != 1 {
		t.Errorf("%d righe", n)
	}
}

func TestVideoWorkerLimit(t *testing.T) {
	app, _, _, _ := recapTestApp(t)
	defer app.Cleanup()
	f := newFakeRender()
	w := testWorker(t, app, f)
	w.maxQueued = 1

	mustEnqueue(t, w, app, "1001", true)
	f.waitStart(t)
	mustEnqueue(t, w, app, "1002", true)
	if _, err := w.enqueue(app, "1003", "x", recapFor("1003"), true); !errors.Is(err, errVideoQueueFull) {
		t.Fatalf("coda piena: %v", err)
	}
}

func TestVideoWorkerCancel(t *testing.T) {
	app, _, _, _ := recapTestApp(t)
	defer app.Cleanup()
	f := newFakeRender()
	w := testWorker(t, app, f)

	a := mustEnqueue(t, w, app, "1001", true)
	f.waitStart(t)
	b := mustEnqueue(t, w, app, "1002", true)

	// in coda: annullato subito, non parte mai
	if err := w.cancel(app, b.Id); err != nil {
		t.Fatal(err)
	}
	waitRow(t, app, b.Id, videoCancelled)
	// in corso: il render si ferma, niente file
	if err := w.cancel(app, a.Id); err != nil {
		t.Fatal(err)
	}
	ra := waitRow(t, app, a.Id, videoCancelled)
	if ra.GetString("video") != "" || ra.GetDateTime("finished_at").IsZero() {
		t.Errorf("riga annullata: %v", ra.FieldsData())
	}
	f.noStart(t)
	f.checkDirsGone(t)
	// annullare un lavoro finito non cambia niente
	if err := w.cancel(app, a.Id); err != nil {
		t.Fatal(err)
	}
	waitRow(t, app, a.Id, videoCancelled)
}

func TestVideoWorkerFailures(t *testing.T) {
	app, _, _, _ := recapTestApp(t)
	defer app.Cleanup()
	f := newFakeRender()
	w := testWorker(t, app, f)

	a := mustEnqueue(t, w, app, "1001", true)
	f.waitStart(t)
	f.release <- &recapvideo.UnavailableError{Program: "Chromium", Reason: "non c'e`"}
	r := waitRow(t, app, a.Id, videoFailed)
	views, _ := recapVideoViews(app, []*core.Record{r})
	if !views[0].Unavailable || !strings.HasPrefix(views[0].Error, recapVideoUnavailableMsg) {
		t.Errorf("senza Chromium: %+v", views[0])
	}

	// riprova: la stessa riga, poi un errore di ffmpeg
	mustEnqueue(t, w, app, "1001", true)
	f.waitStart(t)
	f.release <- errors.New("ffmpeg non riuscito: exit status 1: disco pieno")
	r = waitRow(t, app, a.Id, videoFailed)
	views, _ = recapVideoViews(app, []*core.Record{r})
	if views[0].Unavailable || !strings.Contains(views[0].Error, "disco pieno") {
		t.Errorf("errore di ffmpeg: %+v", views[0])
	}
	f.checkDirsGone(t)
}

// Riavvio: alla chiusura il render in corso torna in coda (da capo); al nuovo
// avvio le righe in coda e quelle rimaste "in corso" (server morto senza
// chiudersi) ripartono nell'ordine di richiesta.
func TestVideoWorkerRestart(t *testing.T) {
	app, _, _, _ := recapTestApp(t)
	defer app.Cleanup()
	f := newFakeRender()
	w := testWorker(t, app, f)

	a := mustEnqueue(t, w, app, "1001", true)
	f.waitStart(t)
	b := mustEnqueue(t, w, app, "1002", true)
	waitRow(t, app, a.Id, videoRunning)

	w.shutdown()
	ra := waitRow(t, app, a.Id, videoQueued)
	if ra.GetInt("frames_done") != 0 || !ra.GetDateTime("started_at").IsZero() {
		t.Errorf("riga rimessa in coda con l'avanzamento vecchio: %v", ra.FieldsData())
	}
	waitRow(t, app, b.Id, videoQueued)
	f.noStart(t)
	if f.maxSeen != 1 {
		t.Error("partito anche il lavoro in coda")
	}
	f.checkDirsGone(t)

	// kill -9 a meta` render: la riga e` rimasta "in corso"
	c := mustEnqueue(t, w, app, "1000", false)
	stale, _ := app.FindRecordById(recapVideosTable, c.Id)
	stale.Set("status", videoRunning)
	stale.Set("frames_done", 700)
	// chiesto prima degli altri due: deve ripartire per primo
	stale.Set("requested_at", types.NowDateTime().Add(-time.Hour))
	if err := app.Save(stale); err != nil {
		t.Fatal(err)
	}

	w.start(app)
	for _, want := range []string{"1000", "1001", "1002"} {
		if got := f.waitStart(t); got != want {
			t.Fatalf("dopo il riavvio e` partito %s, voluto %s", got, want)
		}
		f.release <- nil
	}
	for _, id := range []string{a.Id, b.Id, c.Id} {
		waitRow(t, app, id, videoReady)
	}
}

func TestRecapVideoETA(t *testing.T) {
	for _, c := range []struct {
		done, total int
		elapsed     time.Duration
		want        int
	}{
		{0, 1000, time.Minute, 0},
		{40, 1000, time.Minute, 0},       // meno del 5%: non attendibile
		{500, 1000, 10 * time.Second, 0}, // troppo presto
		{500, 1000, time.Minute, 60},
		{900, 1000, 90 * time.Second, 10},
		{1000, 1000, time.Minute, 0},
	} {
		if got := recapVideoETA(c.done, c.total, c.elapsed); got != c.want {
			t.Errorf("%d/%d in %s: %d, voluto %d", c.done, c.total, c.elapsed, got, c.want)
		}
	}
}

func TestRecapVideoFileName(t *testing.T) {
	if got := recapVideoFileName(2026, "1234", false); got != "recap-2026-1234.mp4" {
		t.Error(got)
	}
	if got := recapVideoFileName(2026, "completo", true); got != "recap-2026-prova-completo.mp4" {
		t.Error(got)
	}
}

func TestRecapPlayerFS(t *testing.T) {
	// il video usa i file del lettore della pagina: devono esserci tutti
	for _, name := range []string{"player.css", "stamps.js", "recap.js", "data/italy.json", "fonts/GothamBlack.ttf", "fonts/GothamMedium.ttf", "img/logo_mensa_italia.svg"} {
		f, err := recapPlayerFS().Open(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		_ = f.Close()
	}
}

func TestRecapVideoRoutes(t *testing.T) {
	app, superToken, userToken, _ := recapTestApp(t)
	f := newFakeRender()
	available := error(nil)
	old := recapVideos
	recapVideos = newVideoWorker(f.render, func() error { return available }, recapPlayerFS())
	recapVideos.progressEvery = 50 * time.Millisecond
	t.Cleanup(func() { recapVideos.shutdown(); recapVideos = old })
	defer app.Cleanup()
	router := recapMux(t, app)

	do := func(t *testing.T, method, url, token string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, nil)
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	view := func(t *testing.T, res *httptest.ResponseRecorder) recapVideoView {
		t.Helper()
		var v recapVideoView
		if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
			t.Fatalf("%d %s: %v", res.Code, res.Body, err)
		}
		return v
	}
	videos := func(t *testing.T, res *httptest.ResponseRecorder, key string) []recapVideoView {
		t.Helper()
		var out map[string][]recapVideoView
		if res.Code != http.StatusOK {
			t.Fatalf("%d %s", res.Code, res.Body)
		}
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", res.Body, err)
		}
		return out[key]
	}

	t.Run("permessi", func(t *testing.T) {
		for _, c := range []struct {
			method, url, token string
			want               int
		}{
			{http.MethodPost, "/api/admin/recap/4001/video", "", http.StatusUnauthorized},
			{http.MethodPost, "/api/admin/recap/4001/video", userToken, http.StatusForbidden},
			{http.MethodPost, "/api/admin/recap-fixtures/completo/video", userToken, http.StatusForbidden},
			{http.MethodGet, "/api/admin/recap/4001/video", userToken, http.StatusForbidden},
			{http.MethodGet, "/api/admin/recap-videos", "", http.StatusUnauthorized},
			{http.MethodGet, "/api/admin/recap-videos", userToken, http.StatusForbidden},
			{http.MethodDelete, "/api/admin/recap-videos/abcdefghij01234", userToken, http.StatusForbidden},
			{http.MethodGet, "/api/admin/recap-videos/abcdefghij01234/file", "", http.StatusUnauthorized},
			{http.MethodGet, "/api/admin/recap-videos/abcdefghij01234/file", userToken, http.StatusForbidden},
			{http.MethodGet, "/api/admin/recap-videos/abcdefghij01234/file?token=finto", "", http.StatusUnauthorized},
		} {
			if res := do(t, c.method, c.url, c.token); res.Code != c.want {
				t.Errorf("%s %s: %d, voluto %d", c.method, c.url, res.Code, c.want)
			}
		}
		// il file token di un socio non apre i video
		u, _ := app.FindRecordById("users", "4001")
		tok, _ := u.NewFileToken()
		if res := do(t, http.MethodGet, "/api/admin/recap-videos/abcdefghij01234/file?token="+tok, ""); res.Code != http.StatusUnauthorized {
			t.Errorf("file token di un socio: %d", res.Code)
		}
		if n, _ := app.CountRecords(recapVideosTable); n != 0 {
			t.Error("righe create senza permesso")
		}
	})

	t.Run("errori", func(t *testing.T) {
		recapFake(t, nil, recap.ErrUserNotFound)
		for _, c := range []struct {
			method, url string
			want        int
		}{
			{http.MethodPost, "/api/admin/recap/NON-VALIDO/video", http.StatusBadRequest},
			{http.MethodPost, "/api/admin/recap/4001/video?year=1999", http.StatusBadRequest},
			{http.MethodPost, "/api/admin/recap/4001/video?music=forse", http.StatusBadRequest},
			{http.MethodPost, "/api/admin/recap/9999/video", http.StatusNotFound},
			{http.MethodPost, "/api/admin/recap-fixtures/inesistente/video", http.StatusNotFound},
			{http.MethodGet, "/api/admin/recap-fixtures/inesistente/video", http.StatusNotFound},
			{http.MethodGet, "/api/admin/recap/4001/video?year=1999", http.StatusBadRequest},
			{http.MethodDelete, "/api/admin/recap-videos/abcdefghij01234", http.StatusNotFound},
			{http.MethodDelete, "/api/admin/recap-videos/NON-VALIDO", http.StatusNotFound},
			{http.MethodGet, "/api/admin/recap-videos/abcdefghij01234/file", http.StatusNotFound},
		} {
			if res := do(t, c.method, c.url, superToken); res.Code != c.want {
				t.Errorf("%s %s: %d %s, voluto %d", c.method, c.url, res.Code, res.Body, c.want)
			}
		}
	})

	t.Run("stato senza lavoro", func(t *testing.T) {
		if v := videos(t, do(t, http.MethodGet, "/api/admin/recap/4001/video?year=2026", superToken), "videos"); v == nil || len(v) != 0 {
			t.Errorf("videos = %#v, voluto []", v)
		}
		if v := videos(t, do(t, http.MethodGet, "/api/admin/recap-videos", superToken), "items"); v == nil || len(v) != 0 {
			t.Errorf("items = %#v, voluto []", v)
		}
	})

	t.Run("server senza Chromium", func(t *testing.T) {
		available = &recapvideo.UnavailableError{Program: "Chromium", Reason: "prova"}
		defer func() { available = nil }()
		calls := recapFake(t, recap.Fixture(recap.FixtureFull), nil)
		res := do(t, http.MethodPost, "/api/admin/recap/4001/video", superToken)
		if res.Code != http.StatusServiceUnavailable || !strings.Contains(res.Body.String(), recapVideoUnavailableMsg) {
			t.Errorf("%d %s", res.Code, res.Body)
		}
		if len(*calls) != 0 {
			t.Error("recap calcolato per niente")
		}
	})

	var ready recapVideoView
	t.Run("socio: dalla richiesta al file", func(t *testing.T) {
		calls := recapFake(t, recapFor("Anna Socia"), nil)
		res := do(t, http.MethodPost, "/api/admin/recap/4001/video?year=2026&music=0", superToken)
		if res.Code != http.StatusAccepted {
			t.Fatalf("%d %s", res.Code, res.Body)
		}
		v := view(t, res)
		if len(*calls) != 1 || (*calls)[0] != (recapFakeCall{"4001", 2026}) {
			t.Errorf("recap calcolato con %v", *calls)
		}
		if v.Music || v.Subject != "4001" || v.Name != "Anna Socia" || v.Year != 2026 || v.FileName != "recap-2026-4001.mp4" ||
			(v.Status != videoQueued && v.Status != videoRunning) || v.RequestedAt == "" {
			t.Errorf("lavoro %+v", v)
		}
		f.waitStart(t)
		waitRow(t, app, v.ID, videoRunning)

		// non ancora pronto
		if res := do(t, http.MethodGet, "/api/admin/recap-videos/"+v.ID+"/file", superToken); res.Code != http.StatusNotFound {
			t.Errorf("file prima del tempo: %d", res.Code)
		}
		st := videos(t, do(t, http.MethodGet, "/api/admin/recap/4001/video?year=2026", superToken), "videos")
		if len(st) != 1 || st[0].ID != v.ID || st[0].Status != videoRunning || st[0].Done != 250 || st[0].Total != 1000 {
			t.Errorf("in corso: %+v", st)
		}
		// un altro socio non ha video
		if st := videos(t, do(t, http.MethodGet, "/api/admin/recap/4002/video", superToken), "videos"); len(st) != 0 {
			t.Errorf("video di un altro socio: %+v", st)
		}

		f.release <- nil
		waitRow(t, app, v.ID, videoReady)
		st = videos(t, do(t, http.MethodGet, "/api/admin/recap/4001/video", superToken), "videos")
		if len(st) != 1 || st[0].Status != videoReady || st[0].Percent != 100 || st[0].Size == 0 || st[0].FinishedAt == "" {
			t.Fatalf("pronto: %+v", st)
		}
		ready = st[0]

		check := func(t *testing.T, res *httptest.ResponseRecorder) {
			t.Helper()
			if res.Code != http.StatusOK {
				t.Fatalf("file: %d %s", res.Code, res.Body)
			}
			if cd := res.Header().Get("Content-Disposition"); cd != `attachment; filename="recap-2026-4001.mp4"` {
				t.Errorf("Content-Disposition %q", cd)
			}
			if ct := res.Header().Get("Content-Type"); ct != "video/mp4" {
				t.Errorf("Content-Type %q", ct)
			}
			if cc := res.Header().Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control %q", cc)
			}
			if !strings.HasSuffix(res.Body.String(), "video finto di Anna Socia") || int64(res.Body.Len()) != ready.Size {
				t.Errorf("contenuto %q", res.Body)
			}
		}
		// con l'header, come una fetch della pagina
		check(t, do(t, http.MethodGet, "/api/admin/recap-videos/"+v.ID+"/file", superToken))
		// con il file token, come la navigazione con cui la pagina scarica
		su, _ := app.FindRecordById(core.CollectionNameSuperusers, "superuser000001")
		tok, _ := su.NewFileToken()
		check(t, do(t, http.MethodGet, "/api/admin/recap-videos/"+v.ID+"/file?token="+tok, ""))
		// un token di auth al posto del file token no
		if res := do(t, http.MethodGet, "/api/admin/recap-videos/"+v.ID+"/file?token="+strings.TrimSpace(superToken), ""); res.Code != http.StatusUnauthorized {
			t.Errorf("token di auth in query: %d", res.Code)
		}
	})

	t.Run("socio di prova: annullamento", func(t *testing.T) {
		calls := recapFake(t, nil, errors.New("non va chiamato"))
		res := do(t, http.MethodPost, "/api/admin/recap-fixtures/senza_timbri/video", superToken)
		if res.Code != http.StatusAccepted {
			t.Fatalf("%d %s", res.Code, res.Body)
		}
		v := view(t, res)
		if !v.Music || v.Subject != "prova-senza_timbri" || v.FileName != "recap-2026-prova-senza_timbri.mp4" || len(*calls) != 0 {
			t.Errorf("lavoro %+v, Build chiamata %d volte", v, len(*calls))
		}
		f.waitStart(t)
		waitRow(t, app, v.ID, videoRunning)
		res = do(t, http.MethodDelete, "/api/admin/recap-videos/"+v.ID, superToken)
		if res.Code != http.StatusOK {
			t.Fatalf("annullamento: %d %s", res.Code, res.Body)
		}
		waitRow(t, app, v.ID, videoCancelled)
		if res := do(t, http.MethodGet, "/api/admin/recap-videos/"+v.ID+"/file", superToken); res.Code != http.StatusNotFound {
			t.Errorf("file di un video annullato: %d", res.Code)
		}
		st := videos(t, do(t, http.MethodGet, "/api/admin/recap-fixtures/senza_timbri/video", superToken), "videos")
		if len(st) != 1 || st[0].Status != videoCancelled {
			t.Errorf("stato del socio di prova: %+v", st)
		}
	})

	t.Run("elenco", func(t *testing.T) {
		items := videos(t, do(t, http.MethodGet, "/api/admin/recap-videos", superToken), "items")
		if len(items) != 2 || items[0].Subject != "prova-senza_timbri" || items[1].ID != ready.ID || items[1].Status != videoReady || items[1].Size != ready.Size {
			t.Errorf("elenco: %+v", items)
		}
	})

	t.Run("coda piena", func(t *testing.T) {
		recapFake(t, recapFor("x"), nil)
		// uno in corso e recapVideoMaxQueued in coda, poi la coda e` piena
		for i := range recapVideoMaxQueued + 1 {
			res := do(t, http.MethodPost, fmt.Sprintf("/api/admin/recap/%d/video", 5000+i), superToken)
			if res.Code != http.StatusAccepted {
				t.Fatalf("lavoro %d: %d %s", i, res.Code, res.Body)
			}
			if i == 0 {
				f.waitStart(t)
			}
		}
		res := do(t, http.MethodPost, "/api/admin/recap/6000/video", superToken)
		if res.Code != http.StatusTooManyRequests || !strings.Contains(res.Body.String(), "troppi video in coda") {
			t.Errorf("coda piena: %d %s", res.Code, res.Body)
		}
		// lo stesso video gia` in coda non conta come richiesta nuova
		if res := do(t, http.MethodPost, "/api/admin/recap/5001/video", superToken); res.Code != http.StatusAccepted {
			t.Errorf("doppio clic a coda piena: %d %s", res.Code, res.Body)
		}
		n, _ := app.CountRecords(recapVideosTable, dbx.HashExp{"status": videoQueued})
		if int(n) != recapVideoMaxQueued {
			t.Errorf("%d in coda", n)
		}
	})
}

// Il lavoratore si ferma con il server: la chiusura di un'app di test (che
// fa scattare OnTerminate) rimette in coda il render in corso.
func TestRecapVideoTerminate(t *testing.T) {
	app, _, _, _ := recapTestApp(t)
	f := newFakeRender()
	old := recapVideos
	recapVideos = newVideoWorker(f.render, func() error { return nil }, recapPlayerFS())
	t.Cleanup(func() { recapVideos.shutdown(); recapVideos = old })
	recapMux(t, app)

	row, err := recapVideos.enqueue(app, "1001", "x", recapFor("x"), true)
	if err != nil {
		t.Fatal(err)
	}
	f.waitStart(t)
	waitRow(t, app, row.Id, videoRunning)

	// la chiusura del server, come la fa scattare PocketBase; il database
	// resta aperto (lo chiuderebbe l'ultimo passo, qui assente) e la riga si
	// rilegge
	defer app.Cleanup()
	if err := app.OnTerminate().Trigger(&core.TerminateEvent{App: app}); err != nil {
		t.Fatal(err)
	}
	r, err := app.FindRecordById(recapVideosTable, row.Id)
	if err != nil {
		t.Fatal(err)
	}
	if r.GetString("status") != videoQueued {
		t.Errorf("dopo la chiusura: %s", r.GetString("status"))
	}
	f.checkDirsGone(t)
}
