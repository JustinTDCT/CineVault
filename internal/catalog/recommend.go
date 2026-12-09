package catalog

import (
	"fmt"
)

// A library's Recommended tab is rows, like Plex's Recommended and
// Jellyfin's Suggestions: which rows depends on the kind of library. An
// admin sets the default order and which are on for each library; anyone
// can keep their own (Library recommendations spec).

// Recommended row IDs.
const (
	RecContinue  = "continue"    // started, not finished
	RecReleased  = "released"    // newest release dates
	RecRecent    = "recent"      // newest files
	RecNewShows  = "new_shows"   // TV: shows new to the library
	RecUnwatched = "unwatched"   // best rated not yet watched
	RecWatched   = "watched"     // watched most recently
	RecBecause   = "because"     // like the last one watched
	RecStarring  = "starring"    // an actor with several titles here
	RecDirected  = "directed"    // a director with several titles here
	RecGenres    = "genres"      // "Top in <genre>" for three genres
	RecSeries    = "next"        // books: the next in series being read
	RecPlayed    = "played"      // music: albums played most recently
	RecMost      = "most"        // music: albums played most
	RecArtists   = "artists"     // music: artists played most
	RecPlaylists = "playlists"   // music: playlists
	RecThisDay   = "on_this_day" // pictures taken on this day in other years
	RecPlaces    = "places"      // pictures: a few places
	RecRecorded  = "recorded"    // home videos: newest recorded
	RecEvents    = "events"      // home videos: newest events
	RecAuthors   = "authors"     // books: more by authors you read
)

// RecRow is a row a library may show, with its name for that library.
type RecRow struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// RecLayoutRow is a row on or off, in order.
type RecLayoutRow struct {
	ID string `json:"id"`
	On bool   `json:"on"`
}

// RecLayout is a library's rows in order.
type RecLayout struct {
	Rows []RecLayoutRow `json:"rows"`
}

// RecRows are the rows a kind of library can show, in their default order;
// all are on by default.
func RecRows(kind string) []RecRow {
	watch, watched := "Continue watching", "Recently watched"
	switch kind {
	case "book", "comic":
		watch, watched = "Continue reading", "Recently finished"
	case "audiobook":
		watch, watched = "Continue listening", "Recently finished"
	}
	r := func(id, label string) RecRow { return RecRow{ID: id, Label: label} }
	switch kind {
	case "movie":
		return []RecRow{r(RecContinue, watch), r(RecReleased, "Recently released"), r(RecRecent, "Recently added"),
			r(RecUnwatched, "Top unwatched"), r(RecWatched, watched), r(RecBecause, "Because you watched…"),
			r(RecStarring, "Starring…"), r(RecDirected, "Directed by…"), r(RecGenres, "Top in a genre (three rows)")}
	case "tv":
		return []RecRow{r(RecContinue, watch), r(RecReleased, "Recently aired"), r(RecRecent, "New episodes"), r(RecNewShows, "Recently added shows"),
			r(RecUnwatched, "Top unwatched"), r(RecWatched, watched), r(RecBecause, "Because you watched…"),
			r(RecGenres, "Top in a genre (three rows)")}
	case "musicvideo":
		return []RecRow{r(RecRecent, "Recently added"), r(RecReleased, "Recently released"), r(RecPlayed, "Recently played"),
			r(RecMost, "Most played"), r(RecArtists, "Artists you play"), r(RecWatched, watched),
			r(RecUnwatched, "Not watched yet"), r(RecGenres, "Top in a genre (three rows)")}
	case "music":
		return []RecRow{r(RecRecent, "Recently added"), r(RecReleased, "Recently released"), r(RecPlayed, "Recently played"), r(RecMost, "Most played"),
			r(RecArtists, "Artists you play"), r(RecPlaylists, "Playlists"), r(RecGenres, "Top in a genre (three rows)")}
	case "audiobook", "book", "comic":
		if kind == "comic" {
			return []RecRow{r(RecContinue, watch), r(RecSeries, "Next in the series"), r(RecRecent, "Recently added"),
				r(RecReleased, "Recently released"), r(RecWatched, watched), r(RecGenres, "Top in a genre (three rows)")}
		}
		return []RecRow{r(RecContinue, watch), r(RecSeries, "Continue the series"), r(RecAuthors, "More by authors you read"),
			r(RecRecent, "Recently added"), r(RecReleased, "Recently released"), r(RecWatched, watched), r(RecGenres, "Top in a genre (three rows)")}
	case "picture":
		return []RecRow{r(RecThisDay, "On this day"), r(RecRecent, "Recently added"), r(RecPlaces, "Places (three rows)")}
	case KindAdultMovie:
		return []RecRow{r(RecContinue, watch), r(RecReleased, "Recently released"), r(RecRecent, "Recently added"), r(RecWatched, watched), r(RecUnwatched, "Not watched yet")}
	case KindPersonal, KindAdultClip:
		return []RecRow{r(RecContinue, watch), r(RecThisDay, "On this day"), r(RecRecorded, "Recently recorded"), r(RecEvents, "Events"),
			r(RecRecent, "Recently added"), r(RecWatched, watched), r(RecUnwatched, "Not watched yet")}
	}
	return []RecRow{r(RecRecent, "Recently added")}
}

// ResolveRecLayout puts a saved layout over the kind's rows: rows it
// doesn't know are dropped, rows it leaves out are added (on) where they
// sit in the default order.
func ResolveRecLayout(saved *RecLayout, kind string) RecLayout {
	all := RecRows(kind)
	if saved == nil {
		out := RecLayout{}
		for _, r := range all {
			out.Rows = append(out.Rows, RecLayoutRow{ID: r.ID, On: true})
		}
		return out
	}
	known := map[string]bool{}
	for _, r := range all {
		known[r.ID] = true
	}
	var out RecLayout
	seen := map[string]bool{}
	for _, r := range saved.Rows {
		if known[r.ID] && !seen[r.ID] {
			seen[r.ID] = true
			out.Rows = append(out.Rows, r)
		}
	}
	for i, r := range all {
		if seen[r.ID] {
			continue
		}
		// After the row before it in the default order, else at the start.
		at := 0
		for j := i - 1; j >= 0; j-- {
			if k := indexRec(out.Rows, all[j].ID); k >= 0 {
				at = k + 1
				break
			}
		}
		out.Rows = append(out.Rows[:at], append([]RecLayoutRow{{ID: r.ID, On: true}}, out.Rows[at:]...)...)
		seen[r.ID] = true
	}
	return out
}

func indexRec(rows []RecLayoutRow, id string) int {
	for i, r := range rows {
		if r.ID == id {
			return i
		}
	}
	return -1
}

// CheckRecLayout refuses rows the kind doesn't have, or a row twice.
func CheckRecLayout(l RecLayout, kind string) error {
	known := map[string]bool{}
	for _, r := range RecRows(kind) {
		known[r.ID] = true
	}
	seen := map[string]bool{}
	for _, r := range l.Rows {
		if !known[r.ID] {
			return fmt.Errorf("this library has no %q row", r.ID)
		}
		if seen[r.ID] {
			return fmt.Errorf("row %q is listed twice", r.ID)
		}
		seen[r.ID] = true
	}
	return nil
}

// RecArtist is an artist in "Artists you play": a name and an album whose
// cover stands for them.
type RecArtist struct {
	Name      string `json:"name"`
	TitleID   int64  `json:"title_id"`
	Plays     int    `json:"plays"`
	PosterURL string `json:"poster_url,omitempty"`
}

// HasReleasedRow is whether a kind of library has "Recently released" (and
// so the setting for how far back it reaches): those with release dates.
func HasReleasedRow(kind string) bool {
	for _, r := range RecRows(kind) {
		if r.ID == RecReleased {
			return true
		}
	}
	return false
}
