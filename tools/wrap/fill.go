package wrap

import (
	"bytes"
	"encoding/json"
	"html"
	"regexp"
	"strconv"
	"strings"
)

// Le maniglie della pagina: {{wrap:NOME}}, vedi Fill.
var handleRe = regexp.MustCompile(`\{\{wrap:([^{}\s]*)\}\}`)

// Handle e' quello che serve per riempire le maniglie di una pagina.
type Handle struct {
	ID    string
	Year  int
	Title string
	// Data e' il recap del socio (recap.Recap o qualunque valore che si
	// serializza nel JSON del contratto). nil = null.
	Data any
	// Images: path dell'immagine nel recap (Stamp.Image) -> URL da cui la
	// pagina la carica.
	Images map[string]string
	// Asset da' l'URL del file in assets con quel nome originale; false se
	// il wrap non ce l'ha.
	Asset func(name string) (string, bool)
	// Warn riceve le maniglie che diventano stringa vuota per un errore di
	// chi ha scritto la pagina (sconosciute, asset che non c'e'). Puo'
	// essere nil.
	Warn func(msg, handle string)
}

// Fill sostituisce nella pagina le maniglie {{wrap:NOME}}:
//
//   - data: il JSON intero di h.Data, sicuro dentro
//     <script type="application/json"> (<, > e & diventano < ...);
//   - data.PERCORSO: un valore solo, per percorso a punti (indici numerici
//     per gli array), con escape HTML; percorso inesistente = vuoto. Un
//     oggetto o un array diventano il loro JSON;
//   - images: il JSON di h.Images (mai null: {} se vuota);
//   - asset.NOMEFILE: l'URL del file, con escape HTML;
//   - id, year, title: i campi della riga, con escape HTML.
//
// Una maniglia sconosciuta diventa vuota e finisce in h.Warn.
func Fill(page string, h Handle) (string, error) {
	var (
		dataJSON []byte
		tree     any
		treeErr  error
		treeDone bool
	)
	data := func() ([]byte, error) {
		if dataJSON == nil {
			b, err := marshalHTMLSafe(h.Data)
			if err != nil {
				return nil, err
			}
			dataJSON = b
		}
		return dataJSON, nil
	}
	parsed := func() (any, error) {
		if !treeDone {
			treeDone = true
			b, err := data()
			if err != nil {
				treeErr = err
				return nil, err
			}
			d := json.NewDecoder(bytes.NewReader(b))
			d.UseNumber()
			treeErr = d.Decode(&tree)
		}
		return tree, treeErr
	}
	warn := func(msg, handle string) {
		if h.Warn != nil {
			h.Warn(msg, handle)
		}
	}

	var firstErr error
	out := handleRe.ReplaceAllStringFunc(page, func(m string) string {
		name := handleRe.FindStringSubmatch(m)[1]
		switch {
		case name == "data":
			b, err := data()
			if err != nil {
				firstErr = err
				return ""
			}
			return string(b)
		case strings.HasPrefix(name, "data."):
			t, err := parsed()
			if err != nil {
				firstErr = err
				return ""
			}
			return html.EscapeString(scalar(lookup(t, strings.TrimPrefix(name, "data."))))
		case name == "images":
			imgs := h.Images
			if imgs == nil {
				imgs = map[string]string{}
			}
			b, err := marshalHTMLSafe(imgs)
			if err != nil {
				firstErr = err
				return ""
			}
			return string(b)
		case strings.HasPrefix(name, "asset."):
			file := strings.TrimPrefix(name, "asset.")
			if h.Asset != nil {
				if u, ok := h.Asset(file); ok {
					return html.EscapeString(u)
				}
			}
			warn("wrap: asset inesistente nella pagina", m)
			return ""
		case name == "id":
			return html.EscapeString(h.ID)
		case name == "year":
			return strconv.Itoa(h.Year)
		case name == "title":
			return html.EscapeString(h.Title)
		}
		warn("wrap: maniglia sconosciuta nella pagina", m)
		return ""
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

// AssetNames sono i NOMEFILE delle maniglie {{wrap:asset.NOMEFILE}} della
// pagina, una volta sola ciascuno, nell'ordine in cui compaiono.
func AssetNames(page string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range handleRe.FindAllStringSubmatch(page, -1) {
		name, ok := strings.CutPrefix(m[1], "asset.")
		if !ok || name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// marshalHTMLSafe e' json.Marshal, che gia' scrive <, >, &, U+2028 e U+2029
// come < ...: il risultato non chiude mai lo <script> che lo contiene.
func marshalHTMLSafe(v any) ([]byte, error) {
	return json.Marshal(v)
}

// lookup segue un percorso a punti nel JSON decodificato; nil se non c'e'.
func lookup(v any, path string) any {
	if path == "" {
		return nil
	}
	for _, part := range strings.Split(path, ".") {
		switch t := v.(type) {
		case map[string]any:
			next, ok := t[part]
			if !ok {
				return nil
			}
			v = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(t) || part != strconv.Itoa(i) {
				return nil
			}
			v = t[i]
		default:
			return nil
		}
	}
	return v
}

// scalar scrive un valore del JSON come testo: stringhe cosi' come sono,
// numeri come nel JSON, null come vuoto, oggetti e array come JSON.
func scalar(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
