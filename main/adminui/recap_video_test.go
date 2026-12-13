package adminui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

	"github.com/pocketbase/pocketbase/core"
)

// fakeRender e` un render finto: per ogni video aspetta il via dal test (o
// l'annullamento), poi scrive un file piccolo. Conta i render in corso per
// verificare che non siano mai piu` di uno.
type fakeRender struct {
	mu      sync.Mutex
	started chan string // l'Output di ogni render che parte
	release chan error  // il risultato da dare al render in corso
	active  int
	maxSeen int
}

func newFakeRender() *fakeRender {
	return &fakeRender{started: make(chan string, 10), release: make(chan error)}
}

func (f *fakeRender) render(ctx context.Context, _ core.App, r *recap.Recap, opts recapvideo.Options) (*recapvideo.Result, error) {
	f.mu.Lock()
	f.active++
	f.maxSeen = max(f.maxSeen, f.active)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	if r == nil || opts.Player == nil || opts.TempDir == "" {
		return nil, errors.New("opzioni mancanti")
	}
	f.started <- opts.Output
	opts.Progress(1, 4)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-f.release:
		if err != nil {
			return nil, err
		}
	}
	opts.Progress(4, 4)
	if err := os.WriteFile(opts.Output, []byte("mp4 finto "+opts.Output), 0o600); err != nil {
		return nil, err
	}
	return &recapvideo.Result{Frames: 4}, nil
}

func (f *fakeRender) waitStart(t *testing.T) string {
	t.Helper()
	select {
	case out := <-f.started:
		return out
	case <-time.After(5 * time.Second):
		t.Fatal("il render non e` partito")
	}
	return ""
}

// waitState aspetta che il lavoro arrivi allo stato voluto.
func waitState(t *testing.T, q *videoQueue, id, subject, state string) videoJob {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		j, _, ok := q.get(id, subject)
		if ok && j.state == state {
			return j
		}
		if time.Now().After(deadline) {
			t.Fatalf("lavoro %s: stato %q (trovato %v), voluto %q", id, j.state, ok, state)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func testQueue(t *testing.T, f *fakeRender) *videoQueue {
	t.Helper()
	q := newVideoQueue(f.render, func() error { return nil }, fstest.MapFS{})
	t.Cleanup(q.shutdown)
	return q
}

func TestVideoQueueOneAtATime(t *testing.T) {
	f := newFakeRender()
	q := testQueue(t, f)
	full := recap.Fixture(recap.FixtureFull)

	a, err := q.enqueue(nil, "socio:1", "a.mp4", full, true)
	if err != nil {
		t.Fatal(err)
	}
	outA := f.waitStart(t)
	b, err := q.enqueue(nil, "socio:2", "b.mp4", full, true)
	if err != nil {
		t.Fatal(err)
	}
	c, err := q.enqueue(nil, "socio:3", "c.mp4", full, false)
	if err != nil {
		t.Fatal(err)
	}

	ja := waitState(t, q, a.id, "socio:1", videoRunning)
	if ja.done != 1 || ja.total != 4 {
		t.Errorf("avanzamento %d/%d", ja.done, ja.total)
	}
	for i, x := range []*videoJob{b, c} {
		j, pos, _ := q.get(x.id, x.subject)
		if j.state != videoQueued || pos != i+1 {
			t.Errorf("lavoro %d: %s, posto %d", i, j.state, pos)
		}
	}
	// stesso socio, anno e musica mentre aspetta: lo stesso lavoro
	if again, _ := q.enqueue(nil, "socio:2", "b.mp4", full, true); again.id != b.id {
		t.Error("doppio clic: due lavori")
	}
	// un altro socio non vede il lavoro
	if _, _, ok := q.get(a.id, "socio:2"); ok {
		t.Error("lavoro visibile da un altro socio")
	}

	f.release <- nil
	ja = waitState(t, q, a.id, "socio:1", videoReady)
	if ja.path != outA || ja.size == 0 || ja.rec != nil {
		t.Errorf("lavoro pronto: %+v", ja)
	}
	f.waitStart(t)
	f.release <- nil
	f.waitStart(t)
	f.release <- nil
	waitState(t, q, c.id, "socio:3", videoReady)
	if f.maxSeen != 1 {
		t.Errorf("render in parallelo: %d", f.maxSeen)
	}
}

func TestVideoQueueLimit(t *testing.T) {
	f := newFakeRender()
	q := testQueue(t, f)
	q.maxWaiting = 1
	full := recap.Fixture(recap.FixtureFull)

	if _, err := q.enqueue(nil, "socio:1", "a.mp4", full, true); err != nil {
		t.Fatal(err)
	}
	f.waitStart(t)
	if _, err := q.enqueue(nil, "socio:2", "b.mp4", full, true); err != nil {
		t.Fatal(err)
	}
	if _, err := q.enqueue(nil, "socio:3", "c.mp4", full, true); !errors.Is(err, errVideoQueueFull) {
		t.Fatalf("coda piena: %v", err)
	}
}

func TestVideoQueueCancel(t *testing.T) {
	f := newFakeRender()
	q := testQueue(t, f)
	full := recap.Fixture(recap.FixtureFull)

	a, _ := q.enqueue(nil, "socio:1", "a.mp4", full, true)
	outA := f.waitStart(t)
	b, _ := q.enqueue(nil, "socio:2", "b.mp4", full, true)

	// in coda: annullato subito, non parte mai
	if !q.cancelJob(b.id, "socio:2") {
		t.Fatal("annullamento in coda")
	}
	if j, _, _ := q.get(b.id, "socio:2"); j.state != videoCancelled {
		t.Errorf("in coda annullato: %s", j.state)
	}
	// un altro socio non puo` annullarlo
	if q.cancelJob(a.id, "socio:2") {
		t.Error("annullato da un altro socio")
	}
	// in corso: il render si ferma, niente file
	if !q.cancelJob(a.id, "socio:1") {
		t.Fatal("annullamento in corso")
	}
	waitState(t, q, a.id, "socio:1", videoCancelled)
	if _, err := os.Stat(outA); !os.IsNotExist(err) {
		t.Errorf("file di un video annullato: %v", err)
	}
	select {
	case out := <-f.started:
		t.Errorf("partito un render annullato: %s", out)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestVideoQueueExpiry(t *testing.T) {
	f := newFakeRender()
	q := testQueue(t, f)
	q.ttl = 50 * time.Millisecond

	a, _ := q.enqueue(nil, "socio:1", "a.mp4", recap.Fixture(recap.FixtureFull), true)
	out := f.waitStart(t)
	f.release <- nil
	waitState(t, q, a.id, "socio:1", videoReady)
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, _, ok := q.get(a.id, "socio:1"); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lavoro non scaduto")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("file scaduto ancora li`: %v", err)
	}
}

func TestVideoQueueFailures(t *testing.T) {
	app, _, _, _ := recapTestApp(t)
	defer app.Cleanup()
	f := newFakeRender()
	q := testQueue(t, f)
	full := recap.Fixture(recap.FixtureFull)

	a, _ := q.enqueue(app, "socio:1", "a.mp4", full, true)
	f.waitStart(t)
	f.release <- &recapvideo.UnavailableError{Program: "Chromium", Reason: "non c'e`"}
	j := waitState(t, q, a.id, "socio:1", videoFailed)
	if !j.unavailable || !strings.HasPrefix(j.errMsg, recapVideoUnavailableMsg) {
		t.Errorf("senza Chromium: %+v", j)
	}

	b, _ := q.enqueue(app, "socio:1", "a.mp4", full, true)
	f.waitStart(t)
	f.release <- errors.New("ffmpeg non riuscito: exit status 1: disco pieno")
	j = waitState(t, q, b.id, "socio:1", videoFailed)
	if j.unavailable || !strings.Contains(j.errMsg, "disco pieno") {
		t.Errorf("errore di ffmpeg: %+v", j)
	}
}

func TestVideoQueueShutdown(t *testing.T) {
	f := newFakeRender()
	q := testQueue(t, f)
	full := recap.Fixture(recap.FixtureFull)

	_, _ = q.enqueue(nil, "socio:1", "a.mp4", full, true)
	f.waitStart(t)
	_, _ = q.enqueue(nil, "socio:2", "b.mp4", full, true)
	dir := q.dir
	q.shutdown()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("cartella dei video rimasta: %v", err)
	}
	if len(q.jobs) != 0 || len(q.waiting) != 0 {
		t.Errorf("lavori rimasti: %d %d", len(q.jobs), len(q.waiting))
	}
	if f.maxSeen != 1 {
		t.Errorf("partito anche il lavoro in coda")
	}
	// dopo la chiusura la coda si riusa (i test riaprono il server)
	a, err := q.enqueue(nil, "socio:1", "a.mp4", full, true)
	if err != nil {
		t.Fatal(err)
	}
	f.waitStart(t)
	f.release <- nil
	waitState(t, q, a.id, "socio:1", videoReady)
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
	defer app.Cleanup()
	router := recapMux(t, app)

	f := newFakeRender()
	available := error(nil)
	old := recapVideos
	recapVideos = newVideoQueue(f.render, func() error { return available }, recapPlayerFS())
	t.Cleanup(func() { recapVideos.shutdown(); recapVideos = old })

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

	t.Run("permessi", func(t *testing.T) {
		for _, c := range []struct {
			method, url, token string
			want               int
		}{
			{http.MethodPost, "/api/admin/recap/4001/video", "", http.StatusUnauthorized},
			{http.MethodPost, "/api/admin/recap/4001/video", userToken, http.StatusForbidden},
			{http.MethodPost, "/api/admin/recap-fixtures/completo/video", userToken, http.StatusForbidden},
			{http.MethodGet, "/api/admin/recap/4001/video/abcdefghij0123456789", userToken, http.StatusForbidden},
			{http.MethodGet, "/api/admin/recap/4001/video/abcdefghij0123456789/file", "", http.StatusUnauthorized},
			{http.MethodDelete, "/api/admin/recap/4001/video/abcdefghij0123456789", userToken, http.StatusForbidden},
		} {
			if res := do(t, c.method, c.url, c.token); res.Code != c.want {
				t.Errorf("%s %s: %d, voluto %d", c.method, c.url, res.Code, c.want)
			}
		}
		if len(recapVideos.jobs) != 0 {
			t.Error("lavori creati senza permesso")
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
			{http.MethodGet, "/api/admin/recap/4001/video/abcdefghij0123456789", http.StatusNotFound},
			{http.MethodGet, "/api/admin/recap/4001/video/corto", http.StatusNotFound},
			{http.MethodGet, "/api/admin/recap/4001/video/abcdefghij0123456789/file", http.StatusNotFound},
			{http.MethodDelete, "/api/admin/recap/4001/video/abcdefghij0123456789", http.StatusNotFound},
		} {
			if res := do(t, c.method, c.url, superToken); res.Code != c.want {
				t.Errorf("%s %s: %d %s, voluto %d", c.method, c.url, res.Code, res.Body, c.want)
			}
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

	t.Run("socio: dalla richiesta al file", func(t *testing.T) {
		calls := recapFake(t, recap.Fixture(recap.FixtureFull), nil)
		res := do(t, http.MethodPost, "/api/admin/recap/4001/video?year=2026&music=0", superToken)
		if res.Code != http.StatusAccepted {
			t.Fatalf("%d %s", res.Code, res.Body)
		}
		v := view(t, res)
		if len(*calls) != 1 || (*calls)[0] != (recapFakeCall{"4001", 2026}) {
			t.Errorf("recap calcolato con %v", *calls)
		}
		if v.Music || v.FileName != "recap-2026-4001.mp4" || !recapVideoJobRe.MatchString(v.ID) {
			t.Errorf("lavoro %+v", v)
		}
		f.waitStart(t)
		base := "/api/admin/recap/4001/video/" + v.ID

		// non ancora pronto
		if res := do(t, http.MethodGet, base+"/file", superToken); res.Code != http.StatusNotFound {
			t.Errorf("file prima del tempo: %d", res.Code)
		}
		if v := view(t, do(t, http.MethodGet, base, superToken)); v.Status != videoRunning || v.Percent != 25 || v.Done != 1 || v.Total != 4 {
			t.Errorf("in corso: %+v", v)
		}
		// il lavoro di un socio non si vede dalla route di un altro
		if res := do(t, http.MethodGet, "/api/admin/recap/4002/video/"+v.ID, superToken); res.Code != http.StatusNotFound {
			t.Errorf("da un altro socio: %d", res.Code)
		}
		if res := do(t, http.MethodGet, "/api/admin/recap-fixtures/completo/video/"+v.ID, superToken); res.Code != http.StatusNotFound {
			t.Errorf("dal socio di prova: %d", res.Code)
		}

		f.release <- nil
		waitState(t, recapVideos, v.ID, "socio:4001", videoReady)
		got := view(t, do(t, http.MethodGet, base, superToken))
		if got.Status != videoReady || got.Percent != 100 || got.Size == 0 {
			t.Errorf("pronto: %+v", got)
		}
		res = do(t, http.MethodGet, base+"/file", superToken)
		if res.Code != http.StatusOK {
			t.Fatalf("file: %d %s", res.Code, res.Body)
		}
		if cd := res.Header().Get("Content-Disposition"); cd != `attachment; filename="recap-2026-4001.mp4"` {
			t.Errorf("Content-Disposition %q", cd)
		}
		if ct := res.Header().Get("Content-Type"); ct != "video/mp4" {
			t.Errorf("Content-Type %q", ct)
		}
		if !strings.HasPrefix(res.Body.String(), "mp4 finto ") || int64(res.Body.Len()) != got.Size {
			t.Errorf("contenuto %q", res.Body)
		}
	})

	t.Run("socio di prova: annullamento", func(t *testing.T) {
		calls := recapFake(t, nil, errors.New("non va chiamato"))
		res := do(t, http.MethodPost, "/api/admin/recap-fixtures/senza_timbri/video", superToken)
		if res.Code != http.StatusAccepted {
			t.Fatalf("%d %s", res.Code, res.Body)
		}
		v := view(t, res)
		if !v.Music || v.FileName != "recap-2026-prova-senza_timbri.mp4" || len(*calls) != 0 {
			t.Errorf("lavoro %+v, Build chiamata %d volte", v, len(*calls))
		}
		f.waitStart(t)
		base := "/api/admin/recap-fixtures/senza_timbri/video/" + v.ID
		if res := do(t, http.MethodDelete, base, superToken); res.Code != http.StatusOK {
			t.Fatalf("annullamento: %d %s", res.Code, res.Body)
		}
		waitState(t, recapVideos, v.ID, "prova:senza_timbri", videoCancelled)
		if res := do(t, http.MethodGet, base+"/file", superToken); res.Code != http.StatusNotFound {
			t.Errorf("file di un video annullato: %d", res.Code)
		}
	})

	t.Run("coda piena", func(t *testing.T) {
		recapFake(t, recap.Fixture(recap.FixtureFull), nil)
		// uno in corso e recapVideoMaxWaiting in coda, poi la coda e` piena
		for i := range recapVideoMaxWaiting + 1 {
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
	})
}
