// Package adminui aggiunge alla dashboard di PocketBase (/_/) le pagine
// custom di Mensa, tramite le UI extension introdotte con la v0.37.
//
// Le UI extension sono ancora sperimentali e non documentate: l'API lato
// browser (window.app.routes, app.store.headerLinks, i componenti t.*) puo`
// cambiare a ogni minor di PocketBase. A ogni bump va riaperta la dashboard
// per controllare che le pagine si carichino.
//
// Struttura: ogni cartella di ext/ e` una UI extension a se`, chiamata
// "mensa-<cartella>", con il suo main.js e i suoi file statici serviti sotto
// /_/extensions/mensa-<cartella>/. PocketBase concatena i main.js in
// /_/extensions.js nell'ordine di registrazione: prima ext/common (gli helper
// condivisi in window.mensa), poi le altre in ordine alfabetico. Lato Go ogni
// pagina registra le sue route in un init() con addRoutes: aggiungere una
// pagina non tocca file comuni.
package adminui

import (
	"embed"
	"io/fs"
	"sort"
	"strings"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// ExtensionPrefix precede il nome della cartella nel nome dell'estensione e
// nel path dei suoi file statici.
const ExtensionPrefix = "mensa-"

// commonDir e` caricata per prima: definisce window.mensa.
const commonDir = "common"

//go:embed ext
var extFS embed.FS

// routeRegistrars sono le funzioni con cui ogni pagina aggiunge le sue route
// sotto /api/admin (gia` riservato ai superuser).
var routeRegistrars []func(g *router.RouterGroup[*core.RequestEvent])

// addRoutes va chiamata da un init() del file della pagina.
func addRoutes(f func(g *router.RouterGroup[*core.RequestEvent])) {
	routeRegistrars = append(routeRegistrars, f)
}

// extensions restituisce le estensioni in ordine: common, poi le altre in
// ordine alfabetico.
func extensions() []core.UIExtension {
	entries, err := fs.ReadDir(extFS, "ext")
	if err != nil {
		// solo se manca la directory embeddata: errore di build, non di runtime
		panic(err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != commonDir {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Strings(dirs)
	dirs = append([]string{commonDir}, dirs...)

	out := make([]core.UIExtension, 0, len(dirs))
	for _, d := range dirs {
		sub, err := fs.Sub(extFS, "ext/"+d)
		if err != nil {
			panic(err)
		}
		out = append(out, core.UIExtension{Name: ExtensionPrefix + d, FS: sub})
	}
	return out
}

// Register va chiamata dentro OnServe, prima di e.Next(): PocketBase legge
// e.UIExtensions in un hook che gira per ultimo.
func Register(se *core.ServeEvent) {
	se.UIExtensions = append(se.UIExtensions, extensions()...)

	// Fuori da --dev PocketBase serve tutto /_/ con max-age di due settimane:
	// va bene per gli asset con hash, ma /_/extensions.js ha un nome fisso e
	// dopo un deploy i browser continuerebbero a usare la versione vecchia.
	se.Router.BindFunc(func(e *core.RequestEvent) error {
		if strings.HasPrefix(e.Request.URL.Path, "/_/extensions") {
			e.Response.Header().Set("Cache-Control", "no-cache")
		}
		return e.Next()
	})

	// il lavoratore dei video del recap (recap_video.go): parte con il
	// server, riprende i lavori rimasti in coda e si ferma alla chiusura
	recapVideos.start(se.App)
	se.App.OnTerminate().BindFunc(recapVideoTerminate)

	g := se.Router.Group("/api/admin").Bind(apis.RequireSuperuserAuth())
	for _, register := range routeRegistrars {
		register(g)
	}
}
