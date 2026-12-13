package adminui

import (
	"errors"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"

	"mensadb/tools/recap"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/list"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Vista "Recap": il recap di fine anno di un socio, animato come lo vedrebbe
// lui, con accanto la spiegazione di quali slide gli spettano e perche`.
//
// Il calcolo e` tutto in tools/recap: qui si passa il JSON del contratto
// (recap.Recap) cosi` com'e`, senza aggiungere ne` togliere niente. La pagina
// disegna soltanto.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/recap/{id}", recapGet)
		g.GET("/recap-fixtures/{name}", recapGetFixture)
		g.GET("/recap-image", recapGetImage)
	})
}

// recapDefaultYear e` l'anno del recap quando la richiesta non lo dice.
const recapDefaultYear = 2026

// recapMinYear e recapMaxYear delimitano gli anni accettati: il primo recap
// e` quello del 2026, e un anno lontano e` di sicuro un errore di battitura.
const (
	recapMinYear = 2026
	recapMaxYear = 2100
)

// recapImageThumb e` la miniatura chiesta per le immagini dei timbri: nel
// lettore un tassello e` al massimo 320 px su 1080, quindi poco piu` di 250
// px sullo schermo della dashboard. Si usa solo se il campo la dichiara.
const recapImageThumb = "0x250"

// recapBuild e` recap.Build; i test la sostituiscono per provare ogni
// risposta senza dipendere dal calcolo vero.
var recapBuild = recap.Build

func recapGet(e *core.RequestEvent) error {
	id := strings.TrimSpace(e.Request.PathValue("id"))
	if !usersIDRe.MatchString(id) {
		return e.BadRequestError("Numero di socio non valido.", nil)
	}

	year := recapDefaultYear
	if s := strings.TrimSpace(e.Request.URL.Query().Get("year")); s != "" {
		y, err := strconv.Atoi(s)
		if err != nil || y < recapMinYear || y > recapMaxYear {
			return e.BadRequestError("Anno non valido.", nil)
		}
		year = y
	}

	rec, err := recapBuild(e.App, id, year)
	switch {
	case errors.Is(err, recap.ErrUserNotFound):
		return e.NotFoundError("Socio non trovato.", nil)
	case errors.Is(err, recap.ErrNotImplemented):
		// la pagina riconosce il 501 e lo mostra come "calcolo non ancora
		// disponibile", con le scorciatoie ai soci di prova
		return e.Error(http.StatusNotImplemented, "Il calcolo del recap non è ancora disponibile.", nil)
	case err != nil:
		e.App.Logger().Error("recap da dashboard non riuscito", "err", err, "user", id, "year", year)
		return e.InternalServerError("Calcolo del recap non riuscito.", nil)
	case rec == nil:
		e.App.Logger().Error("recap da dashboard vuoto", "user", id, "year", year)
		return e.InternalServerError("Calcolo del recap non riuscito.", nil)
	}
	return e.JSON(http.StatusOK, rec)
}

func recapGetFixture(e *core.RequestEvent) error {
	rec := recap.Fixture(e.Request.PathValue("name"))
	if rec == nil {
		return e.NotFoundError("Socio di prova inesistente.", nil)
	}
	return e.JSON(http.StatusOK, rec)
}

// recapImagePathRe e` la forma di Stamp.Image nel contratto:
// /api/files/<collection>/<record>/<file>.
var recapImagePathRe = regexp.MustCompile(`^/api/files/([A-Za-z0-9_]{1,100})/([A-Za-z0-9_]{1,15})/([^/?#]{1,255})$`)

// recapGetImage serve un file di un record per path dell'API dei file, letto
// dallo storage: e` come la pagina mostra le immagini dei timbri. Non si puo`
// usare /api/files direttamente: con S3 acceso risponde con un redirect verso
// il bucket, che la CSP della dashboard (img-src 'self') blocca. La pagina lo
// scarica con il token del superuser e lo passa al lettore come blob.
//
// Si serve solo un file che il record ha davvero in un suo campo file, e se
// il campo dichiara la miniatura recapImageThumb si serve quella (generata
// al primo uso, come fa PocketBase); se la miniatura non si puo` fare, il
// file originale.
func recapGetImage(e *core.RequestEvent) error {
	m := recapImagePathRe.FindStringSubmatch(e.Request.URL.Query().Get("path"))
	if m == nil || path.Clean(m[3]) != m[3] || strings.HasPrefix(m[3], ".") {
		return e.BadRequestError("Path del file non valido.", nil)
	}
	collection, err := e.App.FindCollectionByNameOrId(m[1])
	if err != nil {
		return e.NotFoundError("File non trovato.", nil)
	}
	record, err := e.App.FindRecordById(collection, m[2])
	if err != nil {
		return e.NotFoundError("File non trovato.", nil)
	}
	filename := m[3]
	var field *core.FileField
	for _, f := range collection.Fields {
		ff, ok := f.(*core.FileField)
		if ok && list.ExistInSlice(filename, record.GetStringSlice(ff.Name)) {
			field = ff
			break
		}
	}
	if field == nil {
		return e.NotFoundError("File non trovato.", nil)
	}

	fsys, err := e.App.NewFilesystem()
	if err != nil {
		return e.InternalServerError("Storage dei file non disponibile.", err)
	}
	defer func() { _ = fsys.Close() }()

	key := record.BaseFilesPath() + "/" + filename
	if list.ExistInSlice(recapImageThumb, field.Thumbs) {
		thumbKey := record.BaseFilesPath() + "/thumbs_" + filename + "/" + recapImageThumb + "_" + filename
		exists, _ := fsys.Exists(thumbKey)
		if !exists {
			// un formato che la libreria delle miniature non legge (svg,
			// webp animato...) lascia l'originale: meglio grande che niente
			if err := fsys.CreateThumb(key, thumbKey, recapImageThumb); err == nil {
				exists = true
			} else {
				e.App.Logger().Debug("miniatura per il recap non generata", "file", key, "err", err)
			}
		}
		if exists {
			key = thumbKey
		}
	}

	e.Response.Header().Set("Cache-Control", "private, max-age=3600")
	if err := fsys.Serve(e.Response, e.Request, key, filename); err != nil {
		return e.NotFoundError("File non trovato.", err)
	}
	return nil
}
