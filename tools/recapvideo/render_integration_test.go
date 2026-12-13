package recapvideo

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"mensadb/tools/recap"
)

// Prove con Chromium e ffmpeg veri: rendono video di pochi fotogrammi. Si
// saltano da sole dove mancano (la CI non li ha); in locale:
//
//	RECAP_CHROMIUM=/percorso/di/chrome go test ./tools/recapvideo/

// playerDir e` la cartella dei file del lettore della dashboard.
const playerDir = "../../main/adminui/ext/recap"

func needPrograms(t *testing.T) {
	t.Helper()
	if err := Check(); err != nil {
		t.Skipf("niente video su questa macchina: %v", err)
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("manca ffprobe")
	}
}

type probe struct {
	Streams []struct {
		CodecType  string `json:"codec_type"`
		CodecName  string `json:"codec_name"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		PixFmt     string `json:"pix_fmt"`
		RFrameRate string `json:"r_frame_rate"`
		SampleRate string `json:"sample_rate"`
		NbFrames   string `json:"nb_frames"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func ffprobe(t *testing.T, file string) probe {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json", file).Output()
	if err != nil {
		t.Fatalf("ffprobe: %v", err)
	}
	var p probe
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// leftovers sono i processi di Chromium e ffmpeg ancora vivi lanciati da un
// render (Chromium di chromedp ha il profilo in una cartella chromedp-runner).
func leftovers(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Skip("niente /proc: non si possono contare i processi")
	}
	var out []string
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		cmd := strings.ReplaceAll(string(b), "\x00", " ")
		if strings.Contains(cmd, "chromedp-runner") || strings.Contains(cmd, "image2pipe") {
			out = append(out, e.Name()+": "+cmd)
		}
	}
	return out
}

// noLeftovers aspetta un attimo che i processi uccisi siano spariti. Conta
// solo quelli che non c'erano gia` prima della prova (before): sulla stessa
// macchina puo` girare un altro render, per esempio un server di prova.
func noLeftovers(t *testing.T, before []string) {
	t.Helper()
	var left []string
	for range 50 {
		left = nil
		for _, p := range leftovers(t) {
			if !slices.Contains(before, p) {
				left = append(left, p)
			}
		}
		if len(left) == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("processi rimasti: %q", left)
}

func emptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		t.Errorf("file di lavoro rimasto: %s", e.Name())
	}
}

func TestRenderShortVideo(t *testing.T) {
	needPrograms(t)
	for _, music := range []bool{true, false} {
		t.Run("musica="+strconv.FormatBool(music), func(t *testing.T) {
			before := leftovers(t)
			tmp, outDir := t.TempDir(), t.TempDir()
			out := filepath.Join(outDir, "recap.mp4")
			var calls, last int
			res, err := Render(t.Context(), nil, recap.Fixture(recap.FixtureFull), Options{
				Player: os.DirFS(playerDir), Output: out, Music: music, TempDir: tmp, MaxFrames: 45,
				Progress: func(done, total int) { calls, last = calls+1, done },
			})
			if err != nil {
				t.Fatal(err)
			}
			if res.Frames != 45 || res.Seconds != 1.5 || calls != 45 || last != 45 {
				t.Errorf("risultato %+v, progress chiamata %d volte (ultima %d)", res, calls, last)
			}
			if len(res.Blocked) != 0 {
				t.Errorf("Chromium ha provato ad andare in rete: %q", res.Blocked)
			}
			if len(res.Slides) != 10 || len(res.Skipped) != 0 {
				t.Errorf("slide %q, saltate %q", res.Slides, res.Skipped)
			}

			p := ffprobe(t, out)
			var video, audio int
			for _, s := range p.Streams {
				switch s.CodecType {
				case "video":
					video++
					if s.CodecName != "h264" || s.Width != Width || s.Height != Height || s.PixFmt != "yuv420p" || s.RFrameRate != "30/1" || s.NbFrames != "45" {
						t.Errorf("video: %+v", s)
					}
				case "audio":
					audio++
					if s.CodecName != "aac" || s.SampleRate != "48000" {
						t.Errorf("audio: %+v", s)
					}
				}
			}
			wantAudio := 0
			if music {
				wantAudio = 1
			}
			if video != 1 || audio != wantAudio {
				t.Errorf("tracce: %d video, %d audio", video, audio)
			}
			if d, _ := strconv.ParseFloat(p.Format.Duration, 64); d < 1.45 || d > 1.6 {
				t.Errorf("durata %s", p.Format.Duration)
			}
			// nella cartella d'uscita solo il video, niente file provvisori
			if entries, _ := os.ReadDir(outDir); len(entries) != 1 {
				t.Errorf("cartella d'uscita: %v", entries)
			}
			emptyDir(t, tmp)
			noLeftovers(t, before)
		})
	}
}

func TestRenderCancel(t *testing.T) {
	needPrograms(t)
	before := leftovers(t)
	tmp := t.TempDir()
	out := filepath.Join(t.TempDir(), "recap.mp4")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := Render(ctx, nil, recap.Fixture(recap.FixtureNoStamps), Options{
		Player: os.DirFS(playerDir), Output: out, Music: true, TempDir: tmp,
		Progress: func(done, _ int) {
			if done == 10 {
				cancel()
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errore %v, voluto context.Canceled", err)
	}
	for _, f := range []string{out, out + ".part"} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s non deve esistere: %v", f, err)
		}
	}
	emptyDir(t, tmp)
	noLeftovers(t, before)
}

func TestRenderFFmpegError(t *testing.T) {
	needPrograms(t)
	before := leftovers(t)
	tmp := t.TempDir()
	// una cartella che non esiste: ffmpeg non apre il file e si ferma
	out := filepath.Join(t.TempDir(), "manca", "recap.mp4")
	_, err := Render(t.Context(), nil, recap.Fixture(recap.FixtureNoStamps), Options{
		Player: os.DirFS(playerDir), Output: out, TempDir: tmp, MaxFrames: 30,
	})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg") || !strings.Contains(err.Error(), "No such file or directory") {
		t.Fatalf("l'errore deve riportare lo stderr di ffmpeg: %v", err)
	}
	emptyDir(t, tmp)
	noLeftovers(t, before)
}
