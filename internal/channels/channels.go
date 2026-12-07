// Package channels plays libraries back to back like TV stations (the
// Channels spec): a channel's rules pick items from any libraries, an
// order arranges them into rounds, and a schedule lays them end to end in
// time, so a live channel shows everyone the same thing.
package channels

import (
	"errors"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
)

// The orders a channel can play in.
const (
	OrderShuffle  = "shuffle"  // a fresh shuffle each round
	OrderRelease  = "release"  // oldest first
	OrderEpisodes = "episodes" // shows whole, in episode order; everything else by release
	OrderRotate   = "rotate"   // each slot the next episode of the next show
)

// Rules are what a channel plays: any of its groups (an item in any group
// is in), under a channel-wide age ceiling, in an order.
type Rules struct {
	Groups []Group `json:"groups"`
	// RatedUpTo is the highest age rating allowed (in the server's region),
	// "" for none; IncludeUnrated lets unrated items in under it.
	RatedUpTo      string `json:"rated_up_to,omitempty"`
	IncludeUnrated bool   `json:"include_unrated,omitempty"`
	Order          string `json:"order"`
}

// Group is one set of conditions; all of them must hold.
type Group struct {
	Libraries []int64  `json:"libraries"`
	Genres    []string `json:"genres,omitempty"` // any of them
	YearFrom  int      `json:"year_from,omitempty"`
	YearTo    int      `json:"year_to,omitempty"`
	// Length in minutes, 0 for no bound.
	MinMinutes int `json:"min_minutes,omitempty"`
	MaxMinutes int `json:"max_minutes,omitempty"`
}

// Check reports what's wrong with rules, in words.
func (r *Rules) Check() error {
	if len(r.Groups) == 0 {
		return errors.New("Choose at least one library.")
	}
	if len(r.Groups) > 20 {
		return errors.New("A channel can have at most 20 rule groups.")
	}
	for i, g := range r.Groups {
		if len(g.Libraries) == 0 {
			return errors.New("Every rule group needs at least one library.")
		}
		if g.YearFrom != 0 && g.YearTo != 0 && g.YearFrom > g.YearTo {
			return errors.New("A year range ends before it starts.")
		}
		if g.MinMinutes < 0 || g.MaxMinutes < 0 || (g.MaxMinutes != 0 && g.MinMinutes > g.MaxMinutes) {
			return errors.New("A length range doesn't make sense.")
		}
		for j := range g.Genres {
			r.Groups[i].Genres[j] = strings.TrimSpace(g.Genres[j])
		}
	}
	switch r.Order {
	case "":
		r.Order = OrderShuffle
	case OrderShuffle, OrderRelease, OrderEpisodes, OrderRotate:
	default:
		return errors.New("Unknown order.")
	}
	return nil
}

// Item is one thing a channel can play: a film, an episode, a music
// video or a song, with the file that plays.
type Item struct {
	VersionID int64
	TitleID   int64
	EpisodeID int64 // shows
	TrackID   int64 // songs
	Seconds   float64
	MediaType string
	Released  string // YYYY-MM-DD or YYYY, for release order
	Season    int
	Episode   int
	Disc      int
	Track     int
}

// key identifies an item across rebuilds.
func (it Item) key() int64 { return it.VersionID }

// Round arranges the items for one round of the channel: a shuffle seeded
// by (seed, round), or the same fixed order every round.
func Round(items []Item, order string, seed uint64, round int) []Item {
	out := append([]Item(nil), items...)
	release := func(a, b Item) bool {
		if a.Released != b.Released {
			return a.Released < b.Released
		}
		if a.TitleID != b.TitleID {
			return a.TitleID < b.TitleID
		}
		if a.Season != b.Season {
			return a.Season < b.Season
		}
		if a.Episode != b.Episode {
			return a.Episode < b.Episode
		}
		if a.Disc != b.Disc {
			return a.Disc < b.Disc
		}
		if a.Track != b.Track {
			return a.Track < b.Track
		}
		return a.VersionID < b.VersionID
	}
	switch order {
	case OrderRelease, OrderEpisodes:
		// Episodes: a show stays together, in order, at its first
		// episode's place; release order already does that once shows
		// share one release key, so give every episode its show's earliest.
		if order == OrderEpisodes {
			first := map[int64]string{}
			for _, it := range out {
				if it.EpisodeID != 0 && (first[it.TitleID] == "" || it.Released < first[it.TitleID]) {
					first[it.TitleID] = it.Released
				}
			}
			for i := range out {
				if f, ok := first[out[i].TitleID]; ok && out[i].EpisodeID != 0 {
					out[i].Released = f
				}
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return release(out[i], out[j]) })
		if order == OrderEpisodes {
			// Put the real release dates back.
			byVersion := map[int64]string{}
			for _, it := range items {
				byVersion[it.VersionID] = it.Released
			}
			for i := range out {
				out[i].Released = byVersion[out[i].VersionID]
			}
		}
	case OrderRotate:
		// Shows in turn, each its next episode; other items take turns too.
		queues := map[int64][]Item{}
		var shows []int64
		sort.SliceStable(out, func(i, j int) bool { return release(out[i], out[j]) })
		for _, it := range out {
			k := it.TitleID
			if it.EpisodeID == 0 {
				k = -it.VersionID // each film is its own queue of one
			}
			if _, ok := queues[k]; !ok {
				shows = append(shows, k)
			}
			queues[k] = append(queues[k], it)
		}
		out = out[:0]
		for len(shows) > 0 {
			next := shows[:0]
			for _, k := range shows {
				q := queues[k]
				out = append(out, q[0])
				if len(q) > 1 {
					queues[k] = q[1:]
					next = append(next, k)
				}
			}
			shows = next
		}
	default:
		sort.Slice(out, func(i, j int) bool { return out[i].VersionID < out[j].VersionID })
		r := rand.New(rand.NewPCG(seed, uint64(round)))
		r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	}
	return out
}

// Cursor is where a channel has got to: which round, and the next item's
// place in it. Avoid is the item played just before the round began: if
// the round would start with it, that item goes to the round's end, so the
// same thing never plays twice in a row (decision 13).
type Cursor struct {
	Seed  uint64 `json:"seed"`
	Round int    `json:"round"`
	Pos   int    `json:"pos"`
	Last  int64  `json:"last,omitempty"`
	Avoid int64  `json:"avoid,omitempty"`
}

func (c *Cursor) round(items []Item, order string) []Item {
	r := Round(items, order, c.Seed, c.Round)
	if c.Avoid != 0 && len(r) > 1 && r[0].key() == c.Avoid {
		r = append(r[1:], r[0])
	}
	return r
}

// Next returns the next item and moves the cursor on; false when there's
// nothing to play.
func Next(items []Item, order string, c *Cursor) (Item, bool) {
	return (&player{items: items, order: order, c: c, at: -1}).next()
}

// player keeps the current round while a schedule is laid out, so a big
// channel isn't shuffled again for every slot.
type player struct {
	items []Item
	order string
	c     *Cursor
	at    int // the round cached, -1 for none
	round []Item
	avoid int64
}

func (p *player) next() (Item, bool) {
	if len(p.items) == 0 {
		return Item{}, false
	}
	get := func() []Item {
		if p.at != p.c.Round || p.avoid != p.c.Avoid {
			p.round, p.at, p.avoid = p.c.round(p.items, p.order), p.c.Round, p.c.Avoid
		}
		return p.round
	}
	round := get()
	if p.c.Pos >= len(round) {
		p.c.Round++
		p.c.Pos = 0
		p.c.Avoid = p.c.Last
		round = get()
	}
	it := round[p.c.Pos]
	p.c.Pos++
	p.c.Last = it.key()
	return it, true
}

// Entry is one slot of a channel's schedule.
type Entry struct {
	Start time.Time
	Item  Item
}

// End is when an entry's item finishes.
func (e Entry) End() time.Time {
	return e.Start.Add(time.Duration(e.Item.Seconds * float64(time.Second)))
}

// MinSeconds is the shortest item a schedule plays: shorter files (a
// broken file, a 2-second sting) would make the schedule churn.
const MinSeconds = 5

// Extend lays items end to end from start until the schedule reaches
// until, moving the cursor on.
func Extend(items []Item, order string, c *Cursor, start, until time.Time) []Entry {
	playable := items[:0:0]
	for _, it := range items {
		if it.Seconds >= MinSeconds {
			playable = append(playable, it)
		}
	}
	var out []Entry
	at := start
	p := &player{items: playable, order: order, c: c, at: -1}
	for at.Before(until) {
		it, ok := p.next()
		if !ok {
			break
		}
		e := Entry{Start: at, Item: it}
		out = append(out, e)
		at = e.End()
	}
	return out
}

// Ahead is how far ahead a live schedule is kept.
const Ahead = 48 * time.Hour

// Now finds the entry playing at t and how far into it, from a schedule in
// time order; false when nothing is.
func Now(entries []Entry, t time.Time) (Entry, time.Duration, bool) {
	i := sort.Search(len(entries), func(i int) bool { return entries[i].End().After(t) })
	if i == len(entries) || entries[i].Start.After(t) {
		return Entry{}, 0, false
	}
	return entries[i], t.Sub(entries[i].Start), true
}
