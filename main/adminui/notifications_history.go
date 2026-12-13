package adminui

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Storico delle notifiche: user_notifications ha una riga per destinatario,
// quindi un invio a tutti sono migliaia di righe. Lo storico le raggruppa in
// "invii":
//
//   - quelle con data.manual_id (inviate da questa pagina) per manual_id;
//   - le altre per testo (tr, titolo, descrizione), tipo e giorno UTC:
//     una notifica d'evento mandata a una regione diventa una riga sola,
//     mentre quelle con il nome del socio nel testo (compleanni, classifica)
//     restano una per socio.
//
// user_notifications non ha un indice su created: i filtri per data
// scorrono la tabella. Con il periodo di default (30 giorni) e i volumi di
// oggi va bene; se diventasse lento, l'indice va aggiunto con una migrazione.

// notifRome e` il fuso dei filtri per giorno della pagina.
var notifRome = func() *time.Location {
	if loc, err := time.LoadLocation("Europe/Rome"); err == nil {
		return loc
	}
	return time.UTC
}()

const (
	notifHistoryDays        = 30
	notifHistoryPerPage     = 30
	notifGroupRecipientsMax = 200
)

// notifHistoryBaseSQL estrae tipo e manual_id da data e calcola la chiave del
// gruppo. json_valid evita l'errore di json_extract sulle righe con data
// vuota o non JSON.
const notifHistoryBaseSQL = `
	SELECT n.id, n.user, n.tr, n.title, n.description, n.seen, n.created, n.data,
		COALESCE(u.name, '') AS user_name,
		CASE WHEN json_valid(n.data) THEN COALESCE(CAST(json_extract(n.data, '$.type') AS TEXT), '') ELSE '' END AS type,
		CASE WHEN json_valid(n.data) THEN COALESCE(CAST(json_extract(n.data, '$.manual_id') AS TEXT), '') ELSE '' END AS manual_id
	FROM user_notifications n
	LEFT JOIN users u ON u.id = n.user
	WHERE n.created >= {:from} AND n.created < {:to}`

const notifHistoryKeySQL = `CASE WHEN manual_id != '' THEN 'm:' || manual_id
	ELSE 'a:' || substr(created, 1, 10) || char(31) || type || char(31) || tr || char(31) || title || char(31) || description END`

type notifHistoryFilter struct {
	from, to time.Time
	typ      string
	user     string
	q        string
	manual   bool
}

// notifParseFilter legge i filtri dalla query: from e to sono giorni
// (YYYY-MM-DD, ora di Roma, to compreso), il default sono gli ultimi 30.
func notifParseFilter(e *core.RequestEvent) (notifHistoryFilter, string) {
	q := e.Request.URL.Query()
	now := time.Now().In(notifRome)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, notifRome)
	f := notifHistoryFilter{
		from:   today.AddDate(0, 0, -notifHistoryDays+1),
		to:     today.AddDate(0, 0, 1),
		typ:    q.Get("type"),
		user:   strings.TrimSpace(q.Get("user")),
		q:      strings.TrimSpace(q.Get("q")),
		manual: q.Get("manual") == "1" || q.Get("manual") == "true",
	}
	if s := q.Get("from"); s != "" {
		d, err := time.ParseInLocation(time.DateOnly, s, notifRome)
		if err != nil {
			return f, "Data di inizio non valida."
		}
		f.from = d
	}
	if s := q.Get("to"); s != "" {
		d, err := time.ParseInLocation(time.DateOnly, s, notifRome)
		if err != nil {
			return f, "Data di fine non valida."
		}
		f.to = d.AddDate(0, 0, 1)
	}
	if !f.to.After(f.from) {
		return f, "La data di fine viene prima di quella di inizio."
	}
	return f, ""
}

func notifDBDate(t time.Time) string {
	d, _ := types.ParseDateTime(t.UTC())
	return d.String()
}

// where ritorna le condizioni sulle colonne di notifHistoryBaseSQL (escluso il
// periodo, che sta gia` nella base) e i parametri. Con withType false il
// filtro sul tipo non c'e`: serve per i conteggi per tipo.
func (f notifHistoryFilter) where(withType bool) (string, dbx.Params) {
	params := dbx.Params{"from": notifDBDate(f.from), "to": notifDBDate(f.to)}
	var conds []string
	if withType && f.typ != "" {
		conds = append(conds, "type = {:type}")
		params["type"] = f.typ
	}
	if f.user != "" {
		conds = append(conds, "user = {:user}")
		params["user"] = f.user
	}
	if f.q != "" {
		conds = append(conds, `(title LIKE {:q} ESCAPE '\' OR description LIKE {:q} ESCAPE '\' OR tr LIKE {:q} ESCAPE '\')`)
		params["q"] = "%" + notifEscapeLike(f.q) + "%"
	}
	if f.manual {
		conds = append(conds, "manual_id != ''")
	}
	if len(conds) == 0 {
		return "1 = 1", params
	}
	return strings.Join(conds, " AND "), params
}

type notifHistoryGroup struct {
	Key         string `db:"gkey" json:"key"`
	Title       string `db:"title" json:"title"`
	Description string `db:"description" json:"description"`
	Tr          string `db:"tr" json:"tr"`
	Type        string `db:"type" json:"type"`
	Manual      bool   `db:"manual" json:"manual"`
	Count       int    `db:"cnt" json:"count"`
	Seen        int    `db:"seen_cnt" json:"seen"`
	First       string `db:"first_at" json:"first"`
	Last        string `db:"last_at" json:"last"`
	// User e UserName: il destinatario, solo se e` uno.
	User     string `db:"user" json:"user,omitempty"`
	UserName string `db:"user_name" json:"user_name,omitempty"`
}

type notifTypeCount struct {
	Type  string `db:"type" json:"type"`
	Count int    `db:"cnt" json:"count"`
}

type notifHistoryResponse struct {
	Items      []notifHistoryGroup `json:"items"`
	Page       int                 `json:"page"`
	PerPage    int                 `json:"per_page"`
	TotalItems int                 `json:"total_items"`
	// Notifications e Seen contano le righe (una per destinatario).
	Notifications int              `json:"notifications"`
	Seen          int              `json:"seen"`
	Types         []notifTypeCount `json:"types"`
	From          string           `json:"from"`
	To            string           `json:"to"`
}

func notificationsHistory(e *core.RequestEvent) error {
	f, errMsg := notifParseFilter(e)
	if errMsg != "" {
		return e.BadRequestError(errMsg, nil)
	}
	page, _ := strconv.Atoi(e.Request.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}

	db := e.App.DB()
	where, params := f.where(true)
	filtered := "SELECT *, " + notifHistoryKeySQL + " AS gkey FROM (" + notifHistoryBaseSQL + ") WHERE " + where

	resp := notifHistoryResponse{
		Items:   []notifHistoryGroup{},
		Types:   []notifTypeCount{},
		Page:    page,
		PerPage: notifHistoryPerPage,
		From:    f.from.Format(time.DateOnly),
		To:      f.to.AddDate(0, 0, -1).Format(time.DateOnly),
	}

	var totals struct {
		Rows   int `db:"n_rows"`
		Seen   int `db:"seen_cnt"`
		Groups int `db:"n_groups"`
	}
	err := db.NewQuery(`SELECT COUNT(*) AS n_rows,
			COALESCE(SUM(CASE WHEN seen != '' THEN 1 ELSE 0 END), 0) AS seen_cnt,
			COUNT(DISTINCT gkey) AS n_groups
		FROM (` + filtered + `)`).Bind(params).One(&totals)
	if err != nil {
		return e.InternalServerError("Lettura dello storico non riuscita.", err)
	}
	resp.Notifications, resp.Seen, resp.TotalItems = totals.Rows, totals.Seen, totals.Groups

	// per i titoli e le descrizioni dei gruppi manuali basta una riga
	// qualsiasi: sono uguali in tutto il gruppo
	params["limit"] = notifHistoryPerPage
	params["offset"] = (page - 1) * notifHistoryPerPage
	err = db.NewQuery(`SELECT gkey, MIN(title) AS title, MIN(description) AS description, MIN(tr) AS tr,
			MIN(type) AS type, MAX(manual_id != '') AS manual,
			COUNT(*) AS cnt, SUM(CASE WHEN seen != '' THEN 1 ELSE 0 END) AS seen_cnt,
			MIN(created) AS first_at, MAX(created) AS last_at,
			CASE WHEN COUNT(*) = 1 THEN MIN(user) ELSE '' END AS user,
			CASE WHEN COUNT(*) = 1 THEN MIN(user_name) ELSE '' END AS user_name
		FROM (` + filtered + `)
		GROUP BY gkey
		ORDER BY last_at DESC
		LIMIT {:limit} OFFSET {:offset}`).Bind(params).All(&resp.Items)
	if err != nil {
		return e.InternalServerError("Lettura dello storico non riuscita.", err)
	}

	whereNoType, paramsNoType := f.where(false)
	err = db.NewQuery(`SELECT type, COUNT(*) AS cnt FROM (` + notifHistoryBaseSQL + `) WHERE ` + whereNoType + `
		GROUP BY type ORDER BY cnt DESC`).Bind(paramsNoType).All(&resp.Types)
	if err != nil {
		return e.InternalServerError("Lettura dello storico non riuscita.", err)
	}

	return e.JSON(http.StatusOK, resp)
}

type notifRecipient struct {
	ID       string `db:"id" json:"id"`
	User     string `db:"user" json:"user"`
	UserName string `db:"user_name" json:"user_name"`
	Created  string `db:"created" json:"created"`
	Seen     string `db:"seen" json:"seen"`
}

type notifGroupResponse struct {
	Key        string           `json:"key"`
	Count      int              `json:"count"`
	Seen       int              `json:"seen"`
	Data       map[string]any   `json:"data"`
	TrParams   string           `json:"tr_named_params"`
	Recipients []notifRecipient `json:"recipients"`
	// Truncated: i destinatari sono piu` di quelli elencati.
	Truncated bool `json:"truncated"`
}

// notificationsGroup: il dettaglio di un invio dello storico, con gli stessi
// filtri della lista e la chiave del gruppo.
func notificationsGroup(e *core.RequestEvent) error {
	f, errMsg := notifParseFilter(e)
	if errMsg != "" {
		return e.BadRequestError(errMsg, nil)
	}
	key := e.Request.URL.Query().Get("key")
	if key == "" {
		return e.BadRequestError("Manca la chiave dell'invio.", nil)
	}
	where, params := f.where(true)
	params["key"] = key
	params["limit"] = notifGroupRecipientsMax
	group := "SELECT *, " + notifHistoryKeySQL + " AS gkey FROM (" + notifHistoryBaseSQL + ") WHERE " + where
	group = "SELECT * FROM (" + group + ") WHERE gkey = {:key}"

	db := e.App.DB()
	resp := notifGroupResponse{Key: key, Recipients: []notifRecipient{}}
	var totals struct {
		Rows int `db:"n_rows"`
		Seen int `db:"seen_cnt"`
	}
	if err := db.NewQuery(`SELECT COUNT(*) AS n_rows, COALESCE(SUM(CASE WHEN seen != '' THEN 1 ELSE 0 END), 0) AS seen_cnt
		FROM (` + group + `)`).Bind(params).One(&totals); err != nil {
		return e.InternalServerError("Lettura dell'invio non riuscita.", err)
	}
	if totals.Rows == 0 {
		return e.NotFoundError("Invio non trovato nel periodo scelto.", nil)
	}
	resp.Count, resp.Seen = totals.Rows, totals.Seen

	var sample struct {
		Data     string `db:"data"`
		TrParams string `db:"tr_named_params"`
	}
	if err := db.NewQuery(`SELECT g.data, COALESCE(n.tr_named_params, '') AS tr_named_params
		FROM (` + group + `) g JOIN user_notifications n ON n.id = g.id
		ORDER BY g.created LIMIT 1`).Bind(params).One(&sample); err != nil {
		return e.InternalServerError("Lettura dell'invio non riuscita.", err)
	}
	if json.Unmarshal([]byte(sample.Data), &resp.Data) == nil {
		// internal_id e` l'id della singola riga, non dell'invio
		delete(resp.Data, "internal_id")
	}
	if sample.TrParams != "null" {
		resp.TrParams = sample.TrParams
	}

	if err := db.NewQuery(`SELECT id, user, user_name, created, seen FROM (` + group + `)
		ORDER BY created DESC LIMIT {:limit}`).Bind(params).All(&resp.Recipients); err != nil {
		return e.InternalServerError("Lettura dei destinatari non riuscita.", err)
	}
	resp.Truncated = resp.Count > len(resp.Recipients)

	return e.JSON(http.StatusOK, resp)
}

// notifParseStates legge notify_me_events come dbtools.GetUsersByState.
func notifParseStates(value string) []string {
	var out []string
	_ = json.Unmarshal([]byte(value), &out)
	return out
}
