package match

import (
	"context"
	"fmt"

	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
)

// Filling in what earlier matching didn't keep (Library recommendations
// spec, 8 Dec): music videos' genres, albums' full release dates. It runs
// in the background after matching and at start, at MusicBrainz's pace
// (the shared client waits a second between requests).

// FillItem is a title to fill in: a music video's recording, or an album's
// release group.
type FillItem struct {
	TitleID int64
	MBID    string
}

// FillStore is what the filler needs from the database.
type FillStore interface {
	// MusicVideosToFill are matched music videos not filled in yet.
	MusicVideosToFill(ctx context.Context, limit int) ([]FillItem, error)
	// AlbumDatesToFill are matched albums with no release date, not filled in yet.
	AlbumDatesToFill(ctx context.Context, limit int) ([]FillItem, error)
	// SaveFilledGenres sets genres (unless locked; none leaves them) and
	// marks the title filled.
	SaveFilledGenres(ctx context.Context, titleID int64, genres []string) error
	// SaveFilledDate sets the release date ("" none; unless locked) and
	// marks the title filled.
	SaveFilledDate(ctx context.Context, titleID int64, date string) error
}

// FillSource is MusicBrainz.
type FillSource interface {
	Recording(ctx context.Context, id string, max int) (musicbrainz.RecordingInfo, error)
	ReleaseGroupGenres(ctx context.Context, id string, max int) ([]string, error)
	ArtistGenres(ctx context.Context, id string, max int) ([]string, error)
	ReleaseGroupDate(ctx context.Context, id string) (string, error)
}

// Filler fills titles in, a batch at a time.
type Filler struct {
	Store FillStore
	MB    FillSource
}

// FillResult counts what a run did.
type FillResult struct {
	Videos, Albums int
}

// Run fills in everything waiting, stopping at the first MusicBrainz error
// (what's left is tried on the next run).
func (f Filler) Run(ctx context.Context) (FillResult, error) {
	var res FillResult
	for {
		items, err := f.Store.MusicVideosToFill(ctx, 50)
		if err != nil || len(items) == 0 {
			if err != nil {
				return res, err
			}
			break
		}
		for _, it := range items {
			genres, err := f.videoGenres(ctx, it.MBID)
			if err != nil {
				return res, fmt.Errorf("music video %d: %w", it.TitleID, err)
			}
			if err := f.Store.SaveFilledGenres(ctx, it.TitleID, genres); err != nil {
				return res, err
			}
			res.Videos++
		}
	}
	for {
		items, err := f.Store.AlbumDatesToFill(ctx, 50)
		if err != nil || len(items) == 0 {
			return res, err
		}
		for _, it := range items {
			d, err := f.MB.ReleaseGroupDate(ctx, it.MBID)
			if err != nil {
				return res, fmt.Errorf("album %d: %w", it.TitleID, err)
			}
			if err := f.Store.SaveFilledDate(ctx, it.TitleID, FullDate(d)); err != nil {
				return res, err
			}
			res.Albums++
		}
	}
}

// videoGenres: the recording's own genres, else its album's, else its
// artist's; at most four.
func (f Filler) videoGenres(ctx context.Context, recordingID string) ([]string, error) {
	info, err := f.MB.Recording(ctx, recordingID, 4)
	if err != nil || len(info.Genres) > 0 {
		return info.Genres, err
	}
	if info.ReleaseGroupID != "" {
		g, err := f.MB.ReleaseGroupGenres(ctx, info.ReleaseGroupID, 4)
		if err != nil || len(g) > 0 {
			return g, err
		}
	}
	if info.ArtistID != "" {
		return f.MB.ArtistGenres(ctx, info.ArtistID, 4)
	}
	return nil, nil
}
