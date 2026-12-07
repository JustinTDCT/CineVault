package catalog

import (
	"time"

	"github.com/JustinTDCT/CineVault/internal/channels"
)

// Channels (the Channels spec): a person's, shared, or server-wide.

// Channel scopes.
const (
	ChannelPersonal = "personal"
	ChannelShared   = "shared"
	ChannelServer   = "server"
)

// Channel is one channel as a person sees it.
type Channel struct {
	ID            int64          `json:"id"`
	Number        int            `json:"number"`
	Name          string         `json:"name"`
	OwnerID       int64          `json:"owner_id,omitempty"`
	OwnerName     string         `json:"owner_name,omitempty"`
	Scope         string         `json:"scope"`
	ShareWith     string         `json:"share_with"`
	Picks         []int64        `json:"picks"`
	Rules         channels.Rules `json:"rules"`
	RecordHistory bool           `json:"record_history"`
	Rating        string         `json:"rating,omitempty"`
	ItemCount     int            `json:"item_count"`
	TotalSeconds  float64        `json:"total_seconds"`
	// For the person asking: theirs (editable), added from someone else,
	// hidden (a server-wide channel they hid).
	Mine     bool `json:"mine"`
	Added    bool `json:"added,omitempty"`
	Hidden   bool `json:"hidden,omitempty"`
	Editable bool `json:"editable"`
	// Pinned to the person's side menu.
	Pinned bool `json:"pinned,omitempty"`
	// Member is the person's own list entry: "added", "hidden" or "".
	Member string `json:"-"`
	Stale  bool   `json:"-"`
	// Cursor is the live schedule's place (stored as JSON).
	Cursor channels.Cursor `json:"-"`
}

// ChannelEntry is one slot of a schedule, with what's needed to show it.
type ChannelEntry struct {
	ChannelID int64     `json:"channel_id"`
	Start     time.Time `json:"start"`
	Seconds   float64   `json:"seconds"`
	VersionID int64     `json:"version_id"`
	TitleID   int64     `json:"title_id"`
	LibraryID int64     `json:"library_id"`
	MediaType string    `json:"media_type"`
	Title     string    `json:"title"`
	Year      int       `json:"year,omitempty"`
	// An episode's numbers and name; a song's name, artist and album (a
	// music video's artist).
	Season      int    `json:"season,omitempty"`
	Episode     int    `json:"episode,omitempty"`
	EpisodeName string `json:"episode_name,omitempty"`
	Song        string `json:"song,omitempty"`
	Artist      string `json:"artist,omitempty"`
	Album       string `json:"album,omitempty"`
	// Explicit is set for a file marked explicit.
	Explicit bool `json:"explicit,omitempty"`
}

// ChannelSummary is what a channel's rules would play.
type ChannelSummary struct {
	Items   int     `json:"items"`
	Seconds float64 `json:"seconds"`
	Rating  string  `json:"rating,omitempty"`
}

// ChannelPerson is someone a channel can be shared with.
type ChannelPerson struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// ChannelItemFilter is what a channel's items must also pass: the "Rated
// up to" rule as a title filter, and whether explicit files may play.
type ChannelItemFilter struct {
	Rated      TitleFilter
	NoExplicit bool
	Region     string
	Subscribed bool
}
