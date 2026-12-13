package adminui

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"mensadb/tools/dbtools"
	"mensadb/tools/regionkey"
	"mensadb/tools/regionmedals"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/pocketbase/pocketbase/tools/security"
)

// Pagina "Notifiche": storico delle notifiche salvate in user_notifications
// (notifications_history.go) e invio manuale.
//
// L'invio riusa il trasporto di sempre (tools/dbtools): niente topic FCM, una
// notifica per utente, salvata in user_notifications e mandata ai token dei
// suoi users_devices. I gruppi sono quelli che il codice usa gia`:
//
//   - user: un socio, con SendPushNotificationToUser;
//   - region: i soci attivi del registro la cui area porta alla regione
//     (regionmedals.ActiveMembers, la stessa regola delle medaglie di
//     regione), con SendPushNotificationToUsers;
//   - interest: chi ha scelto di ricevere gli eventi di una regione
//     (users_metadata notify_me_events, dbtools.GetUsersByState: gli stessi
//     destinatari di un evento locale), con SendPushNotificationToUsers;
//   - all: tutti gli utenti, con SendPushNotificationToAllUsers, come il
//     messaggio degli sviluppatori e gli eventi nazionali.
//
// Per region e interest restano fuori i soci non registrati nell'app (non
// hanno un record users: la notifica non si salverebbe) e chi ha spento le
// notifiche generali (notify_general = false), come per compleanni e
// classifica. Per all no: SendPushNotificationToAllUsers non filtra, e
// l'anteprima lo dice. Per user si manda comunque, con un avviso.
//
// Ogni invio porta in data un manual_id: raggruppa le righe nello storico e
// finisce nel log di PocketBase insieme al superuser che ha inviato.

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/notifications/history", notificationsHistory)
		g.GET("/notifications/history/group", notificationsGroup)
		g.GET("/notifications/regions", notificationsRegions)
		g.GET("/notifications/users", notificationsUsers)
		g.POST("/notifications/preview", notificationsPreview)
		g.POST("/notifications/send", notificationsSend)
	})
}

const (
	notifTargetUser     = "user"
	notifTargetRegion   = "region"
	notifTargetInterest = "interest"
	notifTargetAll      = "all"

	// notifManualType e` data.type delle notifiche manuali senza collegamento:
	// l'app non lo conosce, quindi mostra la campanella e, toccata, apre il
	// dettaglio con titolo e testo.
	notifManualType = "admin_message"

	// notifConfirmAllWord va scritta per mandare a tutti: la seconda conferma
	// della pagina, ricontrollata qui.
	notifConfirmAllWord = "TUTTI"

	notifMaxTitleRunes = 120
	// Il payload FCM non supera i 4 KB: 600 caratteri stanno larghi anche
	// con lettere accentate ed emoji.
	notifMaxBodyRunes = 600

	// notifDuplicateWindow: lo stesso invio (destinatari e testo) ripetuto entro
	// questo tempo viene rifiutato, contro i doppi clic e le doppie schede.
	notifDuplicateWindow = 2 * time.Minute
)

// Punti di invio, sostituibili nei test: nessun test deve arrivare a Firebase.
var (
	notifSendToUser  = func(app core.App, n dbtools.PushNotification) { dbtools.SendPushNotificationToUser(app, n) }
	notifSendToUsers = func(app core.App, ns []dbtools.PushNotification) { dbtools.SendPushNotificationToUsers(app, ns) }
	notifSendToAll   = func(app core.App, n dbtools.PushNotification) { dbtools.SendPushNotificationToAllUsers(app, n) }

	// notifRunAsync fa partire gli invii di gruppo, che per migliaia di utenti
	// durano minuti: la richiesta risponde subito. Nei test e` sincrona.
	notifRunAsync = func(f func()) { go f() }
)

// notifLinkKinds: i collegamenti che l'app sa aprire da una notifica, con la
// chiave dell'id in data (NotificationRouter.targetFromData dell'app).
var notifLinkKinds = map[string]string{
	"event":        "event_id",
	"deal":         "deal_id",
	"local_office": "slug",
}

type notifTarget struct {
	Kind string `json:"kind"`
	// User e` l'id del socio per Kind user.
	User string `json:"user"`
	// Region e` la chiave di regione (regionkey) per Kind region, il nome
	// della regione (positions.state) per Kind interest.
	Region string `json:"region"`
}

type notifLink struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type notifPreviewRequest struct {
	Target notifTarget `json:"target"`
	Link   notifLink   `json:"link"`
}

type notifSendRequest struct {
	Target  notifTarget `json:"target"`
	Link    notifLink   `json:"link"`
	Title   string      `json:"title"`
	Body    string      `json:"body"`
	Confirm string      `json:"confirm"`
}

type notifDevice struct {
	Name     string `json:"name"`
	Language string `json:"language"`
	Created  string `json:"created"`
	Updated  string `json:"updated"`
}

type notifUser struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Email     string        `json:"email"`
	NotifyOff bool          `json:"notify_off"`
	Devices   []notifDevice `json:"devices"`
}

// notifAudience e` a chi arriva un invio.
type notifAudience struct {
	// People: quante notifiche si salvano (una per utente).
	People int `json:"people"`
	// WithDevice: quanti di questi hanno almeno un dispositivo con token,
	// cioe` ricevono anche la push e non solo la notifica in app.
	WithDevice int `json:"with_device"`
	// Devices: i token a cui parte la push.
	Devices int `json:"devices"`
	// NotifyOff: chi ha notify_general = false. Per region e interest sono
	// esclusi (NotifyOffExcluded), per all e user inclusi.
	NotifyOff         int  `json:"notify_off"`
	NotifyOffExcluded bool `json:"notify_off_excluded"`
	// NotInApp: per region, i soci del registro senza un utente nell'app.
	NotInApp int `json:"not_in_app,omitempty"`
	// Label descrive i destinatari per il riepilogo ("Lombardia", un nome).
	Label string     `json:"label"`
	User  *notifUser `json:"user,omitempty"`

	userIDs []string
}

type notifPreviewResponse struct {
	Audience  notifAudience `json:"audience"`
	LinkLabel string        `json:"link_label,omitempty"`
}

type notifSendResponse struct {
	ManualID string        `json:"manual_id"`
	Audience notifAudience `json:"audience"`
	// Async: l'invio continua in background (gruppi), i numeri sono quelli
	// previsti.
	Async bool `json:"async"`
}

// notifIndex sono i dati che servono per contare i destinatari, letti
// con tre query in tutto.
type notifIndex struct {
	users     map[string]bool
	devices   map[string]int // token per utente
	notifyOff map[string]bool
}

func notifLoadIndex(app core.App) (*notifIndex, error) {
	idx := &notifIndex{users: map[string]bool{}, devices: map[string]int{}, notifyOff: map[string]bool{}}

	var ids []string
	if err := app.DB().NewQuery("SELECT id FROM users").Column(&ids); err != nil {
		return nil, err
	}
	for _, id := range ids {
		idx.users[id] = true
	}

	var devs []struct {
		User  string `db:"user"`
		Count int    `db:"n"`
	}
	if err := app.DB().NewQuery(`SELECT user, COUNT(*) AS n FROM users_devices
		WHERE user != '' AND firebase_id != '' GROUP BY user`).All(&devs); err != nil {
		return nil, err
	}
	for _, d := range devs {
		idx.devices[d.User] = d.Count
	}

	ids = nil
	if err := app.DB().NewQuery(`SELECT DISTINCT user FROM users_metadata
		WHERE key = 'notify_general' AND value = 'false'`).Column(&ids); err != nil {
		return nil, err
	}
	for _, id := range ids {
		idx.notifyOff[id] = true
	}
	return idx, nil
}

// count riempie i numeri di a per gli utenti dati. Con excludeOff chi ha
// spento le notifiche generali resta fuori da a.userIDs.
func (idx *notifIndex) count(a *notifAudience, ids []string, excludeOff bool) {
	seen := map[string]bool{}
	a.NotifyOffExcluded = excludeOff
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if !idx.users[id] {
			a.NotInApp++
			continue
		}
		if idx.notifyOff[id] {
			a.NotifyOff++
			if excludeOff {
				continue
			}
		}
		a.userIDs = append(a.userIDs, id)
		a.People++
		if n := idx.devices[id]; n > 0 {
			a.WithDevice++
			a.Devices += n
		}
	}
	sort.Strings(a.userIDs)
}

// errNotifTarget: errFoo e non notifFoo per staticcheck (ST1012).
var errNotifTarget = errors.New("destinatari non validi")

// notifResolveAudience dice a chi arriverebbe un invio, senza mandare niente.
func notifResolveAudience(app core.App, target notifTarget) (*notifAudience, error) {
	idx, err := notifLoadIndex(app)
	if err != nil {
		return nil, err
	}
	a := &notifAudience{}

	switch target.Kind {
	case notifTargetUser:
		user, err := app.FindRecordById("users", strings.TrimSpace(target.User))
		if err != nil {
			return nil, errNotifTarget
		}
		info, err := notifLoadUser(app, user, idx)
		if err != nil {
			return nil, err
		}
		a.User = info
		a.Label = notifUserLabel(info)
		idx.count(a, []string{user.Id}, false)

	case notifTargetRegion:
		key := regionkey.OfRegistryArea(target.Region)
		if key == "" {
			return nil, errNotifTarget
		}
		members, err := regionmedals.ActiveMembers(app)
		if err != nil {
			return nil, err
		}
		a.Label = key
		idx.count(a, members[key], true)

	case notifTargetInterest:
		state := strings.TrimSpace(target.Region)
		if !notifValidState(app, state) {
			return nil, errNotifTarget
		}
		ids, err := dbtools.GetUsersByState(app, state)
		if err != nil {
			return nil, err
		}
		a.Label = state
		idx.count(a, ids, true)

	case notifTargetAll:
		ids := make([]string, 0, len(idx.users))
		for id := range idx.users {
			ids = append(ids, id)
		}
		a.Label = "tutti gli utenti dell'app"
		idx.count(a, ids, false)

	default:
		return nil, errNotifTarget
	}
	return a, nil
}

// notifValidState: una regione di positions.state (quelle tra cui l'app fa
// scegliere le notifiche degli eventi), "NaN" esclusa.
func notifValidState(app core.App, state string) bool {
	if state == "" || state == "NaN" {
		return false
	}
	for _, s := range notifPositionStates(app) {
		if s == state {
			return true
		}
	}
	return false
}

func notifPositionStates(app core.App) []string {
	c, err := app.FindCollectionByNameOrId("positions")
	if err != nil {
		return nil
	}
	f, ok := c.Fields.GetByName("state").(*core.SelectField)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(f.Values))
	for _, v := range f.Values {
		if v != "NaN" {
			out = append(out, v)
		}
	}
	return out
}

func notifUserLabel(u *notifUser) string {
	if u.Name != "" {
		return u.Name
	}
	if u.Email != "" {
		return u.Email
	}
	return u.ID
}

// notifLoadUser: nome, mail e dispositivi del socio, senza i token.
func notifLoadUser(app core.App, user *core.Record, idx *notifIndex) (*notifUser, error) {
	info := &notifUser{
		ID:        user.Id,
		Name:      user.GetString("name"),
		Email:     user.Email(),
		NotifyOff: idx.notifyOff[user.Id],
		Devices:   []notifDevice{},
	}
	var devs []struct {
		Name     string `db:"device_name"`
		Language string `db:"language"`
		Created  string `db:"created"`
		Updated  string `db:"updated"`
	}
	err := app.DB().NewQuery(`SELECT device_name, language, created, updated FROM users_devices
		WHERE user = {:u} AND firebase_id != '' ORDER BY updated DESC`).
		Bind(dbx.Params{"u": user.Id}).All(&devs)
	if err != nil {
		return nil, err
	}
	for _, d := range devs {
		info.Devices = append(info.Devices, notifDevice(d))
	}
	return info, nil
}

// notifResolveLink controlla che il collegamento esista e ritorna il nome da
// mostrare, o il messaggio d'errore per la pagina. Kind vuoto = nessun
// collegamento.
func notifResolveLink(app core.App, link notifLink) (label, errMsg string) {
	id := strings.TrimSpace(link.ID)
	switch link.Kind {
	case "":
		return "", ""
	case "event":
		r, err := app.FindRecordById("events", id)
		if err != nil {
			return "", "Evento non trovato."
		}
		return "Evento: " + r.GetString("name"), ""
	case "deal":
		r, err := app.FindRecordById("deals", id)
		if err != nil {
			return "", "Convenzione non trovata."
		}
		return "Convenzione: " + r.GetString("name"), ""
	case "local_office":
		if id == "" {
			return "", "Sede locale senza slug."
		}
		r, err := app.FindFirstRecordByData("local_offices", "slug", id)
		if err != nil {
			return "", "Sede locale non trovata."
		}
		return "Sede locale: " + r.GetString("name"), ""
	}
	return "", "Collegamento non valido."
}

func notificationsPreview(e *core.RequestEvent) error {
	var req notifPreviewRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Richiesta non valida.", err)
	}
	a, err := notifResolveAudience(e.App, req.Target)
	if errors.Is(err, errNotifTarget) {
		return e.BadRequestError("Destinatari non validi.", nil)
	}
	if err != nil {
		return e.InternalServerError("Calcolo dei destinatari non riuscito.", err)
	}
	label, errMsg := notifResolveLink(e.App, req.Link)
	if errMsg != "" {
		return e.BadRequestError(errMsg, nil)
	}
	return e.JSON(http.StatusOK, notifPreviewResponse{Audience: *a, LinkLabel: label})
}

// notifRecentSends ricorda gli ultimi invii per rifiutare i doppioni.
var notifRecentSends = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

// notifClaimSend registra l'invio con chiave key; false se uno identico e`
// partito da meno di notifDuplicateWindow.
func notifClaimSend(key string, now time.Time) bool {
	notifRecentSends.Lock()
	defer notifRecentSends.Unlock()
	for k, t := range notifRecentSends.at {
		if now.Sub(t) > notifDuplicateWindow {
			delete(notifRecentSends.at, k)
		}
	}
	if t, ok := notifRecentSends.at[key]; ok && now.Sub(t) <= notifDuplicateWindow {
		return false
	}
	notifRecentSends.at[key] = now
	return true
}

func notifSendKey(req notifSendRequest, title, body string) string {
	h := sha256.Sum256([]byte(strings.Join([]string{
		req.Target.Kind, req.Target.User, req.Target.Region, req.Link.Kind, req.Link.ID, title, body,
	}, "\x1f")))
	return hex.EncodeToString(h[:])
}

func notificationsSend(e *core.RequestEvent) error {
	var req notifSendRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Richiesta non valida.", err)
	}

	title := strings.TrimSpace(req.Title)
	body := strings.TrimSpace(req.Body)
	if title == "" || body == "" {
		return e.BadRequestError("Servono titolo e testo.", nil)
	}
	if utf8.RuneCountInString(title) > notifMaxTitleRunes {
		return e.BadRequestError("Titolo troppo lungo.", nil)
	}
	if utf8.RuneCountInString(body) > notifMaxBodyRunes {
		return e.BadRequestError("Testo troppo lungo.", nil)
	}
	if req.Target.Kind == notifTargetAll && req.Confirm != notifConfirmAllWord {
		return e.BadRequestError("Per inviare a tutti serve la conferma esplicita.", nil)
	}

	if _, errMsg := notifResolveLink(e.App, req.Link); errMsg != "" {
		return e.BadRequestError(errMsg, nil)
	}
	a, err := notifResolveAudience(e.App, req.Target)
	if errors.Is(err, errNotifTarget) {
		return e.BadRequestError("Destinatari non validi.", nil)
	}
	if err != nil {
		return e.InternalServerError("Calcolo dei destinatari non riuscito.", err)
	}
	if a.People == 0 {
		return e.BadRequestError("Nessun destinatario.", nil)
	}

	if !notifClaimSend(notifSendKey(req, title, body), time.Now()) {
		return e.Error(http.StatusConflict, "Lo stesso messaggio agli stessi destinatari è appena partito: controlla lo storico prima di rimandarlo.", nil)
	}

	manualID := security.RandomStringWithAlphabet(15, "abcdefghijklmnopqrstuvwxyz0123456789")
	data := map[string]string{"type": notifManualType, "manual_id": manualID}
	if req.Link.Kind != "" {
		data["type"] = req.Link.Kind
		data[notifLinkKinds[req.Link.Kind]] = strings.TrimSpace(req.Link.ID)
	}
	base := dbtools.PushNotification{Title: title, Body: body}

	by := ""
	if e.Auth != nil {
		by = e.Auth.Email()
	}
	e.App.Logger().Info("adminui: notifica manuale",
		"manual_id", manualID, "kind", req.Target.Kind, "user", req.Target.User, "region", req.Target.Region,
		"link", req.Link.Kind+":"+req.Link.ID, "people", a.People, "devices", a.Devices, "title", title, "by", by)

	app := e.App
	async := false
	switch req.Target.Kind {
	case notifTargetUser:
		n := base
		n.UserId = a.userIDs[0]
		n.Data = notifCopyData(data)
		notifSendToUser(app, n)
	case notifTargetAll:
		async = true
		n := base
		n.Data = notifCopyData(data)
		notifRunAsync(func() {
			defer notifRecover(app, manualID)
			notifSendToAll(app, n)
		})
	default:
		async = true
		// una mappa Data per utente: SendPushNotificationToUser ci scrive
		// dentro internal_id
		ns := make([]dbtools.PushNotification, 0, len(a.userIDs))
		for _, id := range a.userIDs {
			n := base
			n.UserId = id
			n.Data = notifCopyData(data)
			ns = append(ns, n)
		}
		notifRunAsync(func() {
			defer notifRecover(app, manualID)
			notifSendToUsers(app, ns)
		})
	}

	return e.JSON(http.StatusOK, notifSendResponse{ManualID: manualID, Audience: *a, Async: async})
}

func notifCopyData(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

func notifRecover(app core.App, manualID string) {
	if r := recover(); r != nil {
		app.Logger().Error("adminui: invio notifica manuale interrotto", "manual_id", manualID, "panic", r)
	}
}

type notifRegion struct {
	Key string `json:"key"`
	// Offices: le sedi locali della regione, per riconoscerla.
	Offices []string `json:"offices,omitempty"`
	notifAudience
}

type notifRegionsResponse struct {
	Region   []notifRegion `json:"region"`
	Interest []notifRegion `json:"interest"`
	All      notifAudience `json:"all"`
}

// notificationsRegions elenca le regioni con i destinatari di ciascuna, per
// la scelta nella pagina.
func notificationsRegions(e *core.RequestEvent) error {
	app := e.App
	idx, err := notifLoadIndex(app)
	if err != nil {
		return e.InternalServerError("Lettura dei destinatari non riuscita.", err)
	}

	members, err := regionmedals.ActiveMembers(app)
	if err != nil {
		return e.InternalServerError("Lettura del registro soci non riuscita.", err)
	}
	var offices []struct {
		Name string `db:"name"`
		Key  string `db:"region_key"`
	}
	// region_key c'e` dalla migrazione del gruppo locale; se mancasse si va
	// avanti senza nomi delle sedi
	_ = app.DB().NewQuery("SELECT name, region_key FROM local_offices WHERE region_key != '' ORDER BY name").All(&offices)
	officesByKey := map[string][]string{}
	for _, o := range offices {
		officesByKey[o.Key] = append(officesByKey[o.Key], o.Name)
	}

	resp := notifRegionsResponse{Region: []notifRegion{}, Interest: []notifRegion{}}
	for key, ids := range members {
		opt := notifRegion{Key: key, Offices: officesByKey[key]}
		idx.count(&opt.notifAudience, ids, true)
		opt.userIDs = nil
		resp.Region = append(resp.Region, opt)
	}
	sort.Slice(resp.Region, func(i, j int) bool { return resp.Region[i].Key < resp.Region[j].Key })

	// notify_me_events in una passata sola, invece di GetUsersByState per
	// ogni regione: stessa regola
	byState, err := notifUsersByStates(app)
	if err != nil {
		return e.InternalServerError("Lettura delle preferenze non riuscita.", err)
	}
	for _, state := range notifPositionStates(app) {
		opt := notifRegion{Key: state}
		idx.count(&opt.notifAudience, byState[state], true)
		opt.userIDs = nil
		resp.Interest = append(resp.Interest, opt)
	}

	all := make([]string, 0, len(idx.users))
	for id := range idx.users {
		all = append(all, id)
	}
	idx.count(&resp.All, all, false)
	resp.All.userIDs = nil

	return e.JSON(http.StatusOK, resp)
}

// notifUsersByStates e` dbtools.GetUsersByState per tutte le regioni insieme.
func notifUsersByStates(app core.App) (map[string][]string, error) {
	var rows []struct {
		User  string `db:"user"`
		Value string `db:"value"`
	}
	if err := app.DB().NewQuery("SELECT user, value FROM users_metadata WHERE key = 'notify_me_events'").All(&rows); err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, r := range rows {
		for _, s := range notifParseStates(r.Value) {
			out[s] = append(out[s], r.User)
		}
	}
	return out, nil
}

type notifUserItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Devices int    `json:"devices"`
}

// notificationsUsers cerca i soci per nome, mail o id (anche parziali).
func notificationsUsers(e *core.RequestEvent) error {
	q := strings.TrimSpace(e.Request.URL.Query().Get("q"))
	items := []notifUserItem{}
	if q == "" {
		return e.JSON(http.StatusOK, map[string]any{"items": items})
	}
	like := "%" + notifEscapeLike(q) + "%"
	err := e.App.DB().NewQuery(`SELECT u.id, u.name, u.email,
			(SELECT COUNT(*) FROM users_devices d WHERE d.user = u.id AND d.firebase_id != '') AS devices
		FROM users u
		WHERE u.id = {:q} OR u.name LIKE {:like} ESCAPE '\' OR u.email LIKE {:like} ESCAPE '\'
		ORDER BY (u.id = {:q}) DESC, u.name
		LIMIT 20`).
		Bind(dbx.Params{"q": q, "like": like}).All(&items)
	if err != nil {
		return e.InternalServerError("Ricerca non riuscita.", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"items": items})
}

func notifEscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
