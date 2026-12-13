package adminui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"mensadb/tools/recapvideo"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Musica del recap: quando il browser del super amministratore sa fare il
// video da se' (ext/recap/export.js), la musica la scarica da qui e la monta
// lui, con gli stessi tagli e dissolvenze del render lato server. Il file e`
// quello incorporato in tools/recapvideo: una sola copia nel repo.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/recap-music", recapMusicGet)
	})
}

// recapMusicETag e` l'impronta della musica: cambia solo con un binario
// nuovo, e il browser la riusa finche' non cambia.
var recapMusicETag = sync.OnceValue(func() string {
	sum := sha256.Sum256(recapvideo.Music())
	return `"` + hex.EncodeToString(sum[:8]) + `"`
})

func recapMusicGet(e *core.RequestEvent) error {
	h := e.Response.Header()
	h.Set("Content-Type", "audio/mpeg")
	// privata: la route e` solo per i superuser. Un giorno di cache basta:
	// la musica cambia solo con un rilascio, e l'ETag la riconosce.
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("ETag", recapMusicETag())
	h.Set("X-Content-Type-Options", "nosniff")
	// ServeContent risponde anche a If-None-Match e alle richieste Range
	http.ServeContent(e.Response, e.Request, "musica_recap.mp3", time.Time{}, bytes.NewReader(recapvideo.Music()))
	return nil
}
