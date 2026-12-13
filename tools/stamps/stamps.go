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
	InkGold  Ink = "gold"  // timbro internazionale
)

// Valid dice se ink e` uno dei colori previsti.
func (i Ink) Valid() bool {
	return i == InkBlack || i == InkRed || i == InkGold
}

func (i Ink) color() color.NRGBA {
	switch i {
	case InkRed:
		return aitools.InkRed
	case InkGold:
		return aitools.InkGold
	default:
		return aitools.InkBlack
	}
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

// Create genera l'immagine con Gemini a partire da prompt, salva il timbro con
// la descrizione data e gli associa un codice segreto nuovo.
//
// La generazione puo` durare qualche decina di secondi.
func Create(app core.App, prompt, description string, ink Ink) (*Created, error) {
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
