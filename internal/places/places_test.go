package places

import "testing"

func TestNear(t *testing.T) {
	for _, c := range []struct {
		lat, lon float64
		country  string
		city     string
	}{
		{43.6532, -79.3832, "Canada", "Toronto"},
		{48.8584, 2.2945, "France", ""},       // the nearest locality: "Paris 16 Passy"
		{-33.8568, 151.2153, "Australia", ""}, // "The Rocks"
		{51.5007, -0.1246, "United Kingdom", ""},
	} {
		p, ok := Near(c.lat, c.lon)
		if !ok || p.Country != c.country || (c.city != "" && p.City != c.city) || p.DistanceKm > 15 {
			t.Errorf("%v,%v: %+v %v", c.lat, c.lon, p, ok)
		}
	}
	if _, ok := Near(0, 0); ok {
		t.Error("0,0 is no position")
	}
	if _, ok := Near(-48.876, -123.393); ok {
		t.Error("Point Nemo has a town")
	}
	if l := (Place{City: "Toronto", Region: "Ontario", Country: "Canada"}).Label(); l != "Toronto, Ontario, Canada" {
		t.Error(l)
	}
	if l := (Place{City: "Singapore", Region: "", Country: "Singapore"}).Label(); l != "Singapore" {
		t.Error(l)
	}
}

func TestSearch(t *testing.T) {
	got := Search("toronto", 5)
	if len(got) == 0 || got[0].City != "Toronto" || got[0].CountryCode == "" || got[0].Lat == 0 {
		t.Fatalf("toronto: %+v", got)
	}
	if many := Search("san", 10); len(many) != 10 {
		t.Errorf("limit: %d", len(many))
	}
	if Search("", 5) != nil || Search("zzzzqqq", 5) != nil {
		t.Error("nothing")
	}
}
