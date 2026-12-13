package adminui

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"mensadb/tools/recapvideo"
)

func TestRecapMusicRoute(t *testing.T) {
	app, superToken, userToken, _ := recapTestApp(t)
	defer app.Cleanup()
	router := recapMux(t, app)

	do := func(token string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/recap-music", nil)
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("permessi", func(t *testing.T) {
		if res := do("", nil); res.Code != http.StatusUnauthorized {
			t.Errorf("senza token: %d", res.Code)
		}
		if res := do(userToken, nil); res.Code != http.StatusForbidden {
			t.Errorf("socio con l'app: %d", res.Code)
		}
	})

	t.Run("contenuto", func(t *testing.T) {
		res := do(superToken, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("%d %s", res.Code, res.Body)
		}
		music := recapvideo.Music()
		if len(music) < 100_000 || !bytes.Equal(res.Body.Bytes(), music) {
			t.Errorf("corpo di %d byte, la musica ne ha %d", res.Body.Len(), len(music))
		}
		// un MP3: tag ID3 in testa o subito un frame MPEG
		b := res.Body.Bytes()
		if !bytes.HasPrefix(b, []byte("ID3")) && !(b[0] == 0xff && b[1]&0xe0 == 0xe0) {
			t.Errorf("non sembra un MP3: % x", b[:4])
		}
		h := res.Header()
		if h.Get("Content-Type") != "audio/mpeg" || h.Get("Cache-Control") != "private, max-age=86400" || h.Get("ETag") == "" {
			t.Errorf("intestazioni %v", h)
		}

		// di nuovo con l'ETag: 304 senza corpo
		res2 := do(superToken, map[string]string{"If-None-Match": h.Get("ETag")})
		if res2.Code != http.StatusNotModified || res2.Body.Len() != 0 {
			t.Errorf("con If-None-Match: %d, %d byte", res2.Code, res2.Body.Len())
		}
	})
}
