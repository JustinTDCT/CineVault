package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/JustinTDCT/CineVault/internal/match"
)

// EpisodeOrders lists and changes shows' episode orders (match.Orders).
type EpisodeOrders interface {
	List(ctx context.Context, titleID int64) (string, []match.EpisodeOrder, error)
	Set(ctx context.Context, titleID int64, order string) (int, error)
}

// episodeOrders is GET /api/titles/{id}/episode-orders: the show's order now
// and the ones it can have.
func (s *Server) episodeOrders(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if s.opt.EpisodeOrders == nil {
		writeError(w, http.StatusServiceUnavailable, "TMDb isn't configured; set CINEVAULT_TMDB_TOKEN")
		return
	}
	current, orders, err := s.opt.EpisodeOrders.List(r.Context(), id)
	if s.orderError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"current": current, "orders": orders})
}

// setEpisodeOrder is PUT /api/titles/{id}/episode-order {"order": "tvdb:dvd"}:
// the show's episodes get their details in that order.
func (s *Server) setEpisodeOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if s.opt.EpisodeOrders == nil {
		writeError(w, http.StatusServiceUnavailable, "TMDb isn't configured; set CINEVAULT_TMDB_TOKEN")
		return
	}
	var req struct {
		Order string `json:"order"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil || req.Order == "" {
		writeError(w, http.StatusBadRequest, `request body must be JSON like {"order": "tmdb"}`)
		return
	}
	if !s.scanning.TryLock() {
		writeError(w, http.StatusConflict, "a scan or match is running; try again when it finishes")
		return
	}
	defer s.scanning.Unlock()
	n, err := s.opt.EpisodeOrders.Set(r.Context(), id, req.Order)
	if s.orderError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": req.Order, "episodes": n})
}

func (s *Server) orderError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, match.ErrNoTitle):
		writeError(w, http.StatusNotFound, "title not found")
	case errors.Is(err, match.ErrNotAShow):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusBadGateway, err.Error())
	}
	return true
}

// pathID reads a positive ID from the path.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad title ID")
		return 0, false
	}
	return id, true
}
