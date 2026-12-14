package wrap

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/inflector"
)

// Come arrivano alla vista web dell'app i file della pagina e le immagini
// dei timbri. /api/files non va bene: vuole un'identita' (vedi main.go,
// OnFileDownloadRequest) e con S3 acceso risponde con un redirect verso il
// bucket, cioe' un'altra origine, che sporcherebbe il canvas e che per i
// caratteri vorrebbe CORS. Quindi due rotte sullo stesso host, senza
// autenticazione:
//
//   - asset: /api/cs/wrap/<id>/assets/<nome originale>?v=<nome salvato>. Sono
//     il motore, i caratteri, la musica: gli stessi file che la dashboard
//     serve gia' come estensione. Il nome salvato in v cambia a ogni
//     riallineamento al modello, quindi con v giusto la risposta si tiene in
//     cache a lungo, senza v (un percorso relativo chiesto dal motore) si
//     rivalida. Del percorso conta solo l'ultimo pezzo: "fonts/X.ttf" chiesto
//     relativo a un <base> sugli asset trova X.ttf;
//   - immagini dei timbri: /api/cs/wrap/<id>/image?path=...&exp=...&sig=...,
//     con una firma che vale ImageTTL. La pagina le carica tutte all'avvio.

// RoutePrefix e' la radice delle rotte del socio (main/api/cs).
const RoutePrefix = "/api/cs/wrap/"

// ImageTTL e' quanto vale il link firmato di un'immagine: largo, la pagina
// le scarica tutte appena aperta, ma un'app tenuta aperta a lungo non resta
// senza immagini se ricarica la pagina.
const ImageTTL = 12 * time.Hour

// stampImagePrefix: si firmano e si servono solo le immagini dei timbri, la
// forma di recap.Stamp.Image.
const stampImagePrefix = "/api/files/stamp/"

var (
	// ErrBadSignature: link dell'immagine scaduto, alterato o non di un timbro.
	ErrBadSignature = errors.New("wrap: link dell'immagine non valido")
	// ErrAssetNotFound: il wrap non ha un file con quel nome.
	ErrAssetNotFound = errors.New("wrap: asset non trovato")
)

// AssetURL e' l'URL del file stored (nome salvato da PocketBase) che nella
// pagina si chiama name (conta solo l'ultimo pezzo del percorso).
func AssetURL(wrapID, name, stored string) string {
	return RoutePrefix + wrapID + "/assets/" + url.PathEscape(path.Base(name)) + "?v=" + url.QueryEscape(stored)
}

// AssetFile trova tra gli assets del wrap il file salvato da PocketBase per
// il nome originale name (o per l'ultimo pezzo del percorso, se name ne ha
// uno). PocketBase non conserva il nome originale: lo salva come
// snakecase(nome)_<10 caratteri a caso><estensione>, quindi si cerca il file
// che ha quella forma.
func AssetFile(rec *core.Record, name string) (string, bool) {
	name = path.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == "/" {
		return "", false
	}
	re := storedNameRe(name)
	for _, stored := range rec.GetStringSlice(FieldAssets) {
		if re.MatchString(stored) {
			return stored, true
		}
	}
	return "", false
}

var extInvalidChars = regexp.MustCompile(`[^\w\.\*\-\+\=\#]+`)

// storedNameRe e' la forma del nome che PocketBase da' al file name
// (filesystem.normalizeName), con la parte casuale come jolly.
func storedNameRe(name string) *regexp.Regexp {
	if len(name) > 300 {
		name = name[len(name)-300:]
	}
	ext := extension(name)
	cleanExt := "." + strings.Trim(extInvalidChars.ReplaceAllString(ext, ""), ".")
	extPattern := regexp.QuoteMeta(cleanExt)
	if cleanExt == "." {
		// l'estensione PocketBase la ricava dal contenuto
		extPattern = `\.[A-Za-z0-9]+`
	}
	clean := inflector.Snakecase(strings.Trim(strings.TrimSuffix(name, ext), "."))
	namePattern := regexp.QuoteMeta(clean)
	switch {
	case len(clean) < 3:
		namePattern += `[a-z0-9]{10}`
	case len(clean) > 100:
		namePattern = regexp.QuoteMeta(clean[:100])
	}
	return regexp.MustCompile(`^` + namePattern + `_[a-z0-9]{10}` + extPattern + `$`)
}

// extension e' l'estensione come la intende PocketBase: anche doppia
// (".tar.gz").
func extension(name string) string {
	primary := strings.LastIndex(name, ".")
	if primary == -1 {
		return ""
	}
	if secondary := strings.LastIndex(name[:primary], "."); secondary >= 0 {
		return name[secondary:]
	}
	return name[primary:]
}

// AssetContentType e' il Content-Type di un asset dal suo nome: quello che
// lo storage ricava dal contenuto non basta (un .js o un .css diventano
// text/plain, e un foglio di stile text/plain il browser lo scarta).
func AssetContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".svg":
		return "image/svg+xml"
	case ".mp3":
		return "audio/mpeg"
	case ".html":
		return "text/html; charset=utf-8"
	}
	return mime.TypeByExtension(path.Ext(name))
}

// imageKey e' la chiave della firma delle immagini: ricavata dal segreto dei
// file token dei soci, che sta nel DB (vale su tutte le istanze e dopo un
// riavvio) e che PocketBase rigenera quando si invalidano i file token.
func imageKey(app core.App) ([]byte, error) {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return nil, fmt.Errorf("wrap: collection users: %w", err)
	}
	if users.FileToken.Secret == "" {
		return nil, errors.New("wrap: segreto dei file token dei soci vuoto")
	}
	k := sha256.Sum256([]byte("mensa-wrap-image\n" + users.FileToken.Secret))
	return k[:], nil
}

func imageSig(key []byte, wrapID, p string, exp int64) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(wrapID + "\n" + p + "\n" + strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

// imageURLs da' a ogni path di timbro il suo link firmato, valido fino a
// now+ImageTTL. Path che non sono di un timbro restano fuori.
func imageURLs(app core.App, wrapID string, paths []string, now time.Time) (map[string]string, error) {
	out := map[string]string{}
	if len(paths) == 0 {
		return out, nil
	}
	key, err := imageKey(app)
	if err != nil {
		return nil, err
	}
	exp := now.Add(ImageTTL).Unix()
	for _, p := range paths {
		if p == "" || !strings.HasPrefix(p, stampImagePrefix) {
			continue
		}
		q := url.Values{}
		q.Set("path", p)
		q.Set("exp", strconv.FormatInt(exp, 10))
		q.Set("sig", imageSig(key, wrapID, p, exp))
		out[p] = RoutePrefix + wrapID + "/image?" + q.Encode()
	}
	return out, nil
}

// VerifyImage controlla il link firmato di un'immagine: ErrBadSignature se
// non e' di un timbro, e' scaduto o la firma non torna.
func VerifyImage(app core.App, wrapID, p, exp, sig string, now time.Time) error {
	if !strings.HasPrefix(p, stampImagePrefix) {
		return ErrBadSignature
	}
	e, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || now.Unix() >= e {
		return ErrBadSignature
	}
	key, err := imageKey(app)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(sig), []byte(imageSig(key, wrapID, p, e))) {
		return ErrBadSignature
	}
	return nil
}
