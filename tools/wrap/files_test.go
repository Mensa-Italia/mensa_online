package wrap

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

// storedNameRe riconosce i nomi che PocketBase da' davvero ai file, e non
// quelli di un altro file.
func TestStoredNameMatchesPocketBase(t *testing.T) {
	names := []string{
		"recap.js", "stamps.js", "player.css", "GothamBlack.ttf", "GothamMedium.ttf",
		"musica_recap.mp3", "mp4-muxer.js", "italy.json", "logo_mensa_italia.svg",
		"member2026_positivo.webp", "a.js", "x.tar.gz", "Nome Con Spazi.PNG",
		strings.Repeat("lungo", 30) + ".js",
	}
	for _, name := range names {
		for range 5 {
			f, err := filesystem.NewFileFromBytes([]byte("x"), name)
			if err != nil {
				t.Fatal(err)
			}
			if !storedNameRe(name).MatchString(f.Name) {
				t.Errorf("%s salvato come %s: non riconosciuto", name, f.Name)
			}
		}
	}

	others := map[string]string{
		"recap.js":        "recap_extra_abcdefghij.js",
		"stamps.js":       "recap_abcdefghij.js",
		"player.css":      "player_abcdefghij.js",
		"GothamBlack.ttf": "gotham_medium_abcdefghij.ttf",
		"italy.json":      "italy_abcdefghi.json",
	}
	for name, stored := range others {
		if storedNameRe(name).MatchString(stored) {
			t.Errorf("%s non e' %s", stored, name)
		}
	}
}

func TestAssetFileAndURL(t *testing.T) {
	app := newApp(t)
	c, _ := app.FindCollectionByNameOrId(Table)
	r := core.NewRecord(c)
	r.Set(FieldAssets, []string{"recap_aaaaaaaaaa.js", "stamps_bbbbbbbbbb.js", "gotham_black_cccccccccc.ttf", "musica_recap_dddddddddd.mp3"})

	cases := map[string]string{
		"recap.js":              "recap_aaaaaaaaaa.js",
		"stamps.js":             "stamps_bbbbbbbbbb.js",
		"GothamBlack.ttf":       "gotham_black_cccccccccc.ttf",
		"fonts/GothamBlack.ttf": "gotham_black_cccccccccc.ttf",
		"musica_recap.mp3":      "musica_recap_dddddddddd.mp3",
	}
	for name, want := range cases {
		if got, ok := AssetFile(r, name); !ok || got != want {
			t.Errorf("%s: got %q %v, want %q", name, got, ok, want)
		}
	}
	for _, name := range []string{"player.css", "", "/", "recap.mjs"} {
		if got, ok := AssetFile(r, name); ok {
			t.Errorf("%q: trovato %q", name, got)
		}
	}

	if got, want := AssetURL("w1", "fonts/Gotham Black.ttf", "gotham_black_cccccccccc.ttf"),
		"/api/cs/wrap/w1/assets/Gotham%20Black.ttf?v=gotham_black_cccccccccc.ttf"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAssetContentType(t *testing.T) {
	cases := map[string]string{
		"recap.js": "text/javascript", "player.css": "text/css", "italy.json": "application/json",
		"GothamBlack.ttf": "font/ttf", "x.woff2": "font/woff2", "logo.svg": "image/svg+xml",
		"musica.mp3": "audio/mpeg", "m.webp": "image/webp", "p.PNG": "image/png",
	}
	for name, want := range cases {
		if got := AssetContentType(name); !strings.HasPrefix(got, want) {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

func TestImageSignature(t *testing.T) {
	app := newApp(t)
	now := mustTime(t, "2027-01-10T10:00:00Z")
	p := "/api/files/stamp/abc123/timbro_x.png"

	urls, err := imageURLs(app, "w1", []string{p, "/api/files/users/u/avatar.png", ""}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(urls) != 1 {
		t.Fatalf("si firmano solo le immagini dei timbri: %v", urls)
	}
	u, err := url.Parse(urls[p])
	if err != nil || u.Path != "/api/cs/wrap/w1/image" {
		t.Fatalf("url %q (%v)", urls[p], err)
	}
	q := u.Query()
	if q.Get("path") != p {
		t.Fatalf("path %q", q.Get("path"))
	}
	exp, sig := q.Get("exp"), q.Get("sig")

	if err := VerifyImage(app, "w1", p, exp, sig, now); err != nil {
		t.Fatalf("link appena firmato: %v", err)
	}
	if err := VerifyImage(app, "w1", p, exp, sig, now.Add(ImageTTL-time.Second)); err != nil {
		t.Fatalf("poco prima della scadenza: %v", err)
	}
	bad := []struct {
		name              string
		wrap, p, exp, sig string
		at                time.Time
	}{
		{"scaduto", "w1", p, exp, sig, now.Add(ImageTTL)},
		{"altro wrap", "w2", p, exp, sig, now},
		{"altro file", "w1", "/api/files/stamp/abc123/altro.png", exp, sig, now},
		{"scadenza allungata", "w1", p, "99999999999", sig, now},
		{"scadenza illeggibile", "w1", p, "domani", sig, now},
		{"firma alterata", "w1", p, exp, strings.Repeat("0", len(sig)), now},
		{"firma vuota", "w1", p, exp, "", now},
		{"non e' un timbro", "w1", "/api/files/users/u/avatar.png", exp, sig, now},
	}
	for _, b := range bad {
		if err := VerifyImage(app, b.wrap, b.p, b.exp, b.sig, b.at); !errors.Is(err, ErrBadSignature) {
			t.Errorf("%s: %v", b.name, err)
		}
	}

	// la firma dipende dal segreto dei file token dei soci: rigenerato
	// quello, i link vecchi non valgono piu'
	users, _ := app.FindCollectionByNameOrId("users")
	users.FileToken.Secret = strings.Repeat("s", 50)
	if err := app.Save(users); err != nil {
		t.Fatal(err)
	}
	if err := VerifyImage(app, "w1", p, exp, sig, now); !errors.Is(err, ErrBadSignature) {
		t.Errorf("segreto cambiato: %v", err)
	}
}
