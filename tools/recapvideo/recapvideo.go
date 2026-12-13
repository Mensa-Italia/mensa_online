// Package recapvideo fa il video MP4 del recap di fine anno di un socio,
// lo stesso che il lettore della dashboard mostra animato.
//
// Il video non si ridisegna in Go: lo disegna il motore del lettore
// (main/adminui/ext/recap/recap.js), che ha una timeline unica e
// posizionabile, RecapEngine.seekTo(t), senza orologio. Go avvia Chromium
// headless e lo pilota col protocollo DevTools (chromedp): porta il motore su
// ogni fotogramma, fa lo screenshot e lo passa sullo stdin di ffmpeg, che
// scrive l'MP4 con la musica. E` come e` stato fatto il video del prototipo
// approvato, ma tutto dentro il server.
//
// Chromium carica la pagina da un piccolo server HTTP interno al processo,
// solo su 127.0.0.1 e solo per la durata del render (vedi pageServer), e non
// puo` fare richieste altrove.
//
// Il render dura minuti e usa CPU: chi lo chiama (main/adminui) lo fa girare
// fuori dalle richieste HTTP, uno alla volta.
package recapvideo

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"mensadb/tools/recap"

	"github.com/chromedp/cdproto/page"
	"github.com/pocketbase/pocketbase/core"
)

// Formato del video: verticale, come il prototipo approvato.
const (
	Width  = 1080
	Height = 1920
	FPS    = 30
)

// musicMP3 e` la musica scelta per il recap (strumentale, 64,4 s, finisce da
// sola intorno ai 62 s): piu` o meno quanto il recap completo.
//
//go:embed musica_recap.mp3
var musicMP3 []byte

// Music restituisce l'MP3 della musica del recap, lo stesso che il render
// monta sul video: la dashboard lo serve al browser, che quando puo` fa il
// video da se'. I byte sono quelli incorporati nel binario: chi li riceve li
// legge soltanto, non li modifica.
func Music() []byte {
	return musicMP3
}

// Formato degli screenshot passati a ffmpeg: PNG con optimizeForSpeed.
// Senza perdita, quindi nessun artefatto sui fondi blu pieni e sul testo; un
// JPEG di qualita` 95 non fa risparmiare quasi niente, perche` il tempo va
// nel disegno della pagina, non nella compressione dell'immagine.
const (
	frameFormat  = page.CaptureScreenshotFormatPng
	frameCodec   = "png" // decoder di ffmpeg per frameFormat
	frameQuality = 0     // solo per JPEG
)

// Options sono le opzioni di un render.
type Options struct {
	// Player sono i file del lettore della dashboard (player.css,
	// stamps.js, recap.js, caratteri, data/italy.json, loghi): la radice di
	// main/adminui/ext/recap. Non si duplicano qui: li passa adminui.
	Player fs.FS
	// Output e` il file MP4 da scrivere. Si scrive prima un file provvisorio
	// accanto, rinominato solo a video finito: un file con quel nome e`
	// sempre completo.
	Output string
	// Music: con la musica (tagliata alla durata del video, dissolvenza
	// in chiusura, volume normalizzato) o muto.
	Music bool
	// TempDir e` dove mettere i file di lavoro; "" = os.TempDir().
	TempDir string
	// Progress, se c'e`, viene chiamata dopo ogni fotogramma.
	Progress func(done, total int)
	// MaxFrames, se positivo, ferma il video dopo tanti fotogrammi: solo
	// per i test, che vogliono un video vero ma corto.
	MaxFrames int
}

// Result descrive il video scritto.
type Result struct {
	Frames  int
	Seconds float64
	Slides  []string
	// Skipped sono le slide che il motore ha saltato (dati mancanti).
	Skipped []string
	// MissingImages sono le immagini dei timbri non servite: il motore ha
	// disegnato il timbro al loro posto.
	MissingImages []string
	// Blocked sono le richieste di Chromium fuori da 127.0.0.1, bloccate.
	// Dovrebbe essere sempre vuoto.
	Blocked []string
	Elapsed time.Duration
}

// Render fa il video del recap r e lo scrive in opts.Output. app serve per
// le immagini dei timbri (storage di PocketBase); con app nil i timbri sono
// tutti disegnati.
//
// Annullare ctx ferma davvero Chromium e ffmpeg e ripulisce i file di
// lavoro; l'errore e` allora quello del contesto. Se Chromium o ffmpeg
// mancano l'errore e` un *UnavailableError (errors.Is ErrUnavailable).
func Render(ctx context.Context, app core.App, r *recap.Recap, opts Options) (*Result, error) {
	if r == nil {
		return nil, errors.New("recapvideo: recap mancante")
	}
	if opts.Player == nil {
		return nil, errors.New("recapvideo: file del lettore mancanti")
	}
	if opts.Output == "" {
		return nil, errors.New("recapvideo: file di uscita mancante")
	}
	progs, err := findPrograms()
	if err != nil {
		return nil, err
	}
	started := time.Now()

	recapJSON, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(opts.TempDir, "recapvideo-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(work) }()

	srv, err := newPageServer(app, opts.Player, recapJSON)
	if err != nil {
		return nil, err
	}
	defer srv.close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	b, err := startBrowser(ctx, progs)
	if err != nil {
		return nil, ctxErr(ctx, err)
	}
	defer b.close()
	info, err := b.load(srv)
	if err != nil {
		return nil, ctxErr(ctx, err)
	}

	frames := int(math.Round(info.Total * FPS))
	if opts.MaxFrames > 0 && frames > opts.MaxFrames {
		frames = opts.MaxFrames
	}
	job := ffmpegJob{Frames: frames, FPS: FPS, Codec: frameCodec, Output: opts.Output + ".part"}
	if opts.Music {
		job.Music = filepath.Join(work, "musica.mp3")
		if err := os.WriteFile(job.Music, musicMP3, 0o600); err != nil {
			return nil, err
		}
	}
	defer func() { _ = os.Remove(job.Output) }() // c'e` ancora solo se il render non e` finito

	enc, err := startEncoder(ctx, progs, job)
	if err != nil {
		return nil, err
	}
	for f := 0; f < frames; f++ {
		img, err := b.frame(float64(f)/FPS, frameFormat, frameQuality)
		if err == nil && f == 0 {
			err = checkSize(img)
		}
		if err != nil {
			enc.abort()
			return nil, ctxErr(ctx, fmt.Errorf("fotogramma %d di %d: %w", f+1, frames, err))
		}
		if err := enc.write(img); err != nil {
			return nil, ctxErr(ctx, err)
		}
		if opts.Progress != nil {
			opts.Progress(f+1, frames)
		}
	}
	if err := enc.finish(); err != nil {
		return nil, ctxErr(ctx, err)
	}
	if err := os.Rename(job.Output, opts.Output); err != nil {
		return nil, err
	}
	return &Result{
		Frames:        frames,
		Seconds:       job.duration(),
		Slides:        info.Slides,
		Skipped:       info.Skipped,
		MissingImages: srv.missed(),
		Blocked:       b.blockedRequests(),
		Elapsed:       time.Since(started),
	}, nil
}

// ctxErr: se il contesto e` stato annullato, l'errore che conta e` quello
// (Chromium e ffmpeg uccisi danno errori a cascata che non dicono niente).
func ctxErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// encoder e` ffmpeg in esecuzione, con i fotogrammi che arrivano su stdin.
// La scrittura sta in una goroutine con un piccolo buffer: mentre ffmpeg
// legge e codifica un fotogramma, Chromium disegna il successivo.
type encoder struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	stdin  io.WriteCloser
	stderr *tailBuffer
	frames chan []byte
	once   sync.Once     // chiusura di frames
	failed chan struct{} // chiuso al primo errore di scrittura
	done   chan struct{} // chiuso quando la goroutine di scrittura finisce
	err    error         // primo errore di scrittura, valido dopo failed
}

func startEncoder(ctx context.Context, progs programs, job ffmpegJob) (*encoder, error) {
	ctx, cancel := context.WithCancel(ctx)
	path, args := niceCommand(progs.nice, progs.ffmpeg, ffmpegArgs(job)...)
	cmd := exec.CommandContext(ctx, path)
	cmd.Args = args
	cmd.WaitDelay = 5 * time.Second
	setProcAttr(cmd)
	stderr := &tailBuffer{max: 4096}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("avvio di ffmpeg non riuscito: %w", err)
	}
	e := &encoder{cmd: cmd, cancel: cancel, stdin: stdin, stderr: stderr,
		frames: make(chan []byte, 4), failed: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(e.done)
		for img := range e.frames {
			if e.err != nil {
				continue // ffmpeg non legge piu`: si svuota il canale
			}
			if _, err := e.stdin.Write(img); err != nil {
				e.err = err
				close(e.failed)
			}
		}
	}()
	return e, nil
}

// write passa un fotogramma a ffmpeg. Se ffmpeg si e` fermato restituisce
// il suo errore, con lo stderr.
func (e *encoder) write(img []byte) error {
	select {
	case <-e.failed:
		return e.finish()
	case e.frames <- img:
		return nil
	}
}

// finish chiude stdin e aspetta che ffmpeg finisca di scrivere il file.
func (e *encoder) finish() error {
	e.closeFrames()
	<-e.done
	_ = e.stdin.Close()
	err := e.cmd.Wait()
	e.cancel()
	if err != nil {
		return fmt.Errorf("ffmpeg non riuscito: %w: %s", err, e.stderr.String())
	}
	if e.err != nil {
		return fmt.Errorf("scrittura dei fotogrammi a ffmpeg non riuscita: %w: %s", e.err, e.stderr.String())
	}
	return nil
}

// abort uccide ffmpeg e aspetta che sia uscito.
func (e *encoder) abort() {
	e.cancel()
	e.closeFrames()
	<-e.done
	_ = e.stdin.Close()
	_ = e.cmd.Wait()
}

func (e *encoder) closeFrames() {
	e.once.Do(func() { close(e.frames) })
}

// tailBuffer tiene gli ultimi max byte scritti: lo stderr di ffmpeg nei
// messaggi d'errore, senza crescere senza limite.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
