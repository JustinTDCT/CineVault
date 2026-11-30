// Package collections makes collections from TMDb's: every TMDb collection
// a movie on the server belongs to becomes a collection, with the films
// TMDb lists that no library has as placeholders
// (docs/specs/collections-and-viewing-orders.md §10).
package collections

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// Store is what the job needs from the database.
type Store interface {
	AutoCollectionsDue(ctx context.Context) ([]catalog.AutoCollection, error)
	SaveAutoCollection(ctx context.Context, a catalog.AutoCollection, overview, poster, backdrop string, parts []catalog.CollectionPart) error
}

// Fetcher reads a TMDb collection (*tmdb.Client).
type Fetcher interface {
	Collection(ctx context.Context, id int) (tmdb.Collection, error)
}

// RefetchAfter is how long TMDb's list of a collection's films is kept
// before it's read again.
const RefetchAfter = 30 * 24 * time.Hour

// Auto keeps collections made from TMDb's up to date.
type Auto struct {
	Store Store
	// TMDb lists each collection's films; nil: collections get only the
	// server's own movies.
	TMDb Fetcher
	// Enabled is the server's "Make collections from TMDb" setting.
	Enabled func(ctx context.Context) bool
	Log     *slog.Logger
	// Every is how often it runs on its own (default an hour).
	Every time.Duration

	mu   sync.Mutex
	kick chan struct{}
}

// Kick asks for a run soon, as after a match.
func (a *Auto) Kick() {
	a.mu.Lock()
	if a.kick == nil {
		a.kick = make(chan struct{}, 1)
	}
	k := a.kick
	a.mu.Unlock()
	select {
	case k <- struct{}{}:
	default:
	}
}

// Run runs at start, then every hour and when kicked, until ctx ends.
func (a *Auto) Run(ctx context.Context) {
	a.Kick()
	every := a.Every
	if every <= 0 {
		every = time.Hour
	}
	t := time.NewTicker(every)
	defer t.Stop()
	a.mu.Lock()
	k := a.kick
	a.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-k:
		}
		if n, err := a.RunOnce(ctx, time.Now()); err != nil && ctx.Err() == nil {
			a.logger().Warn("collections from TMDb", "error", err)
		} else if n > 0 {
			a.logger().Info("collections from TMDb", "updated", n)
		}
	}
}

// RunOnce makes or updates every collection due, and returns how many.
func (a *Auto) RunOnce(ctx context.Context, now time.Time) (int, error) {
	if a.Enabled != nil && !a.Enabled(ctx) {
		return 0, nil
	}
	due, err := a.Store.AutoCollectionsDue(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range due {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		var parts []catalog.CollectionPart
		var overview, poster, backdrop string
		if a.TMDb != nil && (c.Fetched.IsZero() || now.Sub(c.Fetched) > RefetchAfter) {
			got, err := a.TMDb.Collection(ctx, c.TMDbID)
			if err != nil {
				// The server's own movies still make the collection.
				a.logger().Warn("TMDb collection", "id", c.TMDbID, "error", err)
			} else {
				if got.Name != "" {
					c.Name = got.Name
				}
				overview, poster, backdrop = got.Overview, image("w500", got.PosterPath), image("w1280", got.BackdropPath)
				parts = Parts(got)
			}
		}
		if err := a.Store.SaveAutoCollection(ctx, c, overview, poster, backdrop, parts); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Parts are a TMDb collection's films (not other kinds).
func Parts(c tmdb.Collection) []catalog.CollectionPart {
	out := make([]catalog.CollectionPart, 0, len(c.Parts))
	for _, p := range c.Parts {
		if p.ID == 0 || strings.TrimSpace(p.Title) == "" || (p.MediaType != "" && p.MediaType != "movie") {
			continue
		}
		date := p.ReleaseDate
		if len(date) != 10 {
			date = ""
		}
		out = append(out, catalog.CollectionPart{TMDbID: p.ID, Name: p.Title, ReleaseDate: date,
			PosterURL: image("w500", p.PosterPath), Overview: p.Overview})
	}
	return out
}

func image(size, path string) string {
	if path == "" {
		return ""
	}
	return tmdb.ImageBaseURL + size + path
}

func (a *Auto) logger() *slog.Logger {
	if a.Log != nil {
		return a.Log
	}
	return slog.Default()
}
