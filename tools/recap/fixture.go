package recap

// Nomi dei recap di prova.
const (
	FixtureFull     = "completo"
	FixtureNoStamps = "senza_timbri"
)

// Fixture restituisce un recap di prova con dati inventati: "completo" e'
// una socia con 9 timbri che vede tutte le slide, "senza_timbri" un socio
// senza timbri. Serve alla pagina della dashboard per mostrare il recap
// senza scegliere un socio vero, e ai test di chi lo disegna. nil se il nome
// non esiste.
func Fixture(name string) *Recap {
	association := Association{Events: 212, Stamps: 128, Attendances: 1150, Regions: 17, TopRegion: "Lombardia"}
	switch name {
	case FixtureFull:
		milano := Point{Lat: 45.4642, Lon: 9.19}
		stamp := func(id, label, at, city, region string, lat, lon float64, national bool, redemptions int) Stamp {
			ink := "black"
			if national {
				ink = "red"
			}
			return Stamp{ID: id, Ink: ink, Label: label, RedeemedAt: at, EventID: "ev" + id, City: city, Region: region,
				Position: &Point{Lat: lat, Lon: lon}, IsNational: national, Redemptions: redemptions}
		}
		regions := []string{"Lombardia", "Piemonte", "Emilia-Romagna", "Puglia", "Lazio"}
		return &Recap{
			Year: 2026,
			Slides: []string{SlideOpening, SlideStamps, SlideMap, SlideMonth, SlideProfile, SlideCompany,
				SlideOrganizer, SlideLocalGroup, SlideAssociation, SlideCard},
			Member: Member{ID: "prova-completo", Name: "Giulia Ferri", Region: "Lombardia", Home: &milano, MembershipActive: true},
			Stamps: []Stamp{
				stamp("01", "Aperitivo di inizio anno", "2026-01-17T21:40", "Milano", "Lombardia", 45.4642, 9.19, false, 24),
				stamp("02", "Cena di San Valentino", "2026-02-14T22:05", "Milano", "Lombardia", 45.4642, 9.19, false, 18),
				stamp("03", "Pi Day", "2026-03-14T18:20", "Torino", "Piemonte", 45.0703, 7.6869, false, 31),
				stamp("04", "Visita a Brera", "2026-05-09T11:30", "Milano", "Lombardia", 45.4719, 9.1881, false, 13),
				stamp("05", "Raduno nazionale di primavera", "2026-05-23T16:10", "Bologna", "Emilia-Romagna", 44.4949, 11.3426, true, 88),
				stamp("06", "Escape room", "2026-05-30T20:15", "Milano", "Lombardia", 45.4781, 9.2275, false, 20),
				stamp("07", "Mensa al mare", "2026-07-19T01:12", "Bari", "Puglia", 41.1171, 16.8719, false, 27),
				stamp("08", "Raduno nazionale d'autunno", "2026-10-11T00:35", "Roma", "Lazio", 41.9028, 12.4964, true, 96),
				stamp("09", "Cena di Natale", "2026-12-12T21:50", "Milano", "Lombardia", 45.4642, 9.19, false, 35),
			},
			Map:       &Map{Regions: regions, Farthest: &Farthest{Label: "Mensa al mare", City: "Bari", Position: Point{Lat: 41.1171, Lon: 16.8719}, Km: 790}},
			Month:     &Month{Counts: [12]int{1, 1, 1, 0, 3, 0, 1, 0, 0, 1, 0, 1}, Best: 5, ActiveMonths: 7, NightStamps: 2},
			Profile:   &Profile{Key: ProfileGlobetrotter, Value: 5, Regions: regions},
			Company:   &Company{Members: 212, BusiestLabel: "Raduno nazionale d'autunno", BusiestPeople: 96},
			Organizer: &Organizer{Events: 2, People: 31, Top: []OrganizedEvent{{Label: "Escape room", People: 19}, {Label: "Visita a Brera", People: 12}}},
			LocalGroup: &LocalGroup{Region: "Lombardia", Events: 41, Attended: 5, TopPercent: 5, Cities: []CityEvents{
				{City: "Milano", Position: milano, Events: 24, Attended: 5},
				{City: "Bergamo", Position: Point{Lat: 45.6983, Lon: 9.6773}, Events: 6},
				{City: "Brescia", Position: Point{Lat: 45.5416, Lon: 10.2118}, Events: 5},
				{City: "Pavia", Position: Point{Lat: 45.1847, Lon: 9.1582}, Events: 3},
				{City: "Como", Position: Point{Lat: 45.8081, Lon: 9.0852}, Events: 3},
			}},
			Association: association,
		}
	case FixtureNoStamps:
		return &Recap{
			Year:   2026,
			Slides: []string{SlideOpening, SlideAssociation, SlideLocalGroup, SlideInvite},
			Member: Member{ID: "prova-senza-timbri", Name: "Marco Bellini", Region: "Toscana", Home: &Point{Lat: 43.7696, Lon: 11.2558}, MembershipActive: true},
			Stamps: []Stamp{},
			LocalGroup: &LocalGroup{Region: "Toscana", Events: 12, Cities: []CityEvents{
				{City: "Firenze", Position: Point{Lat: 43.7696, Lon: 11.2558}, Events: 6},
				{City: "Pisa", Position: Point{Lat: 43.7228, Lon: 10.4017}, Events: 3},
				{City: "Siena", Position: Point{Lat: 43.3188, Lon: 11.3308}, Events: 2},
				{City: "Lucca", Position: Point{Lat: 43.8429, Lon: 10.5027}, Events: 1},
			}},
			Association: association,
			NextEvent:   &NextEvent{ID: "prova-evento", Label: "Aperitivo di gennaio", WhenStart: "2027-01-16T19:00", City: "Firenze"},
		}
	}
	return nil
}
