package recapvideo

import (
	"errors"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// fakeLookPath fa finta che nel PATH ci siano solo i programmi in found.
func fakeLookPath(t *testing.T, found ...string) {
	t.Helper()
	old := lookPath
	lookPath = func(name string) (string, error) {
		if slices.Contains(found, name) {
			if strings.Contains(name, "/") {
				return name, nil
			}
			return "/usr/bin/" + name, nil
		}
		return "", exec.ErrNotFound
	}
	t.Cleanup(func() { lookPath = old })
}

func TestFindChromium(t *testing.T) {
	cases := []struct {
		name    string
		env     string
		found   []string
		want    string
		wantErr string
	}{
		{name: "dal PATH, alpine", found: []string{"chromium", "google-chrome"}, want: "/usr/bin/chromium"},
		{name: "dal PATH, debian", found: []string{"chromium-browser"}, want: "/usr/bin/chromium-browser"},
		{name: "dal PATH, chrome", found: []string{"google-chrome"}, want: "/usr/bin/google-chrome"},
		{name: "la variabile vince sul PATH", env: "/opt/chrome/chrome", found: []string{"chromium", "/opt/chrome/chrome"}, want: "/opt/chrome/chrome"},
		{name: "spazi intorno alla variabile", env: "  /opt/chrome/chrome ", found: []string{"/opt/chrome/chrome"}, want: "/opt/chrome/chrome"},
		{name: "variabile sbagliata: niente ripiego sul PATH", env: "/non/esiste", found: []string{"chromium"}, wantErr: "RECAP_CHROMIUM"},
		{name: "nessun Chromium", found: []string{"ffmpeg"}, wantErr: "nessuno fra chromium, chromium-browser, google-chrome"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fakeLookPath(t, c.found...)
			got, err := findChromium(c.env)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("errore %v, voluto uno che contiene %q", err, c.wantErr)
				}
				var ue *UnavailableError
				if !errors.As(err, &ue) || ue.Program != "Chromium" || !errors.Is(err, ErrUnavailable) {
					t.Fatalf("errore non tipizzato: %#v", err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("findChromium = %q, %v; voluto %q", got, err, c.want)
			}
		})
	}
}

func TestFindProgramsWithoutFFmpeg(t *testing.T) {
	oldEnv := chromiumEnv
	chromiumEnv = func() string { return "" }
	t.Cleanup(func() { chromiumEnv = oldEnv })
	fakeLookPath(t, "chromium", "nice")
	_, err := findPrograms()
	var ue *UnavailableError
	if !errors.As(err, &ue) || ue.Program != "ffmpeg" || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("senza ffmpeg: %v", err)
	}
	if err := Check(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Check senza ffmpeg: %v", err)
	}

	fakeLookPath(t, "chromium", "ffmpeg")
	p, err := findPrograms()
	if err != nil || p.nice != "" || p.ffmpeg != "/usr/bin/ffmpeg" {
		t.Fatalf("senza nice si va avanti senza: %+v, %v", p, err)
	}
}

func TestNiceCommand(t *testing.T) {
	path, args := niceCommand("/usr/bin/nice", "/usr/bin/ffmpeg", "-i", "x")
	if path != "/usr/bin/nice" || strings.Join(args, " ") != "/usr/bin/nice -n 19 /usr/bin/ffmpeg -i x" {
		t.Fatalf("con nice: %s %q", path, args)
	}
	path, args = niceCommand("", "/usr/bin/ffmpeg", "-i", "x")
	if path != "/usr/bin/ffmpeg" || strings.Join(args, " ") != "/usr/bin/ffmpeg -i x" {
		t.Fatalf("senza nice: %s %q", path, args)
	}
}

func TestFFmpegArgs(t *testing.T) {
	withMusic := strings.Join(ffmpegArgs(ffmpegJob{Frames: 1935, FPS: 30, Codec: "png", Music: "/tmp/m.mp3", Output: "/tmp/v.mp4.part"}), " ")
	want := "-hide_banner -loglevel error -y -f image2pipe -framerate 30 -c:v png -i pipe:0 " +
		"-i /tmp/m.mp3 -filter_complex [1:a]apad,atrim=0:64.500,asetpts=PTS-STARTPTS,afade=t=in:st=0:d=0.150," +
		"afade=t=out:st=62.700:d=1.800,loudnorm=I=-16:TP=-1.5:LRA=11,aresample=48000[a] -map 0:v -map [a] " +
		"-c:v libx264 -preset medium -crf 17 -pix_fmt yuv420p -r 30 -c:a aac -b:a 192k " +
		"-movflags +faststart -f mp4 /tmp/v.mp4.part"
	if withMusic != want {
		t.Fatalf("con musica:\n got %s\nwant %s", withMusic, want)
	}

	muted := strings.Join(ffmpegArgs(ffmpegJob{Frames: 45, FPS: 30, Codec: "mjpeg", Output: "/tmp/v.mp4"}), " ")
	want = "-hide_banner -loglevel error -y -f image2pipe -framerate 30 -c:v mjpeg -i pipe:0 -map 0:v " +
		"-c:v libx264 -preset medium -crf 17 -pix_fmt yuv420p -r 30 -an -movflags +faststart -f mp4 /tmp/v.mp4"
	if muted != want {
		t.Fatalf("muto:\n got %s\nwant %s", muted, want)
	}
}

func TestAudioFilterShortVideo(t *testing.T) {
	// un video piu` corto della dissolvenza: la dissolvenza parte da zero
	f := audioFilter(1)
	if !strings.Contains(f, "atrim=0:1.000,") || !strings.Contains(f, "afade=t=out:st=0.000:d=1.800") {
		t.Fatalf("filtro: %s", f)
	}
}

func TestTailBuffer(t *testing.T) {
	b := &tailBuffer{max: 8}
	_, _ = b.Write([]byte("0123456789"))
	_, _ = b.Write([]byte("ab"))
	if got := b.String(); got != "456789ab" {
		t.Fatalf("tail = %q", got)
	}
}

func TestPageServer(t *testing.T) {
	player := fstest.MapFS{"recap.js": {Data: []byte("// motore")}}
	srv, err := newPageServer(nil, player, []byte(`{"year":2026}`))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.close()

	if !strings.HasPrefix(srv.origin(), "http://127.0.0.1:") {
		t.Fatalf("il server deve ascoltare solo su 127.0.0.1: %s", srv.origin())
	}
	get := func(path string) (int, string) {
		t.Helper()
		res, err := http.Get(srv.origin() + path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	for path, want := range map[string]string{
		srv.prefix + "/recap.json":      `{"year":2026}`,
		srv.prefix + "/player/recap.js": "// motore",
	} {
		if code, body := get(path); code != 200 || body != want {
			t.Errorf("%s: %d %q", path, code, body)
		}
	}
	if code, body := get(srv.prefix + "/render.html"); code != 200 || !strings.Contains(body, `<script src="recap.js">`) {
		t.Errorf("render.html: %d", code)
	}
	if code, body := get(srv.prefix + "/render.js"); code != 200 || !strings.Contains(body, "window.recapReady") {
		t.Errorf("render.js: %d", code)
	}
	// senza il prefisso casuale non si vede niente
	for _, path := range []string{"/recap.json", "/player/recap.js", "/render.html", "/" + strings.Repeat("0", 32) + "/recap.json"} {
		if code, _ := get(path); code != 404 {
			t.Errorf("%s senza prefisso: %d", path, code)
		}
	}
	// senza app le immagini non ci sono: il motore disegna il timbro
	if code, _ := get(srv.prefix + "/image?path=/api/files/stamp/abc/x.png"); code != 404 {
		t.Errorf("immagine senza app: %d", code)
	}
	if m := srv.missed(); len(m) != 1 || m[0] != "/api/files/stamp/abc/x.png" {
		t.Errorf("immagini mancate: %q", m)
	}

	for u, want := range map[string]bool{
		srv.url():                             true,
		srv.origin() + "/":                    true,
		"data:image/png;base64,AAAA":          true,
		"blob:" + srv.origin() + "/abc":       true,
		"about:blank":                         true,
		"https://fonts.googleapis.com/x.css":  false,
		"http://127.0.0.1:1/x":                false,
		srv.origin() + ".evil.example/x":      false,
		"http://localhost" + srv.prefix + "/": false,
	} {
		if got := srv.allowed(u); got != want {
			t.Errorf("allowed(%q) = %v", u, got)
		}
	}
}

func TestRenderArguments(t *testing.T) {
	if _, err := Render(t.Context(), nil, nil, Options{Player: fstest.MapFS{}, Output: filepath.Join(t.TempDir(), "x.mp4")}); err == nil {
		t.Error("senza recap deve fallire")
	}
}
