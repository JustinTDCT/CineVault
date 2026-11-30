package server

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Display is how the server presents titles (Settings → General).
type Display struct {
	// RatingRegion is the country whose age ratings are shown, filtered and
	// drawn on posters: an ISO 3166-1 code such as "US" or "GB".
	RatingRegion string `json:"rating_region"`
	// ExplicitAge is what music and music videos marked explicit count as
	// for age limits: 13 to 21; 0 means catalog.DefaultExplicitAge.
	ExplicitAge int `json:"explicit_age,omitempty"`
}

// DefaultRatingRegion is used until one is chosen.
const DefaultRatingRegion = "US"

// DisplaySettings reads and saves the display choices.
type DisplaySettings struct {
	Get func() Display
	Set func(ctx context.Context, d Display) error
}

var regionCode = regexp.MustCompile(`^[A-Z]{2}$`)

// ratingRegion is the region in force.
func (s *Server) ratingRegion() string {
	if s.opt.Display != nil {
		if r := s.opt.Display.Get().RatingRegion; regionCode.MatchString(r) {
			return r
		}
	}
	return DefaultRatingRegion
}

// contentRating sets a title's age rating for the region: the cache's for a
// subscriber (its CacheExtra is only kept while subscribed), else TMDb's.
func contentRating(t *catalog.Title, region string) {
	t.ContentRating, t.ContentRatingFrom = catalog.EffectiveRating(*t, region)
}

// getDisplay is GET /api/settings/display.
func (s *Server) getDisplay(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.displayNow())
}

// displayNow is the display choices in force.
func (s *Server) displayNow() Display {
	d := Display{RatingRegion: s.ratingRegion(), ExplicitAge: catalog.DefaultExplicitAge}
	if s.opt.Display != nil {
		if a := s.opt.Display.Get().ExplicitAge; a >= 13 && a <= 21 {
			d.ExplicitAge = a
		}
	}
	return d
}

// putDisplay is PUT /api/settings/display: {"rating_region": "GB"}.
func (s *Server) putDisplay(w http.ResponseWriter, r *http.Request) {
	if s.opt.Display == nil {
		writeError(w, http.StatusNotFound, "display settings aren't configurable here")
		return
	}
	var body struct {
		RatingRegion *string `json:"rating_region"`
		ExplicitAge  *int    `json:"explicit_age"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || (body.RatingRegion == nil && body.ExplicitAge == nil) {
		writeError(w, http.StatusBadRequest, `request body must be JSON like {"rating_region": "US", "explicit_age": 18}`)
		return
	}
	req := s.displayNow()
	if body.RatingRegion != nil {
		req.RatingRegion = strings.ToUpper(strings.TrimSpace(*body.RatingRegion))
		if !regionCode.MatchString(req.RatingRegion) {
			writeError(w, http.StatusBadRequest, "rating_region must be a two-letter country code such as US or GB")
			return
		}
	}
	if body.ExplicitAge != nil {
		if *body.ExplicitAge < 13 || *body.ExplicitAge > 21 {
			writeError(w, http.StatusBadRequest, "explicit_age must be from 13 to 21")
			return
		}
		req.ExplicitAge = *body.ExplicitAge
	}
	if err := s.opt.Display.Set(r.Context(), req); err != nil {
		s.internalError(w, "save display settings", err)
		return
	}
	catalog.SetExplicitAge(req.ExplicitAge)
	writeJSON(w, http.StatusOK, s.displayNow())
}
