package recap

import "testing"

// Un evento organizzato dalla sede ma tenuto all'estero conta tra gli eventi
// della regione e non diventa una citta': prima usciva "Svizzera" con un
// punto sul bordo della sagoma.
func TestLocalGroupForeignEvent(t *testing.T) {
	sh := &shared{events: []eventRow{
		{ID: "milano", HasPosition: 1, Lat: 45.4642, Lon: 9.19, State: "Lombardia",
			Address: "Via Torino 12, 20123 Milano MI", OfficeRegion: "Lombardia"},
		{ID: "lugano", HasPosition: 1, Lat: 46.0037, Lon: 8.9511, State: "NaN",
			Address: "Via Nassa 5, 6900 Lugano, Svizzera", OfficeRegion: "Lombardia"},
	}}
	lg := sh.localGroupOf("Lombardia", map[string]bool{"lugano": true})
	if lg.Events != 2 || lg.Attended != 1 {
		t.Errorf("eventi %d, presenze %d: l'evento all'estero deve contare", lg.Events, lg.Attended)
	}
	if len(lg.Cities) != 1 || lg.Cities[0].City != "Milano" || lg.Cities[0].Events != 1 {
		t.Errorf("citta' %+v: solo Milano", lg.Cities)
	}
}
