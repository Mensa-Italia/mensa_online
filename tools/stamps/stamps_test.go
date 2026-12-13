package stamps_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	_ "mensadb/migrations"
	"mensadb/tools/stamps"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// DB PocketBase vero con lo schema di produzione (migrazioni incluse, quindi
// anche stamp.event e stamp.ink), Gemini sostituito.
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
	restore := stamps.SetImageGenerator(func(prompt string, ink stamps.Ink) ([]byte, error) {
		calls = append(calls, string(ink)+"|"+prompt)
		return pngOf(stamps.InkColor(ink)), nil
	})
	t.Cleanup(restore)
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

var t0 = time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)

func dt(t time.Time) string {
	d, _ := types.ParseDateTime(t)
	return d.String()
}

// save crea un record; created, se dato, resta quello (SetRaw: l'autodate
// lo riscriverebbe).
func save(t *testing.T, app core.App, collection string, values map[string]any) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	for k, v := range values {
		if k == "created" {
			r.SetRaw(k, v)
			continue
		}
		r.Set(k, v)
	}
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func mkEvent(t *testing.T, app core.App, name string, created, whenStart time.Time, national bool) *core.Record {
	return save(t, app, "events", map[string]any{
		"name": name, "description": "Descrizione di " + name, "is_national": national,
		"created": dt(created), "when_start": dt(whenStart),
	})
}

func mkStamp(t *testing.T, app core.App, description string, created time.Time) *core.Record {
	return save(t, app, "stamp", map[string]any{"description": description, "created": dt(created)})
}

var userSeq int

// redeem: un riscatto di un utente nuovo (stamp_users e` unico per timbro e
// utente).
func redeem(t *testing.T, app core.App, stamp *core.Record, at time.Time) {
	t.Helper()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	userSeq++
	u := core.NewRecord(users)
	u.SetEmail(fmt.Sprintf("socio%d@example.com", userSeq))
	u.SetPassword("password-di-prova")
	u.Set("username", fmt.Sprintf("socio%d", userSeq))
	u.Set("name", "Socio")
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	save(t, app, "stamp_users", map[string]any{"stamp": stamp.Id, "user": u.Id, "created": dt(at)})
}

func eventOf(t *testing.T, app core.App, stamp *core.Record) string {
	t.Helper()
	r, err := app.FindRecordById("stamp", stamp.Id)
	if err != nil {
		t.Fatal(err)
	}
	return r.GetString("event")
}

func TestCreateSavesStampSecretEventAndInk(t *testing.T) {
	app, calls := newTestApp(t)
	ev := mkEvent(t, app, "Raduno 2027", t0, t0.Add(48*time.Hour), false)

	got, err := stamps.Create(app, "prompt libero", "Raduno 2027", stamps.InkGold, ev.Id)
	if err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0] != "gold|prompt libero" {
		t.Fatalf("chiamate a Gemini = %v", *calls)
	}
	saved, _ := app.FindRecordById("stamp", got.Stamp.Id)
	if saved.GetString("event") != ev.Id || saved.GetString("ink") != "gold" || saved.GetString("image") == "" ||
		saved.GetString("prompt") != "prompt libero" {
		t.Fatalf("timbro salvato male: event=%q ink=%q image=%q", saved.GetString("event"), saved.GetString("ink"), saved.GetString("image"))
	}
	code, err := stamps.FindCode(app, got.Stamp.Id)
	if err != nil || code == "" || code != got.Code {
		t.Fatalf("codice = %q (%v), atteso %q", code, err, got.Code)
	}

	free, err := stamps.Create(app, "Ingresso nel consiglio", "Consiglio 2027", stamps.InkBlue, "")
	if err != nil {
		t.Fatal(err)
	}
	if free.Stamp.GetString("event") != "" {
		t.Fatal("il timbro libero non deve avere un evento")
	}
	if img, err := stamps.ReadImage(app, free.Stamp); err != nil || stamps.DetectInk(img) != stamps.InkBlue {
		t.Fatalf("immagine riletta: ink=%q err=%v", stamps.DetectInk(img), err)
	}
}

func TestRegenerateUsesLinkedEvent(t *testing.T) {
	app, calls := newTestApp(t)
	ev := mkEvent(t, app, "Cena sociale Bologna", t0, t0.Add(time.Hour), true)

	created, err := stamps.Create(app, "x", "Cena sociale Bologna", stamps.InkGold, ev.Id)
	if err != nil {
		t.Fatal(err)
	}
	oldImage := created.Stamp.GetString("image")
	*calls = nil

	// colore vuoto: quello salvato (oro), non la regola dell'evento (rosso)
	regen, err := stamps.Regenerate(app, created.Stamp, "")
	if err != nil {
		t.Fatal(err)
	}
	if regen.Event == nil || regen.Event.Id != ev.Id || regen.Ink != stamps.InkGold {
		t.Fatalf("evento=%v ink=%q", regen.Event, regen.Ink)
	}
	if want := "gold|Cena sociale Bologna\n\n\nDescrizione di Cena sociale Bologna"; (*calls)[0] != want {
		t.Fatalf("prompt = %q, atteso %q", (*calls)[0], want)
	}

	// colore esplicito: vince e viene salvato; il codice non cambia
	if _, err := stamps.Regenerate(app, created.Stamp, stamps.InkBlue); err != nil {
		t.Fatal(err)
	}
	saved, _ := app.FindRecordById("stamp", created.Stamp.Id)
	if saved.GetString("image") == oldImage || saved.GetString("ink") != "blue" {
		t.Fatalf("image=%q ink=%q", saved.GetString("image"), saved.GetString("ink"))
	}
	if code, _ := stamps.FindCode(app, saved.Id); code != created.Code {
		t.Fatalf("codice cambiato: %q -> %q", created.Code, code)
	}
}

// Un timbro libero non si aggancia piu` a un evento omonimo: usa il suo
// prompt, o la descrizione se il prompt e` vuoto.
func TestRegenerateFreeStamp(t *testing.T) {
	app, calls := newTestApp(t)
	mkEvent(t, app, "Festa", t0, t0, true)

	created, err := stamps.Create(app, "Torta con 50 candeline, coriandoli", "Festa", stamps.InkBlack, "")
	if err != nil {
		t.Fatal(err)
	}
	*calls = nil

	regen, err := stamps.Regenerate(app, created.Stamp, "")
	if err != nil {
		t.Fatal(err)
	}
	if regen.Event != nil || regen.Ink != stamps.InkBlack || (*calls)[0] != "black|Torta con 50 candeline, coriandoli" {
		t.Fatalf("evento=%v ink=%q chiamata=%q", regen.Event, regen.Ink, (*calls)[0])
	}
	if created.Stamp.GetString("description") != "Festa" {
		t.Fatalf("la descrizione di un timbro libero non si tocca: %q", created.Stamp.GetString("description"))
	}

	// prompt svuotato a mano: si torna alla descrizione
	created.Stamp.Set("prompt", "")
	if _, err := stamps.Regenerate(app, created.Stamp, ""); err != nil {
		t.Fatal(err)
	}
	if (*calls)[1] != "black|Festa" {
		t.Fatalf("chiamata = %q", (*calls)[1])
	}
}

// Evento modificato dopo il timbro: la rigenerazione prende nome e
// descrizione nuovi, e aggiorna anche il nome del timbro. Modificare
// l'evento da solo non rigenera niente.
func TestRegenerateAfterEventChange(t *testing.T) {
	app, calls := newTestApp(t)
	ev := mkEvent(t, app, "Cena", t0, t0, false)

	created, err := stamps.Create(app, stamps.EventPrompt(ev), "Cena", stamps.InkBlack, ev.Id)
	if err != nil {
		t.Fatal(err)
	}
	image := created.Stamp.GetString("image")

	ev.Set("name", "Cena di gala")
	ev.Set("description", "Con premiazione")
	if err := app.Save(ev); err != nil {
		t.Fatal(err)
	}
	if r, _ := app.FindRecordById("stamp", created.Stamp.Id); r.GetString("image") != image || r.GetString("description") != "Cena" || len(*calls) != 1 {
		t.Fatal("la modifica dell'evento non deve toccare il timbro")
	}

	if next, _ := stamps.PromptFor(app, created.Stamp); next != "Cena di gala\n\n\nCon premiazione" {
		t.Fatalf("PromptFor = %q", next)
	}
	if _, err := stamps.Regenerate(app, created.Stamp, ""); err != nil {
		t.Fatal(err)
	}
	saved, _ := app.FindRecordById("stamp", created.Stamp.Id)
	if saved.GetString("description") != "Cena di gala" || saved.GetString("prompt") != "Cena di gala\n\n\nCon premiazione" {
		t.Fatalf("description=%q prompt=%q", saved.GetString("description"), saved.GetString("prompt"))
	}
}

// Senza colore salvato (timbro vecchio) vale la regola dell'evento.
func TestRegenerateWithoutStoredInk(t *testing.T) {
	app, _ := newTestApp(t)
	ev := mkEvent(t, app, "Convegno", t0, t0, true)
	st := save(t, app, "stamp", map[string]any{"description": "Convegno", "event": ev.Id})

	regen, err := stamps.Regenerate(app, st, "")
	if err != nil {
		t.Fatal(err)
	}
	if regen.Ink != stamps.InkRed {
		t.Fatalf("ink = %q, atteso rosso (evento nazionale)", regen.Ink)
	}
}

func TestLinkEvents(t *testing.T) {
	app, _ := newTestApp(t)
	day := 24 * time.Hour

	// nome unico
	unico := mkEvent(t, app, "Gita al lago", t0, t0.Add(10*day), false)
	stUnico := mkStamp(t, app, "Gita al lago", t0.Add(time.Minute))

	// due "Aperitivo mensile": il timbro creato 90 secondi dopo il secondo
	// evento e` il suo, anche se il primo ha when_start piu` vicino
	ap1 := mkEvent(t, app, "Aperitivo mensile", t0, t0.Add(5*day), false)
	ap2 := mkEvent(t, app, "Aperitivo mensile", t0.Add(30*day), t0.Add(35*day), false)
	stAp1 := mkStamp(t, app, "Aperitivo mensile", t0.Add(40*time.Second))
	stAp2 := mkStamp(t, app, "Aperitivo mensile", t0.Add(30*day+90*time.Second))

	// due "Cena": timbro fatto a mano molto dopo, riscatti sulla prima
	cena1 := mkEvent(t, app, "Cena", t0, t0.Add(60*day), false)
	mkEvent(t, app, "Cena", t0.Add(day), t0.Add(120*day), false)
	stCena := mkStamp(t, app, "Cena", t0.Add(50*day))
	redeem(t, app, stCena, t0.Add(60*day+2*time.Hour))
	redeem(t, app, stCena, t0.Add(60*day+3*time.Hour))

	// due "Quiz": a mano, senza riscatti -> l'ultimo creato prima del timbro
	mkEvent(t, app, "Quiz", t0, t0.Add(day), false)
	quiz2 := mkEvent(t, app, "Quiz", t0.Add(10*day), t0.Add(11*day), false)
	stQuiz := mkStamp(t, app, "Quiz", t0.Add(20*day))

	// due "Torneo": timbro piu` vecchio di entrambi, niente riscatti -> ambiguo
	mkEvent(t, app, "Torneo", t0.Add(5*day), t0.Add(6*day), false)
	mkEvent(t, app, "Torneo", t0.Add(7*day), t0.Add(8*day), false)
	stTorneo := mkStamp(t, app, "Torneo", t0)

	// maiuscole e spazi non contano
	norm := mkEvent(t, app, "Serata  Giochi ", t0, t0, false)
	stNorm := mkStamp(t, app, "serata giochi", t0.Add(time.Minute))

	// nessun evento: timbro libero
	stLibero := mkStamp(t, app, "Ingresso nel consiglio", t0)

	// gia` collegato: non si tocca
	altro := mkEvent(t, app, "Altro", t0, t0, false)
	stGia := save(t, app, "stamp", map[string]any{"description": "Gita al lago", "event": altro.Id, "created": dt(t0)})

	report, err := stamps.LinkEvents(app)
	if err != nil {
		t.Fatal(err)
	}

	want := map[*core.Record]string{
		stUnico: unico.Id, stAp1: ap1.Id, stAp2: ap2.Id, stCena: cena1.Id,
		stQuiz: quiz2.Id, stTorneo: "", stNorm: norm.Id, stLibero: "", stGia: altro.Id,
	}
	for st, ev := range want {
		if got := eventOf(t, app, st); got != ev {
			t.Errorf("%q (%s): evento %q, atteso %q", st.GetString("description"), st.Id, got, ev)
		}
	}

	if report.OnlyCandidate != 2 || report.ByCreation != 2 || report.ByRedemptions != 1 ||
		report.ByPrecedingEvent != 1 || report.NoEvent != 1 ||
		len(report.Ambiguous) != 1 || report.Ambiguous[0] != stTorneo.Id {
		t.Errorf("report: %s %v", report, report.Ambiguous)
	}

	// rilanciato non cambia niente
	again, err := stamps.LinkEvents(app)
	if err != nil {
		t.Fatal(err)
	}
	if again.Linked() != 0 || len(again.Ambiguous) != 1 || again.NoEvent != 1 {
		t.Errorf("secondo giro: %s", again)
	}
}

func TestBackfillInk(t *testing.T) {
	app, _ := newTestApp(t)

	gold, err := stamps.Create(app, "x", "Oro", stamps.InkGold, "")
	if err != nil {
		t.Fatal(err)
	}
	// come un timbro vecchio: colore non salvato
	if _, err := app.DB().NewQuery("UPDATE stamp SET ink = '' WHERE id = {:id}").
		Bind(map[string]any{"id": gold.Stamp.Id}).Execute(); err != nil {
		t.Fatal(err)
	}
	mkStamp(t, app, "Senza immagine", t0)

	filled, failed, err := stamps.BackfillInk(app)
	if err != nil || filled != 1 || failed != 0 {
		t.Fatalf("filled=%d failed=%d err=%v", filled, failed, err)
	}
	if r, _ := app.FindRecordById("stamp", gold.Stamp.Id); r.GetString("ink") != "gold" {
		t.Fatalf("ink = %q", r.GetString("ink"))
	}
}

func TestDetectInk(t *testing.T) {
	cases := map[string]struct {
		c    color.NRGBA
		want stamps.Ink
	}{
		"nero":          {color.NRGBA{10, 10, 10, 255}, stamps.InkBlack},
		"rosso":         {color.NRGBA{230, 20, 20, 255}, stamps.InkRed},
		"oro a mano":    {color.NRGBA{201, 162, 39, 255}, stamps.InkGold},
		"oro generato":  {color.NRGBA{212, 175, 55, 255}, stamps.InkGold},
		"rosso scurito": {color.NRGBA{160, 10, 10, 255}, stamps.InkRed},
		"blu":           {color.NRGBA{30, 70, 200, 255}, stamps.InkBlue},
		"blu mensa":     {color.NRGBA{0, 114, 206, 255}, stamps.InkBlue},
	}
	for name, tc := range cases {
		if got := stamps.DetectInk(pngOf(tc.c)); got != tc.want {
			t.Errorf("%s: %q, atteso %q", name, got, tc.want)
		}
	}
	if got := stamps.DetectInk([]byte("non un'immagine")); got != "" {
		t.Errorf("immagine illeggibile: %q", got)
	}
}
