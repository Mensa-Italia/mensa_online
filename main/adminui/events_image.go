package adminui

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif" // decoder per le copertine
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"

	"github.com/pocketbase/pocketbase/core"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decoder per le copertine
)

// Anteprime come data URL: la CSP della dashboard accetta solo immagini
// same-origin o data:, e con S3 attivo /api/files risponde con un redirect
// verso il bucket. Le copertine caricate dall'app possono pesare diversi MB:
// si rimpiccioliscono qui, in memoria, senza scrivere niente sullo storage.

const (
	// file piu` grandi non si leggono nemmeno
	maxPreviewSource = 25 << 20
	// sotto questa soglia, e se gia` piccola, l'immagine passa com'e`
	maxRawPreview = 512 << 10
	// immagini che non si sanno decodificare (svg...) passano com'e` fino a qui
	maxUndecodedPreview = 1 << 20
)

// readRecordFile legge un file di un record dallo storage (locale o S3).
func readRecordFile(app core.App, rec *core.Record, name string) ([]byte, error) {
	if name == "" {
		return nil, errors.New("nessun file")
	}
	fsys, err := app.NewFilesystem()
	if err != nil {
		return nil, err
	}
	defer func() { _ = fsys.Close() }()

	r, err := fsys.GetReader(rec.BaseFilesPath() + "/" + name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()

	b, err := io.ReadAll(io.LimitReader(r, maxPreviewSource+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxPreviewSource {
		return nil, errors.New("file troppo grande per l'anteprima")
	}
	return b, nil
}

// previewDataURL restituisce l'immagine come data URL, ridotta perche` il
// lato lungo non superi maxSide. JPEG se opaca, PNG se ha trasparenze (i
// timbri). "" se non e` un'immagine utilizzabile.
func previewDataURL(b []byte, maxSide int) string {
	if len(b) == 0 {
		return ""
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		if len(b) <= maxUndecodedPreview && strings.HasPrefix(http.DetectContentType(b), "image/") {
			return dataURL(b)
		}
		return ""
	}

	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	if w <= maxSide && h <= maxSide && len(b) <= maxRawPreview {
		return dataURL(b)
	}

	if w >= h && w > maxSide {
		h = max(1, h*maxSide/w)
		w = maxSide
	} else if h > maxSide {
		w = max(1, w*maxSide/h)
		h = maxSide
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, bounds, draw.Src, nil)

	var buf bytes.Buffer
	if o, ok := src.(interface{ Opaque() bool }); ok && o.Opaque() {
		err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82})
	} else {
		err = png.Encode(&buf, dst)
	}
	if err != nil {
		return ""
	}
	return dataURL(buf.Bytes())
}
