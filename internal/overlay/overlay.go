// Package overlay checks a library's poster overlay layout: which overlays
// (quality, ratings, edition…) sit in which of eight spots on a poster,
// and which of each overlay's items are on. The web app draws them; the
// server only keeps the layout and refuses one it doesn't understand.
package overlay

import (
	"fmt"
	"regexp"
)

// Layout maps a spot to the overlays stacked there, top to bottom.
type Layout map[string][]Item

// Item is one overlay in a spot: its type and its items' switches.
type Item struct {
	Type    string          `json:"type"`
	Options map[string]bool `json:"options,omitempty"`
}

// Spots are where an overlay can go.
var Spots = []string{"top_left", "top", "top_right", "left", "right", "bottom_left", "bottom", "bottom_right"}

// Types are the overlays there are. The web app's catalogue says what each
// shows and which items it has.
var Types = []string{"ratings", "content_rating", "quality", "audio", "edition", "year", "runtime", "new", "cache", "series", "tracks"}

// Limits keep a layout small.
const (
	MaxPerSpot   = 6
	MaxOptions   = 16
	maxOptionLen = 32
)

var optionName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Validate reports the first problem with a layout, or nil.
func (l Layout) Validate() error {
	for spot, items := range l {
		if !contains(Spots, spot) {
			return fmt.Errorf("%q isn't a spot on the poster", spot)
		}
		if len(items) > MaxPerSpot {
			return fmt.Errorf("%s has %d overlays; the most is %d", spot, len(items), MaxPerSpot)
		}
		seen := map[string]bool{}
		for _, it := range items {
			if !contains(Types, it.Type) {
				return fmt.Errorf("%q isn't an overlay", it.Type)
			}
			if seen[it.Type] {
				return fmt.Errorf("%s has %s twice", spot, it.Type)
			}
			seen[it.Type] = true
			if len(it.Options) > MaxOptions {
				return fmt.Errorf("%s has too many switches", it.Type)
			}
			for k := range it.Options {
				if len(k) > maxOptionLen || !optionName.MatchString(k) {
					return fmt.Errorf("%q isn't a switch name", k)
				}
			}
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
