package artwork

import (
	"context"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
	"github.com/JustinTDCT/CineVault/internal/openlibrary"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

type fakes struct{ asked []string }

func (f *fakes) Images(_ context.Context, kind string, id int) (tmdb.Images, error) {
	f.asked = append(f.asked, kind)
	return tmdb.Images{
		Posters:   []tmdb.Image{{FilePath: "/a.jpg", Width: 2000, Height: 3000}, {FilePath: "/fr.jpg", Language: "fr"}, {}},
		Backdrops: []tmdb.Image{{FilePath: "/b.jpg", Width: 3840, Height: 2160}},
	}, nil
}
func (f *fakes) ReleaseGroupImages(context.Context, string) ([]musicbrainz.CoverImage, error) {
	return []musicbrainz.CoverImage{{URL: "https://ca/back.jpg", ThumbURL: "https://ca/back-250.jpg", Types: []string{"Back"}},
		{URL: "https://ca/front.jpg", ThumbURL: "https://ca/front-250.jpg", Front: true, Types: []string{"Front"}}}, nil
}
func (f *fakes) WorkDetails(context.Context, string) (openlibrary.Details, error) {
	return openlibrary.Details{Covers: []int{8231856, 12}}, nil
}

func TestOptions(t *testing.T) {
	f := &fakes{}
	fd := Finder{TMDb: f, CoverArt: f, OpenLibrary: f}
	ctx := context.Background()

	ps, err := fd.Options(ctx, catalog.Title{MediaType: "movie", TMDbID: 181812}, Poster)
	if err != nil || len(ps) != 2 || ps[0].URL != tmdb.ImageBaseURL+"w780/a.jpg" || ps[0].ThumbURL != tmdb.ImageBaseURL+"w342/a.jpg" ||
		ps[0].Width != 2000 || ps[1].Label != "fr" || ps[0].Source != "TMDb" {
		t.Errorf("movie posters: %+v %v", ps, err)
	}
	bs, _ := fd.Options(ctx, catalog.Title{MediaType: "tv", TMDbID: 1}, Background)
	if len(bs) != 1 || bs[0].URL != tmdb.ImageBaseURL+"w1280/b.jpg" || f.asked[1] != "tv" {
		t.Errorf("show backgrounds: %+v", bs)
	}
	if none, _ := fd.Options(ctx, catalog.Title{MediaType: "movie"}, Poster); len(none) != 0 {
		t.Errorf("unmatched movie: %+v", none)
	}
	as, _ := fd.Options(ctx, catalog.Title{MediaType: "music", MBReleaseGroupID: "x"}, Poster)
	if len(as) != 2 || as[0].URL != "https://ca/front.jpg" || as[1].Label != "Back" {
		t.Errorf("album covers: %+v", as)
	}
	if none, _ := fd.Options(ctx, catalog.Title{MediaType: "music", MBReleaseGroupID: "x"}, Background); len(none) != 0 {
		t.Errorf("album backgrounds: %+v", none)
	}
	bk, _ := fd.Options(ctx, catalog.Title{MediaType: "book", OLWorkID: "OL1W"}, Poster)
	if len(bk) != 2 || bk[0].URL != "https://covers.openlibrary.org/b/id/8231856-L.jpg" || bk[0].ThumbURL != "https://covers.openlibrary.org/b/id/8231856-M.jpg" {
		t.Errorf("book covers: %+v", bk)
	}
	if _, err := fd.Options(ctx, catalog.Title{MediaType: "movie"}, "logo"); err == nil {
		t.Error("logo accepted")
	}
	if none, err := (Finder{}).Options(ctx, catalog.Title{MediaType: "movie", TMDbID: 1}, Poster); err != nil || len(none) != 0 {
		t.Errorf("no TMDb: %+v %v", none, err)
	}
}
