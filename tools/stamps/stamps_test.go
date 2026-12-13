package stamps

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	_ "mensadb/migrations"

	"github.com/pocketbase/pocketbase/core"
)

// DB PocketBase vero con lo schema di produzione, Gemini sostituito.
func newTestApp(t *testing.T) (core.App, *[]string) {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}

	var calls []string
	old := generateImage
	generateImage = func(prompt string, ink Ink) ([]byte, error) {
		calls = append(calls, string(ink)+"|"+prompt)
		return pngOf(ink.color()), nil
	}
	t.Cleanup(func() { generateImage = old })
	return app, &calls
}

// pngOf: sfondo trasparente con un quadrato pieno del colore dato.
func pngOf(c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 16; y < 48; y++ {
		for x := 16; x < 48; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func mkEvent(t *testing.T, app core.App, name, desc string, national bool) *core.Record {
	t.Helper()
	coll, err := app.FindCollectionByNameOrId("events")
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(coll)
	r.Set("name", name)
	r.Set("description", desc)
	r.Set("is_national", national)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCreateSavesStampAndSecret(t *testing.T) {
	app, calls := newTestApp(t)

	got, err := Create(app, "prompt libero", "Raduno 2027", InkGold)
	if err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0] != "gold|prompt libero" {
		t.Fatalf("chiamate a Gemini = %v", *calls)
	}
	if got.Stamp.GetString("description") != "Raduno 2027" || got.Stamp.GetString("image") == "" {
		t.Fatalf("timbro salvato male: %v", got.Stamp)
	}
	code, err := FindCode(app, got.Stamp.Id)
	if err != nil || code == "" || code != got.Code {
		t.Fatalf("codice = %q (%v), atteso %q", code, err, got.Code)
	}
	if img, err := ReadImage(app, got.Stamp); err != nil || DetectInk(img) != InkGold {
		t.Fatalf("immagine riletta: ink=%q err=%v", DetectInk(img), err)
	}
}

func TestRegenerateUsesEventRule(t *testing.T) {
	app, calls := newTestApp(t)
	mkEvent(t, app, "Cena sociale Bologna", "Quiz e giochi", true)

	created, err := Create(app, "x", "Cena sociale Bologna", InkBlack)
	if err != nil {
		t.Fatal(err)
	}
	oldImage := created.Stamp.GetString("image")
	*calls = nil

	// colore vuoto: regola automatica, l'evento e` nazionale -> rosso
	regen, err := Regenerate(app, created.Stamp, "")
	if err != nil {
		t.Fatal(err)
	}
	if regen.Event == nil || regen.Ink != InkRed {
		t.Fatalf("evento=%v ink=%q, attesi evento trovato e rosso", regen.Event, regen.Ink)
	}
	if want := "red|Cena sociale Bologna\n\n\nQuiz e giochi"; (*calls)[0] != want {
		t.Fatalf("prompt = %q, atteso %q", (*calls)[0], want)
	}

	// colore esplicito: vince sulla regola, il codice non cambia
	if _, err := Regenerate(app, created.Stamp, InkGold); err != nil {
		t.Fatal(err)
	}
	saved, _ := app.FindRecordById("stamp", created.Stamp.Id)
	if saved.GetString("image") == oldImage {
		t.Fatal("immagine non sostituita")
	}
	if code, _ := FindCode(app, saved.Id); code != created.Code {
		t.Fatalf("codice cambiato: %q -> %q", created.Code, code)
	}
	if img, _ := ReadImage(app, saved); DetectInk(img) != InkGold {
		t.Fatal("la nuova immagine non e` oro")
	}
}

func TestRegenerateWithoutEvent(t *testing.T) {
	app, calls := newTestApp(t)

	created, err := Create(app, "x", "Timbro libero", InkBlack)
	if err != nil {
		t.Fatal(err)
	}
	*calls = nil

	regen, err := Regenerate(app, created.Stamp, "")
	if err != nil {
		t.Fatal(err)
	}
	if regen.Event != nil || regen.Ink != InkBlack || (*calls)[0] != "black|Timbro libero" {
		t.Fatalf("evento=%v ink=%q chiamata=%q", regen.Event, regen.Ink, (*calls)[0])
	}
}

func TestDetectInk(t *testing.T) {
	cases := map[string]struct {
		c    color.NRGBA
		want Ink
	}{
		"nero":          {color.NRGBA{10, 10, 10, 255}, InkBlack},
		"rosso":         {color.NRGBA{230, 20, 20, 255}, InkRed},
		"oro a mano":    {color.NRGBA{201, 162, 39, 255}, InkGold},
		"oro generato":  {color.NRGBA{212, 175, 55, 255}, InkGold},
		"rosso scurito": {color.NRGBA{160, 10, 10, 255}, InkRed},
	}
	for name, tc := range cases {
		if got := DetectInk(pngOf(tc.c)); got != tc.want {
			t.Errorf("%s: %q, atteso %q", name, got, tc.want)
		}
	}
	if got := DetectInk([]byte("non un'immagine")); got != "" {
		t.Errorf("immagine illeggibile: %q", got)
	}
}
