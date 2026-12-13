package recap

// slidesFor e' l'elenco ordinato delle slide (capitolo 3 della specifica).
// Chi non ha timbri vede subito l'anno dell'associazione, perche' per lui il
// recap e' quel racconto; chi ne ha lo trova in penultima posizione.
func slidesFor(stamps int, hasMap, hasOrganizer, hasLocalGroup bool) []string {
	s := []string{SlideOpening}
	if stamps == 0 {
		s = append(s, SlideAssociation)
	}
	if stamps >= 1 {
		s = append(s, SlideStamps)
	}
	if hasMap {
		s = append(s, SlideMap)
	}
	if stamps >= 3 {
		s = append(s, SlideMonth, SlideProfile)
	}
	if stamps >= 1 {
		s = append(s, SlideCompany)
	}
	if hasOrganizer {
		s = append(s, SlideOrganizer)
	}
	if hasLocalGroup {
		s = append(s, SlideLocalGroup)
	}
	if stamps >= 1 {
		return append(s, SlideAssociation, SlideCard)
	}
	return append(s, SlideInvite)
}

// topPercent e' il gradino "Sei tra il N% dei soci piu' presenti". I
// gradini vengono dalle misure di dicembre e vanno rifatti a gennaio. Chi
// si e' nascosto dalla classifica non lo riceve.
func topPercent(stamps int, hidden bool) int {
	switch {
	case hidden || stamps < 3:
		return 0
	case stamps <= 5:
		return 10
	case stamps <= 9:
		return 5
	}
	return 3
}

// bestMonth ritorna il mese (1-12) con piu' timbri, a parita' il piu'
// recente, e quanti mesi ne hanno almeno uno. Senza timbri il mese e' 0.
func bestMonth(counts [12]int) (best, active int) {
	top := 0
	for i, c := range counts {
		if c == 0 {
			continue
		}
		active++
		if c >= top {
			top, best = c, i+1
		}
	}
	return best, active
}
