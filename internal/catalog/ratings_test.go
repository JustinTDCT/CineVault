package catalog

import "testing"

func TestRatingAgeFor(t *testing.T) {
	cases := []struct {
		region, rating string
		age            int
		ok             bool
	}{
		{"US", "PG-13", 13, true}, {"US", "tv-ma", 17, true}, {"US", "NR", 0, false}, {"US", "Unrated", 0, false},
		{"GB", "12A", 12, true}, {"GB", "U", 0, true}, {"DE", "FSK 16", 16, true}, {"AU", "MA15+", 15, true},
		{"SE", "15", 15, true}, {"SE", "Btl", 0, false}, {"US", "", 0, false}, {"FR", "TP", 0, true},
	}
	for _, c := range cases {
		if age, ok := RatingAgeFor(c.region, c.rating); age != c.age || ok != c.ok {
			t.Errorf("%s %q: %d %v", c.region, c.rating, age, ok)
		}
	}
}

func TestViewer(t *testing.T) {
	kid := Viewer{Levels: map[int64]string{2: AccessNone, 3: AccessEdit}, AgeLimit: "PG-13", Region: "US"}
	for rating, want := range map[string]bool{"G": true, "PG": true, "PG-13": true, "TV-PG": true, "TV-14": false, "R": false, "": false, "NR": false} {
		if got := kid.RatingAllowed(rating); got != want {
			t.Errorf("PG-13 limit, %q: %v", rating, got)
		}
	}
	kid.AllowUnrated = true
	if !kid.RatingAllowed("") || !kid.RatingAllowed("NR") || kid.RatingAllowed("R") {
		t.Error("allow unrated")
	}
	if kid.Level(1) != AccessView || kid.Level(2) != AccessNone || kid.Level(3) != AccessEdit {
		t.Error("levels")
	}
	if h := kid.Hidden(); len(h) != 1 || h[0] != 2 {
		t.Errorf("hidden %v", h)
	}
	all := Viewer{All: true, Levels: map[int64]string{2: AccessNone}}
	if all.Level(2) != AccessEdit || len(all.Hidden()) != 0 || !all.RatingAllowed("NC-17") {
		t.Error("all")
	}
	if got := kid.AllowedRatings([]string{"G", "R", "PG-13", "TV-MA"}); len(got) != 2 {
		t.Errorf("allowed %v", got)
	}
	// Another country's limit, in its own ratings.
	uk := Viewer{AgeLimit: "12", Region: "GB"}
	if !uk.RatingAllowed("12A") || uk.RatingAllowed("15") {
		t.Error("GB 12")
	}
}
