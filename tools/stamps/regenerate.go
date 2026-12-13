package stamps

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // timbri caricati a mano
	_ "image/png"
	"strings"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

// EventOf restituisce l'evento collegato al timbro, nil se e` un timbro
// libero o l'evento non c'e` piu`.
func EventOf(app core.App, stamp *core.Record) *core.Record {
	id := stamp.GetString("event")
	if id == "" {
		return nil
	}
	event, err := app.FindRecordById("events", id)
	if err != nil {
		return nil
	}
	return event
}

// StoredInk e` il colore salvato sul timbro, "" se manca (timbri precedenti
// al campo ink non ancora riempiti).
func StoredInk(stamp *core.Record) Ink {
	ink := Ink(stamp.GetString("ink"))
	if ink.Valid() {
		return ink
	}
	return ""
}

// Regenerated e` il risultato di Regenerate.
type Regenerated struct {
	Image []byte
	Ink   Ink
	// Event e` l'evento da cui e` stato preso il prompt, nil se il prompt
	// e` la descrizione del timbro.
	Event *core.Record
}

// PromptFor e` il prompt con cui il timbro verrebbe rigenerato adesso: quello
// dell'evento collegato (letto ora), oppure per un timbro libero il prompt
// salvato, o la descrizione se il prompt e` vuoto.
func PromptFor(app core.App, stamp *core.Record) (prompt string, event *core.Record) {
	if event = EventOf(app, stamp); event != nil {
		return EventPrompt(event), event
	}
	if p := strings.TrimSpace(stamp.GetString("prompt")); p != "" {
		return p, nil
	}
	return stamp.GetString("description"), nil
}

// Regenerate rifa` l'immagine del timbro e salva il record (con le eventuali
// altre modifiche gia` fatte su stamp). Il codice segreto non cambia, quindi
// link e QR restano validi.
//
// Prompt: vedi PromptFor. Per un timbro d'evento anche la descrizione torna
// il nome attuale dell'evento. Colore: ink; se vuoto quello salvato sul
// timbro, e se manca anche quello rosso per un evento nazionale e nero negli
// altri casi.
func Regenerate(app core.App, stamp *core.Record, ink Ink) (*Regenerated, error) {
	prompt, event := PromptFor(app, stamp)
	if event != nil {
		stamp.Set("description", event.GetString("name"))
	}
	if ink == "" {
		ink = StoredInk(stamp)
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
	stamp.Set("ink", string(ink))
	stamp.Set("prompt", prompt)
	if err := app.Save(stamp); err != nil {
		return nil, fmt.Errorf("salvataggio timbro: %w", err)
	}

	return &Regenerated{Image: img, Ink: ink, Event: event}, nil
}

// DetectInk stima il colore di un timbro gia` generato (anche fatto a mano)
// dalla media dei pixel opachi, scegliendo il piu` vicino tra i colori
// previsti. "" se l'immagine non si legge o non ha pixel opachi.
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
	for _, ink := range Inks {
		c := ink.color()
		dr, dg, db := int(avg.R)-int(c.R), int(avg.G)-int(c.G), int(avg.B)-int(c.B)
		if d := dr*dr + dg*dg + db*db; bestDist < 0 || d < bestDist {
			best, bestDist = ink, d
		}
	}
	return best
}
