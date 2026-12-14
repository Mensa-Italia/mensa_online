package wrapnotify

import (
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"mensadb/tools/dbtools"
	"mensadb/tools/recap"
	"mensadb/tools/wrap"
)

const (
	// enabledKey accende la notifica: finche` non vale "true" il cron non
	// manda niente, cosi` si accende solo dopo aver caricato le chiavi su
	// Tolgee. Se e` spenta allo start del wrap e la si accende dopo, la
	// notifica parte allora.
	enabledKey = "notify_wrap"
	trTag      = "push_notification.wrap"
)

// running impedisce due giri sovrapposti nello stesso processo: il cron
// gira ogni minuto e mandare a tutti i soci puo` durare di piu`.
var running sync.Mutex

// Run annuncia i wrap appena diventati visibili: per ogni wrap con la
// finestra aperta (start <= now < end) e notified vuoto, una notifica a ogni
// socio attivo con l'account nell'app che non ha spento `notify_general`.
// Non serve un dispositivo registrato: la notifica salvata la vede anche chi
// non ha le push.
//
// Una volta sola per wrap: notified si scrive PRIMA di cominciare a mandare,
// con un UPDATE condizionato (vince un solo giro anche fra due processi).
// Se il giro si interrompe a meta`, chi non l'ha ricevuta resta senza:
// meglio una notifica persa che una doppia a tutti i soci.
func Run(app core.App, now time.Time) (int, error) {
	if dbtools.GetInternalConfig(app, enabledKey) != "true" {
		return 0, nil
	}
	if !running.TryLock() {
		return 0, nil
	}
	defer running.Unlock()

	pending, err := app.FindRecordsByFilter(wrap.Table, wrap.FieldNotified+" = ''", "year", 0, 0)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", wrap.Table, err)
	}
	sent := 0
	for _, w := range pending {
		if !wrap.InWindow(w, now) {
			continue
		}
		claimed, err := claim(app, w.Id, now)
		if err != nil {
			return sent, err
		}
		if !claimed {
			continue
		}
		n, err := notify(app, w)
		sent += n
		if err != nil {
			return sent, err
		}
		app.Logger().Info("[CRON] wrapnotify: notifica mandata", "wrap", w.Id, "year", w.GetInt(wrap.FieldYear), "sent", n)
	}
	return sent, nil
}

// claim segna il wrap come notificato, solo se nessuno l'ha gia` fatto.
func claim(app core.App, id string, now time.Time) (bool, error) {
	at, err := types.ParseDateTime(now)
	if err != nil {
		return false, err
	}
	res, err := app.DB().NewQuery(`UPDATE ` + wrap.Table + ` SET ` + wrap.FieldNotified + ` = {:at}, updated = {:at}
		WHERE id = {:id} AND ` + wrap.FieldNotified + ` = ''`).
		Bind(dbx.Params{"at": at.String(), "id": id}).Execute()
	if err != nil {
		return false, fmt.Errorf("segno di notifica del wrap %s: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func notify(app core.App, w *core.Record) (int, error) {
	var ids []string
	err := app.DB().NewQuery(`
		SELECT m.id FROM members_registry m
		WHERE m.is_active = TRUE
		  AND EXISTS (SELECT 1 FROM users u WHERE u.id = m.id)
		  AND NOT EXISTS (SELECT 1 FROM users_metadata um
		                  WHERE um.user = m.id AND um.key = 'notify_general' AND um.value = 'false')
		ORDER BY m.id`).Column(&ids)
	if err != nil {
		return 0, fmt.Errorf("members_registry: %w", err)
	}
	sent := 0
	for _, id := range ids {
		// Chi non ha un recap (l'account di sistema) non riceve l'invito.
		if !recap.HasRecap(id) {
			continue
		}
		dbtools.SendPushNotificationToUser(app, message(id, w))
		sent++
	}
	return sent, nil
}

func message(userID string, w *core.Record) dbtools.PushNotification {
	year := strconv.Itoa(w.GetInt(wrap.FieldYear))
	return dbtools.PushNotification{
		UserId:        userID,
		TrTag:         trTag,
		TrNamedParams: map[string]string{"year": year},
		Data:          map[string]string{"type": "wrap", "wrap_id": w.Id},
		// Testo di riserva finche` le chiavi non sono su Tolgee.
		Title: "Il tuo " + year + " in Mensa è pronto",
		Body:  "Timbri, luoghi e numeri del tuo anno: guardalo ora nell'app.",
	}
}
