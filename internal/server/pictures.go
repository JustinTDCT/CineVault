package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/picture"
	"github.com/JustinTDCT/CineVault/internal/places"
)

// Pictures serves Pictures libraries: the list, sorted and grouped by when,
// where, type or folder, and each picture as a thumbnail or full size.
type Pictures struct {
	List func(ctx context.Context, libraryID int64, sort string, asc bool, offset, limit int, f catalog.TitleFilter) ([]catalog.Picture, int, error)
	File func(ctx context.Context, versionID int64) (catalog.PictureFile, error)
	// Render makes upright JPEGs (thumbnails, and formats browsers can't
	// show); nil serves files as they are.
	Render *picture.Renderer
	// Phase 2 (Pictures spec): the map's points, edits, and the map tiles
	// setting (nil: no map).
	Points  func(ctx context.Context, libraryID int64, f catalog.TitleFilter) ([]catalog.PicturePoint, error)
	Edit    func(ctx context.Context, e catalog.PictureEdit, libraryIDs []int64) (int, error)
	Maps    func() MapSettings
	SetMaps func(ctx context.Context, m MapSettings) error
}

// MapSettings is where the Pictures map's tiles come from (Pictures spec,
// decision 6): "off" (no map), "osm" (OpenStreetMap's), or "custom" (a
// tile server's {z}/{x}/{y} address). The viewer's browser loads them.
type MapSettings struct {
	Tiles       string `json:"tiles"`
	URL         string `json:"url,omitempty"`
	Attribution string `json:"attribution,omitempty"`
}

// OpenStreetMap's standard tiles and the credit its licence asks for.
const (
	osmTiles       = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	osmAttribution = "© OpenStreetMap contributors"
)

// Resolved fills in OpenStreetMap's address and credit.
func (m MapSettings) Resolved() MapSettings {
	switch m.Tiles {
	case "osm":
		return MapSettings{Tiles: "osm", URL: osmTiles, Attribution: osmAttribution}
	case "custom":
		return m
	}
	return MapSettings{Tiles: "off"}
}

// PicturePage is GET /api/libraries/{id}/pictures.
type PicturePage struct {
	Total int               `json:"total"`
	Items []catalog.Picture `json:"items"`
}

func (s *Server) routePictures(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/libraries/{id}/pictures", s.listPictures)
	mux.HandleFunc("GET /api/versions/{id}/picture", s.servePicture)
	mux.HandleFunc("GET /api/libraries/{id}/pictures/map", s.pictureMap)
	mux.HandleFunc("PUT /api/pictures/edit", s.editPictures)
	mux.HandleFunc("GET /api/places", s.searchPlaces)
	mux.HandleFunc("GET /api/maps", s.getMaps)
	mux.HandleFunc("PUT /api/settings/maps", s.putMaps)
}

// pictureMap is GET /api/libraries/{id}/pictures/map: every geotagged
// picture the person may see.
func (s *Server) pictureMap(w http.ResponseWriter, r *http.Request) {
	if s.opt.Pictures == nil || s.opt.Pictures.Points == nil {
		writeError(w, http.StatusNotFound, "The map isn't available on this server")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Bad library ID")
		return
	}
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		s.internalError(w, "check access", err)
		return
	}
	pts, err := s.opt.Pictures.Points(r.Context(), id, f)
	if err != nil {
		s.internalError(w, "list places", err)
		return
	}
	if pts == nil {
		pts = []catalog.PicturePoint{}
	}
	writeJSON(w, http.StatusOK, pts)
}

// pictureEditBody is PUT /api/pictures/edit.
type pictureEditBody struct {
	TitleIDs   []int64               `json:"title_ids"`
	Taken      string                `json:"taken"`
	TakenReset bool                  `json:"taken_reset"`
	Place      *catalog.PicturePlace `json:"place"`
	PlaceClear bool                  `json:"place_clear"`
	PlaceReset bool                  `json:"place_reset"`
	Rotate     int                   `json:"rotate"`
}

// ParseTaken reads a date typed by hand: "1985", "1985-07", "1985-07-04"
// or "1985-07-04T14:30", with how exact it is.
func ParseTaken(v string) (time.Time, string, bool) {
	v = strings.TrimSpace(v)
	for _, f := range []struct{ layout, precision string }{
		{"2006-01-02T15:04:05", "time"}, {"2006-01-02T15:04", "time"}, {"2006-01-02 15:04", "time"},
		{"2006-01-02", "day"}, {"2006-01", "month"}, {"2006", "year"},
	} {
		if t, err := time.Parse(f.layout, v); err == nil && t.Year() >= 1800 && t.Year() <= 2200 {
			return t, f.precision, true
		}
	}
	return time.Time{}, "", false
}

// editPictures is PUT /api/pictures/edit: change pictures' dates, places
// and turns, for those who may edit their libraries. Kept in CineVault,
// never written into the files.
func (s *Server) editPictures(w http.ResponseWriter, r *http.Request) {
	if s.opt.Pictures == nil || s.opt.Pictures.Edit == nil {
		writeError(w, http.StatusNotFound, "Pictures aren't available on this server")
		return
	}
	var b pictureEditBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&b); err != nil || len(b.TitleIDs) == 0 || len(b.TitleIDs) > 10000 {
		writeError(w, http.StatusBadRequest, `Send {"title_ids": [...]} with what to change.`)
		return
	}
	e := catalog.PictureEdit{TitleIDs: b.TitleIDs, TakenReset: b.TakenReset, Place: b.Place, PlaceClear: b.PlaceClear, PlaceReset: b.PlaceReset}
	if b.Taken != "" && !b.TakenReset {
		t, precision, ok := ParseTaken(b.Taken)
		if !ok {
			writeError(w, http.StatusBadRequest, "Give the date as a year (1985), a month (1985-07), a day (1985-07-04) or a day and time (1985-07-04T14:30).")
			return
		}
		e.Taken, e.TakenPrecision = &t, precision
	}
	if p := b.Place; p != nil && (p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180) {
		writeError(w, http.StatusBadRequest, "That place's position is off the map.")
		return
	}
	switch b.Rotate {
	case 0, 90, -90, 180, 270, -270:
		e.Rotate = b.Rotate
	default:
		writeError(w, http.StatusBadRequest, "rotate is 90, -90 or 180.")
		return
	}
	// Only libraries the person may edit.
	libs, err := s.opt.Libraries.Libraries(r.Context())
	if err != nil {
		s.internalError(w, "list libraries", err)
		return
	}
	v := requestViewer(r)
	var ids []int64
	for _, l := range libs {
		if l.MediaType == "picture" && (v.All || v.Level(l.ID) == catalog.AccessEdit) {
			ids = append(ids, l.ID)
		}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusForbidden, "Changing pictures is for admins and people with Edit on their library.")
		return
	}
	n, err := s.opt.Pictures.Edit(r.Context(), e, ids)
	if err != nil {
		s.internalError(w, "change pictures", err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusForbidden, "None of those pictures are in a library you may change.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"changed": n})
}

// searchPlaces is GET /api/places?q=: towns from the built-in list.
func (s *Server) searchPlaces(w http.ResponseWriter, r *http.Request) {
	out := places.Search(r.URL.Query().Get("q"), 15)
	if out == nil {
		out = []places.Place{}
	}
	writeJSON(w, http.StatusOK, out)
}

// getMaps is GET /api/maps: where the map's tiles come from, for anyone.
func (s *Server) getMaps(w http.ResponseWriter, r *http.Request) {
	m := MapSettings{Tiles: "off"}
	if s.opt.Pictures != nil && s.opt.Pictures.Maps != nil {
		m = s.opt.Pictures.Maps().Resolved()
	}
	writeJSON(w, http.StatusOK, m)
}

// tileURL is a tile server's address: http(s) with {z}, {x} and {y}.
var tileURL = regexp.MustCompile(`^https?://[^\s]+$`)

// putMaps is PUT /api/settings/maps (admins).
func (s *Server) putMaps(w http.ResponseWriter, r *http.Request) {
	if s.opt.Pictures == nil || s.opt.Pictures.SetMaps == nil {
		writeError(w, http.StatusNotFound, "The map isn't available on this server")
		return
	}
	var m MapSettings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&m); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"tiles": "off" | "osm" | "custom", "url", "attribution"}.`)
		return
	}
	switch m.Tiles {
	case "off", "osm":
		m.URL, m.Attribution = "", ""
	case "custom":
		m.URL, m.Attribution = strings.TrimSpace(m.URL), strings.TrimSpace(m.Attribution)
		if !tileURL.MatchString(m.URL) || !strings.Contains(m.URL, "{z}") || !strings.Contains(m.URL, "{x}") || !strings.Contains(m.URL, "{y}") {
			writeError(w, http.StatusBadRequest, "A tile server's address starts with http:// or https:// and has {z}, {x} and {y} in it, like https://tiles.example.com/{z}/{x}/{y}.png.")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "tiles is off, osm or custom.")
		return
	}
	if err := s.opt.Pictures.SetMaps(r.Context(), m); err != nil {
		s.internalError(w, "save the map setting", err)
		return
	}
	writeJSON(w, http.StatusOK, m.Resolved())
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
	// Full size in a format browsers show and not turned by a person: the
	// file itself (browsers turn JPEGs upright from their EXIF).
	if size == 0 && ((picture.BrowserFormats[f.Format] && f.Rotate == 0) || s.opt.Pictures.Render == nil) {
		http.ServeFile(w, r, f.Path)
		return
	}
	if s.opt.Pictures.Render == nil {
		writeError(w, http.StatusNotFound, "Thumbnails aren't available on this server")
		return
	}
	out, err := s.opt.Pictures.Render.JPEG(r.Context(), id, f.Path, f.Orientation, size, f.Rotate)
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
