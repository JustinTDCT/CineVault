package match

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/tmdb"
	"github.com/JustinTDCT/CineVault/internal/tvdb"
)

type fakeOrderStore struct {
	show  ShowOrder
	order string
	tvdb  int
	saved []tmdb.Season
}

func (f *fakeOrderStore) ShowForOrder(context.Context, int64) (ShowOrder, error) { return f.show, nil }
func (f *fakeOrderStore) SetTVDBID(_ context.Context, _ int64, id int) error     { f.tvdb = id; return nil }
func (f *fakeOrderStore) SetEpisodeOrder(_ context.Context, _ int64, o string) error {
	f.order, f.saved = o, nil
	return nil
}
func (f *fakeOrderStore) SaveSeason(_ context.Context, _ int64, s tmdb.Season) error {
	f.saved = append(f.saved, s)
	return nil
}

type fakeOrderTMDb struct{}

func (fakeOrderTMDb) TV(context.Context, int) (tmdb.Show, error) {
	s := tmdb.Show{ID: 1437, Seasons: []tmdb.SeasonSummary{{SeasonNumber: 1}}}
	s.ExternalIDs.TVDBID = 78874
	return s, nil
}
func (fakeOrderTMDb) Season(_ context.Context, _, n int) (tmdb.Season, error) {
	return tmdb.Season{SeasonNumber: n, Episodes: []tmdb.Episode{{EpisodeNumber: 1, Name: "Serenity"}, {EpisodeNumber: 2}}}, nil
}
func (fakeOrderTMDb) EpisodeGroups(context.Context, int) ([]tmdb.EpisodeGroupSummary, error) {
	return []tmdb.EpisodeGroupSummary{{ID: "g1", Name: "DVD Order", Type: 3, EpisodeCount: 14, GroupCount: 1}}, nil
}
func (fakeOrderTMDb) EpisodeGroupDetails(_ context.Context, id string) (tmdb.EpisodeGroup, error) {
	g := tmdb.EpisodeGroup{ID: id}
	g.Groups = append(g.Groups, struct {
		Name     string `json:"name"`
		Order    int    `json:"order"`
		Episodes []struct {
			tmdb.Episode
			Order int `json:"order"`
		} `json:"episodes"`
	}{Name: "Volume 1", Order: 1})
	g.Groups[0].Episodes = append(g.Groups[0].Episodes, struct {
		tmdb.Episode
		Order int `json:"order"`
	}{Episode: tmdb.Episode{ID: 5, SeasonNumber: 1, EpisodeNumber: 11, Name: "Serenity"}, Order: 0})
	return g, nil
}

type fakeOrderTVDB struct{}

func (fakeOrderTVDB) SeasonTypes(context.Context, int) ([]string, error) {
	return []string{"official", "dvd", "absolute"}, nil
}
func (fakeOrderTVDB) Episodes(_ context.Context, _ int, t string) ([]tvdb.Episode, error) {
	if t != "dvd" {
		return nil, tvdb.ErrNotFound
	}
	return []tvdb.Episode{{Season: 1, Number: 2, Name: "The Train Job"}, {Season: 1, Number: 1, Name: "Serenity", Image: "https://artworks.thetvdb.com/a.jpg"}, {Season: 0, Number: 1, Name: "Special"}}, nil
}

func TestEpisodeOrders(t *testing.T) {
	store := &fakeOrderStore{show: ShowOrder{TitleID: 9, MediaType: "tv", Matched: true, TMDbID: 1437}}
	o := Orders{Store: store, TMDb: fakeOrderTMDb{}, TVDB: fakeOrderTVDB{}}
	current, orders, err := o.List(context.Background(), 9)
	if err != nil || current != OrderTMDb {
		t.Fatalf("list %v %v", current, err)
	}
	var ids []string
	for _, x := range orders {
		ids = append(ids, x.ID)
	}
	if strings.Join(ids, ",") != "tmdb,tmdb-group:g1,tvdb:official,tvdb:dvd,tvdb:absolute" || store.tvdb != 78874 {
		t.Errorf("orders %v tvdb %d", ids, store.tvdb)
	}
	if orders[1].Name != "DVD Order" || orders[3].Name != "DVD order" || orders[3].Source != "TheTVDB" {
		t.Errorf("names %+v", orders)
	}

	// A TMDb group: its groups become seasons, places become numbers.
	n, err := o.Set(context.Background(), 9, "tmdb-group:g1")
	if err != nil || n != 1 || store.order != "tmdb-group:g1" || store.saved[0].SeasonNumber != 1 || store.saved[0].Episodes[0].EpisodeNumber != 1 {
		t.Fatalf("group: %d %v %+v", n, err, store)
	}
	// TheTVDB's DVD order, by season, with its own images.
	store.show.TVDBID = 78874
	n, err = o.Set(context.Background(), 9, "tvdb:dvd")
	if err != nil || n != 3 || len(store.saved) != 2 || store.saved[0].SeasonNumber != 0 || store.saved[1].Source != "tvdb" ||
		store.saved[1].Episodes[1].StillPath != "https://artworks.thetvdb.com/a.jpg" {
		t.Fatalf("tvdb: %d %v %+v", n, err, store.saved)
	}
	// Back to TMDb's aired order: stored as none.
	if _, err := o.Set(context.Background(), 9, "tmdb"); err != nil || store.order != "" || len(store.saved) != 1 {
		t.Errorf("aired: %v %+v", err, store)
	}
	// An order the show doesn't have is refused, and nothing changes.
	store.order = "kept"
	if _, err := o.Set(context.Background(), 9, "tvdb:regional"); err == nil || store.order != "kept" {
		t.Errorf("unknown order: %v %q", err, store.order)
	}
	// Without a TVDB key only TMDb's orders are offered.
	if _, orders, _ := (Orders{Store: store, TMDb: fakeOrderTMDb{}}).List(context.Background(), 9); len(orders) != 2 {
		t.Errorf("no tvdb: %+v", orders)
	}
	// Movies and unmatched shows have no orders.
	store.show.MediaType = "movie"
	if _, _, err := o.List(context.Background(), 9); !errors.Is(err, ErrNotAShow) {
		t.Errorf("movie: %v", err)
	}
}
