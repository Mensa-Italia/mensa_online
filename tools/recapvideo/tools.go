package recapvideo

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"mensadb/tools/env"
)

// ErrUnavailable: su questo server mancano i programmi per fare il video
// (Chromium o ffmpeg). Non e` un guasto del render: chi chiede il video lo
// mostra come "su questo server non si possono generare video", e il resto
// della pagina continua a funzionare.
var ErrUnavailable = errors.New("recapvideo: su questo server non si possono generare video")

// UnavailableError dice quale programma manca e perche`. errors.Is con
// ErrUnavailable e` vero.
type UnavailableError struct {
	Program string // "Chromium" o "ffmpeg"
	Reason  string
}

func (e *UnavailableError) Error() string {
	return fmt.Sprintf("recapvideo: %s non disponibile: %s", e.Program, e.Reason)
}

func (e *UnavailableError) Unwrap() error { return ErrUnavailable }

// chromiumNames sono i nomi con cui si cerca Chromium nel PATH, in ordine:
// il primo e` quello del pacchetto alpine dell'immagine di produzione.
var chromiumNames = []string{"chromium", "chromium-browser", "google-chrome"}

// chromiumEnv e` il valore di RECAP_CHROMIUM; i test la sostituiscono.
var chromiumEnv = env.GetRecapChromium

// lookPath e` exec.LookPath; i test la sostituiscono per provare la scelta
// dell'eseguibile senza dipendere da cosa c'e` sulla macchina.
var lookPath = exec.LookPath

// findChromium sceglie l'eseguibile di Chromium: prima quello indicato in
// RECAP_CHROMIUM (envValue), poi i nomi di chromiumNames nel PATH. Se la
// variabile e` impostata ma non punta a un eseguibile e` un errore, e non si
// ripiega sul PATH: chi l'ha impostata vuole proprio quel Chromium, e un
// ripiego silenzioso nasconderebbe l'errore di configurazione.
func findChromium(envValue string) (string, error) {
	if v := strings.TrimSpace(envValue); v != "" {
		p, err := lookPath(v)
		if err != nil {
			return "", &UnavailableError{Program: "Chromium", Reason: fmt.Sprintf("RECAP_CHROMIUM=%q non e` un eseguibile (%v)", v, err)}
		}
		return p, nil
	}
	for _, name := range chromiumNames {
		if p, err := lookPath(name); err == nil {
			return p, nil
		}
	}
	return "", &UnavailableError{Program: "Chromium", Reason: "nessuno fra " + strings.Join(chromiumNames, ", ") + " nel PATH, e RECAP_CHROMIUM non e` impostata"}
}

// findFFmpeg cerca ffmpeg nel PATH, come gli altri pezzi del server che lo
// usano (podcast, audio del Quid).
func findFFmpeg() (string, error) {
	p, err := lookPath("ffmpeg")
	if err != nil {
		return "", &UnavailableError{Program: "ffmpeg", Reason: "non e` nel PATH"}
	}
	return p, nil
}

// findNice cerca nice: Chromium e ffmpeg girano a priorita` bassa, perche` lo
// stesso server risponde all'app dei soci. Se manca si va avanti senza.
func findNice() string {
	p, err := lookPath("nice")
	if err != nil {
		return ""
	}
	return p
}

// programs sono gli eseguibili trovati per un render.
type programs struct {
	chromium string
	ffmpeg   string
	nice     string // "" se nice non c'e`
}

func findPrograms() (programs, error) {
	chromium, err := findChromium(chromiumEnv())
	if err != nil {
		return programs{}, err
	}
	ffmpeg, err := findFFmpeg()
	if err != nil {
		return programs{}, err
	}
	return programs{chromium: chromium, ffmpeg: ffmpeg, nice: findNice()}, nil
}

// Check dice se su questo server si possono fare video: nil se Chromium e
// ffmpeg ci sono, altrimenti un *UnavailableError. Non avvia niente.
func Check() error {
	_, err := findPrograms()
	return err
}

// niceCommand restituisce path e argomenti per lanciare prog a priorita`
// bassa con nice, se c'e`. nice fa exec del programma: il processo resta uno
// solo, con lo stesso pid, quindi annullarlo ferma proprio il programma.
func niceCommand(nice, prog string, args ...string) (string, []string) {
	if nice == "" {
		return prog, append([]string{prog}, args...)
	}
	return nice, append([]string{nice, "-n", niceLevel, prog}, args...)
}

// niceLevel e` la priorita` di Chromium e ffmpeg: la piu` bassa. Un video in
// piu` o in meno di un minuto non conta, l'app dei soci che rallenta si`.
const niceLevel = "19"
