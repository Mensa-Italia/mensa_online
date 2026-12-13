package adminui

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"mensadb/tools/recap"

	"github.com/pocketbase/pocketbase/core"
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

// recapImageThumb e` la miniatura chiesta per le immagini dei timbri (vedi
// recap.ImageThumb, condivisa con il video).
const recapImageThumb = recap.ImageThumb

// recapBuild e` recap.Build; i test la sostituiscono per provare ogni
// risposta senza dipendere dal calcolo vero.
var recapBuild = recap.Build

func recapGet(e *core.RequestEvent) error {
	id := strings.TrimSpace(e.Request.PathValue("id"))
	if !usersIDRe.MatchString(id) {
		return e.BadRequestError("Numero di socio non valido.", nil)
	}
	year, err := recapParseYear(e, e.Request.URL.Query().Get("year"))
	if err != nil {
		return err
	}
	rec, err := recapLoad(e, id, year)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, rec)
}

// recapParseYear legge l'anno del recap: recapDefaultYear se manca.
func recapParseYear(e *core.RequestEvent, s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return recapDefaultYear, nil
	}
	y, err := strconv.Atoi(s)
	if err != nil || y < recapMinYear || y > recapMaxYear {
		return 0, e.BadRequestError("Anno non valido.", nil)
	}
	return y, nil
}

// recapLoad calcola il recap del socio id: l'errore e` gia` la risposta da
// dare. La usano la pagina e il video, che rispondono allo stesso modo.
func recapLoad(e *core.RequestEvent, id string, year int) (*recap.Recap, error) {
	rec, err := recapBuild(e.App, id, year)
	switch {
	case errors.Is(err, recap.ErrUserNotFound):
		return nil, e.NotFoundError("Socio non trovato.", nil)
	case errors.Is(err, recap.ErrNotImplemented):
		// la pagina riconosce il 501 e lo mostra come "calcolo non ancora
		// disponibile", con le scorciatoie ai soci di prova
		return nil, e.Error(http.StatusNotImplemented, "Il calcolo del recap non è ancora disponibile.", nil)
	case err != nil:
		e.App.Logger().Error("recap da dashboard non riuscito", "err", err, "user", id, "year", year)
		return nil, e.InternalServerError("Calcolo del recap non riuscito.", nil)
	case rec == nil:
		e.App.Logger().Error("recap da dashboard vuoto", "user", id, "year", year)
		return nil, e.InternalServerError("Calcolo del recap non riuscito.", nil)
	}
	return rec, nil
}

func recapGetFixture(e *core.RequestEvent) error {
	rec := recap.Fixture(e.Request.PathValue("name"))
	if rec == nil {
		return e.NotFoundError("Socio di prova inesistente.", nil)
	}
	return e.JSON(http.StatusOK, rec)
}

// recapGetImage serve un file di un record per path dell'API dei file, letto
// dallo storage: e` come la pagina mostra le immagini dei timbri. Non si puo`
// usare /api/files direttamente: con S3 acceso risponde con un redirect verso
// il bucket, che la CSP della dashboard (img-src 'self') blocca. La pagina lo
// scarica con il token del superuser e lo passa al lettore come blob.
//
// Quale file e quale miniatura lo decide recap.ImageKey, la stessa che usa
// il video: la pagina e il video mostrano la stessa immagine.
func recapGetImage(e *core.RequestEvent) error {
	fsys, err := e.App.NewFilesystem()
	if err != nil {
		return e.InternalServerError("Storage dei file non disponibile.", err)
	}
	defer func() { _ = fsys.Close() }()

	key, filename, err := recap.ImageKey(e.App, fsys, e.Request.URL.Query().Get("path"))
	switch {
	case errors.Is(err, recap.ErrImagePath):
		return e.BadRequestError("Path del file non valido.", nil)
	case err != nil:
		return e.NotFoundError("File non trovato.", nil)
	}

	e.Response.Header().Set("Cache-Control", "private, max-age=3600")
	if err := fsys.Serve(e.Response, e.Request, key, filename); err != nil {
		return e.NotFoundError("File non trovato.", err)
	}
	return nil
}
