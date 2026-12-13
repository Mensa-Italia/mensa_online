package recap

import (
	"errors"
	"path"
	"regexp"
	"strings"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/pocketbase/pocketbase/tools/list"
)

// ImageThumb e' la miniatura usata per le immagini dei timbri da chi disegna
// il recap lato server (la pagina della dashboard e il video): nel lettore un
// tassello e' al massimo 320 px su 1080, quindi poco piu' di 250 px sullo
// schermo della dashboard. Si usa solo se il campo la dichiara.
const ImageThumb = "0x250"

var (
	// ErrImagePath: il path non ha la forma di Stamp.Image.
	ErrImagePath = errors.New("recap: path dell'immagine non valido")
	// ErrImageNotFound: collection, record o file inesistenti, o file che
	// il record non ha in nessun suo campo file.
	ErrImageNotFound = errors.New("recap: immagine non trovata")
)

// imagePathRe e' la forma di Stamp.Image nel contratto:
// /api/files/<collection>/<record>/<file>.
var imagePathRe = regexp.MustCompile(`^/api/files/([A-Za-z0-9_]{1,100})/([A-Za-z0-9_]{1,15})/([^/?#]{1,255})$`)

// ImageKey trova nello storage la chiave del file indicato da un path
// dell'API dei file (Stamp.Image), per servirlo con fsys.Serve. Sta qui
// perche' lo usano sia la pagina della dashboard (/api/admin/recap-image)
// sia il video (tools/recapvideo): devono servire lo stesso file, con la
// stessa miniatura.
//
// Si accetta solo un file che il record ha davvero in un suo campo file; se
// il campo dichiara la miniatura ImageThumb si restituisce quella (generata al
// primo uso, come fa PocketBase), e se la miniatura non si puo' fare il file
// originale. name e' il nome del file originale, per il Content-Type.
func ImageKey(app core.App, fsys *filesystem.System, p string) (key, name string, err error) {
	m := imagePathRe.FindStringSubmatch(p)
	if m == nil || path.Clean(m[3]) != m[3] || strings.HasPrefix(m[3], ".") {
		return "", "", ErrImagePath
	}
	collection, err := app.FindCollectionByNameOrId(m[1])
	if err != nil {
		return "", "", ErrImageNotFound
	}
	record, err := app.FindRecordById(collection, m[2])
	if err != nil {
		return "", "", ErrImageNotFound
	}
	name = m[3]
	var field *core.FileField
	for _, f := range collection.Fields {
		ff, ok := f.(*core.FileField)
		if ok && list.ExistInSlice(name, record.GetStringSlice(ff.Name)) {
			field = ff
			break
		}
	}
	if field == nil {
		return "", "", ErrImageNotFound
	}

	key = record.BaseFilesPath() + "/" + name
	if list.ExistInSlice(ImageThumb, field.Thumbs) {
		thumbKey := record.BaseFilesPath() + "/thumbs_" + name + "/" + ImageThumb + "_" + name
		exists, _ := fsys.Exists(thumbKey)
		if !exists {
			// un formato che la libreria delle miniature non legge (svg,
			// webp animato...) lascia l'originale: meglio grande che niente
			if err := fsys.CreateThumb(key, thumbKey, ImageThumb); err == nil {
				exists = true
			} else {
				app.Logger().Debug("miniatura per il recap non generata", "file", key, "err", err)
			}
		}
		if exists {
			key = thumbKey
		}
	}
	return key, name, nil
}
