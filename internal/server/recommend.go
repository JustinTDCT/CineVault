package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// RecommendStore reads a library's Recommended rows (Library
// recommendations spec); internal/db has it.
type RecommendStore interface {
	RecLayout(ctx context.Context, libraryID int64, user *int64) (*catalog.RecLayout, error)
	SetRecLayout(ctx context.Context, libraryID int64, user *int64, l *catalog.RecLayout) error
	RecTitles(ctx context.Context, libraryID int64, row string, limit int, f catalog.TitleFilter) ([]catalog.Title, error)
	RecReleased(ctx context.Context, libraryID int64, kind string, days, limit int, f catalog.TitleFilter) ([]catalog.Title, error)
	RecBecause(ctx context.Context, libraryID int64, limit int, f catalog.TitleFilter) (*catalog.Title, []catalog.Title, error)
	RecPerson(ctx context.Context, libraryID int64, who, seed string, limit int, f catalog.TitleFilter) (string, []catalog.Title, error)
	RecGenres(ctx context.Context, libraryID int64, n int, seed string, f catalog.TitleFilter) ([]string, error)
	RecGenre(ctx context.Context, libraryID int64, genre, seed string, limit int, f catalog.TitleFilter) ([]catalog.Title, error)
	RecArtists(ctx context.Context, libraryID int64, limit int, f catalog.TitleFilter) ([]catalog.RecArtist, error)
	RecPictures(ctx context.Context, libraryID int64, row, place, country string, limit int, f catalog.TitleFilter) ([]catalog.Picture, error)
	RecPlaces(ctx context.Context, libraryID int64, n int, seed string, f catalog.TitleFilter) ([][2]string, error)
	TitlesInOrder(ctx context.Context, ids []int64) ([]catalog.Title, error)
}

// recLimit is how many a row holds.
const recLimit = 20

// RecRowView is one row of a library's Recommended tab, as sent. Kind says
// what it holds: titles, artists, playlists or pictures.
type RecRowView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	// Genre is set on a "Top in" row, to open the library filtered by it.
	Genre     string              `json:"genre,omitempty"`
	Titles    []catalog.Title     `json:"titles,omitempty"`
	Artists   []catalog.RecArtist `json:"artists,omitempty"`
	Playlists []catalog.Playlist  `json:"playlists,omitempty"`
	Pictures  []catalog.Picture   `json:"pictures,omitempty"`
	// Events: a home video library's events.
	Events []catalog.VideoEvent `json:"events,omitempty"`
}

// RecPage is GET /api/libraries/{id}/recommended.
type RecPage struct {
	Rows []RecRowView `json:"rows"`
}

// RecLayoutView is GET /api/libraries/{id}/recommended/layout: every row
// the library can show, on or off, with its name; Own when the person
// keeps their own.
type RecLayoutView struct {
	Rows []RecLayoutRowView `json:"rows"`
	Own  bool               `json:"own"`
}

type RecLayoutRowView struct {
	catalog.RecLayoutRow
	Label string `json:"label"`
}

func (s *Server) routeRecommend(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/libraries/{id}/recommended", s.getRecommended)
	mux.HandleFunc("GET /api/libraries/{id}/recommended/layout", s.getRecLayout)
	mux.HandleFunc("PUT /api/libraries/{id}/recommended/layout", s.putRecLayout)
	mux.HandleFunc("PUT /api/libraries/{id}/recommended/mine", s.putRecMine)
	mux.HandleFunc("DELETE /api/libraries/{id}/recommended/mine", s.putRecMine)
}

// recLibrary is the request's library, when the person may see it.
func (s *Server) recLibrary(w http.ResponseWriter, r *http.Request) (catalog.Library, bool) {
	if s.opt.Recommend == nil {
		writeError(w, http.StatusNotFound, "Recommended isn't available on this server")
		return catalog.Library{}, false
	}
	lib, ok := s.library(w, r)
	if !ok {
		return lib, false
	}
	if requestViewer(r).Level(lib.ID) == catalog.AccessNone {
		writeError(w, http.StatusNotFound, "library not found")
		return lib, false
	}
	return lib, true
}

// recLayoutFor is the rows the person sees: their own, else the library's
// default, else every row.
func (s *Server) recLayoutFor(ctx context.Context, lib catalog.Library) (catalog.RecLayout, bool, error) {
	if who := catalog.Person(ctx); who != nil {
		mine, err := s.opt.Recommend.RecLayout(ctx, lib.ID, who)
		if err != nil {
			return catalog.RecLayout{}, false, err
		}
		if mine != nil {
			return catalog.ResolveRecLayout(mine, lib.TheKind()), true, nil
		}
	}
	def, err := s.opt.Recommend.RecLayout(ctx, lib.ID, nil)
	if err != nil {
		return catalog.RecLayout{}, false, err
	}
	return catalog.ResolveRecLayout(def, lib.TheKind()), false, nil
}

// recSeed changes once a day and differs per person, so picked rows (a
// genre, an actor, a place) stay put through the day.
func recSeed(ctx context.Context, now time.Time) string {
	who := int64(0)
	if p := catalog.Person(ctx); p != nil {
		who = *p
	}
	return fmt.Sprintf("%s/%d", now.Format("2006-01-02"), who)
}

func (s *Server) getRecommended(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.recLibrary(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	layout, _, err := s.recLayoutFor(ctx, lib)
	if err != nil {
		s.internalError(w, "recommended layout", err)
		return
	}
	f, err := s.titleFilter(ctx, r)
	if err != nil {
		s.internalError(w, "check access", err)
		return
	}
	labels := map[string]string{}
	for _, x := range catalog.RecRows(lib.TheKind()) {
		labels[x.ID] = x.Label
	}
	seed := recSeed(ctx, time.Now())
	page := RecPage{Rows: []RecRowView{}}
	subscribed := s.opt.Cache != nil && s.opt.Cache.Subscribed()
	add := func(v RecRowView) {
		if len(v.Titles)+len(v.Artists)+len(v.Playlists)+len(v.Pictures)+len(v.Events) == 0 {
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
	st := s.opt.Recommend
	for _, row := range layout.Rows {
		if !row.On {
			continue
		}
		var err error
		done, herr := s.recHomeVideoRow(r, lib, row.ID, labels[row.ID], f, add)
		if !done && herr == nil {
			done, herr = s.recBookRow(r, lib, row.ID, labels[row.ID], f, add)
		}
		if done || herr != nil {
			if herr != nil {
				s.internalError(w, "recommended row "+row.ID, herr)
				return
			}
			continue
		}
		switch {
		case lib.TheKind() == "picture":
			err = s.recPictureRow(ctx, lib, row.ID, seed, f, add)
		case row.ID == catalog.RecReleased:
			var ts []catalog.Title
			if ts, err = st.RecReleased(ctx, lib.ID, lib.TheKind(), lib.ReleasedWindow(), recLimit, f); err == nil {
				add(RecRowView{ID: row.ID, Label: labels[row.ID], Kind: "titles", Titles: ts})
			}
		case row.ID == catalog.RecBecause:
			var seedTitle *catalog.Title
			var ts []catalog.Title
			if seedTitle, ts, err = st.RecBecause(ctx, lib.ID, recLimit, f); seedTitle != nil {
				add(RecRowView{ID: row.ID, Label: "Because you watched " + seedTitle.Name, Kind: "titles", Titles: ts})
			}
		case row.ID == catalog.RecStarring || row.ID == catalog.RecDirected:
			who, prefix := "cast", "Starring "
			if row.ID == catalog.RecDirected {
				who, prefix = "director", "Directed by "
			}
			var name string
			var ts []catalog.Title
			if name, ts, err = st.RecPerson(ctx, lib.ID, who, seed, recLimit, f); name != "" {
				add(RecRowView{ID: row.ID, Label: prefix + name, Kind: "titles", Titles: ts})
			}
		case row.ID == catalog.RecGenres:
			var gs []string
			if gs, err = st.RecGenres(ctx, lib.ID, 3, seed, f); err == nil {
				for _, g := range gs {
					ts, gerr := st.RecGenre(ctx, lib.ID, g, seed, recLimit, f)
					if gerr != nil {
						err = gerr
						break
					}
					add(RecRowView{ID: "genre:" + g, Label: "Top in " + g, Kind: "titles", Genre: g, Titles: ts})
				}
			}
		case row.ID == catalog.RecArtists:
			var as []catalog.RecArtist
			if as, err = st.RecArtists(ctx, lib.ID, recLimit, f); err == nil {
				// Each artist shows their most played album's cover.
				ids := make([]int64, len(as))
				for i, a := range as {
					ids[i] = a.TitleID
				}
				if albums, aerr := st.TitlesInOrder(ctx, ids); aerr == nil {
					s.listTitles(r, albums)
					cover := map[int64]string{}
					for _, t := range albums {
						cover[t.ID] = t.PosterURL
					}
					for i := range as {
						as[i].PosterURL = cover[as[i].TitleID]
					}
				}
				add(RecRowView{ID: row.ID, Label: labels[row.ID], Kind: "artists", Artists: as})
			}
		case row.ID == catalog.RecPlaylists:
			add(RecRowView{ID: row.ID, Label: labels[row.ID], Kind: "playlists", Playlists: s.recPlaylists(r)})
		default:
			var ts []catalog.Title
			if ts, err = st.RecTitles(ctx, lib.ID, row.ID, recLimit, f); err == nil {
				add(RecRowView{ID: row.ID, Label: labels[row.ID], Kind: "titles", Titles: ts})
			}
		}
		if err != nil {
			s.internalError(w, "recommended row "+row.ID, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) recPictureRow(ctx context.Context, lib catalog.Library, row, seed string, f catalog.TitleFilter, add func(RecRowView)) error {
	st := s.opt.Recommend
	switch row {
	case catalog.RecThisDay:
		ps, err := st.RecPictures(ctx, lib.ID, row, "", "", 40, f)
		if err == nil {
			add(RecRowView{ID: row, Label: "On this day", Kind: "pictures", Pictures: ps})
		}
		return err
	case catalog.RecRecent:
		ps, err := st.RecPictures(ctx, lib.ID, row, "", "", 40, f)
		if err == nil {
			add(RecRowView{ID: row, Label: "Recently added", Kind: "pictures", Pictures: ps})
		}
		return err
	case catalog.RecPlaces:
		pls, err := st.RecPlaces(ctx, lib.ID, 3, seed, f)
		if err != nil {
			return err
		}
		for _, p := range pls {
			ps, err := st.RecPictures(ctx, lib.ID, row, p[0], p[1], 40, f)
			if err != nil {
				return err
			}
			add(RecRowView{ID: "place:" + p[0] + "|" + p[1], Label: "In " + p[0], Kind: "pictures", Pictures: ps})
		}
	}
	return nil
}

// recPlaylists are the person's playlists (their own, added, and the
// server's), most recently changed first.
func (s *Server) recPlaylists(r *http.Request) []catalog.Playlist {
	if s.opt.Music == nil {
		return nil
	}
	all, err := s.opt.Music.Playlists(r.Context())
	if err != nil {
		return nil
	}
	ps := s.sortPlaylists(r, all).Playlists
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].UpdatedAt.After(ps[j].UpdatedAt) })
	if len(ps) > recLimit {
		ps = ps[:recLimit]
	}
	s.withCovers(r, ps)
	return ps
}

func (s *Server) recLayoutView(lib catalog.Library, l catalog.RecLayout, own bool) RecLayoutView {
	labels := map[string]string{}
	for _, x := range catalog.RecRows(lib.TheKind()) {
		labels[x.ID] = x.Label
	}
	v := RecLayoutView{Rows: []RecLayoutRowView{}, Own: own}
	for _, r := range l.Rows {
		v.Rows = append(v.Rows, RecLayoutRowView{RecLayoutRow: r, Label: labels[r.ID]})
	}
	return v
}

// getRecLayout is GET /api/libraries/{id}/recommended/layout: the person's
// rows; ?default=1 (admins) the library's default.
func (s *Server) getRecLayout(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.recLibrary(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("default") == "1" {
		def, err := s.opt.Recommend.RecLayout(r.Context(), lib.ID, nil)
		if err != nil {
			s.internalError(w, "recommended layout", err)
			return
		}
		writeJSON(w, http.StatusOK, s.recLayoutView(lib, catalog.ResolveRecLayout(def, lib.TheKind()), false))
		return
	}
	l, own, err := s.recLayoutFor(r.Context(), lib)
	if err != nil {
		s.internalError(w, "recommended layout", err)
		return
	}
	writeJSON(w, http.StatusOK, s.recLayoutView(lib, l, own))
}

func readRecLayout(w http.ResponseWriter, r *http.Request, lib catalog.Library) (*catalog.RecLayout, bool) {
	var l catalog.RecLayout
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&l); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"rows": [{"id": "continue", "on": true}, …]}`)
		return nil, false
	}
	if err := catalog.CheckRecLayout(l, lib.TheKind()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return &l, true
}

// putRecLayout is PUT /api/libraries/{id}/recommended/layout (admins): the
// library's default rows.
func (s *Server) putRecLayout(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.recLibrary(w, r)
	if !ok {
		return
	}
	if !isAdmin(r) {
		writeError(w, http.StatusForbidden, "Only an admin can change a library's default rows")
		return
	}
	l, ok := readRecLayout(w, r, lib)
	if !ok {
		return
	}
	if err := s.opt.Recommend.SetRecLayout(r.Context(), lib.ID, nil, l); err != nil {
		s.internalError(w, "save recommended layout", err)
		return
	}
	writeJSON(w, http.StatusOK, s.recLayoutView(lib, catalog.ResolveRecLayout(l, lib.TheKind()), false))
}

// putRecMine is PUT /api/libraries/{id}/recommended/mine: the person's own
// rows; DELETE goes back to the library's default.
func (s *Server) putRecMine(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.recLibrary(w, r)
	if !ok {
		return
	}
	who := catalog.Person(r.Context())
	if who == nil {
		writeError(w, http.StatusServiceUnavailable, "Your own rows need accounts")
		return
	}
	var l *catalog.RecLayout
	if r.Method == http.MethodPut {
		if l, ok = readRecLayout(w, r, lib); !ok {
			return
		}
	}
	if err := s.opt.Recommend.SetRecLayout(r.Context(), lib.ID, who, l); err != nil {
		s.internalError(w, "save recommended layout", err)
		return
	}
	layout, own, err := s.recLayoutFor(r.Context(), lib)
	if err != nil {
		s.internalError(w, "recommended layout", err)
		return
	}
	writeJSON(w, http.StatusOK, s.recLayoutView(lib, layout, own))
}
