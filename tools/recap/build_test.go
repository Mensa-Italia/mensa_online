package recap

import (
	"errors"
	"slices"
	"testing"
	"time"

	_ "mensadb/migrations"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Con Go 1.27 serve GOEXPERIMENT=nojsonv2 (vedi migrations).

// buildNow e' l'ora dei test: 13 dicembre 2026, mezzogiorno UTC.
var buildNow = time.Date(2026, time.December, 13, 12, 0, 0, 0, time.UTC)

type seed struct {
	t   *testing.T
	app core.App
}

// newSeededApp prepara un'app con tutte le migrazioni e i dati del recap:
//
//   - 1001 Anna, Lombardia (provincia "Milano"): 10 timbri nel 2026, tra
//     cui uno riscattato la notte di capodanno (23:30 UTC del 31/12/2025)
//     e uno libero; uno doppio, uno riscattato a capodanno 2027 (fuori);
//   - 1002 Bruno, area "Valle d'Aosta" (provincia "AO"): Piemonte
//     accorpato, tre timbri tutti in casa;
//   - 1003 Carla, area "Basilicata" (provincia "Matera"): Puglia accorpata;
//   - 1004 Dario, Lazio, nessun timbro;
//   - 1005 Elena, senza riga nel registro: un timbro libero;
//   - 1006 Franco, Lombardia senza provincia, nascosto dalla classifica;
//   - 1008 Gino, tre timbri nello stesso mese e nella stessa regione;
//   - 1009 Ilaria, tre timbri a dicembre in tre regioni;
//   - 1010 Jacopo, iscrizione scaduta: fuori dalla popolazione dei profili;
//   - 1007 Olga, organizza due eventi del 2026 (e uno del 2025);
//   - 5366 e un utente vuoto, che riscattano ma non contano.
func newSeededApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	s := &seed{t: t, app: app}
	// stamp_users ha un indice unico su (stamp, user): oggi un doppio
	// riscatto non si puo' salvare. Il calcolo tiene comunque il primo, per
	// i dati di prima dell'indice o di un domani senza; per provarlo qui
	// l'indice si toglie.
	if _, err := app.DB().NewQuery("DROP INDEX IF EXISTS `idx_oykQg6h`").Execute(); err != nil {
		t.Fatal(err)
	}

	s.save("local_offices", "loLO", map[string]any{"name": "Lombardia", "region": "Lombardia", "slug": "lombardia"})
	s.save("local_offices", "loPU", map[string]any{"name": "Puglia", "region": "Basilicata e Puglia", "slug": "puglia"})

	s.save("positions", "pMI", map[string]any{"name": "Duomo", "address": "Piazza del Duomo, 20122 Milano MI, Italia", "state": "Lombardia", "lat": 45.4642, "lon": 9.19})
	s.save("positions", "pBG", map[string]any{"name": "Citta' alta", "address": "Via XX Settembre 1, 24122 Bergamo BG, Italia", "state": "Lombardia", "lat": 45.6983, "lon": 9.6773})
	s.save("positions", "pAO", map[string]any{"name": "Teatro romano", "state": "Valle d'Aosta", "lat": 45.737, "lon": 7.3201})
	s.save("positions", "pTO", map[string]any{"name": "Mole", "address": "Via Po 1, Torino", "state": "Piemonte", "lat": 45.0703, "lon": 7.6869})
	s.save("positions", "pMT", map[string]any{"name": "Sassi", "address": "Via Roma 1, Matera", "state": "Basilicata", "lat": 40.6664, "lon": 16.6043})
	s.save("positions", "pBA", map[string]any{"name": "Lungomare", "address": "Lungomare, 70121 Bari BA, Italia", "state": "Puglia", "lat": 41.1171, "lon": 16.8719})
	s.save("positions", "pRM", map[string]any{"name": "Corso", "address": "Via del Corso, 00186 Roma RM, Italia", "state": "Lazio", "lat": 41.9028, "lon": 12.4964})

	for id, name := range map[string]string{"1001": "Anna Rossi", "1002": "Bruno Neri", "1003": "Carla Blu", "1004": "Dario Gialli",
		"1005": "Elena Verdi", "1006": "Franco Viola", "1007": "Olga Rosa", "1008": "Gino Grigi", "1009": "Ilaria Bruni", "5366": "Sistema"} {
		s.save("users", id, map[string]any{"email": id + "@example.test", "name": name, "is_membership_active": true})
	}
	s.save("users", "1010", map[string]any{"email": "1010@example.test", "name": "Jacopo Scaduto", "is_membership_active": false})

	s.save("members_registry", "1001", map[string]any{"name": "Rossi Anna", "area": "Lombardia", "state": "Milano", "city": "Milano", "is_active": true})
	s.save("members_registry", "1002", map[string]any{"area": "Valle d'Aosta", "state": "AO", "is_active": true})
	s.save("members_registry", "1003", map[string]any{"area": "Basilicata", "state": "Matera", "is_active": true})
	s.save("members_registry", "1004", map[string]any{"area": "Lazio", "state": "Roma", "is_active": true})
	s.save("members_registry", "1006", map[string]any{"area": "Lombardia", "state": "", "is_active": true})
	s.save("members_registry", "1007", map[string]any{"area": "Lombardia", "state": "MI", "is_active": true})
	s.save("members_registry", "1008", map[string]any{"area": "Lombardia", "state": "Bergamo", "is_active": true})
	s.save("members_registry", "1009", map[string]any{"area": "Lombardia", "state": "Milano", "is_active": true})
	s.save("users_metadata", "", map[string]any{"user": "1006", "key": "leaderboard_hidden", "value": "true"})
	s.save("users_metadata", "", map[string]any{"user": "1001", "key": "leaderboard_hidden", "value": "false"})

	// Eventi, ciascuno con il suo timbro collegato per relazione.
	s.event("eOld", "Natale 2025", "1007", "pMI", "", false, utc(2025, 12, 15, 19, 0))
	s.event("e1", "Aperitivo", "1007", "pMI", "loLO", false, utc(2026, 1, 10, 18, 0))
	s.event("e2", "Cena", "1007", "pBG", "", false, utc(2026, 3, 20, 19, 0))
	s.event("e3", "Raduno nazionale", "", "pRM", "", true, utc(2026, 5, 1, 9, 0))
	s.event("e11", "Museo del cinema", "", "pTO", "", false, utc(2026, 4, 4, 15, 0))
	s.event("e12", "Assemblea nazionale", "", "pMI", "", true, utc(2026, 4, 18, 9, 0))
	s.event("e8", "Quiz online", "", "", "loLO", false, utc(2026, 6, 10, 18, 0))
	s.event("e4", "Gita ad Aosta", "", "pAO", "", false, utc(2026, 7, 10, 8, 0))
	s.event("e5", "Torino sotterranea", "", "pTO", "", false, utc(2026, 9, 10, 8, 0))
	s.event("e6", "Notte nei Sassi", "", "pMT", "", false, utc(2026, 10, 10, 18, 0))
	s.event("e7", "Mensa al mare", "", "pBA", "", false, utc(2026, 11, 10, 18, 0))
	s.event("e10", "Cena di Natale", "", "pRM", "", false, utc(2026, 12, 20, 18, 0))
	s.event("e9", "Aperitivo di gennaio", "", "pMI", "", false, utc(2027, 1, 16, 18, 0))
	s.save("stamp", "sFree", map[string]any{"description": "Ingresso nel consiglio", "ink": "blue", "image": ""})
	s.save("stamp", "sX", map[string]any{"description": "Compleanno dell'app"})

	redeem := s.redeem
	// Anna
	redeem("1001", "seOld", utc(2025, 12, 31, 23, 30)) // gia' 1 gennaio a Roma: dentro, di notte
	redeem("1001", "se1", utc(2026, 1, 10, 20, 0))
	redeem("1001", "se1", utc(2026, 2, 1, 10, 0))  // doppio: vale il primo
	redeem("1001", "se2", utc(2026, 3, 20, 2, 30)) // ora solare: 3:30 a Roma, notte
	redeem("1001", "se3", utc(2026, 5, 1, 1, 30))  // ora legale: 3:30 a Roma, notte
	redeem("1001", "se8", utc(2026, 6, 10, 18, 0))
	redeem("1001", "se4", utc(2026, 7, 10, 2, 30))  // ora legale: 4:30, ne' notte ne' alba
	redeem("1001", "se5", utc(2026, 9, 10, 4, 30))  // 6:30, alba
	redeem("1001", "se6", utc(2026, 10, 10, 3, 30)) // ora legale: 5:30, alba
	redeem("1001", "se7", utc(2026, 11, 10, 19, 0))
	redeem("1001", "sFree", utc(2026, 11, 20, 10, 0))
	redeem("1001", "se9", utc(2026, 12, 31, 23, 30)) // gia' 2027 a Roma: fuori
	// Bruno
	redeem("1002", "se11", utc(2026, 4, 5, 10, 0))
	redeem("1002", "se4", utc(2026, 7, 11, 10, 0))
	redeem("1002", "se5", utc(2026, 9, 11, 10, 0))
	// Carla
	redeem("1003", "se3", utc(2026, 5, 2, 10, 0))
	redeem("1003", "se6", utc(2026, 10, 11, 10, 0))
	redeem("1003", "se7", utc(2026, 11, 11, 10, 0))
	// Elena
	redeem("1005", "sFree", utc(2026, 2, 2, 10, 0))
	// Franco
	redeem("1006", "se3", utc(2026, 5, 5, 10, 0))
	redeem("1006", "se8", utc(2026, 6, 15, 10, 0))
	redeem("1006", "sFree", utc(2026, 11, 25, 10, 0))
	// Gino: il timbro di Natale 2025 lo aveva gia' dal 2025
	redeem("1008", "seOld", utc(2025, 12, 1, 10, 0))
	redeem("1008", "seOld", utc(2026, 2, 1, 10, 0))
	redeem("1008", "se1", utc(2026, 1, 15, 10, 0))
	redeem("1008", "se2", utc(2026, 1, 16, 10, 0))
	redeem("1008", "se8", utc(2026, 1, 17, 10, 0))
	// Ilaria
	redeem("1009", "se5", utc(2026, 12, 1, 10, 0))
	redeem("1009", "se6", utc(2026, 12, 2, 10, 0))
	redeem("1009", "se1", utc(2026, 12, 3, 10, 0))
	// Jacopo, iscrizione scaduta
	redeem("1010", "sFree", utc(2026, 3, 1, 10, 0))
	redeem("1010", "se8", utc(2026, 3, 2, 10, 0))
	redeem("1010", "sX", utc(2026, 3, 3, 10, 0))
	// Olga timbra il suo evento
	redeem("1007", "se1", utc(2026, 1, 10, 21, 0))
	// chi non conta
	redeem("5366", "se1", utc(2026, 1, 10, 22, 0))
	redeem("5366", "se3", utc(2026, 5, 1, 12, 0))
	redeem("", "se1", utc(2026, 1, 11, 10, 0))
	return app
}

func utc(y, m, d, h, min int) time.Time {
	return time.Date(y, time.Month(m), d, h, min, 0, 0, time.UTC)
}

func (s *seed) save(collection, id string, values map[string]any) {
	s.t.Helper()
	c, err := s.app.FindCollectionByNameOrId(collection)
	if err != nil {
		s.t.Fatal(err)
	}
	r := core.NewRecord(c)
	if id != "" {
		r.Id = id
	}
	for k, v := range values {
		// created e' un autodate: con SetRaw la data resta quella del test.
		if tm, ok := v.(time.Time); ok && k == "created" {
			dt, _ := types.ParseDateTime(tm)
			r.SetRaw(k, dt.String())
			continue
		}
		r.Set(k, v)
	}
	if err := s.app.SaveNoValidate(r); err != nil {
		s.t.Fatalf("%s/%s: %v", collection, id, err)
	}
}

// event crea l'evento id e il suo timbro "s"+id, collegato con stamp.event.
func (s *seed) event(id, name, owner, position, office string, national bool, when time.Time) {
	s.t.Helper()
	s.save("events", id, map[string]any{"name": name, "owner": owner, "position": position, "local_office": office,
		"is_national": national, "when_start": when})
	// La descrizione e` il nome dell'evento, come in produzione: la classifica
	// delle regioni collega ancora timbri ed eventi per nome.
	s.save("stamp", "s"+id, map[string]any{"description": name, "event": id, "image": "s" + id + ".png"})
}

func (s *seed) redeem(user, stamp string, at time.Time) {
	s.t.Helper()
	s.save("stamp_users", "", map[string]any{"user": user, "stamp": stamp, "created": at})
}

func mustBuild(t *testing.T, app core.App, user string) *Recap {
	t.Helper()
	r, err := build(app, user, 2026, buildNow)
	if err != nil {
		t.Fatalf("recap di %s: %v", user, err)
	}
	if err := checkInvariants(r); err != nil {
		t.Fatalf("recap di %s incoerente: %v", user, err)
	}
	return r
}

func stampIDs(r *Recap) []string {
	ids := make([]string, len(r.Stamps))
	for i, s := range r.Stamps {
		ids[i] = s.ID
	}
	return ids
}

func TestBuild(t *testing.T) {
	app := newSeededApp(t)

	t.Run("socio inesistente e account di sistema", func(t *testing.T) {
		for _, id := range []string{"nessuno", "", systemAccount} {
			if _, err := build(app, id, 2026, buildNow); !errors.Is(err, ErrUserNotFound) {
				t.Errorf("%q: %v, atteso ErrUserNotFound", id, err)
			}
		}
	})

	t.Run("associazione", func(t *testing.T) {
		r := mustBuild(t, app, "1004")
		// 11 eventi nel 2026 (fuori Natale 2025 e gennaio 2027); 10 timbri
		// diversi e 25 riscatti, senza 5366, l'utente vuoto, il doppio,
		// quelli fuori dall'anno e i due timbri senza evento (5 riscatti).
		// La regione piu' attiva viene dalla classifica delle regioni: qui
		// Lombardia e Puglia sono a pari punti, partecipazione ed eventi, e
		// vale l'ordine del nome (il caso senza pari merito e` in
		// TestTopRegionFromLeaderboard).
		want := Association{Events: 11, Stamps: 10, Attendances: 25, Regions: 6, TopRegion: "Lombardia"}
		if r.Association != want {
			t.Errorf("associazione %+v, attesa %+v", r.Association, want)
		}
	})

	t.Run("socia con tutte le slide", func(t *testing.T) {
		r := mustBuild(t, app, "1001")
		if r.Member.Name != "Anna Rossi" || r.Member.Region != "Lombardia" || r.Member.HiddenFromLeaderboard || !r.Member.MembershipActive {
			t.Errorf("socia: %+v", r.Member)
		}
		if r.Member.Home == nil || r.Member.Home.Lat != 45.4642 {
			t.Errorf("casa: %+v", r.Member.Home)
		}
		wantSlides := []string{SlideOpening, SlideStamps, SlideMap, SlideMonth, SlideProfile, SlideCompany, SlideLocalGroup, SlideAssociation, SlideCard}
		if !slices.Equal(r.Slides, wantSlides) {
			t.Errorf("slide %v", r.Slides)
		}
		// "Ingresso nel consiglio" (sFree) non c'e`: non e` di un evento.
		wantIDs := []string{"seOld", "se1", "se2", "se3", "se8", "se4", "se5", "se6", "se7"}
		if !slices.Equal(stampIDs(r), wantIDs) {
			t.Fatalf("timbri %v, attesi %v", stampIDs(r), wantIDs)
		}
		first := r.Stamps[0]
		if first.RedeemedAt != "2026-01-01T00:30" || first.Label != "Natale 2025" || first.City != "Milano" || first.Image != "/api/files/stamp/seOld/seOld.png" {
			t.Errorf("primo timbro: %+v", first)
		}
		if s := r.Stamps[1]; s.RedeemedAt != "2026-01-10T21:00" || s.Redemptions != 4 || s.Ink != "black" {
			t.Errorf("timbro doppio: %+v", s)
		}
		if s := r.Stamps[3]; !s.IsNational || s.Ink != "red" || s.Region != "Lazio" || s.City != "Roma" || s.Redemptions != 3 {
			t.Errorf("timbro nazionale: %+v", s)
		}
		if s := r.Stamps[4]; s.EventID != "e8" || s.Position != nil || s.Region != "" || s.City != "" {
			t.Errorf("evento senza posizione: %+v", s)
		}
		if s := r.Stamps[5]; s.City != "Aosta" || s.Region != "Valle d'Aosta" {
			t.Errorf("evento senza indirizzo: %+v", s)
		}
		for _, s := range r.Stamps {
			if s.EventID == "" {
				t.Errorf("timbro senza evento nel recap: %+v", s)
			}
		}

		wantRegions := []string{"Lombardia", "Lazio", "Valle d'Aosta/Vallée d'Aoste", "Piemonte", "Basilicata", "Puglia"}
		if r.Map == nil || !slices.Equal(r.Map.Regions, wantRegions) {
			t.Fatalf("mappa: %+v", r.Map)
		}
		if f := r.Map.Farthest; f == nil || f.Label != "Notte nei Sassi" || f.City != "Matera" ||
			f.Km != roundTen(haversineKm(Point{Lat: 45.4642, Lon: 9.19}, Point{Lat: 40.6664, Lon: 16.6043})) {
			t.Errorf("piu' lontano: %+v", r.Map.Farthest)
		}

		// Senza il timbro libero di novembre il mese migliore e` gennaio.
		want := &Month{Counts: [12]int{2, 0, 1, 0, 1, 1, 1, 0, 1, 1, 1, 0}, Best: 1, ActiveMonths: 8, NightStamps: 3, MorningStamps: 2}
		if *r.Month != *want {
			t.Errorf("mese %+v, atteso %+v", *r.Month, *want)
		}
		if p := r.Profile; p.Key != ProfileGlobetrotter || p.Value != 6 || !slices.Equal(p.Regions, wantRegions) {
			t.Errorf("profilo %+v", p)
		}
		// Bruno, Carla, Franco, Gino, Ilaria, Jacopo, Olga (Elena ha solo il
		// timbro libero, che non conta); il piu' affollato e' l'aperitivo
		// (4, a pari con il quiz, ma preso prima).
		if c := r.Company; c.Members != 7 || c.BusiestLabel != "Aperitivo" || c.BusiestPeople != 4 {
			t.Errorf("compagnia %+v", c)
		}
		if r.Organizer != nil {
			t.Errorf("non organizza: %+v", r.Organizer)
		}
		// Lombardia: aperitivo, cena, assemblea nazionale (a Milano), quiz
		// (senza posizione, della sede). C'era a tre. Con 9 timbri di eventi
		// (il decimo era quello libero) il gradino e` "tra il 5%".
		lg := r.LocalGroup
		wantCities := []CityEvents{
			{City: "Milano", Position: Point{Lat: 45.4642, Lon: 9.19}, Events: 2, Attended: 1},
			{City: "Bergamo", Position: Point{Lat: 45.6983, Lon: 9.6773}, Events: 1, Attended: 1},
		}
		if lg.Events != 4 || lg.Attended != 3 || lg.TopPercent != 5 || !slices.Equal(lg.Cities, wantCities) {
			t.Errorf("gruppo locale %+v", lg)
		}
		if n := r.NextEvent; n == nil || n.ID != "e9" || n.WhenStart != "2027-01-16T19:00" || n.City != "Milano" {
			t.Errorf("prossimo evento %+v", r.NextEvent)
		}
	})

	t.Run("Valle d'Aosta con il Piemonte", func(t *testing.T) {
		r := mustBuild(t, app, "1002")
		if r.Member.Region != "Piemonte" || r.Member.Home == nil || r.Member.Home.Lat != 45.737 {
			t.Errorf("socio: %+v", r.Member)
		}
		// Mesi (3) e quota in casa (3 su 3) battono entrambi due degli altri
		// quattro soci: a pari punteggio vale l'ordine dei tratti, quindi
		// presenza fissa prima di colonna del gruppo.
		if p := r.Profile; p.Key != ProfileRegular || p.Value != 3 || p.Total != 12 {
			t.Errorf("profilo %+v", p)
		}
		lg := r.LocalGroup
		if lg.Events != 3 || lg.Attended != 3 || len(lg.Cities) != 2 || lg.Cities[0].City != "Torino" || lg.Cities[1].City != "Aosta" {
			t.Errorf("gruppo locale %+v", lg)
		}
		if lg.TopPercent != 10 {
			t.Errorf("gradino %d", lg.TopPercent)
		}
		if f := r.Map.Farthest; f == nil || f.City != "Torino" {
			t.Errorf("piu' lontano da Aosta: %+v", f)
		}
	})

	t.Run("Basilicata con la Puglia", func(t *testing.T) {
		r := mustBuild(t, app, "1003")
		if r.Member.Region != "Puglia" {
			t.Errorf("regione %q", r.Member.Region)
		}
		lg := r.LocalGroup
		if lg.Region != "Puglia" || lg.Events != 2 || lg.Attended != 2 {
			t.Errorf("gruppo locale %+v", lg)
		}
		// Un evento nazionale: nessuno degli altri quattro, tranne Anna, ne
		// ha (3 battuti su 4), piu' che con le sue 3 regioni (2 su 4).
		if p := r.Profile; p.Key != ProfileNational || p.Value != 1 {
			t.Errorf("profilo %+v", p)
		}
		if r.NextEvent != nil {
			t.Errorf("nessun evento futuro in Puglia: %+v", r.NextEvent)
		}
	})

	t.Run("socio senza timbri", func(t *testing.T) {
		r := mustBuild(t, app, "1004")
		if !slices.Equal(r.Slides, []string{SlideOpening, SlideAssociation, SlideLocalGroup, SlideInvite}) {
			t.Errorf("slide %v", r.Slides)
		}
		if len(r.Stamps) != 0 || r.Map != nil || r.Month != nil || r.Profile != nil || r.Company != nil || r.Organizer != nil {
			t.Errorf("parti personali senza timbri: %+v", r)
		}
		// Lazio: il raduno nazionale a Roma (la cena di Natale e' il 20).
		lg := r.LocalGroup
		if lg.Events != 2 || lg.Attended != 0 || lg.TopPercent != 0 || len(lg.Cities) != 1 || lg.Cities[0].City != "Roma" || lg.Cities[0].Events != 2 {
			t.Errorf("vicino a te %+v", lg)
		}
		if n := r.NextEvent; n == nil || n.ID != "e10" || n.Label != "Cena di Natale" || n.WhenStart != "2026-12-20T19:00" || n.City != "Roma" {
			t.Errorf("prossimo evento %+v", r.NextEvent)
		}
		// Dopo l'ultimo evento del Lazio non c'e' piu' un prossimo.
		later, err := build(app, "1004", 2026, utc(2026, 12, 21, 0, 0))
		if err != nil {
			t.Fatal(err)
		}
		if later.NextEvent != nil {
			t.Errorf("prossimo evento dopo il 20 dicembre: %+v", later.NextEvent)
		}
	})

	t.Run("socia senza registro, solo un timbro libero", func(t *testing.T) {
		r := mustBuild(t, app, "1005")
		if r.Member.Region != "" || r.Member.Home != nil || r.LocalGroup != nil || r.NextEvent != nil || r.Map != nil {
			t.Errorf("senza registro: %+v", r)
		}
		// Il suo unico timbro non e` di un evento: per il recap non ha
		// timbri, quindi vede la versione di chi non ne ha.
		if len(r.Stamps) != 0 || r.Company != nil {
			t.Errorf("il timbro libero non conta: %+v, %+v", r.Stamps, r.Company)
		}
		if !slices.Equal(r.Slides, []string{SlideOpening, SlideAssociation, SlideInvite}) {
			t.Errorf("slide %v", r.Slides)
		}
	})

	t.Run("socio nascosto e senza provincia", func(t *testing.T) {
		r := mustBuild(t, app, "1006")
		if !r.Member.HiddenFromLeaderboard || r.Member.Home != nil || r.Member.Region != "Lombardia" {
			t.Errorf("socio: %+v", r.Member)
		}
		if r.LocalGroup == nil || r.LocalGroup.TopPercent != 0 {
			t.Errorf("gruppo locale: %+v", r.LocalGroup)
		}
		if r.Map == nil || !slices.Equal(r.Map.Regions, []string{"Lazio"}) || r.Map.Farthest != nil {
			t.Errorf("mappa: %+v", r.Map)
		}
		// Senza il timbro libero ne ha 2: niente mese e niente profilo.
		if len(r.Stamps) != 2 || r.Profile != nil || r.Month != nil {
			t.Errorf("due timbri: %+v, %+v, %+v", r.Stamps, r.Profile, r.Month)
		}
	})

	t.Run("nuova leva", func(t *testing.T) {
		r := mustBuild(t, app, "1008")
		if len(r.Stamps) != 3 {
			t.Errorf("timbri %v: quello del 2025 non conta", stampIDs(r))
		}
		if p := r.Profile; p.Key != ProfileNewcomer || p.Value != 0 {
			t.Errorf("profilo %+v", p)
		}
		if r.Member.Home == nil || r.Member.Home.Lat != 45.6983 {
			t.Errorf("casa a Bergamo: %+v", r.Member.Home)
		}
	})

	t.Run("organizzatrice", func(t *testing.T) {
		r := mustBuild(t, app, "1007")
		want := &Organizer{Events: 2, People: 5, Top: []OrganizedEvent{{Label: "Aperitivo", People: 3}, {Label: "Cena", People: 2}}}
		if o := r.Organizer; o == nil || o.Events != want.Events || o.People != want.People || !slices.Equal(o.Top, want.Top) {
			t.Errorf("organizza %+v, atteso %+v", r.Organizer, want)
		}
		if !slices.Equal(r.Slides, []string{SlideOpening, SlideStamps, SlideMap, SlideCompany, SlideOrganizer, SlideLocalGroup, SlideAssociation, SlideCard}) {
			t.Errorf("slide %v", r.Slides)
		}
		if r.Member.Home == nil || r.Map.Farthest != nil {
			t.Errorf("una regione sola, niente piu' lontano: %+v", r.Map)
		}
	})

	t.Run("popolazione dei profili", func(t *testing.T) {
		sh, err := sharedFor(app, 2026)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for id := range sh.population.byUser {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		// Jacopo (scaduto), Elena, Franco e Olga (meno di 3 timbri di
		// eventi) restano fuori.
		if want := []string{"1001", "1002", "1003", "1008", "1009"}; !slices.Equal(ids, want) {
			t.Errorf("popolazione %v, attesa %v", ids, want)
		}
		if again, _ := sharedFor(app, 2026); again != sh {
			t.Error("la seconda richiesta deve usare la cache")
		}
	})
}

// Le parti comuni si calcolano una volta anche con molte richieste insieme.
func TestBuildConcurrent(t *testing.T) {
	app := newSeededApp(t)
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		go func(i int) {
			_, err := build(app, []string{"1001", "1002", "1004", "1007"}[i%4], 2026, buildNow)
			errs <- err
		}(i)
	}
	for i := 0; i < 16; i++ {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}
