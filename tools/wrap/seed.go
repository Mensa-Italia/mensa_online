package wrap

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"strings"

	recapplayer "mensadb/main/adminui/ext/recap"
	"mensadb/tools/recapvideo"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

// Il modello della pagina: template/index.html, con accanto gli eventuali
// file suoi. Lo scrive e lo cura chi fa la pagina; qui si incorpora e basta.
//
//go:embed template
var templateFS embed.FS

const (
	templateDir   = "template"
	templateIndex = "index.html"
	// musicName e' il nome con cui la pagina chiede la musica del recap
	// (tools/recapvideo.Music).
	musicName = "musica_recap.mp3"
)

// InitialYear e InitialTitle sono la riga che EnsureInitial crea.
const (
	InitialYear  = 2026
	InitialTitle = "Il tuo 2026 in Mensa"
)

// Template e' la pagina del modello incorporato.
func Template() (string, error) {
	b, err := fs.ReadFile(templateFS, templateDir+"/"+templateIndex)
	if err != nil {
		return "", fmt.Errorf("wrap: modello: %w", err)
	}
	return string(b), nil
}

// source e' un posto dove cercare gli asset per nome di file.
type source struct {
	label string
	fsys  fs.FS
	skip  func(p string) bool
	// files sono file in memoria, per nome, al posto di fsys.
	files map[string][]byte
}

// sources sono i posti dove si cercano gli asset, in quest'ordine: a parita'
// di nome vince il primo, cosi' la cartella del modello puo' sostituire un
// file del lettore.
func sources() []source {
	return []source{
		{label: "tools/wrap/template", fsys: mustSub(templateFS, templateDir), skip: func(p string) bool { return p == templateIndex }},
		{label: "main/adminui/ext/recap", fsys: recapplayer.FS},
		{label: "musica del recap (tools/recapvideo)", files: map[string][]byte{musicName: recapvideo.Music()}},
	}
}

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		// solo se manca la cartella incorporata: errore di build
		panic(err)
	}
	return sub
}

// TemplateAssets sono i file che la pagina chiede con {{wrap:asset.NOME}},
// letti dalle sorgenti incorporate (vedi sources). Un NOME che non si trova
// e' un errore, con l'elenco di quelli mancanti.
func TemplateAssets(page string) ([]*filesystem.File, error) {
	return findAssets(page, sources())
}

func findAssets(page string, srcs []source) ([]*filesystem.File, error) {
	byName := map[string][]byte{}
	for _, src := range srcs {
		for name, b := range src.files {
			if _, ok := byName[name]; !ok {
				byName[name] = b
			}
		}
		if src.fsys == nil {
			continue
		}
		err := fs.WalkDir(src.fsys, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || (src.skip != nil && src.skip(p)) {
				return nil
			}
			name := path.Base(p)
			if _, ok := byName[name]; ok {
				return nil
			}
			b, err := fs.ReadFile(src.fsys, p)
			if err != nil {
				return fmt.Errorf("%s/%s: %w", src.label, p, err)
			}
			byName[name] = b
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("wrap: lettura asset da %s: %w", src.label, err)
		}
	}

	var (
		files   []*filesystem.File
		missing []string
	)
	for _, name := range AssetNames(page) {
		name = path.Base(name)
		b, ok := byName[name]
		if !ok {
			missing = append(missing, name)
			continue
		}
		f, err := filesystem.NewFileFromBytes(b, name)
		if err != nil {
			return nil, fmt.Errorf("wrap: asset %s: %w", name, err)
		}
		files = append(files, f)
	}
	if len(missing) > 0 {
		labels := make([]string, 0, len(srcs))
		for _, s := range srcs {
			labels = append(labels, s.label)
		}
		return nil, fmt.Errorf("wrap: la pagina chiede asset che non esistono (%s): cercati per nome in %s",
			strings.Join(missing, ", "), strings.Join(labels, ", "))
	}
	return files, nil
}

// LoadModel da' la pagina del modello con i suoi asset; i test la sostituiscono
// per non dipendere dalla pagina vera.
var LoadModel = func() (string, []*filesystem.File, error) {
	page, err := Template()
	if err != nil {
		return "", nil, err
	}
	files, err := TemplateAssets(page)
	if err != nil {
		return "", nil, err
	}
	return page, files, nil
}

// EnsureInitial crea la riga del wrap InitialYear se non c'e' gia' un wrap di
// quell'anno: titolo InitialTitle, pagina e asset del modello, start ed end
// vuoti (nessun socio lo vede finche' l'amministratore non mette le date).
// Idempotente. Ritorna true se l'ha creata.
func EnsureInitial(app core.App) (bool, error) {
	n, err := app.CountRecords(Table, dbx.HashExp{FieldYear: InitialYear})
	if err != nil {
		return false, fmt.Errorf("wrap: conteggio %s: %w", Table, err)
	}
	if n > 0 {
		return false, nil
	}
	page, files, err := LoadModel()
	if err != nil {
		return false, err
	}
	c, err := app.FindCollectionByNameOrId(Table)
	if err != nil {
		return false, fmt.Errorf("wrap: collection %s: %w", Table, err)
	}
	rec := core.NewRecord(c)
	rec.Set(FieldYear, InitialYear)
	rec.Set(FieldTitle, InitialTitle)
	rec.Set(FieldHTML, page)
	rec.Set(FieldAssets, files)
	if err := app.Save(rec); err != nil {
		return false, fmt.Errorf("wrap: creazione del wrap %d: %w", InitialYear, err)
	}
	return true, nil
}

// SyncTemplate sovrascrive html e assets del wrap con il modello incorporato,
// come per la riga iniziale: i file vecchi li cancella PocketBase al
// salvataggio. Titolo, date, notified e preview_users restano.
func SyncTemplate(app core.App, rec *core.Record) error {
	page, files, err := LoadModel()
	if err != nil {
		return err
	}
	rec.Set(FieldHTML, page)
	rec.Set(FieldAssets, files)
	if err := app.Save(rec); err != nil {
		return fmt.Errorf("wrap: riallineamento di %s al modello: %w", rec.Id, err)
	}
	return nil
}
