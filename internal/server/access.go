package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Library permissions and age limits (accounts-and-sharing spec §4, phase
// 2). Each request carries a viewer; everything that returns titles leaves
// out what the viewer may not see, and a hidden title or library answers
// 404 as if it weren't there, so it can't be opened by its address either.

// viewerFor works out what a profile may see: everything for the owner and
// admins; otherwise their library levels and age limit, in their own rating
// region or the server's. Adult libraries (adult clips and adult movies)
// are hidden unless the person is given access to them, and never shown to
// a child.
func (s *Server) viewerFor(ctx context.Context, u catalog.User) (catalog.Viewer, error) {
	if u.IsAdmin || u.Kind == catalog.UserOwner {
		return catalog.Viewer{All: true}, nil
	}
	a, err := s.opt.Accounts.Store.UserAccess(ctx, u.ID)
	if err != nil {
		return catalog.Viewer{}, err
	}
	region := a.Region
	if region == "" {
		region = s.ratingRegion()
	}
	levels := map[int64]string{}
	for id, l := range a.Levels {
		if l == catalog.AccessEdit && u.Kind != catalog.UserMember {
			l = catalog.AccessView // children and guests never edit
		}
		levels[id] = l
	}
	libs, err := s.opt.Libraries.Libraries(ctx)
	if err != nil {
		return catalog.Viewer{}, err
	}
	for _, l := range libs {
		_, set := levels[l.ID]
		switch {
		case catalog.AdultKind(l.TheKind()) && u.Kind == catalog.UserChild:
			// Adult libraries are never a child's, whatever was set.
			levels[l.ID] = catalog.AccessNone
		case !set && (u.Kind == catalog.UserGuest || catalog.AdultKind(l.TheKind())):
			// A guest sees only the libraries shared with them, and anyone
			// but an admin sees an adult library only once given access.
			levels[l.ID] = catalog.AccessNone
		}
	}
	return catalog.Viewer{Levels: levels, AgeLimit: a.AgeLimit, Region: region, AllowUnrated: a.AllowUnrated}, nil
}

// requestViewer is the request's viewer: everything when accounts are off.
func requestViewer(r *http.Request) catalog.Viewer {
	if wh := requestWho(r); wh != nil && wh.viewer != nil {
		return *wh.viewer
	}
	return catalog.Viewer{All: true}
}

func (s *Server) subscribed() bool { return s.opt.Cache != nil && s.opt.Cache.Subscribed() }

// titleFilter is the request's viewer as a query filter.
func (s *Server) titleFilter(ctx context.Context, r *http.Request) (catalog.TitleFilter, error) {
	v := requestViewer(r)
	f := catalog.TitleFilter{Hidden: v.Hidden(), Subscribed: s.subscribed()}
	if !v.Limited() {
		return f, nil
	}
	var inUse []string
	if s.opt.Accounts != nil {
		var err error
		if inUse, err = s.opt.Accounts.Store.RatingsInUse(ctx, v.Region, f.Subscribed); err != nil {
			return f, err
		}
	} else {
		// Without accounts (tests), the region's scale.
		for _, r := range catalog.RatingScale(v.Region) {
			inUse = append(inUse, r.Rating)
		}
	}
	f.Limited, f.Region, f.AllowUnrated = true, v.Region, v.AllowUnrated
	f.Allowed = v.AllowedRatings(inUse)
	return f, nil
}

// ratingIn is a title's rating in a region, as titles show it
// (catalog.EffectiveRating).
func ratingIn(t catalog.Title, region string) string {
	r, _ := catalog.EffectiveRating(t, region)
	return r
}

// visibleTitles drops what the viewer may not see from a list of titles.
func visibleTitles(v catalog.Viewer, ts []catalog.Title) []catalog.Title {
	if v.All {
		return ts
	}
	out := ts[:0]
	for _, t := range ts {
		if v.Level(t.LibraryID) != catalog.AccessNone && v.RatingAllowed(ratingIn(t, v.Region)) {
			out = append(out, t)
		}
	}
	return out
}

// titleLevel is the viewer's access to one title: "none" when its library
// is hidden or its rating is over the limit, else its library's level.
func (s *Server) titleLevel(ctx context.Context, v catalog.Viewer, titleID int64) (string, error) {
	if v.All {
		return catalog.AccessEdit, nil
	}
	region := v.Region
	if region == "" {
		region = s.ratingRegion()
	}
	lib, rating, err := s.opt.Accounts.Store.TitleGate(ctx, titleID, region, s.subscribed())
	if errors.Is(err, catalog.ErrNotFound) {
		return catalog.AccessNone, nil
	} else if err != nil {
		return "", err
	}
	level := v.Level(lib)
	if level == catalog.AccessNone || !v.RatingAllowed(rating) {
		return catalog.AccessNone, nil
	}
	return level, nil
}

// titleEditRoute reports whether a call changes a title, or reads what only
// someone changing it needs: allowed with Edit on its library.
func titleEditRoute(r *http.Request) bool {
	p := r.URL.Path
	if !strings.HasPrefix(p, "/api/titles/") {
		return false
	}
	rest := strings.TrimPrefix(p, "/api/titles/")
	_, sub, _ := strings.Cut(rest, "/")
	switch r.Method {
	case http.MethodPatch:
		return sub == ""
	case http.MethodGet:
		return sub == "match" || sub == "art" || sub == "episode-orders"
	case http.MethodPost:
		return sub == "match" || sub == "refresh" || sub == "art/upload" || sub == "files/move" || sub == "keep-apart" ||
			(strings.HasPrefix(sub, "moves/") && strings.HasSuffix(sub, "/undo"))
	case http.MethodPut:
		return sub == "art" || sub == "locks" || sub == "episode-order"
	case http.MethodDelete:
		return sub == "art"
	}
	return false
}

// idAfter returns the number after prefix in a path ("/api/titles/" →
// 42 in "/api/titles/42/art").
func idAfter(path, prefix string) (int64, bool) {
	rest, ok := strings.CutPrefix(path, prefix)
	if !ok {
		return 0, false
	}
	id, _, _ := strings.Cut(rest, "/")
	n, err := strconv.ParseInt(id, 10, 64)
	return n, err == nil && n > 0
}

// gate checks one request against the viewer: a hidden library, title or
// file is 404; changing a title needs Edit on its library. It reports
// whether the request may go on (having answered it if not), and whether
// it's a title edit the viewer's library level allows.
func (s *Server) gate(w http.ResponseWriter, r *http.Request, v catalog.Viewer) (ok, editAllowed bool) {
	if v.All {
		return true, false
	}
	ctx := r.Context()
	notFound := func() (bool, bool) {
		writeError(w, http.StatusNotFound, "Not found.")
		return false, false
	}
	p := r.URL.Path
	if id, isLib := idAfter(p, "/api/libraries/"); isLib {
		if v.Level(id) == catalog.AccessNone {
			return notFound()
		}
		return true, false
	}
	titleID, isTitle := idAfter(p, "/api/titles/")
	if vid, isVersion := idAfter(p, "/api/versions/"); isVersion {
		t, explicit, err := s.opt.Accounts.Store.VersionTitle(ctx, vid)
		if errors.Is(err, catalog.ErrNotFound) {
			return notFound()
		} else if err != nil {
			s.internalError(w, "check file", err)
			return false, false
		}
		if explicit && !v.RatingAllowed(catalog.RatingExplicit) {
			return notFound()
		}
		titleID, isTitle = t, true
	}
	if !isTitle {
		return true, false
	}
	level, err := s.titleLevel(ctx, v, titleID)
	if err != nil {
		s.internalError(w, "check title", err)
		return false, false
	}
	if level == catalog.AccessNone {
		return notFound()
	}
	return true, level == catalog.AccessEdit && titleEditRoute(r)
}

// versionVisible reports whether the viewer may play a file (POST
// /api/playback names it in the body, so the gate can't see it).
func (s *Server) versionVisible(r *http.Request, versionID int64) (bool, error) {
	v := requestViewer(r)
	if v.All {
		return true, nil
	}
	t, explicit, err := s.opt.Accounts.Store.VersionTitle(r.Context(), versionID)
	if errors.Is(err, catalog.ErrNotFound) || (err == nil && explicit && !v.RatingAllowed(catalog.RatingExplicit)) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	level, err := s.titleLevel(r.Context(), v, t)
	return level != catalog.AccessNone, err
}

// AccessView is GET /api/users/{id}/access: what the account may see, with
// the choices to show.
type AccessView struct {
	catalog.UserAccess
	// ServerRegion is used when the account has no region of its own;
	// Scale is the region's ratings mildest first, for the age limit.
	ServerRegion string              `json:"server_region"`
	Scale        []catalog.RatingAge `json:"scale"`
	// Applies is false for the owner and admins, who see everything.
	Applies bool `json:"applies"`
	// DefaultLevel is a library's level when not set: "none" for a guest,
	// who sees only what's shared with them; "view" otherwise. CanEdit is
	// false for children and guests.
	DefaultLevel string `json:"default_level"`
	CanEdit      bool   `json:"can_edit"`
}

func (s *Server) accessView(u catalog.User, a catalog.UserAccess) AccessView {
	region := a.Region
	if region == "" {
		region = s.ratingRegion()
	}
	def := catalog.AccessView
	if u.Kind == catalog.UserGuest {
		def = catalog.AccessNone
	}
	return AccessView{UserAccess: a, ServerRegion: s.ratingRegion(), Scale: catalog.RatingScale(region),
		Applies: !u.IsAdmin && u.Kind != catalog.UserOwner, DefaultLevel: def, CanEdit: u.Kind == catalog.UserMember}
}

func (s *Server) getUserAccess(w http.ResponseWriter, r *http.Request) {
	_, u, ok := s.target(w, r)
	if !ok {
		return
	}
	a, err := s.opt.Accounts.Store.UserAccess(r.Context(), u.ID)
	if err != nil {
		s.internalError(w, "read access", err)
		return
	}
	view := s.accessView(u, a)
	// ?region=GB: that region's ratings, for a dialog choosing another one.
	if reg := strings.ToUpper(r.URL.Query().Get("region")); regionCode.MatchString(reg) {
		view.Scale = catalog.RatingScale(reg)
	}
	writeJSON(w, http.StatusOK, view)
}

// putUserAccess sets what an account may see (owner and admins; an account
// can't change its own limits).
func (s *Server) putUserAccess(w http.ResponseWriter, r *http.Request) {
	actor, u, ok := s.target(w, r)
	if !ok {
		return
	}
	if u.ID == actor.ID && actor.Kind != catalog.UserOwner {
		writeError(w, http.StatusForbidden, "Someone else sets your access.")
		return
	}
	var a catalog.UserAccess
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&a); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"libraries": {"1": "none"}, "age_limit": "PG-13", "rating_region": "US", "allow_unrated": false}.`)
		return
	}
	for id, level := range a.Levels {
		if level != catalog.AccessNone && level != catalog.AccessView && level != catalog.AccessEdit {
			writeError(w, http.StatusBadRequest, "A library's access is none, view or edit (library "+strconv.FormatInt(id, 10)+").")
			return
		}
		if level == catalog.AccessEdit && u.Kind != catalog.UserMember {
			writeError(w, http.StatusBadRequest, "Children and guests can view libraries, not edit them.")
			return
		}
	}
	a.Region = strings.ToUpper(strings.TrimSpace(a.Region))
	if a.Region != "" && !regionCode.MatchString(a.Region) {
		writeError(w, http.StatusBadRequest, "The rating region is a two-letter country code, such as US or GB.")
		return
	}
	region := a.Region
	if region == "" {
		region = s.ratingRegion()
	}
	if a.AgeLimit = strings.TrimSpace(a.AgeLimit); a.AgeLimit != "" {
		if _, known := catalog.RatingAgeFor(region, a.AgeLimit); !known {
			writeError(w, http.StatusBadRequest, "That age limit isn't a rating CineVault knows in "+region+".")
			return
		}
	}
	if err := s.opt.Accounts.Store.SetUserAccess(r.Context(), u.ID, a); err != nil {
		s.internalError(w, "save access", err)
		return
	}
	saved, err := s.opt.Accounts.Store.UserAccess(r.Context(), u.ID)
	if err != nil {
		s.internalError(w, "read access", err)
		return
	}
	s.opt.Log.Info("access changed", "user_id", u.ID, "by", actor.ID)
	writeJSON(w, http.StatusOK, s.accessView(u, saved))
}

// getMyAccess is GET /api/me/access: what the profile may see, so the app
// can say why something is missing and offer Edit where allowed.
func (s *Server) getMyAccess(w http.ResponseWriter, r *http.Request) {
	v := requestViewer(r)
	levels := map[int64]string{}
	if !v.All {
		levels = v.Levels
	}
	writeJSON(w, http.StatusOK, map[string]any{"all": v.All, "libraries": levels, "age_limit": v.AgeLimit, "rating_region": v.Region})
}

// withoutExplicit drops the files marked explicit from a title for a viewer
// who can't have them, and editions left with none; a title whose every
// file is explicit is already hidden by its rating.
func withoutExplicit(v catalog.Viewer, t *catalog.Title) {
	if v.All || v.RatingAllowed(catalog.RatingExplicit) {
		return
	}
	eds := t.Editions[:0]
	for _, e := range t.Editions {
		had := len(e.Versions) > 0
		vs := e.Versions[:0]
		for _, x := range e.Versions {
			if x.Explicit == nil || !*x.Explicit {
				vs = append(vs, x)
			}
		}
		e.Versions = vs
		if !had || len(vs) > 0 {
			eds = append(eds, e)
		}
	}
	t.Editions = eds
}

// tracksWithoutExplicit drops explicit songs for a viewer who can't have
// them, and tracks left with no file.
func tracksWithoutExplicit(v catalog.Viewer, ts []catalog.Track) []catalog.Track {
	if v.All || v.RatingAllowed(catalog.RatingExplicit) {
		return ts
	}
	out := ts[:0]
	for _, tr := range ts {
		vs := tr.Versions[:0]
		for _, x := range tr.Versions {
			if x.Explicit == nil || !*x.Explicit {
				vs = append(vs, x)
			}
		}
		if tr.Versions = vs; len(vs) > 0 {
			out = append(out, tr)
		}
	}
	return out
}
