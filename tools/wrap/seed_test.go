package wrap

import (
	"encoding/json"
	"io"
	"net/url"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"mensadb/tools/recap"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

func fileNames(files []*filesystem.File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.OriginalName)
	}
	return out
}

func readFile(t *testing.T, f *filesystem.File) string {
	t.Helper()
	r, err := f.Reader.Open()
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

func TestFindAssets(t *testing.T) {
	srcs := []source{
		{label: "modello", fsys: fstest.MapFS{
			"index.html": {Data: []byte("pagina")},
			"stamps.js":  {Data: []byte("stamps del modello")},
			"extra.css":  {Data: []byte("css")},
		}, skip: func(p string) bool { return p == "index.html" }},
		{label: "lettore", fsys: fstest.MapFS{
			"recap.js":              {Data: []byte("motore")},
			"stamps.js":             {Data: []byte("stamps del lettore")},
			"fonts/GothamBlack.ttf": {Data: []byte("carattere")},
			"data/italy.json":       {Data: []byte("{}")},
		}},
		{label: "musica", files: map[string][]byte{"musica_recap.mp3": []byte("mp3")}},
	}

	page := `{{wrap:asset.recap.js}}{{wrap:asset.stamps.js}}{{wrap:asset.GothamBlack.ttf}}{{wrap:asset.data/italy.json}}{{wrap:asset.musica_recap.mp3}}{{wrap:asset.recap.js}}{{wrap:data}}`
	files, err := findAssets(page, srcs)
	if err != nil {
		t.Fatal(err)
	}
	got := fileNames(files)
	want := []string{"recap.js", "stamps.js", "GothamBlack.ttf", "italy.json", "musica_recap.mp3"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// a parita' di nome vince il modello
	if s := readFile(t, files[1]); s != "stamps del modello" {
		t.Errorf("stamps.js: %q", s)
	}
	if s := readFile(t, files[2]); s != "carattere" {
		t.Errorf("GothamBlack.ttf dalla sottocartella: %q", s)
	}

	// index.html del modello non e' un asset; i nomi mancanti finiscono tutti
	// nell'errore
	_, err = findAssets(`{{wrap:asset.index.html}}{{wrap:asset.recap.js}}{{wrap:asset.manca.png}}`, srcs)
	if err == nil || !strings.Contains(err.Error(), "index.html, manca.png") {
		t.Fatalf("errore: %v", err)
	}

	// una pagina senza asset non ne chiede
	if files, err := findAssets("<p>niente</p>", srcs); err != nil || len(files) != 0 {
		t.Fatalf("got %v (%v)", files, err)
	}
}

// Le sorgenti vere: il lettore e la musica si trovano per nome (la pagina
// vera qui non conta, si usa una pagina di prova).
func TestRealSources(t *testing.T) {
	page := `{{wrap:asset.recap.js}}{{wrap:asset.stamps.js}}{{wrap:asset.player.css}}{{wrap:asset.GothamBlack.ttf}}{{wrap:asset.GothamMedium.ttf}}{{wrap:asset.italy.json}}{{wrap:asset.logo_mensa_italia.svg}}{{wrap:asset.member2026_positivo.webp}}{{wrap:asset.musica_recap.mp3}}`
	files, err := TemplateAssets(page)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 9 {
		t.Fatalf("got %v", fileNames(files))
	}
	for _, f := range files {
		if f.Size == 0 {
			t.Errorf("%s vuoto", f.OriginalName)
		}
	}
	if _, err := TemplateAssets(`{{wrap:asset.index.html}}`); err == nil {
		t.Error("index.html del modello non e' un asset")
	}
	if _, err := Template(); err != nil {
		t.Error(err)
	}
}

// fakeModel sostituisce il modello per la durata del test.
func fakeModel(t *testing.T, page string, assets map[string]string) {
	t.Helper()
	prev := LoadModel
	t.Cleanup(func() { LoadModel = prev })
	LoadModel = func() (string, []*filesystem.File, error) {
		names := make([]string, 0, len(assets))
		for n := range assets {
			names = append(names, n)
		}
		sort.Strings(names)
		var files []*filesystem.File
		for _, n := range names {
			f, err := filesystem.NewFileFromBytes([]byte(assets[n]), n)
			if err != nil {
				return "", nil, err
			}
			files = append(files, f)
		}
		return page, files, nil
	}
}

func TestEnsureInitial(t *testing.T) {
	app := newApp(t)
	fakeModel(t, `<script src="{{wrap:asset.recap.js}}"></script>`, map[string]string{"recap.js": "motore", "musica_recap.mp3": "mp3"})

	created, err := EnsureInitial(app)
	if err != nil || !created {
		t.Fatalf("prima volta: %v %v", created, err)
	}
	created, err = EnsureInitial(app)
	if err != nil || created {
		t.Fatalf("seconda volta: %v %v", created, err)
	}
	recs, err := app.FindAllRecords(Table)
	if err != nil || len(recs) != 1 {
		t.Fatalf("righe: %d (%v)", len(recs), err)
	}
	r := recs[0]
	if r.GetInt(FieldYear) != InitialYear || r.GetString(FieldTitle) != "Il tuo 2026 in Mensa" {
		t.Errorf("riga: %v %q", r.GetInt(FieldYear), r.GetString(FieldTitle))
	}
	if !r.GetDateTime(FieldStart).IsZero() || !r.GetDateTime(FieldEnd).IsZero() || !r.GetDateTime(FieldNotified).IsZero() {
		t.Error("start, end e notified devono restare vuoti")
	}
	if InWindow(r, time.Now()) {
		t.Error("senza date nessuno lo vede")
	}
	if !strings.Contains(r.GetString(FieldHTML), "{{wrap:asset.recap.js}}") {
		t.Errorf("html: %q", r.GetString(FieldHTML))
	}
	for _, name := range []string{"recap.js", "musica_recap.mp3"} {
		if _, ok := AssetFile(r, name); !ok {
			t.Errorf("asset %s mancante: %v", name, r.GetStringSlice(FieldAssets))
		}
	}

	// un wrap del 2026 gia' presente (anche fatto a mano) blocca la semina
	app2 := newApp(t)
	newWrap(t, app2, InitialYear, time.Time{}, time.Time{})
	if created, err := EnsureInitial(app2); err != nil || created {
		t.Fatalf("wrap del 2026 gia' presente: %v %v", created, err)
	}
}

func TestSyncTemplate(t *testing.T) {
	app := newApp(t)
	fakeModel(t, "v1 {{wrap:asset.recap.js}}", map[string]string{"recap.js": "motore v1"})
	if _, err := EnsureInitial(app); err != nil {
		t.Fatal(err)
	}
	r, err := app.FindFirstRecordByFilter(Table, "year = 2026")
	if err != nil {
		t.Fatal(err)
	}
	start := mustTime(t, "2027-01-06T08:00:00Z")
	r.Set(FieldTitle, "Titolo scelto")
	r.Set(FieldStart, start)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	oldStored, _ := AssetFile(r, "recap.js")

	fakeModel(t, "v2 {{wrap:asset.recap.js}}{{wrap:asset.player.css}}", map[string]string{"recap.js": "motore v2", "player.css": "css"})
	if err := SyncTemplate(app, r); err != nil {
		t.Fatal(err)
	}
	r, _ = app.FindRecordById(Table, r.Id)
	if !strings.HasPrefix(r.GetString(FieldHTML), "v2 ") {
		t.Errorf("html non riallineato: %q", r.GetString(FieldHTML))
	}
	if r.GetString(FieldTitle) != "Titolo scelto" || !r.GetDateTime(FieldStart).Time().Equal(start) {
		t.Error("titolo e date devono restare")
	}
	newStored, ok := AssetFile(r, "recap.js")
	if !ok || newStored == oldStored || len(r.GetStringSlice(FieldAssets)) != 2 {
		t.Errorf("asset: %v (prima %s)", r.GetStringSlice(FieldAssets), oldStored)
	}

	// il file vecchio non c'e' piu' nello storage, il nuovo si'
	fsys, err := app.NewFilesystem()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fsys.Close() }()
	if ok, _ := fsys.Exists(r.BaseFilesPath() + "/" + oldStored); ok {
		t.Error("il file vecchio e' rimasto")
	}
	if ok, _ := fsys.Exists(r.BaseFilesPath() + "/" + newStored); !ok {
		t.Error("il file nuovo non c'e'")
	}
}

func TestRender(t *testing.T) {
	app := newApp(t)
	fakeModel(t, "", nil)
	prev := BuildRecap
	t.Cleanup(func() { BuildRecap = prev })
	var calls int
	BuildRecap = func(_ core.App, userID string, year int) (*recap.Recap, error) {
		calls++
		return &recap.Recap{Year: year, Stamps: []recap.Stamp{
			{Image: "/api/files/stamp/s1/a.png"}, {Image: ""}, {Image: "/api/files/stamp/s2/b.png"},
		}}, nil
	}

	w := newWrap(t, app, 2026, time.Time{}, time.Time{})
	f, _ := filesystem.NewFileFromBytes([]byte("motore"), "recap.js")
	w.Set(FieldAssets, []*filesystem.File{f})
	w.Set(FieldHTML, `<title>{{wrap:title}} {{wrap:year}}</title><script src="{{wrap:asset.recap.js}}"></script>`+
		`<script type="application/json">{{wrap:data}}</script><script type="application/json">{{wrap:images}}</script>{{wrap:data.year}}`)
	if err := app.Save(w); err != nil {
		t.Fatal(err)
	}

	now := mustTime(t, "2027-01-10T10:00:00Z")
	out, err := Render(app, w, "4001", now)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "{{wrap:") {
		t.Fatalf("maniglie rimaste: %s", out)
	}
	stored, _ := AssetFile(w, "recap.js")
	for _, want := range []string{
		"<title>Wrap di prova 2026</title>",
		`src="/api/cs/wrap/` + w.Id + `/assets/recap.js?v=` + stored + `"`,
		`"year":2026`,
		`/api/files/stamp/s1/a.png`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("manca %q in %s", want, out)
		}
	}
	// le immagini hanno un link firmato valido
	i := strings.Index(out, `"/api/files/stamp/s2/b.png":"`)
	if i < 0 {
		t.Fatalf("immagine s2 mancante: %s", out)
	}
	rest := out[i+len(`"/api/files/stamp/s2/b.png":"`):]
	var link string // stringa JSON: & e' scritto come \u0026
	if err := json.Unmarshal([]byte(`"`+rest[:strings.Index(rest, `"`)]+`"`), &link); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if err := VerifyImage(app, w.Id, q.Get("path"), q.Get("exp"), q.Get("sig"), now); err != nil {
		t.Errorf("link %s: %v", link, err)
	}

	// una pagina che non usa i dati non calcola il recap
	calls = 0
	w.Set(FieldHTML, "{{wrap:title}}")
	if out, err := Render(app, w, "4001", now); err != nil || out != "Wrap di prova" || calls != 0 {
		t.Errorf("got %q %v, calcoli %d", out, err, calls)
	}

	// l'errore del calcolo torna cosi' com'e'
	BuildRecap = func(core.App, string, int) (*recap.Recap, error) { return nil, recap.ErrUserNotFound }
	w.Set(FieldHTML, "{{wrap:data}}")
	if _, err := Render(app, w, "9999", now); err != recap.ErrUserNotFound {
		t.Errorf("errore: %v", err)
	}
}
