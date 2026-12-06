package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// The title menu's per-person actions (task 3): Mark as watched or
// unwatched, Add to (or Remove from) watchlist, Remove from Continue, and
// play history. Each is the signed-in person's own; any profile may use
// them on titles it can see (the gate answers 404 for the rest).

// WatchingStore keeps each person's marks; nil turns these calls off.
type WatchingStore interface {
	// SetWatched marks a title, or some of a show's episodes (none: all),
	// watched or unwatched.
	SetWatched(ctx context.Context, titleID int64, episodes []int64, watched bool) error
	SetOnWatchlist(ctx context.Context, titleID int64, on bool) error
	RemoveFromContinue(ctx context.Context, titleID int64) error
	WatchlistTitles(ctx context.Context, limit int, f catalog.TitleFilter) ([]catalog.Title, error)
	Plays(ctx context.Context, q catalog.PlayQuery, f catalog.TitleFilter) ([]catalog.Play, error)
}

// WatchlistLength is the most titles the watchlist page shows.
const WatchlistLength = 500

func (s *Server) watchingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/titles/{id}/watched", s.putWatched)
	mux.HandleFunc("PUT /api/titles/{id}/watchlist", s.putWatchlist)
	mux.HandleFunc("DELETE /api/titles/{id}/continue", s.removeFromContinue)
	mux.HandleFunc("GET /api/titles/{id}/plays", s.titlePlays)
	mux.HandleFunc("GET /api/me/plays", s.myPlays)
	mux.HandleFunc("GET /api/me/watchlist", s.myWatchlist)
}

// watchingUnavailable answers when there's no store.
func (s *Server) watchingUnavailable(w http.ResponseWriter) bool {
	if s.opt.Watching == nil {
		writeError(w, http.StatusServiceUnavailable, "Watched marks and the watchlist aren't available.")
		return true
	}
	return false
}

// isAdmin reports whether the request's person sees everyone's history:
// an admin or the owner (everyone, with accounts off).
func isAdmin(r *http.Request) bool {
	wh := requestWho(r)
	if wh == nil || wh.profile == nil {
		return true
	}
	return wh.profile.IsAdmin || wh.profile.Kind == catalog.UserOwner
}

// putWatched is PUT /api/titles/{id}/watched: {"watched": true} for the
// whole title, or with "episode_ids" for some of a show's episodes.
func (s *Server) putWatched(w http.ResponseWriter, r *http.Request) {
	if s.watchingUnavailable(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Watched    *bool   `json:"watched"`
		EpisodeIDs []int64 `json:"episode_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil || body.Watched == nil || len(body.EpisodeIDs) > 5000 {
		writeError(w, http.StatusBadRequest, `Send {"watched": true} (and "episode_ids" for some of a show's episodes).`)
		return
	}
	s.answerMark(w, r, id, s.opt.Watching.SetWatched(r.Context(), id, body.EpisodeIDs, *body.Watched), "mark watched")
}

// putWatchlist is PUT /api/titles/{id}/watchlist: {"on": true} to add, false
// to take it off.
func (s *Server) putWatchlist(w http.ResponseWriter, r *http.Request) {
	if s.watchingUnavailable(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || body.On == nil {
		writeError(w, http.StatusBadRequest, `Send {"on": true} or {"on": false}.`)
		return
	}
	s.answerMark(w, r, id, s.opt.Watching.SetOnWatchlist(r.Context(), id, *body.On), "change the watchlist")
}

// removeFromContinue is DELETE /api/titles/{id}/continue. The place is
// kept; playing the title again puts it back.
func (s *Server) removeFromContinue(w http.ResponseWriter, r *http.Request) {
	if s.watchingUnavailable(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.answerMark(w, r, id, s.opt.Watching.RemoveFromContinue(r.Context(), id), "remove from Continue")
}

// answerMark answers a change with the title as it is now.
func (s *Server) answerMark(w http.ResponseWriter, r *http.Request, id int64, err error, what string) {
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such title")
		return
	} else if err != nil {
		s.internalError(w, what, err)
		return
	}
	s.getTitle(w, r)
}

// PlaysPage is a page of play history; Next is the "before" for the next
// page, empty at the end.
type PlaysPage struct {
	Plays    []catalog.Play `json:"plays"`
	Everyone bool           `json:"everyone"`
	Next     string         `json:"next,omitempty"`
}

// titlePlays is GET /api/titles/{id}/plays: a title's play history,
// everyone's for an admin, else the person's own.
func (s *Server) titlePlays(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.plays(w, r, catalog.PlayQuery{TitleID: id, Everyone: isAdmin(r)})
}

// myPlays is GET /api/me/plays: the History page. ?everyone=1 shows
// everyone's to an admin; ?before= (RFC 3339) pages back.
func (s *Server) myPlays(w http.ResponseWriter, r *http.Request) {
	s.plays(w, r, catalog.PlayQuery{Everyone: r.URL.Query().Get("everyone") == "1" && isAdmin(r)})
}

func (s *Server) plays(w http.ResponseWriter, r *http.Request, q catalog.PlayQuery) {
	if s.watchingUnavailable(w) {
		return
	}
	qs := r.URL.Query()
	if b := qs.Get("before"); b != "" {
		t, err := time.Parse(time.RFC3339Nano, b)
		if err != nil {
			writeError(w, http.StatusBadRequest, "before must be a time (RFC 3339)")
			return
		}
		q.Before = t
	}
	q.Limit = 50
	if n, err := strconv.Atoi(qs.Get("limit")); err == nil && n > 0 && n <= 200 {
		q.Limit = n
	}
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		s.internalError(w, "read access", err)
		return
	}
	ps, err := s.opt.Watching.Plays(r.Context(), q, f)
	if err != nil {
		s.internalError(w, "load play history", err)
		return
	}
	page := PlaysPage{Plays: ps, Everyone: q.Everyone}
	if len(ps) == q.Limit {
		page.Next = ps[len(ps)-1].LastAt.Format(time.RFC3339Nano)
	}
	writeJSON(w, http.StatusOK, page)
}

// myWatchlist is GET /api/me/watchlist: the person's whole watchlist.
func (s *Server) myWatchlist(w http.ResponseWriter, r *http.Request) {
	if s.watchingUnavailable(w) {
		return
	}
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		s.internalError(w, "read access", err)
		return
	}
	ts, err := s.opt.Watching.WatchlistTitles(r.Context(), WatchlistLength, f)
	if err != nil {
		s.internalError(w, "load the watchlist", err)
		return
	}
	ts = visibleTitles(requestViewer(r), ts)
	if s.opt.Cache == nil || !s.opt.Cache.Subscribed() {
		for i := range ts {
			ts[i].Credits, ts[i].CacheExtra = nil, nil
		}
	}
	s.listTitles(r, ts)
	writeJSON(w, http.StatusOK, map[string]any{"titles": ts})
}
