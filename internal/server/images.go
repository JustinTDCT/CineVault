package server

import (
	"net/http"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Every picture a page shows comes from this server (pkg/imagecache): the
// remote addresses titles carry (TMDb, the Cover Art Archive, Open
// Library, Comic Vine, a URL a person entered) become local URLs as they're
// sent, and the image is downloaded once and kept.

func (s *Server) img(u string) string {
	if s.opt.Images == nil {
		return u
	}
	return s.opt.Images.URL(u)
}

// localTitle points a title's art at this server.
func (s *Server) localTitle(t *catalog.Title) {
	contentRating(t, s.ratingRegion())
	t.PosterURL = s.img(t.PosterURL)
	t.BackdropURL = s.img(t.BackdropURL)
	for i := range t.Cast {
		t.Cast[i].ProfileURL = s.img(t.Cast[i].ProfileURL)
	}
	if x := t.CacheExtra; x != nil && x.Artwork != nil {
		art := *x.Artwork
		art.Images = append(art.Images[:0:0], art.Images...)
		for i := range art.Images {
			art.Images[i].URL = s.img(art.Images[i].URL)
		}
		extra := *x
		extra.Artwork = &art
		t.CacheExtra = &extra
	}
}

func (s *Server) localTitles(ts []catalog.Title) {
	for i := range ts {
		s.localTitle(&ts[i])
	}
}

// listTitles readies a list of titles for the request's viewer: images
// from this server, and no explicit files for an age limit below them.
func (s *Server) listTitles(r *http.Request, ts []catalog.Title) {
	s.localTitles(ts)
	v := requestViewer(r)
	for i := range ts {
		withoutExplicit(v, &ts[i])
	}
}

// localSeasons points season posters and episode stills at this server.
func (s *Server) localSeasons(ss []catalog.Season) {
	for i := range ss {
		ss[i].PosterURL = s.img(ss[i].PosterURL)
		for j := range ss[i].Episodes {
			ss[i].Episodes[j].StillURL = s.img(ss[i].Episodes[j].StillURL)
		}
	}
}

// remoteArt turns one of this server's image URLs back into its source's
// address, so art a person picks is stored as the source's (and keeps
// working if the image store is cleared). Anything else comes back as is.
func (s *Server) remoteArt(u string) string {
	if s.opt.Images != nil {
		if r, ok := s.opt.Images.Remote(u); ok {
			return r
		}
	}
	return u
}

// TitleImageURLs lists the remote images of titles, for warming the store.
func TitleImageURLs(ts []catalog.Title) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.PosterURL, t.BackdropURL)
		for _, c := range t.Cast {
			out = append(out, c.ProfileURL)
		}
	}
	return out
}
