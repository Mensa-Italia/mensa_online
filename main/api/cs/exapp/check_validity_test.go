package exapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

// TestCheckValidityMembershipStates: /valid deve dare il socio per valido
// finche' e` nel Registro soci (is_membership_active), anche con la tessera
// formalmente scaduta (periodo di grazia, o data vecchia perche' il socio ha
// rinnovato senza rifare login), e non deve mai dare per valido chi Area32
// ha disattivato, che la tessera sia ancora valida (sospeso) o no.
func TestCheckValidityMembershipStates(t *testing.T) {
	f := newFixture(t)
	day := 24 * time.Hour

	cases := []struct {
		name   string
		active bool
		expire time.Duration // rispetto ad adesso
		want   int
	}{
		{"in regola", true, 200 * day, 200},
		{"in grazia: scaduta da 5 giorni, ancora nel registro", true, -5 * day, 200},
		{"rinnovato senza login: data vecchia, ancora nel registro", true, -60 * day, 200},
		{"sospeso con tessera ancora valida", false, 200 * day, 404},
		{"scaduto e uscito dal registro", false, -20 * day, 404},
	}

	users, _ := f.app.FindCollectionByNameOrId("users")
	grants, _ := f.app.FindCollectionByNameOrId("ex_granted_permissions")

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := core.NewRecord(users)
			u.Id = "valid" + strings.Repeat("0", 9) + string(rune('a'+i))
			u.SetEmail(u.Id + "@example.com")
			u.SetPassword("password-di-prova")
			u.Set("username", "user_"+u.Id)
			u.Set("name", "Socio "+u.Id)
			u.Set("is_membership_active", tc.active)
			u.Set("expire_membership", time.Now().Add(tc.expire))
			if err := f.app.Save(u); err != nil {
				t.Fatal(err)
			}

			g := core.NewRecord(grants)
			g.Set("user", u.Id)
			g.Set("ex_app", f.appA.Id)
			g.Set("permissions", []string{"CHECK_USER_EXISTENCE"})
			if err := f.app.Save(g); err != nil {
				t.Fatal(err)
			}

			form := url.Values{"member_id": {u.Id}}
			req := httptest.NewRequest(http.MethodPost, "/api/cs/exapp/valid", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Authorization", f.keyANone)
			rec := httptest.NewRecorder()
			e := new(core.RequestEvent)
			e.App = f.app
			e.Request = req
			e.Response = rec
			if err := checkValidity(e); err != nil {
				t.Fatalf("handler ha ritornato un errore: %v", err)
			}
			if rec.Code != tc.want {
				t.Fatalf("status = %d, atteso %d (body %q)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}
