package recapvideo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // DecodeConfig del primo fotogramma, se JPEG
	_ "image/png"  // DecodeConfig del primo fotogramma, se PNG
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// Finestra di Chromium: meta` del video, con fattore di scala 2. La pagina
// riduce il palco 1080x1920 a 540x960 e lo screenshot torna a 1080x1920
// pixel veri.
const (
	viewportWidth  = 540
	viewportHeight = 960
	viewportScale  = 2
)

// readyTimeout e` quanto si aspetta che la pagina sia pronta: caratteri,
// confini delle regioni e immagini dei timbri arrivano tutti da 127.0.0.1,
// quindi bastano pochi secondi; il resto e` margine per un server carico.
const readyTimeout = 90 * time.Second

// browser e` l'unica istanza di Chromium di un render, con la sua scheda.
type browser struct {
	ctx         context.Context // contesto della scheda
	cancelTab   context.CancelFunc
	cancelAlloc context.CancelFunc

	mu      sync.Mutex
	blocked []string // richieste fuori da 127.0.0.1, bloccate
	console []string // errori della pagina, per gli errori leggibili
}

// readyInfo e` quello che la pagina di render restituisce quando e` pronta
// (window.recapReady, vedi page/render.js).
type readyInfo struct {
	Total        float64  `json:"total"`
	Slides       []string `json:"slides"`
	Skipped      []string `json:"skipped"`
	Fonts        bool     `json:"fonts"`
	BrokenImages []string `json:"brokenImages"`
}

// chromiumFlags sono le opzioni di Chromium oltre a quelle di base di
// chromedp (che vengono da Puppeteer: niente estensioni, sync, crash report,
// throttling delle schede in background...).
func chromiumFlags() []chromedp.ExecAllocatorOption {
	return []chromedp.ExecAllocatorOption{
		// In un container, come utente non root: la sandbox di Chromium
		// richiede user namespace che il container di solito non concede.
		// La pagina e` nostra e Chromium non va in rete (sotto), quindi la
		// sandbox non protegge da niente che possa arrivare.
		chromedp.NoSandbox,
		// niente GPU nel server: si disegna in software
		chromedp.DisableGPU,
		chromedp.WindowSize(viewportWidth, viewportHeight),
		// Niente rete fuori da 127.0.0.1, nemmeno per le richieste di
		// Chromium stesso (aggiornamenti dei componenti, metriche...): nessun
		// proxy dall'ambiente, nessun nome risolto tranne 127.0.0.1. Le
		// richieste della pagina passano anche dal filtro di Fetch (load).
		chromedp.Flag("no-proxy-server", true),
		chromedp.Flag("host-resolver-rules", "MAP * ~NOTFOUND , EXCLUDE 127.0.0.1"),
		chromedp.Flag("disable-component-update", true),
		chromedp.Flag("disable-domain-reliability", true),
		chromedp.Flag("no-pings", true),
		chromedp.Flag("disable-features", "Translate,BlinkGenPropertyTrees,MediaRouter,OptimizationHints"),
	}
}

// startBrowser avvia Chromium a priorita` bassa e apre una scheda vuota.
// Chromium muore con ctx: chromedp lo ferma e ripulisce i processi figli e
// la cartella del profilo (vedi close).
func startBrowser(ctx context.Context, progs programs) (*browser, error) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromiumFlags()...)
	opts = append(opts,
		chromedp.ExecPath(progs.chromium),
		chromedp.ModifyCmdFunc(func(cmd *exec.Cmd) {
			cmd.Path, cmd.Args = niceCommand(progs.nice, progs.chromium, cmd.Args[1:]...)
			setProcAttr(cmd)
		}),
	)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, opts...)
	tabCtx, cancelTab := chromedp.NewContext(allocCtx)
	b := &browser{ctx: tabCtx, cancelTab: cancelTab, cancelAlloc: cancelAlloc}
	// la prima azione avvia davvero Chromium e apre la scheda
	if err := chromedp.Do(tabCtx); err != nil {
		b.close()
		return nil, fmt.Errorf("avvio di Chromium non riuscito: %w", err)
	}
	return b, nil
}

// close ferma Chromium e aspetta che sia uscito: chromedp uccide anche i
// processi figli rimasti (zygote, renderer, rete) e cancella il profilo.
func (b *browser) close() {
	b.cancelTab()
	b.cancelAlloc()
}

// load apre la pagina di render e aspetta che sia pronta. Ogni richiesta
// della pagina passa da Fetch: quelle per il server interno proseguono, le
// altre vengono bloccate e annotate.
func (b *browser) load(srv *pageServer) (*readyInfo, error) {
	// Il listener gira nel ciclo che legge i messaggi di Chromium: non puo`
	// mandare comandi, quindi la risposta a ogni richiesta va a parte.
	err := chromedp.Listen(b.ctx, func(ev any) {
		e, ok := ev.(*fetch.EventRequestPaused)
		if !ok {
			return
		}
		go b.answer(srv, e)
	})
	if err != nil {
		return nil, err
	}
	console := chromedp.Console(b.ctx)
	go func() {
		for m, err := range console {
			if err != nil {
				return
			}
			if m.Type == chromedp.ConsoleException || m.Type == "error" {
				b.note(m.Text)
			}
		}
	}()

	err = chromedp.Do(b.ctx,
		chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			if _, err := cdp.Call(ctx, t, fetch.Enable, fetch.EnableParams{Patterns: []*fetch.RequestPattern{{URLPattern: "*"}}}); err != nil {
				return err
			}
			_, err := cdp.Call(ctx, t, emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
				Width: viewportWidth, Height: viewportHeight, DeviceScaleFactor: viewportScale,
			})
			return err
		}),
		chromedp.Navigate(srv.url()),
	)
	if err != nil {
		return nil, b.withConsole(err)
	}
	readyCtx, cancel := context.WithTimeout(b.ctx, readyTimeout)
	defer cancel()
	info, err := chromedp.Run(readyCtx, chromedp.Evaluate[readyInfo]("window.recapReady", chromedp.EvalAwaitPromise))
	if err != nil {
		return nil, b.withConsole(fmt.Errorf("la pagina di render non e` partita: %w", err))
	}
	if !info.Fonts {
		return nil, b.withConsole(errors.New("i caratteri Gotham non si sono caricati"))
	}
	if info.Total <= 0 || len(info.Slides) == 0 {
		return nil, b.withConsole(fmt.Errorf("il recap non ha slide da disegnare (saltate: %s)", strings.Join(info.Skipped, "; ")))
	}
	return &info, nil
}

// answer fa proseguire una richiesta per il server interno e blocca le altre.
func (b *browser) answer(srv *pageServer, e *fetch.EventRequestPaused) {
	if srv.allowed(e.Request.URL) {
		_, _ = chromedp.Call(b.ctx, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: e.RequestID})
		return
	}
	b.mu.Lock()
	b.blocked = append(b.blocked, e.Request.URL)
	b.mu.Unlock()
	_, _ = chromedp.Call(b.ctx, fetch.FailRequest, fetch.FailRequestParams{RequestID: e.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
}

func (b *browser) note(s string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.console) < 20 {
		b.console = append(b.console, s)
	}
}

func (b *browser) withConsole(err error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.console) == 0 {
		return err
	}
	return fmt.Errorf("%w (console della pagina: %s)", err, strings.Join(b.console, " | "))
}

func (b *browser) blockedRequests() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.blocked...)
}

// frame porta il motore al tempo t e fotografa la pagina.
//
// seekTo disegna in modo sincrono (DOM, SVG del fondo, canvas della trama);
// captureScreenshot chiede a Chromium un fotogramma nuovo del compositore,
// che quindi contiene gia` tutto quello che seekTo ha cambiato. Non si
// aspetta requestAnimationFrame: fotogrammi presi dopo due
// requestAnimationFrame e una pausa di 50 ms differiscono da quelli presi
// subito quanto due render identici fra loro (qualche pixel sui bordi degli
// elementi animati, dove l'antialiasing di Chromium dipende dalla storia dei
// fotogrammi precedenti), e costano il doppio del tempo.
//
// Il tempo va quasi tutto nel disegno della pagina (circa 100 ms a
// fotogramma su 4 core), non nella compressione dell'immagine.
func (b *browser) frame(t float64, format page.CaptureScreenshotFormat, quality int64) ([]byte, error) {
	seek := "RecapEngine.seekTo(" + strconv.FormatFloat(t, 'g', -1, 64) + ")"
	return chromedp.Run(b.ctx, func(ctx context.Context, tg *chromedp.Target) ([]byte, error) {
		if _, err := chromedp.Evaluate[chromedp.Void](seek)(ctx, tg); err != nil {
			return nil, fmt.Errorf("seekTo(%g): %w", t, err)
		}
		p := page.CaptureScreenshotParams{Format: format, FromSurface: ptr(true), OptimizeForSpeed: ptr(true)}
		if format == page.CaptureScreenshotFormatJpeg {
			p.Quality = ptr(quality)
		}
		res, err := cdp.Call(ctx, tg, page.CaptureScreenshot, p)
		return res.Data, err
	})
}

func ptr[T any](v T) *T { return &v }

// checkSize controlla che un fotogramma sia davvero 1080x1920: un fattore di
// scala non applicato darebbe un video piccolo senza nessun altro errore.
func checkSize(img []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(img))
	if err != nil {
		return fmt.Errorf("fotogramma illeggibile: %w", err)
	}
	if cfg.Width != Width || cfg.Height != Height {
		return fmt.Errorf("fotogramma di %dx%d invece di %dx%d", cfg.Width, cfg.Height, Width, Height)
	}
	return nil
}
