package wrap

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

type warnings []string

func (w *warnings) add(msg, handle string) { *w = append(*w, handle) }

func fillT(t *testing.T, page string, h Handle) string {
	t.Helper()
	out, err := Fill(page, h)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Il JSON intero non chiude lo <script> che lo contiene, anche se i dati
// contengono "</script>", e si rilegge uguale.
func TestFillDataIsSafeInScript(t *testing.T) {
	data := map[string]any{
		"name":  `Anna </script><script>alert(1)</script> & co`,
		"sep":   "a\u2028b\u2029c",
		"count": 3,
	}
	out := fillT(t, `<script type="application/json">{{wrap:data}}</script>`, Handle{Data: data})
	inner := strings.TrimSuffix(strings.TrimPrefix(out, `<script type="application/json">`), `</script>`)
	if strings.Contains(strings.ToLower(inner), "</script") || strings.ContainsAny(inner, "<>&\u2028\u2029") {
		t.Fatalf("JSON non sicuro dentro lo script: %s", inner)
	}
	var back map[string]any
	if err := json.Unmarshal([]byte(inner), &back); err != nil {
		t.Fatal(err)
	}
	if back["name"] != data["name"] || back["sep"] != data["sep"] || back["count"] != float64(3) {
		t.Fatalf("riletto diverso: %v", back)
	}
}

func TestFillDataNil(t *testing.T) {
	if got := fillT(t, "{{wrap:data}}", Handle{}); got != "null" {
		t.Fatalf("got %q", got)
	}
}

func TestFillDataPath(t *testing.T) {
	data := map[string]any{
		"year":   2026,
		"ratio":  0.25,
		"active": true,
		"none":   nil,
		"member": map[string]any{"name": `<b>Anna</b> & "Bea"`},
		"stamps": []any{
			map[string]any{"title": "Primo"},
			map[string]any{"title": "Secondo"},
		},
		"months": []int{1, 2},
		"empty":  map[string]any{},
		"2":      "chiave numerica",
	}
	cases := map[string]string{
		"{{wrap:data.year}}":           "2026",
		"{{wrap:data.ratio}}":          "0.25",
		"{{wrap:data.active}}":         "true",
		"{{wrap:data.none}}":           "",
		"{{wrap:data.member.name}}":    "&lt;b&gt;Anna&lt;/b&gt; &amp; &#34;Bea&#34;",
		"{{wrap:data.stamps.1.title}}": "Secondo",
		"{{wrap:data.stamps.0.title}}": "Primo",
		"{{wrap:data.months}}":         "[1,2]",
		"{{wrap:data.empty}}":          "{}",
		"{{wrap:data.2}}":              "chiave numerica",
		// percorsi inesistenti
		"{{wrap:data.missing}}":           "",
		"{{wrap:data.member.missing}}":    "",
		"{{wrap:data.stamps.2.title}}":    "",
		"{{wrap:data.stamps.-1.title}}":   "",
		"{{wrap:data.stamps.01.title}}":   "",
		"{{wrap:data.stamps.x}}":          "",
		"{{wrap:data.year.deeper}}":       "",
		"{{wrap:data.member..name}}":      "",
		"{{wrap:data.}}":                  "",
		"x{{wrap:data.year}}y{{wrap:id}}": "x2026yW1",
	}
	for page, want := range cases {
		var w warnings
		got := fillT(t, page, Handle{ID: "W1", Data: data, Warn: w.add})
		if got != want {
			t.Errorf("%s: got %q, want %q", page, got, want)
		}
		if len(w) > 0 {
			t.Errorf("%s: un percorso inesistente non e' un avviso: %v", page, w)
		}
	}
}

func TestFillImages(t *testing.T) {
	if got := fillT(t, "{{wrap:images}}", Handle{}); got != "{}" {
		t.Fatalf("senza immagini: %q", got)
	}
	imgs := map[string]string{"/api/files/stamp/a/b.png": "/api/cs/wrap/w/image?path=x&sig=</script>"}
	got := fillT(t, "{{wrap:images}}", Handle{Images: imgs})
	if strings.ContainsAny(got, "<>&") {
		t.Fatalf("JSON non sicuro: %s", got)
	}
	var back map[string]string
	if err := json.Unmarshal([]byte(got), &back); err != nil || !reflect.DeepEqual(back, imgs) {
		t.Fatalf("riletto %v (%v)", back, err)
	}
}

func TestFillAsset(t *testing.T) {
	var w warnings
	h := Handle{
		Asset: func(name string) (string, bool) {
			if name == "recap.js" {
				return "/api/cs/wrap/w/assets/recap.js?v=a&b", true
			}
			return "", false
		},
		Warn: w.add,
	}
	got := fillT(t, `<script src="{{wrap:asset.recap.js}}"></script><img src="{{wrap:asset.manca.png}}">`, h)
	want := `<script src="/api/cs/wrap/w/assets/recap.js?v=a&amp;b"></script><img src="">`
	if got != want {
		t.Fatalf("got %q", got)
	}
	if !reflect.DeepEqual([]string(w), []string{"{{wrap:asset.manca.png}}"}) {
		t.Fatalf("avvisi: %v", w)
	}
	// senza funzione degli asset: vuoto e avviso, niente panic
	w = nil
	if got := fillT(t, "{{wrap:asset.recap.js}}", Handle{Warn: w.add}); got != "" || len(w) != 1 {
		t.Fatalf("got %q, avvisi %v", got, w)
	}
}

func TestFillRowFields(t *testing.T) {
	got := fillT(t, "{{wrap:id}}|{{wrap:year}}|{{wrap:title}}", Handle{ID: "abc", Year: 2026, Title: `Il tuo <2026> & "noi"`})
	if want := "abc|2026|Il tuo &lt;2026&gt; &amp; &#34;noi&#34;"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFillUnknownHandles(t *testing.T) {
	var w warnings
	page := "a{{wrap:boh}}b{{wrap:}}c{{wrap:DATA}}d{{wrap:data x}}e{{ wrap:id }}f{{other:id}}"
	got := fillT(t, page, Handle{ID: "w", Warn: w.add})
	// le maniglie con spazi non sono maniglie: restano come sono
	if want := "abcd{{wrap:data x}}e{{ wrap:id }}f{{other:id}}"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if !reflect.DeepEqual([]string(w), []string{"{{wrap:boh}}", "{{wrap:}}", "{{wrap:DATA}}"}) {
		t.Fatalf("avvisi: %v", w)
	}
	// senza Warn non si rompe niente
	if got := fillT(t, "{{wrap:boh}}", Handle{}); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestFillLeavesNoHandles(t *testing.T) {
	page := "{{wrap:data}}{{wrap:data.a}}{{wrap:images}}{{wrap:asset.x.js}}{{wrap:id}}{{wrap:year}}{{wrap:title}}{{wrap:zzz}}"
	got := fillT(t, page, Handle{Data: map[string]any{"a": "{{wrap:id}}"}})
	// un valore dei dati che somiglia a una maniglia non si riempie di nuovo
	if want := `{"a":"{{wrap:id}}"}{{wrap:id}}{}`; !strings.HasPrefix(got, want) || strings.Count(got, "{{wrap:") != 2 {
		t.Fatalf("got %q", got)
	}
}

func TestFillMarshalError(t *testing.T) {
	if _, err := Fill("{{wrap:data}}", Handle{Data: make(chan int)}); err == nil {
		t.Fatal("dati non serializzabili: serve un errore")
	}
	// se la pagina non usa i dati, non serve serializzarli
	if _, err := Fill("{{wrap:id}}", Handle{Data: make(chan int)}); err != nil {
		t.Fatal(err)
	}
}

func TestAssetNames(t *testing.T) {
	page := `{{wrap:asset.recap.js}} {{wrap:asset.fonts/GothamBlack.ttf}} {{wrap:asset.recap.js}} {{wrap:asset.}} {{wrap:assetx.y}} {{wrap:asset.musica_recap.mp3}}`
	got := AssetNames(page)
	want := []string{"recap.js", "fonts/GothamBlack.ttf", "musica_recap.mp3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
