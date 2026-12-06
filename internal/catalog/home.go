package catalog

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Home's rows. A layout lists them in order, each on or off; a library's
// row is "library:<id>".
const (
	HomeSpotlight = "spotlight"
	HomeContinue  = "continue"
	HomeRecent    = "recent"
	HomeWatchlist = "watchlist"
	HomeLibraries = "libraries" // a tile per library
	homeLibrary   = "library:"
)

// HomeRowLength is how many titles a row holds (music videos: 4, wider).
const HomeRowLength = 7

// SpotlightCount is how many titles the spotlight cycles through.
const SpotlightCount = 5

// HomeRow is one row of a Home layout.
type HomeRow struct {
	ID string `json:"id"`
	On bool   `json:"on"`
}

// HomeLayout is which rows Home shows, in order. It's server-wide until
// accounts exist; then each person keeps their own (accounts-and-sharing
// spec §2).
type HomeLayout struct {
	Rows []HomeRow `json:"rows"`
}

// LibraryRowID is a library's row ID.
func LibraryRowID(id int64) string { return homeLibrary + strconv.FormatInt(id, 10) }

// LibraryRowLibrary returns the library a row ID names, if it names one.
func LibraryRowLibrary(rowID string) (int64, bool) {
	s, ok := strings.CutPrefix(rowID, homeLibrary)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

// ResolveHomeLayout fits a saved layout to the libraries there are now: rows
// of deleted libraries go, and rows the saved layout doesn't have (new
// libraries, or every row when nothing is saved) are added on, a new
// library's row after the last library row. Unknown IDs are dropped.
func ResolveHomeLayout(saved HomeLayout, libraries []Library) HomeLayout {
	exists := map[string]bool{HomeSpotlight: true, HomeContinue: true, HomeWatchlist: true, HomeRecent: true, HomeLibraries: true}
	for _, l := range libraries {
		exists[LibraryRowID(l.ID)] = true
	}
	var out HomeLayout
	seen := map[string]bool{}
	for _, r := range saved.Rows {
		if exists[r.ID] && !seen[r.ID] {
			seen[r.ID] = true
			out.Rows = append(out.Rows, r)
		}
	}
	// A new library's row goes after the last library row; with none,
	// before the library tiles, else at the end.
	insertAfterLibraries := func(row HomeRow) {
		at := len(out.Rows)
		for i, r := range out.Rows {
			if r.ID == HomeLibraries && at == len(out.Rows) {
				at = i
			}
		}
		for i, r := range out.Rows {
			if _, ok := LibraryRowLibrary(r.ID); ok {
				at = i + 1
			}
		}
		out.Rows = append(out.Rows[:at], append([]HomeRow{row}, out.Rows[at:]...)...)
	}
	// A missing spotlight, Continue or Recently added row goes back to its
	// default place near the top.
	for i, id := range []string{HomeSpotlight, HomeContinue, HomeRecent} {
		if !seen[id] {
			seen[id] = true
			at := min(i, len(out.Rows))
			out.Rows = append(out.Rows[:at], append([]HomeRow{{ID: id, On: true}}, out.Rows[at:]...)...)
		}
	}
	// The watchlist (new on 6 Dec, so missing from layouts saved before)
	// goes right after Continue, wherever that is.
	if !seen[HomeWatchlist] {
		seen[HomeWatchlist] = true
		at := len(out.Rows)
		for i, r := range out.Rows {
			if r.ID == HomeContinue {
				at = i + 1
			}
		}
		out.Rows = append(out.Rows[:at], append([]HomeRow{{ID: HomeWatchlist, On: true}}, out.Rows[at:]...)...)
	}
	for _, l := range libraries {
		if id := LibraryRowID(l.ID); !seen[id] {
			seen[id] = true
			insertAfterLibraries(HomeRow{ID: id, On: true})
		}
	}
	if !seen[HomeLibraries] {
		out.Rows = append(out.Rows, HomeRow{ID: HomeLibraries, On: true})
	}
	return out
}

// CheckHomeLayout reports what's wrong with a layout sent to be saved:
// unknown or repeated rows.
func CheckHomeLayout(l HomeLayout, libraries []Library) error {
	known := map[string]bool{HomeSpotlight: true, HomeContinue: true, HomeRecent: true, HomeLibraries: true}
	for _, lib := range libraries {
		known[LibraryRowID(lib.ID)] = true
	}
	seen := map[string]bool{}
	for _, r := range l.Rows {
		if !known[r.ID] {
			return fmt.Errorf("unknown Home row %q", r.ID)
		}
		if seen[r.ID] {
			return fmt.Errorf("Home row %q is listed twice", r.ID)
		}
		seen[r.ID] = true
	}
	return nil
}

// ProgressFraction is how far through a title its saved progress is, from
// 0 to 1, and whether that's known (web/src/home.ts progressFraction).
func ProgressFraction(t Title) (float64, bool) {
	p := t.Progress
	if p == nil {
		return 0, false
	}
	clamp := func(f float64) float64 { return max(0, min(1, f)) }
	switch t.MediaType {
	case "book":
		return clamp(p.PositionSeconds), true
	case "comic":
		if p.PageCount == 0 {
			return 0, false
		}
		return clamp((p.PositionSeconds + 1) / float64(p.PageCount)), true
	}
	if p.DurationSeconds == 0 {
		return 0, false
	}
	return clamp(p.PositionSeconds / p.DurationSeconds), true
}

// InProgress is started and not finished: worth a place in Continue.
// Albums don't count.
func InProgress(t Title) bool {
	if t.MediaType == "music" || (t.Progress != nil && t.Progress.OffContinue) {
		return false
	}
	f, ok := ProgressFraction(t)
	if !ok {
		return false
	}
	if t.MediaType == "comic" {
		return t.Progress.PositionSeconds > 0 && f < 1
	}
	return f >= 0.02 && f < 0.95
}

// SpotlightCandidate is what the spotlight's choice needs to know about a
// movie or show with a backdrop.
type SpotlightCandidate struct {
	ID         int64
	Owned      int // editions with files
	Unowned    int // editions the cache knows that the library lacks
	AddedAt    time.Time
	InProgress bool
}

// SpotlightScore ranks a candidate: two points per edition owned, two for
// a cut the cache knows that the library lacks, two for arriving in the
// last two weeks, one for being half-watched, plus a small shuffle that
// changes daily, so Home doesn't always open on the same title.
func SpotlightScore(c SpotlightCandidate, now time.Time) float64 {
	day := now.Unix() / 86400
	s := float64(c.Owned * 2)
	if c.Unowned > 0 {
		s += 2
	}
	if c.AddedAt.After(now.Add(-14 * 24 * time.Hour)) {
		s += 2
	}
	if c.InProgress {
		s++
	}
	return s + float64((uint64(c.ID)*2654435761+uint64(day)*40503)%1000)/1000
}

// LibraryCount is a library's size for its tile on Home.
type LibraryCount struct {
	Titles       int `json:"titles"`
	MultiEdition int `json:"multi_edition"`
}
