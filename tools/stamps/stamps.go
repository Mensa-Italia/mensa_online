// Package stamps raccoglie la creazione dei timbri (record `stamp` + segreto
// in `stamp_secret`) e la costruzione dei link pubblici, cosi` che il flusso
// automatico alla creazione di un evento e la pagina della dashboard
// facciano esattamente la stessa cosa.
package stamps

import (
	"errors"
	"fmt"
	"image/color"
	"io"
	"mensadb/tools/aitools"

	"github.com/google/uuid"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

// PublicBaseURL e` l'host dei link che finiscono nei QR e nelle condivisioni.
// I QR gia` stampati puntano qui, quindi non dipende dall'ambiente.
const PublicBaseURL = "https://svc.mensa.it"

// Ink e` il colore dell'inchiostro del timbro.
type Ink string

const (
	InkBlack Ink = "black" // timbro locale
	InkRed   Ink = "red"   // timbro nazionale
	InkGold  Ink = "gold"  // timbro internazionale o all'estero
	InkBlue  Ink = "blue"  // riconoscimenti speciali (es. ingresso nel consiglio)
)

// Inks sono i colori previsti, nell'ordine in cui la dashboard li mostra.
var Inks = []Ink{InkBlack, InkRed, InkGold, InkBlue}

// Valid dice se ink e` uno dei colori previsti.
func (i Ink) Valid() bool {
	for _, v := range Inks {
		if i == v {
			return true
		}
	}
	return false
}

func (i Ink) color() color.NRGBA {
	switch i {
	case InkRed:
		return aitools.InkRed
	case InkGold:
		return aitools.InkGold
	case InkBlue:
		return aitools.InkBlue
	default:
		return aitools.InkBlack
	}
}

// EnsureFields aggiunge a `stamp` i campi event, ink e prompt se mancano.
//
//   - event: l'evento del timbro. Vuoto = timbro libero (celebrazioni,
//     riconoscimenti...). Niente cancellazione a cascata: cancellando un
//     evento il timbro e i riscatti restano.
//   - ink: il colore con cui e` stato generato.
//   - prompt: il testo mandato all'AI per l'immagine. Nascosto: lo vedono
//     solo i superuser, in app resta la descrizione (il nome del timbro).
func EnsureFields(app core.App) error {
	c, err := app.FindCollectionByNameOrId("stamp")
	if err != nil {
		return err
	}
	events, err := app.FindCollectionByNameOrId("events")
	if err != nil {
		return err
	}

	changed := false
	if c.Fields.GetByName("event") == nil {
		c.Fields.Add(&core.RelationField{Name: "event", CollectionId: events.Id, MaxSelect: 1})
		c.AddIndex("idx_stamp_event", false, "`event`", "")
		changed = true
	}
	if c.Fields.GetByName("prompt") == nil {
		c.Fields.Add(&core.TextField{Name: "prompt", Hidden: true})
		changed = true
	}
	if c.Fields.GetByName("ink") == nil {
		values := make([]string, len(Inks))
		for i, v := range Inks {
			values[i] = string(v)
		}
		c.Fields.Add(&core.SelectField{Name: "ink", Values: values, MaxSelect: 1})
		changed = true
	}
	if !changed {
		return nil
	}
	return app.Save(c)
}

// InkForEvent e` il colore che un evento ha di default: rosso se nazionale.
func InkForEvent(isNational bool) Ink {
	if isNational {
		return InkRed
	}
	return InkBlack
}

// Created e` il risultato di Create.
type Created struct {
	Stamp *core.Record
	Code  string
	Image []byte
}

// EventPrompt e` il prompt di un timbro d'evento: nome e descrizione
// dell'evento, letti al momento (se l'evento cambia, la rigenerazione prende
// quelli nuovi).
func EventPrompt(event *core.Record) string {
	return event.GetString("name") + "\n\n\n" + event.GetString("description")
}

// Create genera l'immagine con Gemini a partire da prompt, salva il timbro con
// la descrizione data (il nome che si vede in app) e il prompt, collegato
// all'evento eventID ("" = timbro libero), e gli associa un codice segreto
// nuovo.
//
// La generazione puo` durare qualche decina di secondi.
func Create(app core.App, prompt, description string, ink Ink, eventID string) (*Created, error) {
	stampCollection, err := app.FindCollectionByNameOrId("stamp")
	if err != nil {
		return nil, fmt.Errorf("collection stamp: %w", err)
	}
	secretCollection, err := app.FindCollectionByNameOrId("stamp_secret")
	if err != nil {
		return nil, fmt.Errorf("collection stamp_secret: %w", err)
	}

	image, err := generateImage(prompt, ink)
	if err != nil {
		return nil, err
	}
	file, err := filesystem.NewFileFromBytes(image, "stamp.png")
	if err != nil {
		return nil, fmt.Errorf("file immagine: %w", err)
	}

	stamp := core.NewRecord(stampCollection)
	stamp.Set("image", file)
	stamp.Set("description", description)
	stamp.Set("prompt", prompt)
	stamp.Set("ink", string(ink))
	stamp.Set("event", eventID)

	secret := core.NewRecord(secretCollection)
	secret.Set("code", uuid.New().String())

	// Timbro e segreto vanno insieme: un timbro senza segreto non si riscatta.
	err = app.RunInTransaction(func(tx core.App) error {
		if err := tx.Save(stamp); err != nil {
			return fmt.Errorf("salvataggio timbro: %w", err)
		}
		secret.Set("stamp", stamp.Id)
		if err := tx.Save(secret); err != nil {
			return fmt.Errorf("salvataggio segreto: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &Created{Stamp: stamp, Code: secret.GetString("code"), Image: image}, nil
}

// generateImage e` una variabile per poterla sostituire nei test, dove Gemini
// non c'e`.
var generateImage = func(prompt string, ink Ink) ([]byte, error) {
	img, err := aitools.GenerateStampWithInk(prompt, ink.color())
	if err != nil {
		return nil, fmt.Errorf("generazione immagine: %w", err)
	}
	return img, nil
}

// FindCode restituisce il codice segreto del timbro, "" se non ne ha.
func FindCode(app core.App, stampID string) (string, error) {
	records, err := app.FindRecordsByFilter("stamp_secret", "stamp = {:id}", "created", 1, 0, dbx.Params{"id": stampID})
	if err != nil {
		return "", err
	}
	if len(records) == 0 {
		return "", nil
	}
	return records[0].GetString("code"), nil
}

// ReadImage legge dallo storage l'immagine del timbro.
func ReadImage(app core.App, stamp *core.Record) ([]byte, error) {
	name := stamp.GetString("image")
	if name == "" {
		return nil, errors.New("timbro senza immagine")
	}
	fsys, err := app.NewFilesystem()
	if err != nil {
		return nil, err
	}
	defer func() { _ = fsys.Close() }()

	r, err := fsys.GetReader(stamp.BaseFilesPath() + "/" + name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(r)
}

// RedeemURL e` il link che riscatta il timbro: e` il contenuto del QR.
func RedeemURL(stampID, code string) string {
	return fmt.Sprintf("%s/links/stamp/%s:::%s", PublicBaseURL, stampID, code)
}

// QRImageURL restituisce il QR del link di riscatto come immagine.
func QRImageURL(stampID, code string) string {
	return RedeemURL(stampID, code) + "?qrcode"
}

// PreviewURL e` il link senza codice: anteprima social, non riscatta nulla.
func PreviewURL(stampID string) string {
	return PublicBaseURL + "/links/stamp/" + stampID
}
