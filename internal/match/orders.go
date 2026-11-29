package match

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/tmdb"
	"github.com/JustinTDCT/CineVault/internal/tvdb"
)

// A show's episode order says how its files number episodes, so they get
// the right details (decision 0003):
//   - OrderTMDb: TMDb's aired order (the default)
//   - "tmdb-group:<id>": a TMDb episode group (DVD, absolute, story arc…)
//   - "tvdb:<type>": a TheTVDB order (official, dvd, absolute, alternate,
//     regional), when a TVDB key is set
const OrderTMDb = "tmdb"

// EpisodeOrder is one way to number a show's episodes.
type EpisodeOrder struct {
	ID     string `json:"id"`
	Name   string `json:"name"`   // "DVD order"
	Source string `json:"source"` // "TMDb", "TheTVDB"
	Note   string `json:"note,omitempty"`
}

// ShowOrder is a show as the orders need it.
type ShowOrder struct {
	TitleID   int64
	MediaType string
	Matched   bool
	TMDbID    int
	TVDBID    int
	Order     string // "" for OrderTMDb
	Locked    bool
}

// OrderStore is what episode orders need from the database.
type OrderStore interface {
	ShowForOrder(ctx context.Context, titleID int64) (ShowOrder, error)
	SetTVDBID(ctx context.Context, titleID int64, id int) error
	// SetEpisodeOrder saves the order and clears the episodes' details, so
	// they're filled in the new order.
	SetEpisodeOrder(ctx context.Context, titleID int64, order string) error
	SaveSeason(ctx context.Context, titleID int64, s tmdb.Season) error
}

// OrderTMDbSource is TMDb as the orders use it.
type OrderTMDbSource interface {
	TV(ctx context.Context, id int) (tmdb.Show, error)
	Season(ctx context.Context, showID, season int) (tmdb.Season, error)
	EpisodeGroups(ctx context.Context, showID int) ([]tmdb.EpisodeGroupSummary, error)
	EpisodeGroupDetails(ctx context.Context, id string) (tmdb.EpisodeGroup, error)
}

// OrderTVDBSource is TheTVDB as the orders use it.
type OrderTVDBSource interface {
	SeasonTypes(ctx context.Context, seriesID int) ([]string, error)
	Episodes(ctx context.Context, seriesID int, seasonType string) ([]tvdb.Episode, error)
}

// Orders lists and applies shows' episode orders.
type Orders struct {
	Store OrderStore
	TMDb  OrderTMDbSource
	TVDB  OrderTVDBSource // nil without a TVDB key
}

// ErrNotAShow means episode orders don't apply: the title isn't a matched
// show.
var ErrNotAShow = errors.New("episode orders are for shows matched to TMDb")

var tvdbOrderNames = map[string]string{
	"official": "Aired order", "default": "Aired order", "dvd": "DVD order", "absolute": "Absolute order",
	"alternate": "Alternate order", "regional": "Regional order",
}

// List returns a show's order now and the orders it can have: TMDb's aired
// order first, TMDb's episode groups, then TheTVDB's.
func (o Orders) List(ctx context.Context, titleID int64) (string, []EpisodeOrder, error) {
	s, err := o.show(ctx, titleID)
	if err != nil {
		return "", nil, err
	}
	out := []EpisodeOrder{{ID: OrderTMDb, Name: "Aired order", Source: "TMDb", Note: "TMDb's seasons and numbers"}}
	groups, err := o.TMDb.EpisodeGroups(ctx, s.TMDbID)
	if err != nil {
		return "", nil, err
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].Type < groups[j].Type })
	for _, g := range groups {
		kind := tmdb.EpisodeGroupTypes[g.Type]
		name := g.Name
		if kind != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(kind)) {
			name += " (" + kind + ")"
		}
		out = append(out, EpisodeOrder{ID: "tmdb-group:" + g.ID, Name: name, Source: "TMDb",
			Note: plural(g.EpisodeCount, "episode") + " in " + plural(g.GroupCount, "group")})
	}
	if o.TVDB != nil {
		if id, err := o.tvdbID(ctx, &s); err == nil && id > 0 {
			types, err := o.TVDB.SeasonTypes(ctx, id)
			if err != nil {
				return "", nil, err
			}
			for _, t := range types {
				name := tvdbOrderNames[t]
				if name == "" {
					name = strings.ToUpper(t[:1]) + t[1:] + " order"
				}
				out = append(out, EpisodeOrder{ID: "tvdb:" + t, Name: name, Source: tvdb.Name})
			}
		} else if err != nil {
			return "", nil, err
		}
	}
	current := s.Order
	if current == "" {
		current = OrderTMDb
	}
	return current, out, nil
}

// Set changes a show's order and fetches its episodes' details in it; it
// returns how many episodes it filled.
func (o Orders) Set(ctx context.Context, titleID int64, order string) (int, error) {
	_, orders, err := o.List(ctx, titleID)
	if err != nil {
		return 0, err
	}
	known := false
	for _, x := range orders {
		known = known || x.ID == order
	}
	if !known {
		return 0, fmt.Errorf("this show has no episode order %q", order)
	}
	s, err := o.show(ctx, titleID)
	if err != nil {
		return 0, err
	}
	seasons, err := o.Seasons(ctx, s, order)
	if err != nil {
		return 0, err
	}
	stored := order
	if order == OrderTMDb {
		stored = ""
	}
	if err := o.Store.SetEpisodeOrder(ctx, titleID, stored); err != nil {
		return 0, err
	}
	n := 0
	for _, season := range seasons {
		if err := o.Store.SaveSeason(ctx, titleID, season); err != nil {
			return n, err
		}
		n += len(season.Episodes)
	}
	return n, nil
}

// Seasons fetches a show's seasons and episodes in an order.
func (o Orders) Seasons(ctx context.Context, s ShowOrder, order string) ([]tmdb.Season, error) {
	switch {
	case order == OrderTMDb || order == "":
		show, err := o.TMDb.TV(ctx, s.TMDbID)
		if err != nil {
			return nil, err
		}
		var out []tmdb.Season
		for _, sum := range show.Seasons {
			season, err := o.TMDb.Season(ctx, s.TMDbID, sum.SeasonNumber)
			if errors.Is(err, tmdb.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			out = append(out, season)
		}
		return out, nil
	case strings.HasPrefix(order, "tmdb-group:"):
		g, err := o.TMDb.EpisodeGroupDetails(ctx, strings.TrimPrefix(order, "tmdb-group:"))
		if err != nil {
			return nil, err
		}
		return g.Seasons(), nil
	case strings.HasPrefix(order, "tvdb:"):
		if o.TVDB == nil {
			return nil, errors.New("this order is TheTVDB's; set CINEVAULT_TVDB_KEY")
		}
		id, err := o.tvdbID(ctx, &s)
		if err != nil {
			return nil, err
		}
		if id == 0 {
			return nil, errors.New("TMDb doesn't know this show's TheTVDB ID; add {tvdb-…} to its folder name")
		}
		eps, err := o.TVDB.Episodes(ctx, id, strings.TrimPrefix(order, "tvdb:"))
		if err != nil {
			return nil, err
		}
		return tvdbSeasons(eps), nil
	}
	return nil, fmt.Errorf("unknown episode order %q", order)
}

// tvdbSeasons groups TheTVDB's episodes into seasons.
func tvdbSeasons(eps []tvdb.Episode) []tmdb.Season {
	by := map[int]*tmdb.Season{}
	var nums []int
	for _, e := range eps {
		s := by[e.Season]
		if s == nil {
			s = &tmdb.Season{SeasonNumber: e.Season, Source: "tvdb"}
			if e.Season == 0 {
				s.Name = "Specials"
			} else {
				s.Name = fmt.Sprintf("Season %d", e.Season)
			}
			by[e.Season] = s
			nums = append(nums, e.Season)
		}
		s.Episodes = append(s.Episodes, tmdb.Episode{SeasonNumber: e.Season, EpisodeNumber: e.Number, Name: e.Name,
			Overview: e.Overview, AirDate: e.Aired, Runtime: e.Runtime, StillPath: e.Image})
	}
	sort.Ints(nums)
	out := make([]tmdb.Season, 0, len(nums))
	for _, n := range nums {
		out = append(out, *by[n])
	}
	return out
}

func (o Orders) show(ctx context.Context, titleID int64) (ShowOrder, error) {
	s, err := o.Store.ShowForOrder(ctx, titleID)
	if err != nil {
		return s, err
	}
	if s.MediaType != "tv" || !s.Matched || s.TMDbID == 0 {
		return s, ErrNotAShow
	}
	return s, nil
}

// tvdbID is the show's TheTVDB series: from names or hint files, else from
// TMDb (and kept).
func (o Orders) tvdbID(ctx context.Context, s *ShowOrder) (int, error) {
	if s.TVDBID > 0 {
		return s.TVDBID, nil
	}
	show, err := o.TMDb.TV(ctx, s.TMDbID)
	if err != nil {
		return 0, err
	}
	if id := show.ExternalIDs.TVDBID; id > 0 {
		s.TVDBID = id
		if s.TitleID > 0 {
			if err := o.Store.SetTVDBID(ctx, s.TitleID, id); err != nil {
				return 0, err
			}
		}
	}
	return s.TVDBID, nil
}

// plural is "1 group" or "3 groups".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
