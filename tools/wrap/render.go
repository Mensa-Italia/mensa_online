package wrap

import (
	"strings"
	"time"

	"mensadb/tools/recap"

	"github.com/pocketbase/pocketbase/core"
)

// BuildRecap e' recap.Build; i test la sostituiscono per non dipendere dal
// calcolo vero.
var BuildRecap = recap.Build

// Render riempie la pagina del wrap per il socio userID. Non guarda la
// finestra: chi la chiama ha gia' deciso che il socio la puo' vedere. Il
// recap si calcola solo se la pagina lo usa. Gli errori di recap.Build
// (recap.ErrUserNotFound compreso) tornano cosi' come sono.
func Render(app core.App, rec *core.Record, userID string, now time.Time) (string, error) {
	page := rec.GetString(FieldHTML)
	year := rec.GetInt(FieldYear)

	var (
		data   any
		images map[string]string
	)
	if strings.Contains(page, "{{wrap:data") || strings.Contains(page, "{{wrap:images}}") {
		r, err := BuildRecap(app, userID, year)
		if err != nil {
			return "", err
		}
		data = r
		var paths []string
		if r != nil {
			for _, s := range r.Stamps {
				if s.Image != "" {
					paths = append(paths, s.Image)
				}
			}
		}
		images, err = imageURLs(app, rec.Id, paths, now)
		if err != nil {
			return "", err
		}
	}

	return Fill(page, Handle{
		ID:     rec.Id,
		Year:   year,
		Title:  rec.GetString(FieldTitle),
		Data:   data,
		Images: images,
		Asset: func(name string) (string, bool) {
			stored, ok := AssetFile(rec, name)
			if !ok {
				return "", false
			}
			return AssetURL(rec.Id, name, stored), true
		},
		Warn: func(msg, handle string) {
			app.Logger().Warn(msg, "wrap", rec.Id, "handle", handle)
		},
	})
}
