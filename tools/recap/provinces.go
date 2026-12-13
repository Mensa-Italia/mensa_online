package recap

// province e' una provincia con il suo capoluogo. Nome, sigla e regione sono
// quelli di pb_public/province.json (e della sua copia in tools/spatial),
// che non ha coordinate: qui c'e' il centro del capoluogo, il punto "casa"
// del recap. Per le province con piu' capoluoghi si usa quello che ospita
// la prefettura o il piu' popoloso.
type province struct {
	Code    string
	Name    string
	Region  string // come in province.json
	Capital string
	Lat     float64
	Lon     float64
	// Aliases sono altri modi in cui Area32 puo' scrivere la provincia
	// (nomi delle riforme sarde, forme abbreviate).
	Aliases []string
}

// state e' la regione come la scrive positions.state.
func (p province) state() string {
	switch p.Region {
	case "Trentino-Alto Adige/Südtirol":
		return "Trentino-Alto Adige"
	}
	return p.Region
}

// provinces sono le 110 province di province.json, in ordine di nome.
var provinces = []province{
	{Code: "AG", Name: "Agrigento", Region: "Sicilia", Capital: "Agrigento", Lat: 37.3111, Lon: 13.5765},
	{Code: "AL", Name: "Alessandria", Region: "Piemonte", Capital: "Alessandria", Lat: 44.9133, Lon: 8.6150},
	{Code: "AN", Name: "Ancona", Region: "Marche", Capital: "Ancona", Lat: 43.6158, Lon: 13.5189},
	{Code: "AR", Name: "Arezzo", Region: "Toscana", Capital: "Arezzo", Lat: 43.4633, Lon: 11.8796},
	{Code: "AP", Name: "Ascoli Piceno", Region: "Marche", Capital: "Ascoli Piceno", Lat: 42.8540, Lon: 13.5749},
	{Code: "AT", Name: "Asti", Region: "Piemonte", Capital: "Asti", Lat: 44.9008, Lon: 8.2064},
	{Code: "AV", Name: "Avellino", Region: "Campania", Capital: "Avellino", Lat: 40.9146, Lon: 14.7906},
	{Code: "BA", Name: "Bari", Region: "Puglia", Capital: "Bari", Lat: 41.1171, Lon: 16.8719},
	{Code: "BT", Name: "Barletta-Andria-Trani", Region: "Puglia", Capital: "Barletta", Lat: 41.3196, Lon: 16.2838, Aliases: []string{"Andria", "Trani"}},
	{Code: "BL", Name: "Belluno", Region: "Veneto", Capital: "Belluno", Lat: 46.1425, Lon: 12.2167},
	{Code: "BN", Name: "Benevento", Region: "Campania", Capital: "Benevento", Lat: 41.1298, Lon: 14.7826},
	{Code: "BG", Name: "Bergamo", Region: "Lombardia", Capital: "Bergamo", Lat: 45.6983, Lon: 9.6773},
	{Code: "BI", Name: "Biella", Region: "Piemonte", Capital: "Biella", Lat: 45.5628, Lon: 8.0583},
	{Code: "BO", Name: "Bologna", Region: "Emilia-Romagna", Capital: "Bologna", Lat: 44.4949, Lon: 11.3426},
	{Code: "BZ", Name: "Bolzano/Bozen", Region: "Trentino-Alto Adige/Südtirol", Capital: "Bolzano", Lat: 46.4983, Lon: 11.3548, Aliases: []string{"Bozen", "Alto Adige", "Südtirol"}},
	{Code: "BS", Name: "Brescia", Region: "Lombardia", Capital: "Brescia", Lat: 45.5416, Lon: 10.2118},
	{Code: "BR", Name: "Brindisi", Region: "Puglia", Capital: "Brindisi", Lat: 40.6327, Lon: 17.9418},
	{Code: "CA", Name: "Cagliari", Region: "Sardegna", Capital: "Cagliari", Lat: 39.2238, Lon: 9.1217},
	{Code: "CL", Name: "Caltanissetta", Region: "Sicilia", Capital: "Caltanissetta", Lat: 37.4901, Lon: 14.0629},
	{Code: "CB", Name: "Campobasso", Region: "Molise", Capital: "Campobasso", Lat: 41.5603, Lon: 14.6627},
	{Code: "CI", Name: "Carbonia-Iglesias", Region: "Sardegna", Capital: "Carbonia", Lat: 39.1672, Lon: 8.5222, Aliases: []string{"Iglesias", "Sud Sardegna", "Sulcis Iglesiente"}},
	{Code: "CE", Name: "Caserta", Region: "Campania", Capital: "Caserta", Lat: 41.0732, Lon: 14.3328},
	{Code: "CT", Name: "Catania", Region: "Sicilia", Capital: "Catania", Lat: 37.5079, Lon: 15.0830},
	{Code: "CZ", Name: "Catanzaro", Region: "Calabria", Capital: "Catanzaro", Lat: 38.9098, Lon: 16.5877},
	{Code: "CH", Name: "Chieti", Region: "Abruzzo", Capital: "Chieti", Lat: 42.3510, Lon: 14.1675},
	{Code: "CO", Name: "Como", Region: "Lombardia", Capital: "Como", Lat: 45.8081, Lon: 9.0852},
	{Code: "CS", Name: "Cosenza", Region: "Calabria", Capital: "Cosenza", Lat: 39.2983, Lon: 16.2537},
	{Code: "CR", Name: "Cremona", Region: "Lombardia", Capital: "Cremona", Lat: 45.1332, Lon: 10.0227},
	{Code: "KR", Name: "Crotone", Region: "Calabria", Capital: "Crotone", Lat: 39.0808, Lon: 17.1271},
	{Code: "CN", Name: "Cuneo", Region: "Piemonte", Capital: "Cuneo", Lat: 44.3845, Lon: 7.5427},
	{Code: "EN", Name: "Enna", Region: "Sicilia", Capital: "Enna", Lat: 37.5670, Lon: 14.2795},
	{Code: "FM", Name: "Fermo", Region: "Marche", Capital: "Fermo", Lat: 43.1604, Lon: 13.7181},
	{Code: "FE", Name: "Ferrara", Region: "Emilia-Romagna", Capital: "Ferrara", Lat: 44.8381, Lon: 11.6198},
	{Code: "FI", Name: "Firenze", Region: "Toscana", Capital: "Firenze", Lat: 43.7696, Lon: 11.2558},
	{Code: "FG", Name: "Foggia", Region: "Puglia", Capital: "Foggia", Lat: 41.4622, Lon: 15.5446},
	{Code: "FC", Name: "Forlì-Cesena", Region: "Emilia-Romagna", Capital: "Forlì", Lat: 44.2227, Lon: 12.0407, Aliases: []string{"Cesena"}},
	{Code: "FR", Name: "Frosinone", Region: "Lazio", Capital: "Frosinone", Lat: 41.6396, Lon: 13.3426},
	{Code: "GE", Name: "Genova", Region: "Liguria", Capital: "Genova", Lat: 44.4056, Lon: 8.9463},
	{Code: "GO", Name: "Gorizia", Region: "Friuli-Venezia Giulia", Capital: "Gorizia", Lat: 45.9409, Lon: 13.6217},
	{Code: "GR", Name: "Grosseto", Region: "Toscana", Capital: "Grosseto", Lat: 42.7635, Lon: 11.1124},
	{Code: "IM", Name: "Imperia", Region: "Liguria", Capital: "Imperia", Lat: 43.8897, Lon: 8.0390},
	{Code: "IS", Name: "Isernia", Region: "Molise", Capital: "Isernia", Lat: 41.5960, Lon: 14.2333},
	{Code: "AQ", Name: "L'Aquila", Region: "Abruzzo", Capital: "L'Aquila", Lat: 42.3498, Lon: 13.3995},
	{Code: "SP", Name: "La Spezia", Region: "Liguria", Capital: "La Spezia", Lat: 44.1025, Lon: 9.8241},
	{Code: "LT", Name: "Latina", Region: "Lazio", Capital: "Latina", Lat: 41.4676, Lon: 12.9037},
	{Code: "LE", Name: "Lecce", Region: "Puglia", Capital: "Lecce", Lat: 40.3515, Lon: 18.1750},
	{Code: "LC", Name: "Lecco", Region: "Lombardia", Capital: "Lecco", Lat: 45.8566, Lon: 9.3977},
	{Code: "LI", Name: "Livorno", Region: "Toscana", Capital: "Livorno", Lat: 43.5485, Lon: 10.3106},
	{Code: "LO", Name: "Lodi", Region: "Lombardia", Capital: "Lodi", Lat: 45.3142, Lon: 9.5034},
	{Code: "LU", Name: "Lucca", Region: "Toscana", Capital: "Lucca", Lat: 43.8429, Lon: 10.5027},
	{Code: "MC", Name: "Macerata", Region: "Marche", Capital: "Macerata", Lat: 43.3007, Lon: 13.4532},
	{Code: "MN", Name: "Mantova", Region: "Lombardia", Capital: "Mantova", Lat: 45.1564, Lon: 10.7914},
	{Code: "MS", Name: "Massa-Carrara", Region: "Toscana", Capital: "Massa", Lat: 44.0354, Lon: 10.1396, Aliases: []string{"Carrara"}},
	{Code: "MT", Name: "Matera", Region: "Basilicata", Capital: "Matera", Lat: 40.6664, Lon: 16.6043},
	{Code: "VS", Name: "Medio Campidano", Region: "Sardegna", Capital: "Sanluri", Lat: 39.5617, Lon: 8.8986, Aliases: []string{"Villacidro"}},
	{Code: "ME", Name: "Messina", Region: "Sicilia", Capital: "Messina", Lat: 38.1938, Lon: 15.5540},
	{Code: "MI", Name: "Milano", Region: "Lombardia", Capital: "Milano", Lat: 45.4642, Lon: 9.1900},
	{Code: "MO", Name: "Modena", Region: "Emilia-Romagna", Capital: "Modena", Lat: 44.6471, Lon: 10.9252},
	{Code: "MB", Name: "Monza e della Brianza", Region: "Lombardia", Capital: "Monza", Lat: 45.5845, Lon: 9.2744, Aliases: []string{"Monza e Brianza", "Monza Brianza"}},
	{Code: "NA", Name: "Napoli", Region: "Campania", Capital: "Napoli", Lat: 40.8518, Lon: 14.2681},
	{Code: "NO", Name: "Novara", Region: "Piemonte", Capital: "Novara", Lat: 45.4469, Lon: 8.6222},
	{Code: "NU", Name: "Nuoro", Region: "Sardegna", Capital: "Nuoro", Lat: 40.3209, Lon: 9.3307},
	{Code: "OG", Name: "Ogliastra", Region: "Sardegna", Capital: "Tortolì", Lat: 39.9256, Lon: 9.6564, Aliases: []string{"Lanusei"}},
	{Code: "OT", Name: "Olbia-Tempio", Region: "Sardegna", Capital: "Olbia", Lat: 40.9233, Lon: 9.4981, Aliases: []string{"Tempio Pausania", "Gallura", "Gallura Nord-Est Sardegna"}},
	{Code: "OR", Name: "Oristano", Region: "Sardegna", Capital: "Oristano", Lat: 39.9062, Lon: 8.5884},
	{Code: "PD", Name: "Padova", Region: "Veneto", Capital: "Padova", Lat: 45.4064, Lon: 11.8768},
	{Code: "PA", Name: "Palermo", Region: "Sicilia", Capital: "Palermo", Lat: 38.1157, Lon: 13.3615},
	{Code: "PR", Name: "Parma", Region: "Emilia-Romagna", Capital: "Parma", Lat: 44.8015, Lon: 10.3279},
	{Code: "PV", Name: "Pavia", Region: "Lombardia", Capital: "Pavia", Lat: 45.1847, Lon: 9.1582},
	{Code: "PG", Name: "Perugia", Region: "Umbria", Capital: "Perugia", Lat: 43.1107, Lon: 12.3908},
	{Code: "PU", Name: "Pesaro e Urbino", Region: "Marche", Capital: "Pesaro", Lat: 43.9098, Lon: 12.9131, Aliases: []string{"Pesaro-Urbino", "Urbino"}},
	{Code: "PE", Name: "Pescara", Region: "Abruzzo", Capital: "Pescara", Lat: 42.4618, Lon: 14.2161},
	{Code: "PC", Name: "Piacenza", Region: "Emilia-Romagna", Capital: "Piacenza", Lat: 45.0526, Lon: 9.6930},
	{Code: "PI", Name: "Pisa", Region: "Toscana", Capital: "Pisa", Lat: 43.7228, Lon: 10.4017},
	{Code: "PT", Name: "Pistoia", Region: "Toscana", Capital: "Pistoia", Lat: 43.9336, Lon: 10.9173},
	{Code: "PN", Name: "Pordenone", Region: "Friuli-Venezia Giulia", Capital: "Pordenone", Lat: 45.9564, Lon: 12.6615},
	{Code: "PZ", Name: "Potenza", Region: "Basilicata", Capital: "Potenza", Lat: 40.6404, Lon: 15.8056},
	{Code: "PO", Name: "Prato", Region: "Toscana", Capital: "Prato", Lat: 43.8777, Lon: 11.1023},
	{Code: "RG", Name: "Ragusa", Region: "Sicilia", Capital: "Ragusa", Lat: 36.9269, Lon: 14.7255},
	{Code: "RA", Name: "Ravenna", Region: "Emilia-Romagna", Capital: "Ravenna", Lat: 44.4184, Lon: 12.2035},
	{Code: "RC", Name: "Reggio di Calabria", Region: "Calabria", Capital: "Reggio Calabria", Lat: 38.1113, Lon: 15.6473},
	{Code: "RE", Name: "Reggio nell'Emilia", Region: "Emilia-Romagna", Capital: "Reggio Emilia", Lat: 44.6989, Lon: 10.6297},
	{Code: "RI", Name: "Rieti", Region: "Lazio", Capital: "Rieti", Lat: 42.4048, Lon: 12.8620},
	{Code: "RN", Name: "Rimini", Region: "Emilia-Romagna", Capital: "Rimini", Lat: 44.0678, Lon: 12.5695},
	{Code: "RM", Name: "Roma", Region: "Lazio", Capital: "Roma", Lat: 41.9028, Lon: 12.4964},
	{Code: "RO", Name: "Rovigo", Region: "Veneto", Capital: "Rovigo", Lat: 45.0703, Lon: 11.7900},
	{Code: "SA", Name: "Salerno", Region: "Campania", Capital: "Salerno", Lat: 40.6824, Lon: 14.7681},
	{Code: "SS", Name: "Sassari", Region: "Sardegna", Capital: "Sassari", Lat: 40.7259, Lon: 8.5557},
	{Code: "SV", Name: "Savona", Region: "Liguria", Capital: "Savona", Lat: 44.3091, Lon: 8.4772},
	{Code: "SI", Name: "Siena", Region: "Toscana", Capital: "Siena", Lat: 43.3188, Lon: 11.3308},
	{Code: "SR", Name: "Siracusa", Region: "Sicilia", Capital: "Siracusa", Lat: 37.0755, Lon: 15.2866},
	{Code: "SO", Name: "Sondrio", Region: "Lombardia", Capital: "Sondrio", Lat: 46.1699, Lon: 9.8782},
	{Code: "TA", Name: "Taranto", Region: "Puglia", Capital: "Taranto", Lat: 40.4644, Lon: 17.2470},
	{Code: "TE", Name: "Teramo", Region: "Abruzzo", Capital: "Teramo", Lat: 42.6589, Lon: 13.7044},
	{Code: "TR", Name: "Terni", Region: "Umbria", Capital: "Terni", Lat: 42.5636, Lon: 12.6427},
	{Code: "TO", Name: "Torino", Region: "Piemonte", Capital: "Torino", Lat: 45.0703, Lon: 7.6869},
	{Code: "TP", Name: "Trapani", Region: "Sicilia", Capital: "Trapani", Lat: 38.0174, Lon: 12.5365},
	{Code: "TN", Name: "Trento", Region: "Trentino-Alto Adige/Südtirol", Capital: "Trento", Lat: 46.0748, Lon: 11.1217, Aliases: []string{"Trentino"}},
	{Code: "TV", Name: "Treviso", Region: "Veneto", Capital: "Treviso", Lat: 45.6669, Lon: 12.2430},
	{Code: "TS", Name: "Trieste", Region: "Friuli-Venezia Giulia", Capital: "Trieste", Lat: 45.6495, Lon: 13.7768},
	{Code: "UD", Name: "Udine", Region: "Friuli-Venezia Giulia", Capital: "Udine", Lat: 46.0711, Lon: 13.2346},
	{Code: "AO", Name: "Valle d'Aosta/Vallée d'Aoste", Region: "Valle d'Aosta", Capital: "Aosta", Lat: 45.7370, Lon: 7.3201, Aliases: []string{"Valle d'Aosta", "Vallée d'Aoste"}},
	{Code: "VA", Name: "Varese", Region: "Lombardia", Capital: "Varese", Lat: 45.8206, Lon: 8.8251},
	{Code: "VE", Name: "Venezia", Region: "Veneto", Capital: "Venezia", Lat: 45.4408, Lon: 12.3155},
	{Code: "VB", Name: "Verbano-Cusio-Ossola", Region: "Piemonte", Capital: "Verbania", Lat: 45.9214, Lon: 8.5518},
	{Code: "VC", Name: "Vercelli", Region: "Piemonte", Capital: "Vercelli", Lat: 45.3202, Lon: 8.4185},
	{Code: "VR", Name: "Verona", Region: "Veneto", Capital: "Verona", Lat: 45.4384, Lon: 10.9916},
	{Code: "VV", Name: "Vibo Valentia", Region: "Calabria", Capital: "Vibo Valentia", Lat: 38.6762, Lon: 16.1010},
	{Code: "VI", Name: "Vicenza", Region: "Veneto", Capital: "Vicenza", Lat: 45.5455, Lon: 11.5354},
	{Code: "VT", Name: "Viterbo", Region: "Lazio", Capital: "Viterbo", Lat: 42.4207, Lon: 12.1077},
}
