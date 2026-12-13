package adminui

import (
	"database/sql"
	"encoding/json"
	"errors"
	"mensadb/tools/stamps"
	"net/http"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// Scheda evento: tutto quello che e` collegato a un evento, in una risposta.
//
//   - organizzatore (events.owner) e sezione (events.local_office), indirizzo
//     (events.position);
//   - timbri collegati con stamp.event e i loro riscatti (stamp_users);
//   - programma (events_schedule) con gli iscritti
//     (events_schedule_subscribers) e i pagamenti;
//   - tickets acquistati dall'app esterna, con internal_ref_id "event:<id>"
//     (api/cs/exapp/store_user_purchase.go);
//   - per le statistiche ancora legate al nome (view_stats_events,
//     classifiche, medaglie): i riscatti contati per nome e i timbri omonimi
//     non collegati, cosi` si vede se i numeri divergono.
//
// I codici segreti dei timbri (stamp_secret.code) non escono da qui: per
// link e QR c'e` la pagina Timbri.

// PublicEventURL e` il link pubblico dell'evento (main/links/events.go).
const PublicEventURL = stamps.PublicBaseURL + "/links/event/"

const (
	// massimo di riscatti elencati per evento (il totale e` sempre esatto)
	maxRedemptionsListed = 2000
	coverMaxSide         = 960
	stampPreviewMaxSide  = 320
)

type eventDetailEvent struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	WhenStart   string `json:"when_start"`
	WhenEnd     string `json:"when_end"`
	IsNational  bool   `json:"is_national"`
	IsSpot      bool   `json:"is_spot"`
	IsPublic    bool   `json:"is_public"`
	Contact     string `json:"contact"`
	InfoLink    string `json:"info_link"`
	BookingLink string `json:"booking_link"`
	Created     string `json:"created"`
	Updated     string `json:"updated"`
	ImageName   string `json:"image_name"`
	// Image e` un'anteprima della copertina come data URL (CSP della
	// dashboard, redirect di S3): "" se manca o non si legge.
	Image      string `json:"image"`
	ImageError string `json:"image_error,omitempty"`
}

type eventOwner struct {
	ID    string `db:"id" json:"id"`
	Name  string `db:"name" json:"name"`
	Email string `db:"email" json:"email"`
	// EventsCount: tutti gli eventi con questo organizzatore.
	EventsCount int `db:"events_count" json:"events_count"`
	// CanCreateEvents da view_can_user_create_event: meno di due eventi non
	// conclusi, o il potere "events"/"super".
	CanCreateEvents bool `db:"can_create" json:"can_create_events"`
}

type eventPosition struct {
	ID      string  `db:"id" json:"id"`
	Name    string  `db:"name" json:"name"`
	Address string  `db:"address" json:"address"`
	State   string  `db:"state" json:"state"`
	Lat     float64 `db:"lat" json:"lat"`
	Lon     float64 `db:"lon" json:"lon"`
}

type eventLocalOffice struct {
	ID     string `db:"id" json:"id"`
	Name   string `db:"name" json:"name"`
	Region string `db:"region" json:"region"`
	Slug   string `db:"slug" json:"slug"`
}

type eventStamp struct {
	ID          string `db:"id" json:"id"`
	Description string `db:"description" json:"description"`
	Created     string `db:"created" json:"created"`
	Ink         string `db:"ink" json:"ink"`
	ImageName   string `db:"image" json:"-"`
	// HasCode: c'e` un codice in stamp_secret, quindi si puo` riscattare.
	HasCode       bool   `db:"has_code" json:"has_code"`
	Redemptions   int    `db:"redemptions" json:"redemptions"`
	FirstRedeemed string `db:"first_redeemed" json:"first_redeemed"`
	LastRedeemed  string `db:"last_redeemed" json:"last_redeemed"`
	Image         string `db:"-" json:"image"`
}

type eventRedemption struct {
	ID               string `db:"id" json:"id"`
	StampID          string `db:"stamp_id" json:"stamp_id"`
	StampDescription string `db:"stamp_description" json:"stamp_description"`
	UserID           string `db:"user_id" json:"user_id"`
	UserName         string `db:"user_name" json:"user_name"`
	UserEmail        string `db:"user_email" json:"user_email"`
	Created          string `db:"created" json:"created"`
}

type eventSubscriber struct {
	ID            string  `db:"id" json:"id"`
	ScheduleID    string  `db:"schedule_id" json:"-"`
	UserID        string  `db:"user_id" json:"user_id"`
	UserName      string  `db:"user_name" json:"user_name"`
	UserEmail     string  `db:"user_email" json:"user_email"`
	Qt            float64 `db:"qt" json:"qt"`
	Paid          bool    `db:"paid" json:"paid"`
	Show          bool    `db:"show" json:"show"`
	PaymentID     string  `db:"payment_id" json:"payment_id"`
	PaymentStatus string  `db:"payment_status" json:"payment_status"`
	PaymentAmount float64 `db:"payment_amount" json:"payment_amount"`
	// dati di partecipazione (accompagnatori, preferenze...): JSON libero
	PartecipationData json.RawMessage `db:"-" json:"partecipation_data"`
	RawData           string          `db:"partecipation_data" json:"-"`
	Created           string          `db:"created" json:"created"`
}

type eventScheduleItem struct {
	ID                 string  `db:"id" json:"id"`
	Title              string  `db:"title" json:"title"`
	Description        string  `db:"description" json:"description"`
	WhenStart          string  `db:"when_start" json:"when_start"`
	WhenEnd            string  `db:"when_end" json:"when_end"`
	Price              float64 `db:"price" json:"price"`
	InfoLink           string  `db:"info_link" json:"info_link"`
	IsSubscriptable    bool    `db:"is_subscriptable" json:"is_subscriptable"`
	MaxExternalGuests  float64 `db:"max_external_guests" json:"max_external_guests"`
	AlternativeOf      string  `db:"alternative_of" json:"alternative_of"`
	AlternativeOfTitle string  `db:"alternative_of_title" json:"alternative_of_title"`

	Subscribers []eventSubscriber `db:"-" json:"subscribers"`
	// Places e` la somma di qt delle iscrizioni, Paid il numero di
	// iscrizioni pagate.
	Places float64 `db:"-" json:"places"`
	Paid   int     `db:"-" json:"paid"`
}

type eventTicket struct {
	ID          string `db:"id" json:"id"`
	Name        string `db:"name" json:"name"`
	Description string `db:"description" json:"description"`
	UserID      string `db:"user_id" json:"user_id"`
	UserName    string `db:"user_name" json:"user_name"`
	UserEmail   string `db:"user_email" json:"user_email"`
	StartDate   string `db:"start_date" json:"start_date"`
	EndDate     string `db:"end_date" json:"end_date"`
	Deadline    string `db:"deadline" json:"deadline"`
	Created     string `db:"created" json:"created"`
}

type eventBrief struct {
	ID          string `db:"id" json:"id"`
	Name        string `db:"name" json:"name"`
	Description string `db:"description" json:"description,omitempty"`
	WhenStart   string `db:"when_start" json:"when_start,omitempty"`
	Created     string `db:"created" json:"created,omitempty"`
}

type eventDetail struct {
	Event       eventDetailEvent  `json:"event"`
	PublicURL   string            `json:"public_url"`
	Region      string            `json:"region"`
	Owner       *eventOwner       `json:"owner"`
	Position    *eventPosition    `json:"position"`
	LocalOffice *eventLocalOffice `json:"local_office"`

	Stamps           []eventStamp      `json:"stamps"`
	Redemptions      []eventRedemption `json:"redemptions"`
	RedemptionsTotal int               `json:"redemptions_total"`
	DistinctUsers    int               `json:"distinct_users"`

	// RedemptionsByName: riscatti dei timbri con descrizione uguale al nome
	// dell'evento, come li contano view_stats_events e le classifiche.
	RedemptionsByName int `json:"redemptions_by_name"`
	// UnlinkedStamps: timbri omonimi senza evento (da collegare in Timbri).
	UnlinkedStamps []eventBrief `json:"unlinked_stamps"`
	// SameNameEvents: altri eventi con lo stesso nome.
	SameNameEvents []eventBrief `json:"same_name_events"`

	Schedule           []eventScheduleItem `json:"schedule"`
	SubscriptionsTotal int                 `json:"subscriptions_total"`
	PlacesTotal        float64             `json:"places_total"`
	Tickets            []eventTicket       `json:"tickets"`
}

// errEventNotFound: l'evento non esiste (risposta 404).
var errEventNotFound = errors.New("evento non trovato")

func loadEventDetail(app core.App, id string) (*eventDetail, error) {
	event, err := app.FindRecordById("events", id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errEventNotFound
		}
		return nil, err
	}

	d := &eventDetail{
		Event: eventDetailEvent{
			ID:          event.Id,
			Name:        event.GetString("name"),
			Description: event.GetString("description"),
			WhenStart:   event.GetDateTime("when_start").String(),
			WhenEnd:     event.GetDateTime("when_end").String(),
			IsNational:  event.GetBool("is_national"),
			IsSpot:      event.GetBool("is_spot"),
			IsPublic:    event.GetBool("is_public"),
			Contact:     event.GetString("contact"),
			InfoLink:    event.GetString("info_link"),
			BookingLink: event.GetString("booking_link"),
			Created:     event.GetDateTime("created").String(),
			Updated:     event.GetDateTime("updated").String(),
			ImageName:   event.GetString("image"),
		},
		PublicURL:      PublicEventURL + event.Id,
		Stamps:         []eventStamp{},
		Redemptions:    []eventRedemption{},
		UnlinkedStamps: []eventBrief{},
		SameNameEvents: []eventBrief{},
		Schedule:       []eventScheduleItem{},
		Tickets:        []eventTicket{},
	}

	if d.Event.ImageName != "" {
		img, err := readRecordFile(app, event, d.Event.ImageName)
		if err == nil {
			d.Event.Image = previewDataURL(img, coverMaxSide)
		}
		if d.Event.Image == "" {
			d.Event.ImageError = "Copertina non leggibile."
			app.Logger().Warn("copertina evento non leggibile", "event", event.Id, "err", err)
		}
	}

	db := app.DB()
	params := dbx.Params{"id": event.Id, "name": event.GetString("name")}

	if err := db.NewQuery(`SELECT (` + eventRegionSQL + `) FROM events e
		LEFT JOIN local_offices lo ON lo.id = e.local_office
		LEFT JOIN positions p ON p.id = e.position
		WHERE e.id = {:id}`).Bind(params).Row(&d.Region); err != nil {
		return nil, err
	}

	if ownerID := event.GetString("owner"); ownerID != "" {
		var o eventOwner
		err := db.NewQuery(`SELECT u.id, COALESCE(u.name, '') AS name, COALESCE(u.email, '') AS email,
			(SELECT COUNT(*) FROM events WHERE owner = u.id) AS events_count,
			EXISTS (SELECT 1 FROM view_can_user_create_event v WHERE v.user = u.id) AS can_create
			FROM users u WHERE u.id = {:owner}`).Bind(dbx.Params{"owner": ownerID}).One(&o)
		if err == nil {
			d.Owner = &o
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	if posID := event.GetString("position"); posID != "" {
		var p eventPosition
		err := db.NewQuery(`SELECT id, COALESCE(name, '') AS name, COALESCE(address, '') AS address,
			COALESCE(state, '') AS state, COALESCE(lat, 0) AS lat, COALESCE(lon, 0) AS lon
			FROM positions WHERE id = {:pos}`).Bind(dbx.Params{"pos": posID}).One(&p)
		if err == nil {
			d.Position = &p
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	if loID := event.GetString("local_office"); loID != "" {
		var lo eventLocalOffice
		err := db.NewQuery(`SELECT id, COALESCE(name, '') AS name, COALESCE(region, '') AS region,
			COALESCE(slug, '') AS slug FROM local_offices WHERE id = {:lo}`).Bind(dbx.Params{"lo": loID}).One(&lo)
		if err == nil {
			d.LocalOffice = &lo
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	if err := loadEventStamps(app, event, d, params); err != nil {
		return nil, err
	}
	if err := loadEventSchedule(app, d, params); err != nil {
		return nil, err
	}

	if err := db.NewQuery(`SELECT t.id, COALESCE(t.name, '') AS name, COALESCE(t.description, '') AS description,
		COALESCE(t.user_id, '') AS user_id, COALESCE(u.name, '') AS user_name, COALESCE(u.email, '') AS user_email,
		COALESCE(t.start_date, '') AS start_date, COALESCE(t.end_date, '') AS end_date,
		COALESCE(t.deadline, '') AS deadline, t.created
		FROM tickets t LEFT JOIN users u ON u.id = t.user_id
		WHERE t.internal_ref_id = 'event:' || {:id}
		ORDER BY t.created DESC`).Bind(params).All(&d.Tickets); err != nil {
		return nil, err
	}

	return d, nil
}

func loadEventStamps(app core.App, event *core.Record, d *eventDetail, params dbx.Params) error {
	db := app.DB()

	if err := db.NewQuery(`SELECT s.id, COALESCE(s.description, '') AS description, s.created,
		COALESCE(s.ink, '') AS ink, COALESCE(s.image, '') AS image,
		EXISTS (SELECT 1 FROM stamp_secret ss WHERE ss.stamp = s.id AND COALESCE(ss.code, '') != '') AS has_code,
		(SELECT COUNT(*) FROM stamp_users su WHERE su.stamp = s.id) AS redemptions,
		COALESCE((SELECT MIN(su.created) FROM stamp_users su WHERE su.stamp = s.id), '') AS first_redeemed,
		COALESCE((SELECT MAX(su.created) FROM stamp_users su WHERE su.stamp = s.id), '') AS last_redeemed
		FROM stamp s WHERE s.event = {:id}
		ORDER BY s.created`).Bind(params).All(&d.Stamps); err != nil {
		return err
	}

	if len(d.Stamps) > 0 {
		stampCollection, err := app.FindCollectionByNameOrId("stamp")
		if err != nil {
			return err
		}
		for i := range d.Stamps {
			s := &d.Stamps[i]
			if s.ImageName == "" {
				continue
			}
			rec := core.NewRecord(stampCollection)
			rec.Id = s.ID
			img, err := readRecordFile(app, rec, s.ImageName)
			if err != nil {
				app.Logger().Warn("immagine timbro non leggibile", "stamp", s.ID, "err", err)
				continue
			}
			s.Image = previewDataURL(img, stampPreviewMaxSide)
		}
	}

	if err := db.NewQuery(`SELECT COUNT(*), COUNT(DISTINCT su.user)
		FROM stamp_users su JOIN stamp s ON s.id = su.stamp
		WHERE s.event = {:id}`).Bind(params).Row(&d.RedemptionsTotal, &d.DistinctUsers); err != nil {
		return err
	}

	if err := db.NewQuery(`SELECT su.id, s.id AS stamp_id, COALESCE(s.description, '') AS stamp_description,
		COALESCE(su.user, '') AS user_id, COALESCE(u.name, '') AS user_name, COALESCE(u.email, '') AS user_email,
		su.created
		FROM stamp_users su
		JOIN stamp s ON s.id = su.stamp
		LEFT JOIN users u ON u.id = su.user
		WHERE s.event = {:id}
		ORDER BY su.created DESC
		LIMIT {:limit}`).Bind(dbx.Params{"id": event.Id, "limit": maxRedemptionsListed}).All(&d.Redemptions); err != nil {
		return err
	}

	// confronto con il vecchio collegamento per nome
	if err := db.NewQuery(`SELECT COUNT(*) FROM stamp_users su JOIN stamp s ON s.id = su.stamp
		WHERE s.description = {:name}`).Bind(params).Row(&d.RedemptionsByName); err != nil {
		return err
	}
	if err := db.NewQuery(`SELECT id, COALESCE(description, '') AS name, created FROM stamp
		WHERE COALESCE(event, '') = '' AND LOWER(TRIM(description)) = LOWER(TRIM({:name}))
		ORDER BY created`).Bind(params).All(&d.UnlinkedStamps); err != nil {
		return err
	}
	return db.NewQuery(`SELECT id, name, COALESCE(when_start, '') AS when_start FROM events
		WHERE id != {:id} AND LOWER(TRIM(name)) = LOWER(TRIM({:name}))
		ORDER BY when_start DESC LIMIT 20`).Bind(params).All(&d.SameNameEvents)
}

func loadEventSchedule(app core.App, d *eventDetail, params dbx.Params) error {
	db := app.DB()

	if err := db.NewQuery(`SELECT es.id, COALESCE(es.title, '') AS title, COALESCE(es.description, '') AS description,
		COALESCE(es.when_start, '') AS when_start, COALESCE(es.when_end, '') AS when_end,
		COALESCE(es.price, 0) AS price, COALESCE(es.info_link, '') AS info_link,
		COALESCE(es.is_subscriptable, FALSE) AS is_subscriptable,
		COALESCE(es.max_external_guests, 0) AS max_external_guests,
		COALESCE(es.alternative_of, '') AS alternative_of, COALESCE(alt.title, '') AS alternative_of_title
		FROM events_schedule es
		LEFT JOIN events_schedule alt ON alt.id = es.alternative_of
		WHERE es.event = {:id}
		ORDER BY es.when_start, es.created`).Bind(params).All(&d.Schedule); err != nil {
		return err
	}
	if len(d.Schedule) == 0 {
		return nil
	}

	var subs []eventSubscriber
	if err := db.NewQuery(`SELECT ess.id, es.id AS schedule_id,
		COALESCE(ess.user, '') AS user_id, COALESCE(u.name, '') AS user_name, COALESCE(u.email, '') AS user_email,
		COALESCE(ess.qt, 0) AS qt, COALESCE(ess.paid, FALSE) AS paid, COALESCE(ess.show, FALSE) AS show,
		COALESCE(ess.payment, '') AS payment_id, COALESCE(pay.status, '') AS payment_status,
		COALESCE(pay.amount, 0) AS payment_amount,
		COALESCE(ess.partecipation_data, '') AS partecipation_data, ess.created
		FROM events_schedule_subscribers ess
		JOIN events_schedule es ON es.id = ess.event_schedule
		LEFT JOIN users u ON u.id = ess.user
		LEFT JOIN payments pay ON pay.id = ess.payment
		WHERE es.event = {:id}
		ORDER BY ess.created`).Bind(params).All(&subs); err != nil {
		return err
	}

	byID := make(map[string]*eventScheduleItem, len(d.Schedule))
	for i := range d.Schedule {
		d.Schedule[i].Subscribers = []eventSubscriber{}
		byID[d.Schedule[i].ID] = &d.Schedule[i]
	}
	for _, s := range subs {
		item := byID[s.ScheduleID]
		if item == nil {
			continue
		}
		if s.RawData != "" && s.RawData != "null" && json.Valid([]byte(s.RawData)) {
			s.PartecipationData = json.RawMessage(s.RawData)
		}
		item.Places += s.Qt
		if s.Paid {
			item.Paid++
		}
		item.Subscribers = append(item.Subscribers, s)
		d.SubscriptionsTotal++
		d.PlacesTotal += s.Qt
	}
	return nil
}

func getEvent(e *core.RequestEvent) error {
	d, err := loadEventDetail(e.App, e.Request.PathValue("id"))
	if err != nil {
		if errors.Is(err, errEventNotFound) {
			return e.NotFoundError("Evento non trovato.", nil)
		}
		return e.InternalServerError("Lettura dell'evento non riuscita.", err)
	}
	return e.JSON(http.StatusOK, d)
}
