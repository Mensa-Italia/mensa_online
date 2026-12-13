package stamps

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // timbri caricati a mano
	_ "image/png"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

// EventForDescription cerca l'evento a cui si riferisce la descrizione di un
// timbro: il piu` recente il cui nome contiene la descrizione. E` la regola
// storica del tag [UPDATE]. Restituisce nil se non ce n'e`.
func EventForDescription(app core.App, description string) *core.Record {
	if description == "" {
		return nil
	}
	records, err := app.FindRecordsByFilter("events", "name ~ {:name}", "-created", 1, 0, dbx.Params{"name": description})
	if err != nil || len(records) == 0 {
		return nil
	}
	return records[0]
}

// Regenerated e` il risultato di Regenerate.
type Regenerated struct {
	Image []byte
	Ink   Ink
	// Event e` l'evento da cui e` stato preso il prompt, nil se il prompt
	// e` la descrizione del timbro.
	Event *core.Record
}

// Regenerate rifa` l'immagine del timbro e salva il record (con le eventuali
// altre modifiche gia` fatte su stamp). Il codice segreto non cambia, quindi
// link e QR restano validi.
//
// Prompt: se la descrizione corrisponde a un evento si usano nome e
// descrizione dell'evento, altrimenti la descrizione del timbro. Colore: ink,
// oppure, se vuoto, rosso per un evento nazionale e nero negli altri casi.
func Regenerate(app core.App, stamp *core.Record, ink Ink) (*Regenerated, error) {
	description := stamp.GetString("description")
	prompt := description
	event := EventForDescription(app, description)
	if event != nil {
		prompt = event.GetString("name") + "\n\n\n" + event.GetString("description")
	}
	if ink == "" {
		ink = InkForEvent(event != nil && event.GetBool("is_national"))
	}
	if prompt == "" {
		return nil, fmt.Errorf("timbro %s senza descrizione", stamp.Id)
	}

	img, err := generateImage(prompt, ink)
	if err != nil {
		return nil, err
	}
	file, err := filesystem.NewFileFromBytes(img, "stamp.png")
	if err != nil {
		return nil, fmt.Errorf("file immagine: %w", err)
	}
	stamp.Set("image", file)
	if err := app.Save(stamp); err != nil {
		return nil, fmt.Errorf("salvataggio timbro: %w", err)
	}

	return &Regenerated{Image: img, Ink: ink, Event: event}, nil
}

// DetectInk stima il colore di un timbro gia` generato (anche fatto a mano)
// dalla media dei pixel opachi, scegliendo il piu` vicino tra nero, rosso e
// oro. "" se l'immagine non si legge o non ha pixel opachi.
func DetectInk(img []byte) Ink {
	decoded, _, err := image.Decode(bytes.NewReader(img))
	if err != nil {
		return ""
	}

	var sumR, sumG, sumB, n uint64
	b := decoded.Bounds()
	// un pixel ogni 4 per lato basta e costa 1/16
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			c := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
			if c.A < 200 {
				continue
			}
			// sui PNG senza trasparenza lo sfondo bianco non e` inchiostro
			if c.R > 230 && c.G > 230 && c.B > 230 {
				continue
			}
			sumR += uint64(c.R)
			sumG += uint64(c.G)
			sumB += uint64(c.B)
			n++
		}
	}
	if n == 0 {
		return ""
	}
	avg := color.NRGBA{uint8(sumR / n), uint8(sumG / n), uint8(sumB / n), 255}

	best, bestDist := Ink(""), -1
	for _, ink := range []Ink{InkBlack, InkRed, InkGold} {
		c := ink.color()
		dr, dg, db := int(avg.R)-int(c.R), int(avg.G)-int(c.G), int(avg.B)-int(c.B)
		if d := dr*dr + dg*dg + db*db; bestDist < 0 || d < bestDist {
			best, bestDist = ink, d
		}
	}
	return best
}
