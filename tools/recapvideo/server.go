package recapvideo

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"mensadb/tools/recap"

	"github.com/pocketbase/pocketbase/core"
)

//go:embed page
var pageFS embed.FS

// pageServer e` il piccolo server HTTP da cui Chromium carica la pagina di
// render. Vive solo per la durata di un render, ascolta solo su 127.0.0.1 su
// una porta scelta dal sistema, e serve tutto sotto un prefisso casuale: un
// altro processo della macchina che trovasse la porta non indovina il path,
// e il recap (dati personali del socio) resta fra Go e Chromium.
//
// Serve:
//
//	<prefisso>/render.html, render.js   la pagina di render (page/)
//	<prefisso>/player/...               i file del lettore della dashboard
//	<prefisso>/recap.json               il recap congelato nel lavoro
//	<prefisso>/image?path=...           le immagini dei timbri, dallo storage
type pageServer struct {
	srv    *http.Server
	ln     net.Listener
	prefix string // "/<32 cifre esadecimali>"

	mu           sync.Mutex
	missedImages []string // immagini chieste e non servite
}

// newPageServer avvia il server. app serve solo alle immagini dei timbri:
// con app nil (test) ogni immagine risponde 404 e il motore disegna il timbro.
func newPageServer(app core.App, player fs.FS, recapJSON []byte) (*pageServer, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	s := &pageServer{prefix: "/" + hex.EncodeToString(b[:])}

	page, err := fs.Sub(pageFS, "page")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET "+s.prefix+"/player/", http.StripPrefix(s.prefix+"/player/", http.FileServerFS(player)))
	mux.HandleFunc("GET "+s.prefix+"/render.html", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, page, "render.html")
	})
	mux.HandleFunc("GET "+s.prefix+"/render.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, page, "render.js")
	})
	mux.HandleFunc("GET "+s.prefix+"/recap.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(recapJSON)
	})
	mux.HandleFunc("GET "+s.prefix+"/image", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		if !s.serveImage(app, w, r, p) {
			s.mu.Lock()
			s.missedImages = append(s.missedImages, p)
			s.mu.Unlock()
			http.NotFound(w, r)
		}
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s.ln = ln
	s.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.srv.Serve(ln) }()
	return s, nil
}

// serveImage serve l'immagine di un timbro come la serve la dashboard
// (/api/admin/recap-image): stesso file, stessa miniatura. false se non c'e`.
func (s *pageServer) serveImage(app core.App, w http.ResponseWriter, r *http.Request, p string) bool {
	if app == nil {
		return false
	}
	fsys, err := app.NewFilesystem()
	if err != nil {
		return false
	}
	defer func() { _ = fsys.Close() }()
	key, name, err := recap.ImageKey(app, fsys, p)
	if err != nil {
		return false
	}
	return fsys.Serve(w, r, key, name) == nil
}

// origin e` l'origine del server, l'unica da cui Chromium puo` caricare.
func (s *pageServer) origin() string {
	return "http://" + s.ln.Addr().String()
}

// url e` l'indirizzo della pagina di render.
func (s *pageServer) url() string {
	return s.origin() + s.prefix + "/render.html"
}

// allowed dice se Chromium puo` caricare u: solo il server stesso, piu` gli
// URL che non escono dal processo (data:, blob:, about:).
func (s *pageServer) allowed(u string) bool {
	for _, p := range []string{"data:", "blob:", "about:"} {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return strings.HasPrefix(u, s.origin()+"/")
}

func (s *pageServer) missed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.missedImages...)
}

func (s *pageServer) close() {
	if err := s.srv.Close(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		_ = s.ln.Close()
	}
}
