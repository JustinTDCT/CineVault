// Package artwork lists the posters and backgrounds a title's sources have,
// for a person to choose from in the Edit dialog, as Plex does.
package artwork

import (
	"context"
	"fmt"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
	"github.com/JustinTDCT/CineVault/internal/openlibrary"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// Kinds of art.
const (
	Poster     = "poster"
	Background = "background"
)

// Option is an image to choose: URL is what's stored and shown, ThumbURL a
// smaller copy for the grid.
type Option struct {
	URL      string `json:"url"`
	ThumbURL string `json:"thumb_url"`
	Source   string `json:"source"`
	Label    string `json:"label,omitempty"` // "Back", "Booklet", a language
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

// MaxOptions is the most choices listed for one kind.
const MaxOptions = 40

// Finder asks each source for images. A source left nil isn't set up.
type Finder struct {
	TMDb interface {
		Images(ctx context.Context, kind string, id int) (tmdb.Images, error)
	}
	CoverArt interface {
		ReleaseGroupImages(ctx context.Context, releaseGroupID string) ([]musicbrainz.CoverImage, error)
	}
	OpenLibrary interface {
		WorkDetails(ctx context.Context, id string) (openlibrary.Details, error)
	}
}

// Options lists what the title's matched source has for kind, best first.
// A title that isn't matched, or whose source has no images, has none.
func (f Finder) Options(ctx context.Context, t catalog.Title, kind string) ([]Option, error) {
	if kind != Poster && kind != Background {
		return nil, fmt.Errorf("art kind must be %q or %q", Poster, Background)
	}
	out := []Option{}
	switch {
	case (t.MediaType == "movie" || t.MediaType == "tv") && t.TMDbID > 0 && f.TMDb != nil:
		imgs, err := f.TMDb.Images(ctx, t.MediaType, t.TMDbID)
		if err != nil {
			return nil, err
		}
		list, size, thumb := imgs.Posters, "w780", "w342"
		if kind == Background {
			list, size, thumb = imgs.Backdrops, "w1280", "w300"
		}
		for _, im := range list {
			if im.FilePath == "" {
				continue
			}
			label := ""
			if im.Language != "" && im.Language != "en" {
				label = im.Language
			}
			out = append(out, Option{URL: tmdb.ImageBaseURL + size + im.FilePath, ThumbURL: tmdb.ImageBaseURL + thumb + im.FilePath,
				Source: "TMDb", Label: label, Width: im.Width, Height: im.Height})
		}
	case t.MediaType == "music" && kind == Poster && t.MBReleaseGroupID != "" && f.CoverArt != nil:
		imgs, err := f.CoverArt.ReleaseGroupImages(ctx, t.MBReleaseGroupID)
		if err != nil {
			return nil, err
		}
		// The front cover first, then the rest as the archive lists them.
		for _, front := range []bool{true, false} {
			for _, im := range imgs {
				if im.Front != front {
					continue
				}
				label := ""
				if len(im.Types) > 0 && im.Types[0] != "Front" {
					label = im.Types[0]
				}
				out = append(out, Option{URL: im.URL, ThumbURL: im.ThumbURL, Source: "Cover Art Archive", Label: label})
			}
		}
	case (t.MediaType == "book" || t.MediaType == "audiobook") && kind == Poster && t.OLWorkID != "" && f.OpenLibrary != nil:
		d, err := f.OpenLibrary.WorkDetails(ctx, t.OLWorkID)
		if err != nil {
			return nil, err
		}
		for _, id := range d.Covers {
			large, medium := openlibrary.CoverURLs(id)
			out = append(out, Option{URL: large, ThumbURL: medium, Source: "Open Library"})
		}
	}
	if len(out) > MaxOptions {
		out = out[:MaxOptions]
	}
	return out, nil
}
