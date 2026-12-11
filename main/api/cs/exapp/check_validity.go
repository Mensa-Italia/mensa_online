package exapp

import (
	"database/sql"
	"errors"
	"mensadb/main/hooks"
	"slices"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func checkValidity(e *core.RequestEvent) error {
	authKey := e.Request.Header.Get("Authorization")
	if !hooks.CheckKey(e.App, authKey, "CHECK_USER_EXISTENCE") {
		return e.String(401, "Unauthorized")
	}
	keyAppId, err := hooks.GetKeyAppId(e.App, authKey)
	if err != nil {
		return e.String(401, "Unauthorized")
	}

	// 400: richiesta malformata (parametro mancante o vuoto)
	userId := strings.TrimSpace(e.Request.FormValue("member_id"))
	if userId == "" {
		return e.String(400, "Missing member_id")
	}

	records, err := e.App.FindAllRecords("ex_granted_permissions",
		dbx.NewExp("user = {:user}", dbx.Params{"user": userId}),
		dbx.NewExp("ex_app = {:exapp}", dbx.Params{"exapp": keyAppId}),
	)
	if err != nil {
		return e.String(500, "Internal Server Error")
	}
	// Nessun permesso concesso per questo utente: rispondiamo 404
	// per non rivelare all'app esterna se l'utente esiste o meno.
	if len(records) == 0 {
		return e.String(404, "Not Found")
	}

	listOfGrantedPermissions := records[0].GetStringSlice("permissions")
	if !slices.Contains(listOfGrantedPermissions, "CHECK_USER_EXISTENCE") {
		return e.String(403, "Forbidden")
	}

	user, err := e.App.FindRecordById("users", userId)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return e.String(404, "Not Found")
		}
		return e.String(500, "Internal Server Error")
	}

	// L'unico segnale di validita` e` is_membership_active, che il sync
	// notturno allinea al Registro soci di Area32 (vedi
	// dbtools.RemoteRetrieveMembersFromArea32): chi ne esce, per tessera
	// scaduta oltre il periodo di grazia o per sospensione/espulsione decisa
	// dalla segreteria, passa a false e qui risulta 404.
	//
	// expire_membership NON si guarda, di proposito:
	//   - nei 15 giorni di grazia dopo la scadenza il socio e` ancora nel
	//     registro, quindi e` attivo anche se la data e` gia` passata;
	//   - la data si aggiorna solo quando il socio fa login (il sync non la
	//     tocca), quindi dopo un rinnovo resta quella vecchia finche' il socio
	//     non rientra in app: un tetto "scadenza + 15 giorni" respingerebbe
	//     soci rinnovati.
	// Il sospeso con tessera ancora valida (integrity.Deactivated) ha comunque
	// is_membership_active=false, quindi non c'e` modo di scambiarlo per uno
	// in grazia.
	if !user.GetBool("is_membership_active") {
		return e.String(404, "Not Found")
	}

	return e.JSON(200, map[string]interface{}{
		"username":             user.GetString("username"),
		"name":                 user.GetString("name"),
		"is_membership_active": user.GetBool("is_membership_active"),
	})
}
