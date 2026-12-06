package server

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// HomeStore reads what Home's rows show, each row only as long as it's shown.
type HomeStore interface {
	ContinueTitles(ctx context.Context, limit int, f catalog.TitleFilter) ([]catalog.Title, error)
	RecentTitles(ctx context.Context, limit int, f catalog.TitleFilter) ([]catalog.Title, error)
	SpotlightTitles(ctx context.Context, now time.Time, count int, f catalog.TitleFilter) ([]catalog.Title, error)
	LibraryCounts(ctx context.Context, f catalog.TitleFilter) (map[int64]catalog.LibraryCount, error)
}

// HomeSettings keeps the Home layouts: the server's default (Get, Set) and
// each person's own (GetFor, SetFor; nil means "use the default").
type HomeSettings struct {
	Get    func(ctx context.Context) (catalog.HomeLayout, error)
	Set    func(ctx context.Context, l catalog.HomeLayout) error
	GetFor func(ctx context.Context, userID int64) (*catalog.HomeLayout, error)
	SetFor func(ctx context.Context, userID int64, l *catalog.HomeLayout) error
}

// HomeRowView is one row of Home as sent: its titles, and for a library's
// row the library and its size.
type HomeRowView struct {
	ID        string          `json:"id"`
	Titles    []catalog.Title `json:"titles,omitempty"`
	LibraryID int64           `json:"library_id,omitempty"`
	Total     int             `json:"total,omitempty"`
}

// HomePage is GET /api/home: the rows that are on, in order.
type HomePage struct {
	Rows []HomeRowView `json:"rows"`
	// Counts are each library's sizes, for the library tiles.
	Counts map[int64]catalog.LibraryCount `json:"counts"`
}

// HomeLayoutView is GET /api/settings/home: every row, on or off, with a
// name to show.
type HomeLayoutView struct {
	Rows []HomeLayoutRow `json:"rows"`
	// Own is true (GET /api/me/home) when the person has their own layout
	// rather than the server's default.
	Own bool `json:"own"`
}

type HomeLayoutRow struct {
	catalog.HomeRow
	Label string `json:"label"`
}

// homeLayout is the server's default layout, over every library.
func (s *Server) homeLayout(ctx context.Context) (catalog.HomeLayout, []catalog.Library, error) {
	libs, err := s.opt.Libraries.Libraries(ctx)
	if err != nil {
		return catalog.HomeLayout{}, nil, err
	}
	var saved catalog.HomeLayout
	if s.opt.HomeLayout != nil {
		if saved, err = s.opt.HomeLayout.Get(ctx); err != nil {
			return catalog.HomeLayout{}, nil, err
		}
	}
	return catalog.ResolveHomeLayout(saved, libs), libs, nil
}

// myHomeLayout is the request's person's layout (their own, else the
// default) over the libraries they can see; own reports which it is.
func (s *Server) myHomeLayout(r *http.Request) (layout catalog.HomeLayout, libs []catalog.Library, own bool, err error) {
	ctx := r.Context()
	all, err := s.opt.Libraries.Libraries(ctx)
	if err != nil {
		return layout, nil, false, err
	}
	viewer := requestViewer(r)
	libs = []catalog.Library{}
	for _, l := range all {
		if viewer.Level(l.ID) != catalog.AccessNone {
			libs = append(libs, l)
		}
	}
	var saved catalog.HomeLayout
	if s.opt.HomeLayout != nil {
		var mine *catalog.HomeLayout
		if who := catalog.Person(ctx); who != nil && s.opt.HomeLayout.GetFor != nil {
			if mine, err = s.opt.HomeLayout.GetFor(ctx, *who); err != nil {
				return layout, nil, false, err
			}
		}
		if mine != nil {
			saved, own = *mine, true
		} else if saved, err = s.opt.HomeLayout.Get(ctx); err != nil {
			return layout, nil, false, err
		}
	}
	return catalog.ResolveHomeLayout(saved, libs), libs, own, nil
}

func (s *Server) getHome(w http.ResponseWriter, r *http.Request) {
	if s.opt.Home == nil {
		writeError(w, http.StatusServiceUnavailable, "Home isn't available")
		return
	}
	ctx := r.Context()
	layout, libs, _, err := s.myHomeLayout(r)
	if err != nil {
		s.internalError(w, "home layout", err)
		return
	}
	byID := map[int64]catalog.Library{}
	for _, l := range libs {
		byID[l.ID] = l
	}
	access, err := s.titleFilter(ctx, r)
	if err != nil {
		s.internalError(w, "read access", err)
		return
	}
	viewer := requestViewer(r)
	counts, err := s.opt.Home.LibraryCounts(ctx, access)
	if err != nil {
		s.internalError(w, "count library titles", err)
		return
	}
	subscribed := s.opt.Cache != nil && s.opt.Cache.Subscribed()
	page := HomePage{Rows: []HomeRowView{}, Counts: counts}
	for _, row := range layout.Rows {
		if !row.On {
			continue
		}
		v := HomeRowView{ID: row.ID}
		var err error
		switch row.ID {
		case catalog.HomeSpotlight:
			v.Titles, err = s.opt.Home.SpotlightTitles(ctx, time.Now(), catalog.SpotlightCount, access)
		case catalog.HomeContinue:
			v.Titles, err = s.opt.Home.ContinueTitles(ctx, catalog.HomeRowLength, access)
		case catalog.HomeRecent:
			v.Titles, err = s.opt.Home.RecentTitles(ctx, catalog.HomeRowLength, access)
		case catalog.HomeWatchlist:
			if s.opt.Watching == nil {
				continue
			}
			v.Titles, err = s.opt.Watching.WatchlistTitles(ctx, catalog.HomeRowLength, access)
		case catalog.HomeLibraries:
		default:
			id, _ := catalog.LibraryRowLibrary(row.ID)
			lib := byID[id]
			n := catalog.HomeRowLength
			if lib.MediaType == "musicvideo" {
				n = 4
			}
			v.LibraryID, v.Total = id, counts[id].Titles
			// A library with Show on Home off keeps its row off Home too.
			if v.Total == 0 || viewer.Level(id) == catalog.AccessNone || !lib.OnHome {
				continue
			}
			v.Titles, _, err = s.opt.Libraries.BrowseTitles(ctx, id, catalog.BrowseQuery{
				Limit: n, ByArtist: catalog.GroupedByArtist(lib.MediaType), Region: s.ratingRegion(), Subscribed: subscribed, Access: access})
		}
		if err != nil {
			s.internalError(w, "home row "+row.ID, err)
			return
		}
		if !subscribed {
			for i := range v.Titles {
				v.Titles[i].Credits, v.Titles[i].CacheExtra = nil, nil
			}
		}
		s.listTitles(r, v.Titles)
		page.Rows = append(page.Rows, v)
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) layoutView(layout catalog.HomeLayout, libs []catalog.Library) HomeLayoutView {
	names := map[string]string{
		catalog.HomeSpotlight: "Spotlight", catalog.HomeContinue: "Continue",
		catalog.HomeRecent: "Recently added", catalog.HomeWatchlist: "Watchlist", catalog.HomeLibraries: "Your libraries (a tile each)",
	}
	for _, l := range libs {
		names[catalog.LibraryRowID(l.ID)] = l.Name
		if !l.OnHome {
			names[catalog.LibraryRowID(l.ID)] += " (hidden: Show on Home is off in its settings)"
		}
	}
	out := HomeLayoutView{Rows: []HomeLayoutRow{}}
	for _, r := range layout.Rows {
		out.Rows = append(out.Rows, HomeLayoutRow{HomeRow: r, Label: names[r.ID]})
	}
	return out
}

func (s *Server) getHomeLayout(w http.ResponseWriter, r *http.Request) {
	layout, libs, err := s.homeLayout(r.Context())
	if err != nil {
		s.internalError(w, "home layout", err)
		return
	}
	writeJSON(w, http.StatusOK, s.layoutView(layout, libs))
}

func (s *Server) putHomeLayout(w http.ResponseWriter, r *http.Request) {
	if s.opt.HomeLayout == nil {
		writeError(w, http.StatusServiceUnavailable, "Home settings can't be saved")
		return
	}
	var l catalog.HomeLayout
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&l); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"rows": [{"id": "continue", "on": true}, …]}`)
		return
	}
	libs, err := s.opt.Libraries.Libraries(r.Context())
	if err != nil {
		s.internalError(w, "list libraries", err)
		return
	}
	if err := catalog.CheckHomeLayout(l, libs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.opt.HomeLayout.Set(r.Context(), l); err != nil {
		s.internalError(w, "save home layout", err)
		return
	}
	writeJSON(w, http.StatusOK, s.layoutView(catalog.ResolveHomeLayout(l, libs), libs))
}

// getMyHome is GET /api/me/home: the person's layout, theirs or the default.
func (s *Server) getMyHome(w http.ResponseWriter, r *http.Request) {
	layout, libs, own, err := s.myHomeLayout(r)
	if err != nil {
		s.internalError(w, "home layout", err)
		return
	}
	v := s.layoutView(layout, libs)
	v.Own = own
	writeJSON(w, http.StatusOK, v)
}

// putMyHome is PUT /api/me/home: the person's own layout. DELETE goes back
// to the server's default.
func (s *Server) putMyHome(w http.ResponseWriter, r *http.Request) {
	who := catalog.Person(r.Context())
	if s.opt.HomeLayout == nil || s.opt.HomeLayout.SetFor == nil || who == nil {
		writeError(w, http.StatusServiceUnavailable, "Your own Home needs accounts")
		return
	}
	var l *catalog.HomeLayout
	if r.Method == http.MethodPut {
		l = &catalog.HomeLayout{}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(l); err != nil {
			writeError(w, http.StatusBadRequest, `Send {"rows": [{"id": "continue", "on": true}, …]}`)
			return
		}
		_, libs, _, err := s.myHomeLayout(r)
		if err != nil {
			s.internalError(w, "list libraries", err)
			return
		}
		if err := catalog.CheckHomeLayout(*l, libs); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := s.opt.HomeLayout.SetFor(r.Context(), *who, l); err != nil {
		s.internalError(w, "save home layout", err)
		return
	}
	s.getMyHome(w, r)
}
