package match

import (
	"context"
	"errors"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
)

type fillStore struct {
	videos, albums []FillItem
	genres         map[int64][]string
	dates          map[int64]string
}

func (s *fillStore) MusicVideosToFill(context.Context, int) ([]FillItem, error) {
	out := s.videos
	s.videos = nil
	return out, nil
}
func (s *fillStore) AlbumDatesToFill(context.Context, int) ([]FillItem, error) {
	out := s.albums
	s.albums = nil
	return out, nil
}
func (s *fillStore) SaveFilledGenres(_ context.Context, id int64, g []string) error {
	s.genres[id] = g
	return nil
}
func (s *fillStore) SaveFilledDate(_ context.Context, id int64, d string) error {
	s.dates[id] = d
	return nil
}

type fillMB struct{ fail bool }

func (m fillMB) Recording(_ context.Context, id string, _ int) (musicbrainz.RecordingInfo, error) {
	if m.fail {
		return musicbrainz.RecordingInfo{}, errors.New("503")
	}
	switch id {
	case "own":
		return musicbrainz.RecordingInfo{Genres: []string{"Alternative Rock"}, ArtistID: "a", ReleaseGroupID: "rg"}, nil
	case "album":
		return musicbrainz.RecordingInfo{ArtistID: "a", ReleaseGroupID: "rg"}, nil
	case "artist":
		return musicbrainz.RecordingInfo{ArtistID: "a", ReleaseGroupID: "bare"}, nil
	}
	return musicbrainz.RecordingInfo{}, nil
}
func (fillMB) ReleaseGroupGenres(_ context.Context, id string, _ int) ([]string, error) {
	if id == "rg" {
		return []string{"Rock"}, nil
	}
	return nil, nil
}
func (fillMB) ArtistGenres(context.Context, string, int) ([]string, error) { return []string{"Pop"}, nil }
func (fillMB) ReleaseGroupDate(_ context.Context, id string) (string, error) {
	return map[string]string{"full": "1997-05-21", "year": "1997"}[id], nil
}

func TestFiller(t *testing.T) {
	st := &fillStore{
		videos: []FillItem{{1, "own"}, {2, "album"}, {3, "artist"}, {4, "nothing"}},
		albums: []FillItem{{10, "full"}, {11, "year"}},
		genres: map[int64][]string{}, dates: map[int64]string{},
	}
	res, err := Filler{Store: st, MB: fillMB{}}.Run(context.Background())
	if err != nil || res.Videos != 4 || res.Albums != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	want := map[int64]string{1: "Alternative Rock", 2: "Rock", 3: "Pop"}
	for id, g := range want {
		if len(st.genres[id]) != 1 || st.genres[id][0] != g {
			t.Errorf("video %d: %v", id, st.genres[id])
		}
	}
	if g, ok := st.genres[4]; !ok || len(g) != 0 {
		t.Errorf("video with nothing should be marked with no genres: %v %v", g, ok)
	}
	if st.dates[10] != "1997-05-21" || st.dates[11] != "" {
		t.Errorf("dates %v", st.dates)
	}
	// A MusicBrainz error stops the run; nothing is marked.
	st2 := &fillStore{videos: []FillItem{{1, "own"}}, genres: map[int64][]string{}, dates: map[int64]string{}}
	if _, err := (Filler{Store: st2, MB: fillMB{fail: true}}).Run(context.Background()); err == nil || len(st2.genres) != 0 {
		t.Errorf("error: %v %v", err, st2.genres)
	}
}

func TestFullDate(t *testing.T) {
	for in, want := range map[string]string{"1997-05-21": "1997-05-21", "1997-05-21T00:00:00Z": "1997-05-21", "1997-05": "", "1997": "", "": "", "May 1997": ""} {
		if got := FullDate(in); got != want {
			t.Errorf("FullDate(%q) = %q, want %q", in, got, want)
		}
	}
}
