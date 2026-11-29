package titlematch

import "testing"

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"Mission: Impossible - Fallout": "mission impossible fallout",
		"The Lord of the Rings":         "lord of the rings",
		"Beyoncé & Jay-Z":               "beyonce and jay z",
		"It’s Not My Time":              "its not my time",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSimilarity(t *testing.T) {
	if s := Similarity("Spiderman Homecoming", "Spider-Man: Homecoming"); s < CloseMatch {
		t.Errorf("close titles score %.2f", s)
	}
	if s := Similarity("Alien", "Aliens"); s >= 1 || s < 0.8 {
		t.Errorf("Alien/Aliens %.2f", s)
	}
	if s := Similarity("Heat", "Frozen"); s >= CloseMatch {
		t.Errorf("unlike titles score %.2f", s)
	}
	if Similarity("", "x") != 0 || Similarity("The Thing", "thing") != 1 {
		t.Error("edge cases")
	}
}

func TestYearPenalty(t *testing.T) {
	if YearPenalty(1979, 1979) != 0 || YearPenalty(1979, 1980) != 0.03 || YearPenalty(1979, 1986) != 0.15 || YearPenalty(0, 1986) != 0 {
		t.Error("YearPenalty")
	}
}

func TestMentions(t *testing.T) {
	page := Prepare("Ridley Scott's ALIEN (1979): the Director’s Cut runs 116 minutes. Matrix fans…")
	for title, want := range map[string]bool{
		"Alien":           true,
		"Aliens":          false,
		"Ridley Scott":    true,
		"Director's Cut":  true,
		"The Matrix":      true,
		"Blade Runner":    false,
		"":                false,
		"runs 116":        true,
		"cut runs 116 mi": false,
	} {
		if got := page.Mentions(title); got != want {
			t.Errorf("Mentions(%q) = %v, want %v", title, got, want)
		}
	}
}
