package overlay

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	var ok Layout
	if err := json.Unmarshal([]byte(`{"bottom_left":[{"type":"quality","options":{"resolution":true,"hdr":true}},{"type":"edition","options":{"name":true}}],"right":[{"type":"ratings","options":{"tmdb":true,"imdb":false}}],"top":[]}`), &ok); err != nil {
		t.Fatal(err)
	}
	if err := ok.Validate(); err != nil {
		t.Errorf("good layout: %v", err)
	}
	if err := (Layout{}).Validate(); err != nil {
		t.Errorf("empty layout: %v", err)
	}
	many := make([]Item, MaxPerSpot+1)
	for i := range many {
		many[i] = Item{Type: Types[i]}
	}
	for name, l := range map[string]Layout{
		"spot":     {"middle": {{Type: "year"}}},
		"type":     {"top": {{Type: "logo"}}},
		"twice":    {"top": {{Type: "year"}, {Type: "year"}}},
		"crowded":  {"top": many},
		"switch":   {"top": {{Type: "year", Options: map[string]bool{"Bad-Name": true}}}},
		"longname": {"top": {{Type: "year", Options: map[string]bool{strings.Repeat("a", 40): true}}}},
	} {
		if err := l.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
