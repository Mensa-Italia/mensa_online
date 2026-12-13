package adminui

import (
	"encoding/base64"
	"mensadb/tools/qrtools"
	"mensadb/tools/stamps"
	"net/http"
	"strings"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.POST("/stamps", createStamp)
		g.GET("/stamps/{id}", getStamp)
		g.POST("/stamps/{id}/regenerate", regenerateStamp)
	})
}

const badInkMsg = "Colore non valido: usa black, red, gold o blue."

type createStampRequest struct {
	// EventID, se presente, fa generare il timbro dall'evento come avviene
	// alla sua creazione e lo collega: Description viene ignorata. Senza, il
	// timbro e` libero.
	EventID string `json:"event_id"`
	// Description e` il nome del timbro, quello che si vede in app.
	Description string `json:"description"`
	// Prompt, facoltativo, e` il testo per l'immagine dei timbri liberi; se
	// vuoto si usa Description. Lo vedono solo i superuser.
	Prompt string `json:"prompt"`
	// Ink vuoto = nero, o per un evento rosso se nazionale. Oro e blu non
	// hanno un campo sull'evento: si scelgono qui.
	Ink stamps.Ink `json:"ink"`
}

type regenerateRequest struct {
	// Ink vuoto = quello salvato sul timbro, poi la regola dell'evento.
	Ink stamps.Ink `json:"ink"`
}

type eventInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	WhenStart  string `json:"when_start"`
	IsNational bool   `json:"is_national"`
}

type stampResponse struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Created     string `json:"created"`
	// Image e QRImage sono data URL: la CSP della dashboard accetta solo
	// immagini same-origin, e con S3 attivo /api/files risponde con un
	// redirect verso il bucket.
	Image      string `json:"image"`
	QRImage    string `json:"qr_image,omitempty"`
	RedeemURL  string `json:"redeem_url,omitempty"`
	QRURL      string `json:"qr_url,omitempty"`
	PreviewURL string `json:"preview_url"`
	// Event e` l'evento collegato, null per un timbro libero.
	Event *eventInfo `json:"event"`
	// Prompt e` quello salvato (l'ultimo usato, o scritto a mano per i
	// timbri liberi); NextPrompt quello che userebbe una rigenerazione adesso.
	Prompt     string `json:"prompt"`
	NextPrompt string `json:"next_prompt"`
	// Ink e` il colore salvato sul timbro o, se manca, quello stimato
	// dall'immagine (InkDetected). "" se non si capisce.
	Ink         stamps.Ink `json:"ink,omitempty"`
	InkDetected bool       `json:"ink_detected,omitempty"`
}

func createStamp(e *core.RequestEvent) error {
	var req createStampRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Richiesta non valida.", err)
	}
	if req.Ink != "" && !req.Ink.Valid() {
		return e.BadRequestError(badInkMsg, nil)
	}

	description := strings.TrimSpace(req.Description)
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		prompt = description
	}
	ink := req.Ink
	if ink == "" {
		ink = stamps.InkBlack
	}

	if req.EventID != "" {
		event, err := e.App.FindRecordById("events", req.EventID)
		if err != nil {
			return e.NotFoundError("Evento non trovato.", err)
		}
		// Stesso prompt e stessa descrizione di createEventStamp.
		prompt = stamps.EventPrompt(event)
		description = event.GetString("name")
		if req.Ink == "" {
			ink = stamps.InkForEvent(event.GetBool("is_national"))
		}
	}

	if description == "" {
		return e.BadRequestError("Serve una descrizione o un evento.", nil)
	}

	created, err := stamps.Create(e.App, prompt, description, ink, req.EventID)
	if err != nil {
		e.App.Logger().Error("creazione timbro da dashboard fallita", "err", err, "event", req.EventID)
		return e.InternalServerError("Creazione del timbro non riuscita: "+err.Error(), nil)
	}

	return e.JSON(http.StatusOK, buildResponse(e.App, created.Stamp, created.Code, created.Image))
}

func getStamp(e *core.RequestEvent) error {
	stamp, err := e.App.FindRecordById("stamp", e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("Timbro non trovato.", err)
	}

	code, err := stamps.FindCode(e.App, stamp.Id)
	if err != nil {
		return e.InternalServerError("Lettura del codice non riuscita.", err)
	}

	image, err := stamps.ReadImage(e.App, stamp)
	if err != nil {
		// meglio i link senza anteprima che niente
		e.App.Logger().Warn("immagine timbro non leggibile", "stamp", stamp.Id, "err", err)
	}

	return e.JSON(http.StatusOK, buildResponse(e.App, stamp, code, image))
}

func regenerateStamp(e *core.RequestEvent) error {
	var req regenerateRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Richiesta non valida.", err)
	}
	if req.Ink != "" && !req.Ink.Valid() {
		return e.BadRequestError(badInkMsg, nil)
	}

	stamp, err := e.App.FindRecordById("stamp", e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("Timbro non trovato.", err)
	}

	regen, err := stamps.Regenerate(e.App, stamp, req.Ink)
	if err != nil {
		e.App.Logger().Error("rigenerazione timbro da dashboard fallita", "stamp", stamp.Id, "err", err)
		return e.InternalServerError("Rigenerazione non riuscita: "+err.Error(), nil)
	}

	code, err := stamps.FindCode(e.App, stamp.Id)
	if err != nil {
		return e.InternalServerError("Lettura del codice non riuscita.", err)
	}

	return e.JSON(http.StatusOK, buildResponse(e.App, stamp, code, regen.Image))
}

func buildResponse(app core.App, stamp *core.Record, code string, image []byte) stampResponse {
	resp := stampResponse{
		ID:          stamp.Id,
		Description: stamp.GetString("description"),
		Created:     stamp.GetDateTime("created").String(),
		PreviewURL:  stamps.PreviewURL(stamp.Id),
		Ink:         stamps.StoredInk(stamp),
		Prompt:      stamp.GetString("prompt"),
	}
	nextPrompt, event := stamps.PromptFor(app, stamp)
	resp.NextPrompt = nextPrompt
	if event != nil {
		resp.Event = &eventInfo{
			ID:         event.Id,
			Name:       event.GetString("name"),
			WhenStart:  event.GetDateTime("when_start").String(),
			IsNational: event.GetBool("is_national"),
		}
	}
	if len(image) > 0 {
		resp.Image = dataURL(image)
		if resp.Ink == "" {
			resp.Ink = stamps.DetectInk(image)
			resp.InkDetected = resp.Ink != ""
		}
	}
	if code != "" {
		resp.RedeemURL = stamps.RedeemURL(stamp.Id, code)
		resp.QRURL = stamps.QRImageURL(stamp.Id, code)
		if qr := qrtools.GenQrCode(resp.RedeemURL); qr != nil {
			resp.QRImage = dataURL(qr.Bytes())
		}
	}
	return resp
}

func dataURL(b []byte) string {
	return "data:" + http.DetectContentType(b) + ";base64," + base64.StdEncoding.EncodeToString(b)
}
