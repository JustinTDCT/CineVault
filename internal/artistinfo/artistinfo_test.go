package artistinfo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
)

type fakeMB struct {
	search []musicbrainz.Artist
	byID   map[string]musicbrainz.Artist
	asked  []string
}

func (f *fakeMB) SearchArtist(_ context.Context, name string) ([]musicbrainz.Artist, error) {
	f.asked = append(f.asked, "search:"+name)
	return f.search, nil
}
func (f *fakeMB) ArtistByID(_ context.Context, id string) (musicbrainz.Artist, bool, error) {
	f.asked = append(f.asked, "id:"+id)
	a, ok := f.byID[id]
	return a, ok, nil
}

func TestFind(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("Wikimedia wants a User-Agent")
		}
		switch r.URL.Path {
		case "/wd/wiki/Special:EntityData/Q123.json":
			io.WriteString(w, `{"entities":{"Q123":{"claims":{"P18":[{"mainsnak":{"datavalue":{"value":"Sarah McLachlan 2010.jpg"}}}]},
				"sitelinks":{"enwiki":{"title":"Sarah McLachlan"}}}}}`)
		case "/wd/wiki/Special:EntityData/Q9.json":
			io.WriteString(w, `{"entities":{"Q9":{"claims":{},"sitelinks":{"enwiki":{"title":"Nobody"}}}}}`)
		case "/wp/api/rest_v1/page/summary/Sarah_McLachlan":
			io.WriteString(w, `{"type":"standard","extract":"Sarah Ann McLachlan is a Canadian singer-songwriter.","content_urls":{"desktop":{"page":"https://en.wikipedia.org/wiki/Sarah_McLachlan"}},"originalimage":{"source":"https://upload.wikimedia.org/x.jpg"}}`)
		case "/wp/api/rest_v1/page/summary/Nobody":
			io.WriteString(w, `{"type":"standard","extract":"A band.","content_urls":{"desktop":{"page":"https://en.wikipedia.org/wiki/Nobody"}},"originalimage":{"source":"https://upload.wikimedia.org/n.jpg"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	mb := &fakeMB{
		search: []musicbrainz.Artist{{ID: "other", Name: "Sarah McLachlan Tribute", Score: 95}, {ID: "sm", Name: "Sarah McLachlan", Score: 100}},
		byID:   map[string]musicbrainz.Artist{"sm": {ID: "sm", Name: "Sarah McLachlan", Wikidata: "Q123"}, "nb": {ID: "nb", Wikidata: "Q9"}, "bare": {ID: "bare"}},
	}
	f := &Finder{MB: mb, WikidataURL: srv.URL + "/wd", WikipediaURL: srv.URL + "/wp"}
	ctx := context.Background()
	info, err := f.Find(ctx, "sarah mclachlan", "")
	if err != nil {
		t.Fatal(err)
	}
	if info.MBID != "sm" || info.PhotoFrom != "commons" || !strings.HasSuffix(info.PhotoURL, "Special:FilePath/Sarah_McLachlan_2010.jpg?width=800") ||
		!strings.HasPrefix(info.Bio, "Sarah Ann") || info.BioURL != "https://en.wikipedia.org/wiki/Sarah_McLachlan" {
		t.Errorf("info %+v", info)
	}
	// No Wikidata image: Wikipedia's picture.
	info, _ = f.Find(ctx, "Nobody", "nb")
	if info.PhotoFrom != "wikipedia" || info.PhotoURL != "https://upload.wikimedia.org/n.jpg" || mb.asked[len(mb.asked)-1] != "id:nb" {
		t.Errorf("by id %+v %v", info, mb.asked)
	}
	// No Wikidata link: just the ID.
	if info, err := f.Find(ctx, "Bare", "bare"); err != nil || info.MBID != "bare" || info.Bio != "" {
		t.Errorf("bare %+v %v", info, err)
	}
	mb.search = nil
	if _, err := f.Find(ctx, "Unknown Band", ""); !errors.Is(err, ErrUnknown) {
		t.Errorf("unknown: %v", err)
	}
}
