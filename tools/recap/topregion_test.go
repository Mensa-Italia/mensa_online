package recap

import (
	"fmt"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

// La regione piu' attiva e` la prima della classifica delle regioni
// ricalcolata sull'anno solare, non quella con piu' eventi o piu' timbri.
//
// Lombardia: 30 soci e tre eventi, a ognuno dei quali timbra lo stesso socio.
// Puglia: 3 soci e un solo evento, a cui timbrano tutti e tre. Per numero di
// eventi (o di timbri: 3 a 3) vincerebbe la Lombardia; per la classifica, che
// pesa la quota di soci che partecipa, vince la Puglia: li` timbra tutta la
// regione, in Lombardia uno su trenta (sotto la soglia che da` punti pieni).
func TestTopRegionFromLeaderboard(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	s := &seed{t: t, app: app}

	s.save("local_offices", "loLO", map[string]any{"name": "Lombardia", "region": "Lombardia", "slug": "lombardia"})
	s.save("local_offices", "loPU", map[string]any{"name": "Puglia", "region": "Basilicata e Puglia", "slug": "puglia"})
	s.save("positions", "pMI", map[string]any{"name": "Duomo", "address": "Piazza del Duomo, 20122 Milano MI, Italia", "state": "Lombardia", "lat": 45.4642, "lon": 9.19})
	s.save("positions", "pBA", map[string]any{"name": "Lungomare", "address": "Lungomare, 70121 Bari BA, Italia", "state": "Puglia", "lat": 41.1171, "lon": 16.8719})

	member := func(id, area string) {
		s.save("users", id, map[string]any{"email": id + "@example.test", "name": "Socio " + id, "is_membership_active": true})
		s.save("members_registry", id, map[string]any{"area": area, "is_active": true})
	}
	for i := 0; i < 30; i++ {
		member(fmt.Sprintf("%d", 2001+i), "Lombardia")
	}
	for i := 0; i < 3; i++ {
		member(fmt.Sprintf("%d", 2101+i), "Puglia")
	}

	s.event("m1", "Aperitivo a Milano", "", "pMI", "loLO", false, utc(2026, 2, 10, 18, 0))
	s.event("m2", "Cena a Milano", "", "pMI", "loLO", false, utc(2026, 3, 10, 18, 0))
	s.event("m3", "Museo a Milano", "", "pMI", "loLO", false, utc(2026, 4, 10, 18, 0))
	s.event("b1", "Mensa al mare", "", "pBA", "loPU", false, utc(2026, 5, 10, 18, 0))
	s.redeem("2001", "sm1", utc(2026, 2, 10, 20, 0))
	s.redeem("2001", "sm2", utc(2026, 3, 10, 20, 0))
	s.redeem("2001", "sm3", utc(2026, 4, 10, 20, 0))
	for i := 0; i < 3; i++ {
		s.redeem(fmt.Sprintf("%d", 2101+i), "sb1", utc(2026, 5, 10, 20, 0))
	}

	sh, err := loadShared(app, yearWindow(2026))
	if err != nil {
		t.Fatal(err)
	}
	if got := sh.association.TopRegion; got != "Basilicata e Puglia" {
		t.Errorf("regione piu' attiva %q, attesa la prima della classifica (Basilicata e Puglia)", got)
	}
	if sh.association.Events != 4 || sh.association.Regions != 2 {
		t.Errorf("associazione %+v", sh.association)
	}

	// Un anno senza eventi non ha una regione piu' attiva.
	empty, err := loadShared(app, yearWindow(2024))
	if err != nil {
		t.Fatal(err)
	}
	if empty.association.TopRegion != "" {
		t.Errorf("anno vuoto: %q", empty.association.TopRegion)
	}
}
