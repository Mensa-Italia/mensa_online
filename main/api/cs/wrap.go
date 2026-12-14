package cs

import (
	"errors"
	"net/http"
	"path"
	"time"

	"mensadb/tools/recap"
	"mensadb/tools/wrap"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Il wrap (recap di fine anno) per il socio nell'app, vedi tools/wrap.
//
// GET /wrap e GET /wrap/{id}/html vogliono il socio autenticato (record
// users): l'id per recap.Build e' quello del record, cioe' il numero di
// tessera. Asset e immagini invece si servono senza autenticazione, perche'
// li chiede la vista web dell'app, che non manda intestazioni: gli asset sono
// i file del lettore (gli stessi che la dashboard serve come estensione), le
// immagini hanno un link firmato che scade.

// wrapNow e' l'orologio delle rotte; i test lo fermano.
var wrapNow = time.Now

func loadWrap(e *router.RouterGroup[*core.RequestEvent]) {
	e.GET("/wrap", WrapCurrentHandler).Bind(apis.RequireAuth("users"))
	e.GET("/wrap/{id}/html", WrapHTMLHandler).Bind(apis.RequireAuth("users"))
	e.GET("/wrap/{id}/assets/{path...}", WrapAssetHandler)
	e.GET("/wrap/{id}/image", WrapImageHandler)
}

type wrapInfo struct {
	ID    string `json:"id"`
	Year  int    `json:"year"`
	Title string `json:"title"`
	Start string `json:"start"`
	End   string `json:"end"`
}

type wrapCurrentResponse struct {
	Available bool      `json:"available"`
	Wrap      *wrapInfo `json:"wrap,omitempty"`
}

// rfc3339 scrive una data della riga in RFC 3339 (UTC); vuota se manca.
func rfc3339(r *core.Record, field string) string {
	d := r.GetDateTime(field)
	if d.IsZero() {
		return ""
	}
	return d.Time().UTC().Format(time.RFC3339)
}

// WrapCurrentHandler: il wrap piu' recente che il socio vede adesso, o
// {"available":false}.
func WrapCurrentHandler(e *core.RequestEvent) error {
	rec, err := wrap.Current(e.App, e.Auth.Id, wrapNow())
	if errors.Is(err, wrap.ErrNotAvailable) {
		return e.JSON(http.StatusOK, wrapCurrentResponse{})
	}
	if err != nil {
		e.App.Logger().Error("wrap: scelta del wrap non riuscita", "err", err, "user", e.Auth.Id)
		return e.InternalServerError("Wrap non disponibile.", nil)
	}
	return e.JSON(http.StatusOK, wrapCurrentResponse{Available: true, Wrap: &wrapInfo{
		ID:    rec.Id,
		Year:  rec.GetInt(wrap.FieldYear),
		Title: rec.GetString(wrap.FieldTitle),
		Start: rfc3339(rec, wrap.FieldStart),
		End:   rfc3339(rec, wrap.FieldEnd),
	}})
}

// WrapHTMLHandler: la pagina del wrap riempita per il socio; 404 se quel
// wrap adesso lui non lo vede. Ogni pagina mandata conta come un'apertura in
// wrap_opens (la rotta dei superuser, che passa da WriteWrapHTML, no).
func WrapHTMLHandler(e *core.RequestEvent) error {
	now := wrapNow()
	rec, err := wrap.ForUser(e.App, e.Request.PathValue("id"), e.Auth.Id, now)
	if errors.Is(err, wrap.ErrNotAvailable) {
		return e.NotFoundError("Wrap non disponibile.", nil)
	}
	if err != nil {
		e.App.Logger().Error("wrap: lettura non riuscita", "err", err, "user", e.Auth.Id)
		return e.InternalServerError("Wrap non disponibile.", nil)
	}
	if err := WriteWrapHTML(e, rec, e.Auth.Id, now); err != nil {
		return err
	}
	// La pagina e` partita: il socio ha aperto il wrap. Se la riga non si
	// scrive lo dice il log, ma il wrap l'ha gia` avuto.
	if err := wrap.RecordOpen(e.App, rec.Id, e.Auth.Id, now); err != nil {
		e.App.Logger().Error("wrap: apertura non registrata", "err", err, "wrap", rec.Id, "user", e.Auth.Id)
	}
	return nil
}

// WriteWrapHTML risponde con la pagina del wrap riempita per il socio
// userID. La usa anche la rotta dei superuser che la mostra per un socio
// qualunque.
func WriteWrapHTML(e *core.RequestEvent, rec *core.Record, userID string, now time.Time) error {
	page, err := wrap.Render(e.App, rec, userID, now)
	if errors.Is(err, recap.ErrUserNotFound) {
		return e.NotFoundError("Socio non trovato.", nil)
	}
	if err != nil {
		e.App.Logger().Error("wrap: pagina non riempita", "err", err, "wrap", rec.Id, "user", userID)
		return e.InternalServerError("Wrap non disponibile.", nil)
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.HTML(http.StatusOK, page)
}

// WrapAssetHandler serve un file del wrap per nome originale (conta solo
// l'ultimo pezzo del percorso). Con ?v= uguale al nome salvato la risposta
// si tiene in cache a lungo: cambia a ogni riallineamento al modello.
func WrapAssetHandler(e *core.RequestEvent) error {
	rec, err := e.App.FindRecordById(wrap.Table, e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("", nil)
	}
	name := path.Base(e.Request.PathValue("path"))
	stored, ok := wrap.AssetFile(rec, name)
	if !ok {
		return e.NotFoundError("", nil)
	}
	fsys, err := e.App.NewFilesystem()
	if err != nil {
		return e.InternalServerError("", err)
	}
	defer func() { _ = fsys.Close() }()

	h := e.Response.Header()
	if ct := wrap.AssetContentType(name); ct != "" {
		h.Set("Content-Type", ct)
	}
	if e.Request.URL.Query().Get("v") == stored {
		h.Set("Cache-Control", "public, max-age=2592000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if err := fsys.Serve(e.Response, e.Request, rec.BaseFilesPath()+"/"+stored, name); err != nil {
		return e.NotFoundError("", err)
	}
	return nil
}

// WrapImageHandler serve l'immagine di un timbro dietro link firmato (vedi
// wrap.VerifyImage), con la stessa miniatura della dashboard.
func WrapImageHandler(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	p := q.Get("path")
	err := wrap.VerifyImage(e.App, e.Request.PathValue("id"), p, q.Get("exp"), q.Get("sig"), wrapNow())
	if errors.Is(err, wrap.ErrBadSignature) {
		return e.ForbiddenError("Link dell'immagine scaduto o non valido.", nil)
	}
	if err != nil {
		e.App.Logger().Error("wrap: verifica del link dell'immagine", "err", err)
		return e.InternalServerError("", nil)
	}

	fsys, err := e.App.NewFilesystem()
	if err != nil {
		return e.InternalServerError("", err)
	}
	defer func() { _ = fsys.Close() }()
	key, filename, err := recap.ImageKey(e.App, fsys, p)
	if err != nil {
		return e.NotFoundError("", nil)
	}
	e.Response.Header().Set("Cache-Control", "private, max-age=3600")
	if err := fsys.Serve(e.Response, e.Request, key, filename); err != nil {
		return e.NotFoundError("", err)
	}
	return nil
}
