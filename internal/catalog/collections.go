package catalog

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Collection groups titles across libraries, owned or not, with its own
// orders (docs/specs/collections-and-viewing-orders.md).
type Collection struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// TMDbCollectionID: made from this TMDb collection; 0 when by hand.
	TMDbCollectionID int `json:"tmdb_collection_id,omitempty"`
	// Display is how its titles show in library grids: both, card or members.
	Display string `json:"display"`
	// DefaultOrder is release, name, added or custom:<id>.
	DefaultOrder string            `json:"default_order"`
	PosterURL    string            `json:"poster_url,omitempty"`
	BackdropURL  string            `json:"backdrop_url,omitempty"`
	CreatedAt    time.Time         `json:"created_at"`
	Orders       []CollectionOrder `json:"orders"`
	Entries      []CollectionEntry `json:"-"`
}

// Collection display modes.
const (
	DisplayBoth    = "both"
	DisplayCard    = "card"
	DisplayMembers = "members"
)

// Automatic orders, always there and worked out when read.
const (
	OrderRelease = "release"
	OrderName    = "name"
	OrderAdded   = "added"
)

// CollectionOrder is a custom order: entries and section headings.
type CollectionOrder struct {
	ID    int64       `json:"id"`
	Name  string      `json:"name"`
	Items []OrderItem `json:"items"`
}

// OrderItem is an entry or a section heading in a custom order.
type OrderItem struct {
	EntryID int64  `json:"entry_id,omitempty"`
	Section string `json:"section,omitempty"`
}

// CollectionEntry is one thing in a collection: a TMDb movie or show (owned
// when a library has it), or a title with no TMDb ID.
type CollectionEntry struct {
	ID          int64     `json:"id"`
	Kind        string    `json:"kind"` // movie or tv
	TMDbID      int       `json:"tmdb_id,omitempty"`
	TitleID     int64     `json:"title_id,omitempty"`
	Name        string    `json:"name"`
	Year        int       `json:"year,omitempty"`
	ReleaseDate string    `json:"release_date,omitempty"`
	PosterURL   string    `json:"poster_url,omitempty"`
	Overview    string    `json:"overview,omitempty"`
	AddedAt     time.Time `json:"added_at"`
	// Titles that are this entry, in any library (most often one).
	Titles []int64 `json:"-"`
}

// CollectionEdit changes a collection; nil fields stay as they are.
type CollectionEdit struct {
	Name         *string `json:"name"`
	Description  *string `json:"description"`
	Display      *string `json:"display"`
	DefaultOrder *string `json:"default_order"`
}

// OrderChoice is one order a collection can be shown in.
type OrderChoice struct {
	ID   string `json:"id"` // release, name, added or custom:<id>
	Name string `json:"name"`
}

// Choices lists a collection's orders: its custom ones first, then the
// automatic ones.
func (c Collection) Choices() []OrderChoice {
	out := make([]OrderChoice, 0, len(c.Orders)+3)
	for _, o := range c.Orders {
		out = append(out, OrderChoice{ID: CustomOrder(o.ID), Name: o.Name})
	}
	return append(out,
		OrderChoice{ID: OrderRelease, Name: "Release order"},
		OrderChoice{ID: OrderName, Name: "By name"},
		OrderChoice{ID: OrderAdded, Name: "Date added"})
}

// CustomOrder is the order ID of a custom order.
func CustomOrder(id int64) string { return "custom:" + strconv.FormatInt(id, 10) }

// HasOrder says whether id is one of the collection's orders.
func (c Collection) HasOrder(id string) bool {
	return slices.ContainsFunc(c.Choices(), func(o OrderChoice) bool { return o.ID == id })
}

// OrderEntry is an entry, or a section heading, in the order shown.
type OrderEntry struct {
	Section string
	Entry   *CollectionEntry
}

// Arrange puts the entries in an order. dates and names give each entry's
// release date (YYYY-MM-DD) and sort name, from the title that owns it when
// there is one. A custom order's entries come as placed, with their
// sections; entries it doesn't place follow at the end in release order.
// An unknown order is release order.
func (c Collection) Arrange(order string, date, name func(CollectionEntry) string) []OrderEntry {
	byRelease := func(a, b CollectionEntry) int {
		da, db := date(a), date(b)
		switch {
		case da == "" && db != "":
			return 1
		case db == "" && da != "":
			return -1
		}
		return cmp.Or(strings.Compare(da, db), strings.Compare(name(a), name(b)), cmp.Compare(a.ID, b.ID))
	}
	sorted := func(f func(a, b CollectionEntry) int, es []CollectionEntry) []OrderEntry {
		es = slices.Clone(es)
		slices.SortStableFunc(es, f)
		out := make([]OrderEntry, len(es))
		for i := range es {
			out[i] = OrderEntry{Entry: &es[i]}
		}
		return out
	}
	switch order {
	case OrderName:
		return sorted(func(a, b CollectionEntry) int {
			return cmp.Or(strings.Compare(name(a), name(b)), byRelease(a, b))
		}, c.Entries)
	case OrderAdded:
		return sorted(func(a, b CollectionEntry) int {
			return cmp.Or(a.AddedAt.Compare(b.AddedAt), cmp.Compare(a.ID, b.ID))
		}, c.Entries)
	}
	if id, ok := strings.CutPrefix(order, "custom:"); ok {
		for _, o := range c.Orders {
			if strconv.FormatInt(o.ID, 10) != id {
				continue
			}
			byID := make(map[int64]*CollectionEntry, len(c.Entries))
			for i := range c.Entries {
				byID[c.Entries[i].ID] = &c.Entries[i]
			}
			var out []OrderEntry
			placed := map[int64]bool{}
			for _, it := range o.Items {
				switch e := byID[it.EntryID]; {
				case it.Section != "":
					out = append(out, OrderEntry{Section: it.Section})
				case e != nil && !placed[e.ID]:
					placed[e.ID] = true
					out = append(out, OrderEntry{Entry: e})
				}
			}
			var rest []CollectionEntry
			for _, e := range c.Entries {
				if !placed[e.ID] {
					rest = append(rest, e)
				}
			}
			return append(out, sorted(byRelease, rest)...)
		}
	}
	return sorted(byRelease, c.Entries)
}

// CheckOrderItems says what's wrong with a custom order's items, or "": every
// entry must be the collection's and placed once, and sections need a name.
func (c Collection) CheckOrderItems(items []OrderItem) string {
	ids := map[int64]bool{}
	for _, e := range c.Entries {
		ids[e.ID] = true
	}
	seen := map[int64]bool{}
	for _, it := range items {
		switch {
		case it.EntryID != 0 && it.Section != "":
			return "An item is an entry or a section, not both"
		case it.EntryID == 0 && strings.TrimSpace(it.Section) == "":
			return "A section needs a name"
		case it.EntryID != 0 && !ids[it.EntryID]:
			return fmt.Sprintf("Entry %d isn't in this collection", it.EntryID)
		case it.EntryID != 0 && seen[it.EntryID]:
			return fmt.Sprintf("Entry %d is placed twice", it.EntryID)
		}
		seen[it.EntryID] = it.EntryID != 0
	}
	return ""
}

// AutoCollection is a TMDb collection some movie on the server belongs to.
type AutoCollection struct {
	TMDbID int
	Name   string
	// Fetched is when TMDb's list of its films was last read (zero: never,
	// or the collection isn't made yet).
	Fetched time.Time
}

// CollectionPart is a film TMDb lists in a collection.
type CollectionPart struct {
	TMDbID      int
	Name        string
	ReleaseDate string // YYYY-MM-DD or ""
	PosterURL   string
	Overview    string
}
