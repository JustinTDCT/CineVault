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
	list := t.ContentRatings
	if t.CacheExtra != nil && len(t.CacheExtra.ContentRatings) > 0 {
		list = t.CacheExtra.ContentRatings
	}
	t.ContentRating = ""
	for _, r := range list {
		if strings.EqualFold(r.Country, region) {
			t.ContentRating = r.Rating
			return
		}
	}
}

// getDisplay is GET /api/settings/display.
func (s *Server) getDisplay(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, Display{RatingRegion: s.ratingRegion()})
}

// putDisplay is PUT /api/settings/display: {"rating_region": "GB"}.
func (s *Server) putDisplay(w http.ResponseWriter, r *http.Request) {
	if s.opt.Display == nil {
		writeError(w, http.StatusNotFound, "display settings aren't configurable here")
		return
	}
	var req Display
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, `request body must be JSON like {"rating_region": "US"}`)
		return
	}
	req.RatingRegion = strings.ToUpper(strings.TrimSpace(req.RatingRegion))
	if !regionCode.MatchString(req.RatingRegion) {
		writeError(w, http.StatusBadRequest, "rating_region must be a two-letter country code such as US or GB")
		return
	}
	if err := s.opt.Display.Set(r.Context(), req); err != nil {
		s.internalError(w, "save display settings", err)
		return
	}
	writeJSON(w, http.StatusOK, Display{RatingRegion: s.ratingRegion()})
}
