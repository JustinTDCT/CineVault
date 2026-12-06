package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/subfetch"
	"github.com/JustinTDCT/CineVault/internal/subtitles"
)

// Subtitles (SUB-01): a video's tracks, inside the file and beside it, and
// each text track as WebVTT. Picture-based tracks are burned in by
// POST /api/playback with "burn_subtitle".

func (s *Server) subtitleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/versions/{id}/subtitles", s.listSubtitles)
	mux.HandleFunc("GET /api/versions/{id}/subtitles/{track}", s.subtitleVTT)
}

// subtitleVersion loads the file a subtitle request names.
func (s *Server) subtitleVersion(w http.ResponseWriter, r *http.Request) (catalog.Version, bool) {
	pb := s.opt.Playback
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if pb == nil || pb.Subtitles == nil || err != nil || id <= 0 {
		http.NotFound(w, r)
		return catalog.Version{}, false
	}
	v, err := pb.Versions.Version(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "file not found")
		return v, false
	}
	if err != nil {
		s.internalError(w, "load file", err)
		return v, false
	}
	if v.Missing {
		writeError(w, http.StatusConflict, "this file is missing from disk")
		return v, false
	}
	return v, true
}

// listSubtitles is GET /api/versions/{id}/subtitles: [{"id": "s0",
// "label": "English · SDH", "language": "eng", "codec": "subrip", "text":
// true, ...}]. "text": false tracks are pictures, shown by burning them in.
func (s *Server) listSubtitles(w http.ResponseWriter, r *http.Request) {
	v, ok := s.subtitleVersion(w, r)
	if !ok {
		return
	}
	ts, err := s.subtitleTracks(r.Context(), v)
	if err != nil {
		s.opt.Log.Warn("subtitles", "file", v.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "couldn't read this file's subtitles")
		return
	}
	if ts == nil {
		ts = []subtitles.Track{}
	}
	writeJSON(w, http.StatusOK, ts)
}

// subtitleVTT is GET /api/versions/{id}/subtitles/{track}: the track as
// WebVTT, made on first use (a track inside a big file takes a while).
func (s *Server) subtitleVTT(w http.ResponseWriter, r *http.Request) {
	v, ok := s.subtitleVersion(w, r)
	if !ok {
		return
	}
	f := s.opt.Playback.Subtitles
	ts, err := s.subtitleTracks(r.Context(), v)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "couldn't read this file's subtitles")
		return
	}
	t, found := subtitles.Find(ts, r.PathValue("track"))
	if !found {
		writeError(w, http.StatusNotFound, "no such subtitle track")
		return
	}
	path, err := f.VTT(r.Context(), v.ID, v.SizeBytes, v.Path, t)
	switch {
	case errors.Is(err, subtitles.ErrNotText):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case r.Context().Err() != nil:
		return
	case err != nil:
		s.opt.Log.Warn("subtitles", "file", v.Path, "track", t.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "couldn't turn these subtitles into WebVTT")
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, path)
}

// subtitleTracks lists a file's tracks with its downloaded subtitles: those
// kept in the data folder are added, and those beside the video are marked.
func (s *Server) subtitleTracks(ctx context.Context, v catalog.Version) ([]subtitles.Track, error) {
	var downloads []catalog.SubtitleDownload
	if sd := s.opt.SubtitleDownloads; sd != nil {
		ds, err := sd.Store.SubtitleDownloads(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		downloads = ds
	}
	ts, err := s.opt.Playback.Subtitles.List(ctx, v.Path, subfetch.Tracks(downloads, v.Path)...)
	if err != nil {
		return nil, err
	}
	for i := range ts {
		for _, d := range downloads {
			if ts[i].Path() == d.Path || ts[i].ID == fmt.Sprintf("d%d", d.ID) {
				ts[i].Downloaded, ts[i].DownloadID = true, d.ID
			}
		}
	}
	return ts, nil
}
