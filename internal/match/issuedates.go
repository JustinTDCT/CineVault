package match

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/JustinTDCT/CineVault/internal/comicvine"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Comic issues' release dates from Comic Vine (LIB-06, 8 Dec), for issues
// whose files don't say: the day each went on sale, else the month on its
// cover. One request per 100 issues of a series, in the background.

// IssueDateSeries is a matched comic series to date.
type IssueDateSeries struct {
	TitleID  int64
	VolumeID int
}

// DatedIssue is an issue's date by its track number (scan.IssueTrack).
type DatedIssue struct {
	Track     int
	Date      time.Time
	Precision string // day or month
}

// IssueDateStore is what dating issues needs from the database.
type IssueDateStore interface {
	// ComicSeriesToDate are matched series not asked about for their
	// volume yet, or with an issue added since they were.
	ComicSeriesToDate(ctx context.Context, limit int) ([]IssueDateSeries, error)
	// SaveIssueDates dates the series' issues whose files give none, and
	// marks it asked about for this volume.
	SaveIssueDates(ctx context.Context, s IssueDateSeries, issues []DatedIssue) error
}

// IssueDateSource is Comic Vine.
type IssueDateSource interface {
	VolumeIssues(ctx context.Context, volumeID int) ([]comicvine.IssueDate, error)
}

// IssueDater dates comic issues from Comic Vine.
type IssueDater struct {
	Store IssueDateStore
	CV    IssueDateSource
}

// Run dates every series waiting, stopping at the first Comic Vine error
// (the rest wait for the next run); it returns how many series it did.
func (d IssueDater) Run(ctx context.Context) (int, error) {
	n := 0
	for {
		series, err := d.Store.ComicSeriesToDate(ctx, 20)
		if err != nil || len(series) == 0 {
			return n, err
		}
		for _, s := range series {
			raw, err := d.CV.VolumeIssues(ctx, s.VolumeID)
			if err != nil {
				return n, fmt.Errorf("comic series %d: %w", s.TitleID, err)
			}
			if err := d.Store.SaveIssueDates(ctx, s, DatedIssues(raw)); err != nil {
				return n, err
			}
			n++
		}
	}
}

// DatedIssues turns Comic Vine's issues into dates by track number: the
// on-sale day, else the cover's month. Issues with no number or date, or
// a number CineVault can't place ("1/2" aside), are left out.
func DatedIssues(raw []comicvine.IssueDate) []DatedIssue {
	var out []DatedIssue
	for _, r := range raw {
		num := strings.TrimSpace(r.Number)
		if num == "½" || num == "1/2" {
			num = "0.5"
		}
		n, err := strconv.ParseFloat(num, 64)
		if err != nil || n < 0 || n > 9999 {
			continue
		}
		if t, err := time.Parse("2006-01-02", r.StoreDate); err == nil && t.Year() > 1800 {
			out = append(out, DatedIssue{Track: scan.IssueTrack(n), Date: t, Precision: "day"})
			continue
		}
		if t, err := time.Parse("2006-01-02", r.CoverDate); err == nil && t.Year() > 1800 {
			out = append(out, DatedIssue{Track: scan.IssueTrack(n), Date: time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC), Precision: "month"})
		}
	}
	return out
}
