package recap

import (
	"slices"
	"testing"
)

func TestSlidesFor(t *testing.T) {
	cases := []struct {
		name                  string
		stamps                int
		mp, organizer, region bool
		want                  []string
	}{
		{"zero timbri", 0, false, false, true,
			[]string{SlideOpening, SlideAssociation, SlideLocalGroup, SlideInvite}},
		{"zero timbri, senza regione", 0, false, false, false,
			[]string{SlideOpening, SlideAssociation, SlideInvite}},
		{"zero timbri ma organizzatore", 0, false, true, true,
			[]string{SlideOpening, SlideAssociation, SlideOrganizer, SlideLocalGroup, SlideInvite}},
		{"un timbro senza posizione", 1, false, false, true,
			[]string{SlideOpening, SlideStamps, SlideCompany, SlideLocalGroup, SlideAssociation, SlideCard}},
		{"due timbri con mappa", 2, true, false, true,
			[]string{SlideOpening, SlideStamps, SlideMap, SlideCompany, SlideLocalGroup, SlideAssociation, SlideCard}},
		{"tre timbri, tutto", 3, true, true, true,
			[]string{SlideOpening, SlideStamps, SlideMap, SlideMonth, SlideProfile, SlideCompany, SlideOrganizer, SlideLocalGroup, SlideAssociation, SlideCard}},
		{"dieci timbri senza mappa ne' regione", 10, false, false, false,
			[]string{SlideOpening, SlideStamps, SlideMonth, SlideProfile, SlideCompany, SlideAssociation, SlideCard}},
	}
	for _, c := range cases {
		if got := slidesFor(c.stamps, c.mp, c.organizer, c.region); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, attese %v", c.name, got, c.want)
		}
	}
}

func TestTopPercent(t *testing.T) {
	want := map[int]int{0: 0, 1: 0, 2: 0, 3: 10, 5: 10, 6: 5, 9: 5, 10: 3, 40: 3}
	for stamps, w := range want {
		if got := topPercent(stamps, false); got != w {
			t.Errorf("%d timbri: %d, atteso %d", stamps, got, w)
		}
		if got := topPercent(stamps, true); got != 0 {
			t.Errorf("%d timbri da nascosto: %d, atteso 0", stamps, got)
		}
	}
}

func TestBestMonth(t *testing.T) {
	cases := []struct {
		counts       [12]int
		best, active int
	}{
		{[12]int{}, 0, 0},
		{[12]int{0, 0, 4}, 3, 1},
		// parita' tra gennaio e novembre: il piu' recente
		{[12]int{2, 0, 1, 0, 0, 0, 0, 0, 0, 0, 2, 0}, 11, 3},
		{[12]int{3, 0, 1, 0, 0, 0, 0, 0, 0, 0, 2, 0}, 1, 3},
		{[12]int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}, 12, 12},
	}
	for _, c := range cases {
		best, active := bestMonth(c.counts)
		if best != c.best || active != c.active {
			t.Errorf("%v: migliore %d attivi %d, attesi %d %d", c.counts, best, active, c.best, c.active)
		}
	}
}
