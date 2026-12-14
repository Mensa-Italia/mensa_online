package adminui

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"mensadb/main/api/cs"
	"mensadb/tools/wrap"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Rotte dei superuser per il wrap (tools/wrap). La tabella wraps si modifica
// dalla pagina delle collection di PocketBase; qui solo:
//
//   - GET /wraps/{id}/html?user=<socio>: la pagina riempita per un socio
//     qualunque, ignorando finestra e preview_users, per provarla prima del
//     lancio;
//   - POST /wraps/{id}/sync-template: html e assets del wrap riallineati al
//     modello incorporato nel binario (tools/wrap/template).

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/wraps/{id}/html", wrapsGetHTML)
		g.POST("/wraps/{id}/sync-template", wrapsSyncTemplate)
	})
}

func wrapsFind(e *core.RequestEvent) (*core.Record, error) {
	rec, err := e.App.FindRecordById(wrap.Table, e.Request.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, e.NotFoundError("Wrap non trovato.", nil)
	}
	if err != nil {
		return nil, e.InternalServerError("Lettura del wrap non riuscita.", err)
	}
	return rec, nil
}

func wrapsGetHTML(e *core.RequestEvent) error {
	user := strings.TrimSpace(e.Request.URL.Query().Get("user"))
	if !usersIDRe.MatchString(user) {
		return e.BadRequestError("Numero di socio non valido.", nil)
	}
	rec, err := wrapsFind(e)
	if err != nil {
		return err
	}
	return cs.WriteWrapHTML(e, rec, user, time.Now())
}

type wrapsSyncResponse struct {
	ID     string   `json:"id"`
	Assets []string `json:"assets"`
}

func wrapsSyncTemplate(e *core.RequestEvent) error {
	rec, err := wrapsFind(e)
	if err != nil {
		return err
	}
	if err := wrap.SyncTemplate(e.App, rec); err != nil {
		e.App.Logger().Error("wrap: riallineamento al modello non riuscito", "err", err, "wrap", rec.Id)
		return e.InternalServerError("Riallineamento al modello non riuscito: "+err.Error(), nil)
	}
	e.App.Logger().Info("[wrap] riallineato al modello", "wrap", rec.Id, "assets", len(rec.GetStringSlice(wrap.FieldAssets)))
	return e.JSON(http.StatusOK, wrapsSyncResponse{ID: rec.Id, Assets: rec.GetStringSlice(wrap.FieldAssets)})
}
