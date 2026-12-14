// Package recap calcola il recap di fine anno di un socio: i numeri del suo
// anno solare (timbri, regioni, mese, profilo, compagnia, eventi organizzati,
// gruppo locale) e quelli dell'associazione, piu' l'elenco delle slide che
// gli spettano.
//
// Tutto si decide qui, lato server: quali slide si accendono, in che ordine,
// con quali numeri. Chi mostra il recap (la pagina "Recap" della dashboard,
// piu' avanti l'app) disegna soltanto: non ricalcola e non decide.
//
// L'anno e' quello solare in ora di Roma, dal 1 gennaio 00:00 al 31 dicembre
// 23:59, non la stagione di classifiche e medaglie. I conteggi personali sono
// grezzi: tutti i timbri riscattati, senza i filtri della classifica.
package recap

// Chiavi delle slide, nell'ordine in cui possono comparire.
const (
	SlideOpening     = "apertura"
	SlideStamps      = "timbri"
	SlideMap         = "mappa"
	SlideMonth       = "mese"
	SlideProfile     = "profilo"
	SlideCompany     = "compagnia"
	SlideOrganizer   = "organizza"
	SlideLocalGroup  = "gruppo_locale"
	SlideAssociation = "mensa_italia"
	SlideCard        = "card"   // chiusura di chi ha almeno un timbro
	SlideInvite      = "invito" // chiusura di chi non ne ha
)

// Chiavi dei profili. I nomi mostrati non hanno genere.
const (
	ProfileGlobetrotter = "giramondo"            // regioni diverse
	ProfileNational     = "di_casa_ai_nazionali" // timbri di eventi nazionali
	ProfileRegular      = "presenza_fissa"       // mesi diversi con un timbro
	ProfilePillar       = "colonna_del_gruppo"   // timbri nella propria regione
	ProfileNewcomer     = "nuova_leva"           // nessun tratto sopra il minimo
)

// Recap e' tutto quello che serve a disegnare il recap di un socio.
type Recap struct {
	Year int `json:"year"`
	// Slides sono le slide che spettano al socio, gia' in ordine. Per chi
	// non ha timbri "mensa_italia" viene subito dopo "apertura".
	Slides []string `json:"slides"`

	Member      Member      `json:"member"`
	Stamps      []Stamp     `json:"stamps"`
	Map         *Map        `json:"map"`         // nil senza timbri con posizione
	Month       *Month      `json:"month"`       // nil sotto i 3 timbri
	Profile     *Profile    `json:"profile"`     // nil sotto i 3 timbri
	Company     *Company    `json:"company"`     // nil senza timbri
	Organizer   *Organizer  `json:"organizer"`   // nil senza eventi organizzati
	LocalGroup  *LocalGroup `json:"local_group"` // nil senza regione in anagrafica
	Association Association `json:"association"`
	NextEvent   *NextEvent  `json:"next_event"` // il prossimo evento nella regione del socio, se c'e'
}

// Member e' il socio a cui il recap parla.
type Member struct {
	ID   string `json:"id"`
	Name string `json:"name"` // come lo mostra l'app, nome e cognome
	// Region e' la regione dell'anagrafica con gli accorpamenti dei gruppi
	// locali (tools/regionkey), "" se manca.
	Region string `json:"region"`
	// Home e' il punto "casa": il capoluogo della provincia in anagrafica.
	// nil se la provincia manca o non si riconosce.
	Home *Point `json:"home"`
	// HiddenFromLeaderboard: il socio si e' nascosto dalla classifica, quindi
	// niente riga "tra i piu' presenti".
	HiddenFromLeaderboard bool `json:"hidden_from_leaderboard"`
	MembershipActive      bool `json:"membership_active"`
}

// Point e' una posizione geografica.
type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// Stamp e' un timbro riscattato nell'anno. L'elenco e' in ordine di riscatto
// e contiene solo i timbri di un evento: quelli liberi (celebrazioni,
// riconoscimenti) non entrano nel recap, ne' nei suoi conteggi.
type Stamp struct {
	ID string `json:"id"`
	// Image e' il path del file nell'API di PocketBase
	// (/api/files/<collection>/<id>/<file>), "" se il timbro non ha immagine.
	Image string `json:"image"`
	// Ink e' il colore del timbro: black, red, gold, blue. Se sul timbro
	// manca vale red per gli eventi nazionali e black per gli altri.
	Ink string `json:"ink"`
	// Label e' cio' che il timbro celebra: il nome dell'evento (la
	// descrizione del timbro solo se l'evento non ha nome).
	Label string `json:"label"`
	// RedeemedAt e' l'istante del riscatto in ora di Roma, "2006-01-02T15:04".
	RedeemedAt string `json:"redeemed_at"`
	// Dall'evento collegato; City, Region e Position sono vuoti o nil se
	// l'evento non ha una posizione.
	EventID    string `json:"event_id"`
	City       string `json:"city"`
	Region     string `json:"region"` // regione vera dell'evento, senza accorpamenti
	Position   *Point `json:"position"`
	IsNational bool   `json:"is_national"`
	// Redemptions e' quanti soci hanno riscattato questo timbro, lui compreso.
	Redemptions int `json:"redemptions"`
}

// Map e' la slide "Dove sei stato".
type Map struct {
	// Regions sono le regioni visitate (nome come nei confini delle regioni
	// in pb_public/limits_IT_regions.geojson), nell'ordine della prima visita.
	Regions []string `json:"regions"`
	// Farthest e' l'evento piu' lontano da casa. nil se il socio non ha un
	// punto casa o ha visitato una sola regione.
	Farthest *Farthest `json:"farthest"`
}

// Farthest e' l'evento piu' lontano dal punto casa.
type Farthest struct {
	Label    string `json:"label"`
	City     string `json:"city"`
	Position Point  `json:"position"`
	// Km in linea d'aria, arrotondati alla decina.
	Km int `json:"km"`
}

// Month e' la slide "Il tuo mese".
type Month struct {
	// Counts sono i timbri per mese, gennaio per primo.
	Counts [12]int `json:"counts"`
	// Best e' il mese con piu' timbri (1-12); a parita' il piu' recente.
	Best         int `json:"best"`
	ActiveMonths int `json:"active_months"`
	// Timbri inseriti prima delle 4 e dalle 5:00 alle 8:59, ora di Roma
	// (le stesse fasce delle medaglie). Chi disegna mostra la riga di
	// curiosita' solo da 2 in su.
	NightStamps   int `json:"night_stamps"`
	MorningStamps int `json:"morning_stamps"`
}

// Profile e' la slide "Che socio sei".
type Profile struct {
	Key string `json:"key"` // una delle costanti Profile*
	// Value e Total sono i numeri della riga che spiega il profilo:
	// giramondo: Value regioni; di_casa_ai_nazionali: Value eventi nazionali;
	// presenza_fissa: Value mesi (Total 12); colonna_del_gruppo: Value timbri
	// nella propria regione su Total timbri regionali; nuova_leva: zero.
	Value int `json:"value"`
	Total int `json:"total"`
	// Regions e' valorizzato solo per giramondo: le regioni visitate.
	Regions []string `json:"regions"`
}

// Company e' la slide "In compagnia".
type Company struct {
	// Members sono i soci diversi con almeno un timbro in comune nell'anno.
	Members int `json:"members"`
	// Busiest e' il suo timbro piu' riscattato.
	BusiestLabel  string `json:"busiest_label"`
	BusiestPeople int    `json:"busiest_people"`
}

// Organizer e' la slide "Per chi organizza".
type Organizer struct {
	// Events sono tutti gli eventi organizzati nell'anno; People la somma
	// delle persone portate (i riscatti dei timbri di quegli eventi, lui
	// escluso).
	Events int `json:"events"`
	People int `json:"people"`
	// Top sono gli eventi con piu' persone, al massimo 3, dal piu' partecipato.
	Top []OrganizedEvent `json:"top"`
}

// OrganizedEvent e' un evento organizzato dal socio.
type OrganizedEvent struct {
	Label  string `json:"label"`
	People int    `json:"people"`
}

// LocalGroup e' la slide "Il tuo gruppo locale" ("vicino a te" senza timbri).
type LocalGroup struct {
	Region string `json:"region"`
	// Events sono gli eventi dell'anno nella regione; Attended quelli a cui
	// il socio c'era (ha il timbro).
	Events   int `json:"events"`
	Attended int `json:"attended"`
	// Cities raggruppa gli eventi per citta', dalla piu' attiva.
	Cities []CityEvents `json:"cities"`
	// TopPercent e' il gradino "Sei tra il N% dei soci con piu' timbri": 10, 5
	// o 3. Zero se non spetta (meno di 3 timbri o socio nascosto).
	TopPercent int `json:"top_percent"`
}

// CityEvents sono gli eventi di una citta'.
type CityEvents struct {
	City     string `json:"city"`
	Position Point  `json:"position"`
	Events   int    `json:"events"`
	Attended int    `json:"attended"`
}

// Association e' la slide "Il 2026 di Mensa Italia", uguale per tutti.
type Association struct {
	Events      int `json:"events"`
	Stamps      int `json:"stamps"`      // timbri di eventi diversi riscattati
	Attendances int `json:"attendances"` // riscatti
	Regions     int `json:"regions"`     // regioni con almeno un evento
	// TopRegion e' la regione piu' attiva: la prima della classifica delle
	// regioni (tools/leaderboard) ricalcolata sull'anno solare, con il nome
	// che la classifica da` alla sede ("Basilicata e Puglia"). "" se
	// nessuna regione ha punti.
	TopRegion string `json:"top_region"`
}

// NextEvent e' il prossimo evento nella regione del socio.
type NextEvent struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// WhenStart in ora di Roma, "2006-01-02T15:04".
	WhenStart string `json:"when_start"`
	City      string `json:"city"`
}
