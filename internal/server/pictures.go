package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/picture"
)

// Pictures serves Pictures libraries: the list, sorted and grouped by when,
// where, type or folder, and each picture as a thumbnail or full size.
type Pictures struct {
	List func(ctx context.Context, libraryID int64, sort string, asc bool, offset, limit int, f catalog.TitleFilter) ([]catalog.Picture, int, error)
	File func(ctx context.Context, versionID int64) (catalog.PictureFile, error)
	// Render makes upright JPEGs (thumbnails, and formats browsers can't
	// show); nil serves files as they are.
	Render *picture.Renderer
}

// PicturePage is GET /api/libraries/{id}/pictures.
type PicturePage struct {
	Total int               `json:"total"`
	Items []catalog.Picture `json:"items"`
}

func (s *Server) routePictures(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/libraries/{id}/pictures", s.listPictures)
	mux.HandleFunc("GET /api/versions/{id}/picture", s.servePicture)
}

// listPictures is GET /api/libraries/{id}/pictures?sort=taken|type|place|
// folder|name&order=asc|desc&offset=0&limit=200: a page of pictures, each
// with the group (heading) it's under for that sort. Dates are newest
// first unless order=asc.
func (s *Server) listPictures(w http.ResponseWriter, r *http.Request) {
	if s.opt.Pictures == nil {
		writeError(w, http.StatusNotFound, "Pictures aren't available on this server")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Bad library ID")
		return
	}
	q := r.URL.Query()
	sort := q.Get("sort")
	if sort == "" {
		sort = "taken"
	}
	switch sort {
	case "taken", "type", "place", "folder", "name":
	default:
		writeError(w, http.StatusBadRequest, "sort is one of taken, type, place, folder, name")
		return
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		s.internalError(w, "check access", err)
		return
	}
	items, total, err := s.opt.Pictures.List(r.Context(), id, sort, q.Get("order") == "asc", max(0, offset), limit, f)
	if err != nil {
		s.internalError(w, "list pictures", err)
		return
	}
	if items == nil {
		items = []catalog.Picture{}
	}
	writeJSON(w, http.StatusOK, PicturePage{Total: total, Items: items})
}

// servePicture is GET /api/versions/{id}/picture?size=400: an upright JPEG
// at most size pixels on its long side, or with no size the picture itself
// (a JPEG copy for formats browsers can't show). 415 when it can't be
// shown (most camera RAW files).
func (s *Server) servePicture(w http.ResponseWriter, r *http.Request) {
	if s.opt.Pictures == nil {
		writeError(w, http.StatusNotFound, "Pictures aren't available on this server")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Bad file ID")
		return
	}
	f, err := s.opt.Pictures.File(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Not a picture")
		return
	} else if err != nil {
		s.internalError(w, "find picture", err)
		return
	}
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	if size < 0 || size > 4096 {
		size = 0
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	// Full size in a format browsers show: the file itself (browsers turn
	// JPEGs upright from their EXIF).
	if size == 0 && (picture.BrowserFormats[f.Format] || s.opt.Pictures.Render == nil) {
		http.ServeFile(w, r, f.Path)
		return
	}
	if s.opt.Pictures.Render == nil {
		writeError(w, http.StatusNotFound, "Thumbnails aren't available on this server")
		return
	}
	out, err := s.opt.Pictures.Render.JPEG(r.Context(), id, f.Path, f.Orientation, size)
	if errors.Is(err, picture.ErrCantShow) {
		writeError(w, http.StatusUnsupportedMediaType, "This picture can't be shown here: "+f.Format+" files aren't readable by this server's ffmpeg.")
		return
	} else if err != nil {
		s.internalError(w, "make thumbnail", err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, out)
}
