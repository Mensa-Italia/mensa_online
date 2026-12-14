package main

import (
	"log"
	"mensadb/importers"
	"mensadb/main/adminui"
	"mensadb/main/api"
	integrityapi "mensadb/main/api/integrity"
	"mensadb/main/api/zitadelauth"
	"mensadb/main/cmd/quidcmd"
	"mensadb/main/cmd/searchcmd"
	"mensadb/main/crons"
	"mensadb/main/hooks"
	"mensadb/main/links"
	"mensadb/main/utilities"
	"mensadb/mcp"
	_ "mensadb/migrations"
	"mensadb/printful"
	"mensadb/tolgee"
	"mensadb/tools/cdnfiles"
	"mensadb/tools/env"
	"mensadb/tools/memberchanges"
	"mensadb/tools/search"
	"mensadb/tools/stamps"
	"mensadb/tools/wrap"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/plugins/migratecmd"
)

func main() {
	if err := env.MustValidate(); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	app := pocketbase.New()
	crons.CronTasks(app)

	// OnBootstrap fire per qualsiasi subcommand (serve, search-backfill,
	// migrate, ...). Tieni qui SOLO inizializzazioni leggere e idempotenti
	// che servono anche ai comandi CLI (search.Init e` indispensabile per
	// il backfill). Robe network-heavy come Printful / mail importer vanno
	// in OnServe per non bloccare le invocazioni CLI.
	app.OnBootstrap().BindFunc(func(e *core.BootstrapEvent) error {
		if err := e.Next(); err != nil {
			return err
		}
		if err := search.Init(filepath.Join(e.App.DataDir(), "search_index")); err != nil {
			log.Fatalf("search init failed: %v", err)
		}
		return nil
	})

	app.OnTerminate().BindFunc(func(e *core.TerminateEvent) error {
		if err := search.Shutdown(); err != nil {
			log.Printf("search shutdown: %v", err)
		}
		return e.Next()
	})

	app.OnServe().BindFunc(func(e *core.ServeEvent) error {
		printful.Setup(env.GetPrintfulKey())
		printful.SetupWebhook(env.GetPrintfulWebhookURL())
		go importers.GetFullMailList()
		tolgee.Load(env.GetTolgeeKey(), e.App)
		e.Router.Bind(zitadelauth.LoadAuth())
		// Password rifiutata da Area32 => 401 su tutto finche' non si rientra
		// con quella giusta. La priority lo mette dopo entrambi i loader di auth.
		e.Router.Bind(zitadelauth.RejectStaleArea32Password())
		// Gate di integrita`: DEVE stare dopo i loader di auth (Zitadel e
		// quello nativo di PocketBase) perche' legge e.Auth. La priority del
		// middleware (appena dopo il rate limit) garantisce l'ordine a
		// prescindere da dove lo si binda. Va inizializzato prima di api.Load,
		// che registra gli endpoint /api/integrity/*.
		e.Router.Bind(integrityapi.Middleware(integrityapi.Init(e.App)))
		integrityapi.BindRealtime(e.App)
		api.Load(e.Router.Group("/api"))
		adminui.Register(e)
		e.Router.GET("/ical/{hash}", RetrieveICAL)
		e.Router.GET("/static/{path...}", apis.Static(os.DirFS("./pb_public"), false))
		e.Router.GET("/force-stamp-gen/{id}", hooks.ForceStampGen)
		e.Router.GET("/.well-known/apple-app-site-association", utilities.AASAWellKnown)
		e.Router.GET("/.well-known/assetlinks.json", utilities.AssetLinksWellKnown)
		e.Router.GET("/links/event/{id}", links.LinksEvents)
		e.Router.GET("/links/stamp/{id}", links.LinksStamps)

		e.Router.GET("/.well-known/oauth-protected-resource", mcp.WellKnownProtectedResourceHandler(e.App))
		e.Router.GET("/.well-known/oauth-authorization-server", mcp.WellKnownAuthServerHandler())
		e.Router.GET("/authorize", mcp.AuthorizeRedirectHandler())

		// Salva l'addr del server PB cosi` i tool MCP che fanno proxy verso
		// /api/collections/... via loopback (per rispettare le list/view rule)
		// sanno dove andare. Deve avvenire PRIMA di mcp.Init.
		if e.Server != nil {
			mcp.SetServerAddr(e.Server.Addr)
		}
		// Backfill una tantum dei movimenti del registro dagli snapshot S3
		// (tools/memberchanges): in background, l'avvio non aspetta. Se e'
		// gia' stato fatto non fa niente; se S3 non c'e' riprova al prossimo
		// avvio.
		go func(app core.App) {
			defer func() {
				if r := recover(); r != nil {
					app.Logger().Error("[memberchanges] backfill in panic", "panic", r)
				}
			}()
			if err := memberchanges.Backfill(app); err != nil {
				app.Logger().Error("[memberchanges] backfill non riuscito", "err", err)
			}
		}(e.App)

		// Colore dei timbri creati prima del campo stamp.ink: legge le
		// immagini dallo storage, quindi in background. Se e` gia` fatto non
		// trova niente da fare.
		go func(app core.App) {
			defer func() {
				if r := recover(); r != nil {
					app.Logger().Error("[stamps] backfill colore in panic", "panic", r)
				}
			}()
			filled, failed, err := stamps.BackfillInk(app)
			if err != nil {
				app.Logger().Error("[stamps] backfill colore non riuscito", "err", err)
			}
			if filled > 0 || failed > 0 {
				app.Logger().Info("[stamps] backfill colore", "riempiti", filled, "non_riusciti", failed)
			}
		}(e.App)

		// La riga iniziale del wrap del 2026 (tools/wrap), con pagina e file
		// del modello e senza date: invisibile finche' un amministratore non
		// mette start ed end. In background, perche' salva file nello storage
		// (S3 in produzione); se non riesce lo dice il log e ci riprova al
		// prossimo avvio. Se c'e' gia' non fa niente.
		go func(app core.App) {
			defer func() {
				if r := recover(); r != nil {
					app.Logger().Error("[wrap] riga iniziale in panic", "panic", r)
				}
			}()
			created, err := wrap.EnsureInitial(app)
			if err != nil {
				app.Logger().Error("[wrap] riga iniziale non creata", "err", err)
				return
			}
			if created {
				app.Logger().Info("[wrap] creata la riga iniziale", "year", wrap.InitialYear)
			}
		}(e.App)

		mcpHandler := mcp.Init(e.App)
		e.Router.Any("/mcp", func(re *core.RequestEvent) error {
			mcpHandler.ServeHTTP(re.Response, re.Request)
			return nil
		})

		return e.Next()
	})

	// Il download diretto di un file (/api/files/...) richiede una richiesta
	// autenticata: senza, 404. `e.Auth` e` gia` valorizzato a questo punto da
	// due middleware globali — quello Zitadel (zitadelauth.LoadAuth, registrato
	// in OnServe) per il bearer OIDC che manda l'app, e il loader nativo di
	// PocketBase per i token PB. In alternativa vale un file token PocketBase
	// in ?token=, che e` il modo in cui PocketBase stesso autentica i campi
	// `protected`, oppure il cookie dei superuser della dashboard (vedi
	// superuser_files.go).
	//
	// Chi e` autenticato riceve il 307 verso il link S3 firmato: una capability
	// anonima che, fino alla scadenza (S3_PRESIGN_TTL_SECONDS), scarica il file
	// senza header e senza passare piu` da qui. Se S3 e` spento o la firma
	// fallisce, il file lo serve PocketBase.
	//
	// Due interruttori di config, vedi tools/env: FILE_LINK_REQUIRE_AUTH
	// (default true; a false si torna al comportamento storico, link firmato a
	// chiunque) e FILE_LINK_PUBLIC_COLLECTIONS (collection i cui file restano
	// leggibili senza autenticazione, per le anteprime social e simili).
	app.OnFileDownloadRequest().BindFunc(func(e *core.FileDownloadRequestEvent) error {
		if env.GetFileLinkRequireAuth() &&
			!env.IsFileLinkPublicCollection(e.Collection.Name, e.Collection.Id) &&
			!isFileRequestAuthenticated(e) {
			return e.NotFoundError("", nil)
		}

		s3settings := app.Settings().S3
		presignedUrl := cdnfiles.GetFilePresignedURL(app, s3settings.Bucket, e.ServedPath)
		if presignedUrl != "" {
			return e.Redirect(http.StatusTemporaryRedirect, presignedUrl)
		}

		return e.Next()
	})
	bindSuperuserFileCookie(app)

	// Hooks to table events
	hooks.Load(app)

	isGoRun := strings.HasPrefix(os.Args[0], os.TempDir())

	migratecmd.MustRegister(app, app.RootCmd, migratecmd.Config{
		Automigrate: isGoRun,
		Dir:         "./migrations",
	})

	app.RootCmd.AddCommand(searchcmd.New(app))
	app.RootCmd.AddCommand(quidcmd.New(app))

	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
}

// isFileRequestAuthenticated dice se la richiesta di download di un file
// porta un'identita`: l'header Authorization gia` risolto in e.Auth dai
// middleware globali, un file token PocketBase valido nel parametro ?token=
// (quello di POST /api/files/token, che PocketBase usa per i campi
// `protected`), oppure il cookie che la dashboard lascia ai superuser.
func isFileRequestAuthenticated(e *core.FileDownloadRequestEvent) bool {
	if e.Auth != nil {
		return true
	}
	if isSuperuserFileCookieValid(e) {
		return true
	}
	token := e.Request.URL.Query().Get("token")
	if token == "" {
		return false
	}
	record, err := e.App.FindAuthRecordByToken(token, core.TokenTypeFile)
	return err == nil && record != nil
}
