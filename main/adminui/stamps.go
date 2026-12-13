package adminui

import (
	"encoding/base64"
	"mensadb/tools/qrtools"
	"mensadb/tools/stamps"
	"net/http"
	"strings"

	"github.com/pocketbase/pocketbase/core"
)

type createStampRequest struct {
	// EventID, se presente, fa generare il timbro dall'evento come avviene
	// alla sua creazione: Description e IsNational vengono ignorati.
	EventID     string `json:"event_id"`
	Description string `json:"description"`
	IsNational  bool   `json:"is_national"`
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
	EventID    string `json:"event_id,omitempty"`
}

func createStamp(e *core.RequestEvent) error {
	var req createStampRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Richiesta non valida.", err)
	}

	prompt := strings.TrimSpace(req.Description)
	description := prompt
	isNational := req.IsNational

	if req.EventID != "" {
		event, err := e.App.FindRecordById("events", req.EventID)
		if err != nil {
			return e.NotFoundError("Evento non trovato.", err)
		}
		// Stesso prompt e stessa descrizione di createEventStamp.
		prompt = event.GetString("name") + "\n\n\n" + event.GetString("description")
		description = event.GetString("name")
		isNational = event.GetBool("is_national")
	}

	if description == "" {
		return e.BadRequestError("Serve una descrizione o un evento.", nil)
	}

	created, err := stamps.Create(e.App, prompt, description, isNational)
	if err != nil {
		e.App.Logger().Error("creazione timbro da dashboard fallita", "err", err, "event", req.EventID)
		return e.InternalServerError("Creazione del timbro non riuscita: "+err.Error(), nil)
	}

	resp := buildResponse(created.Stamp, created.Code, created.Image)
	resp.EventID = req.EventID
	return e.JSON(http.StatusOK, resp)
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

	return e.JSON(http.StatusOK, buildResponse(stamp, code, image))
}

func buildResponse(stamp *core.Record, code string, image []byte) stampResponse {
	resp := stampResponse{
		ID:          stamp.Id,
		Description: stamp.GetString("description"),
		Created:     stamp.GetDateTime("created").String(),
		PreviewURL:  stamps.PreviewURL(stamp.Id),
	}
	if len(image) > 0 {
		resp.Image = dataURL(image)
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
