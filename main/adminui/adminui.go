// Package adminui aggiunge alla dashboard di PocketBase (/_/) le pagine
// custom di Mensa, tramite le UI extension introdotte con la v0.37.
//
// Le UI extension sono ancora sperimentali e non documentate: l'API lato
// browser (window.app.routes, app.store.headerLinks, i componenti t.*) puo`
// cambiare a ogni minor di PocketBase. A ogni bump va riaperta la dashboard
// per controllare che le pagine si carichino.
package adminui

import (
	"embed"
	"io/fs"
	"strings"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// ExtensionName e` anche il segmento di path dei file statici:
// /_/extensions/mensa/*
const ExtensionName = "mensa"

//go:embed ext
var extFS embed.FS

// Register va chiamata dentro OnServe, prima di e.Next(): PocketBase legge
// e.UIExtensions in un hook che gira per ultimo.
func Register(se *core.ServeEvent) {
	sub, err := fs.Sub(extFS, "ext")
	if err != nil {
		// solo se manca la directory embeddata: errore di build, non di runtime
		panic(err)
	}
	se.UIExtensions = append(se.UIExtensions, core.UIExtension{Name: ExtensionName, FS: sub})

	// Fuori da --dev PocketBase serve tutto /_/ con max-age di due settimane:
	// va bene per gli asset con hash, ma /_/extensions.js ha un nome fisso e
	// dopo un deploy i browser continuerebbero a usare la versione vecchia.
	se.Router.BindFunc(func(e *core.RequestEvent) error {
		if strings.HasPrefix(e.Request.URL.Path, "/_/extensions") {
			e.Response.Header().Set("Cache-Control", "no-cache")
		}
		return e.Next()
	})

	g := se.Router.Group("/api/admin").Bind(apis.RequireSuperuserAuth())
	g.POST("/stamps", createStamp)
	g.GET("/stamps/{id}", getStamp)
	g.POST("/stamps/{id}/regenerate", regenerateStamp)
}
