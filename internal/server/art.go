package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/artwork"
	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// ArtStore keeps the poster and background a person chose (db.DB).
type ArtStore interface {
	SetTitleArt(ctx context.Context, id int64, kind, url string) error
	ClearTitleArt(ctx context.Context, id int64, kind string) error
	SaveTitleArt(ctx context.Context, id int64, kind, contentType string, data []byte) (string, error)
	TitleArt(ctx context.Context, artID int64) (contentType string, data []byte, err error)
}

// ArtFinder lists the images a title's sources have (artwork.Finder).
type ArtFinder interface {
	Options(ctx context.Context, t catalog.Title, kind string) ([]artwork.Option, error)
}

// MaxArtUpload is the largest image a person may upload.
const MaxArtUpload = 20 << 20

// artResponse is GET /api/titles/{id}/art.
type artResponse struct {
	Kind    string           `json:"kind"`
	Current string           `json:"current,omitempty"`
	Custom  bool             `json:"custom"`
	Options []artwork.Option `json:"options"`
	// Error says why the source's choices couldn't be listed; the person
	// can still upload or enter a URL.
	Error string `json:"error,omitempty"`
}

func artKind(w http.ResponseWriter, kind string) bool {
	if kind != artwork.Poster && kind != artwork.Background {
		writeError(w, http.StatusBadRequest, `kind must be "poster" or "background"`)
		return false
	}
	return true
}

// artTitle loads the title in the path for the art endpoints.
func (s *Server) artTitle(w http.ResponseWriter, r *http.Request) (catalog.Title, bool) {
	if s.opt.ArtStore == nil {
		writeError(w, http.StatusServiceUnavailable, "Changing art isn't available on this server")
		return catalog.Title{}, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad title ID")
		return catalog.Title{}, false
	}
	t, err := s.opt.Libraries.Title(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such title")
		return t, false
	}
	if err != nil {
		s.internalError(w, "load the title", err)
		return t, false
	}
	return t, true
}

// titleArt lists the posters (?kind=poster) or backgrounds the title's
// source has, with the one it shows now.
func (s *Server) titleArt(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if !artKind(w, kind) {
		return
	}
	t, ok := s.artTitle(w, r)
	if !ok {
		return
	}
	resp := artResponse{Kind: kind, Current: t.PosterURL, Custom: t.PosterCustom, Options: []artwork.Option{}}
	if kind == artwork.Background {
		resp.Current, resp.Custom = t.BackdropURL, t.BackdropCustom
	}
	if s.opt.Artwork != nil {
		opts, err := s.opt.Artwork.Options(r.Context(), t, kind)
		if err != nil {
			s.opt.Log.Warn("art options", "title", t.ID, "error", err)
			resp.Error = "Couldn't list the source's images: " + err.Error()
		} else {
			resp.Options = opts
		}
	}
	resp.Current = s.img(resp.Current)
	for i := range resp.Options {
		resp.Options[i].URL = s.img(resp.Options[i].URL)
		resp.Options[i].ThumbURL = s.img(resp.Options[i].ThumbURL)
	}
	writeJSON(w, http.StatusOK, resp)
}

// setTitleArt is PUT /api/titles/{id}/art {"kind", "url"}: show this image.
// The URL is an http(s) image or one of this server's uploads.
func (s *Server) setTitleArt(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string `json:"kind"`
		URL  string `json:"url"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"kind": "poster", "url": "https://…"}`)
		return
	}
	if !artKind(w, body.Kind) {
		return
	}
	u := s.remoteArt(strings.TrimSpace(body.URL))
	if !validArtURL(u) {
		writeError(w, http.StatusBadRequest, "The image needs an http:// or https:// address")
		return
	}
	t, ok := s.artTitle(w, r)
	if !ok {
		return
	}
	if err := s.opt.ArtStore.SetTitleArt(r.Context(), t.ID, body.Kind, u); err != nil {
		s.internalError(w, "save the art", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// validArtURL: an absolute http(s) URL with a host, or this server's
// /api/art/{id}.
func validArtURL(u string) bool {
	if strings.HasPrefix(u, "/api/art/") {
		_, err := strconv.ParseInt(strings.TrimPrefix(u, "/api/art/"), 10, 64)
		return err == nil
	}
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "https" || p.Scheme == "http") && p.Host != "" && len(u) <= 2048
}

// clearTitleArt is DELETE /api/titles/{id}/art?kind=: back to the automatic
// art.
func (s *Server) clearTitleArt(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if !artKind(w, kind) {
		return
	}
	t, ok := s.artTitle(w, r)
	if !ok {
		return
	}
	if err := s.opt.ArtStore.ClearTitleArt(r.Context(), t.ID, kind); err != nil {
		s.internalError(w, "reset the art", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// uploadTitleArt is POST /api/titles/{id}/art/upload?kind=, the image as
// the body: JPEG, PNG or WebP, up to 20 MB.
func (s *Server) uploadTitleArt(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if !artKind(w, kind) {
		return
	}
	t, ok := s.artTitle(w, r)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxArtUpload))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "The image is too big; the most is 20 MB")
		return
	}
	ctype := http.DetectContentType(data)
	switch ctype {
	case "image/jpeg", "image/png", "image/webp":
	default:
		writeError(w, http.StatusUnsupportedMediaType, "Upload a JPEG, PNG or WebP image")
		return
	}
	u, err := s.opt.ArtStore.SaveTitleArt(r.Context(), t.ID, kind, ctype, data)
	if err != nil {
		s.internalError(w, "save the image", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": u})
}

// serveArt is GET /api/art/{id}: an uploaded image. Its URL changes with
// every upload, so it can be cached for good.
func (s *Server) serveArt(w http.ResponseWriter, r *http.Request) {
	if s.opt.ArtStore == nil {
		http.NotFound(w, r)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	ctype, data, err := s.opt.ArtStore.TitleArt(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.internalError(w, "load the image", err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}
