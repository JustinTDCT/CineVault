package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/subfetch"
	"github.com/JustinTDCT/CineVault/internal/subtitles"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

// SubtitleDownloads is Settings → Subtitles and Find subtitles… (Subtitle
// downloads spec), for servers with a CineVault Cache subscription.
type SubtitleDownloads struct {
	Settings func(ctx context.Context) (subfetch.Settings, error)
	Save     func(ctx context.Context, s subfetch.Settings) error
	Fetcher  *subfetch.Fetcher
	Store    SubtitleDownloadStore
	Worker   *subfetch.Worker
	// Subscribed reports whether the server has a cache subscription.
	Subscribed func() bool
}

// SubtitleDownloadStore is what the endpoints read.
type SubtitleDownloadStore interface {
	SubtitleTarget(ctx context.Context, versionID int64, serverLanguages []string) (catalog.SubtitleTarget, error)
	SubtitleDownloads(ctx context.Context, versionID int64) ([]catalog.SubtitleDownload, error)
	SubtitleCounts(ctx context.Context, serverLanguages []string) (catalog.SubtitleCounts, error)
	ForgetSubtitleWants(ctx context.Context, versionID int64) error
}

// SubtitleLanguage is one language the pickers offer.
type SubtitleLanguage struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// SubtitleSettingsView is GET /api/settings/subtitles.
type SubtitleSettingsView struct {
	Settings   subfetch.Settings       `json:"settings"`
	Subscribed bool                    `json:"subscribed"`
	Provider   string                  `json:"provider"`
	Counts     *catalog.SubtitleCounts `json:"counts,omitempty"`
	Worker     *subfetch.Status        `json:"worker,omitempty"`
	Languages  []SubtitleLanguage      `json:"languages"`
}

func (s *Server) subtitleDownloadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/subtitles", s.getSubtitleSettings)
	mux.HandleFunc("PUT /api/settings/subtitles", s.putSubtitleSettings)
	mux.HandleFunc("POST /api/settings/subtitles/retry", s.retrySubtitles)
	mux.HandleFunc("GET /api/versions/{id}/subtitles/search", s.searchSubtitles)
	mux.HandleFunc("POST /api/versions/{id}/subtitles/downloads", s.downloadSubtitle)
	mux.HandleFunc("DELETE /api/versions/{id}/subtitles/downloads/{download}", s.removeSubtitle)
}

func (s *Server) subtitleDLOff(w http.ResponseWriter) bool {
	if s.opt.SubtitleDownloads == nil {
		writeError(w, http.StatusNotFound, "Subtitle downloads aren't available on this server")
		return true
	}
	return false
}

// getSubtitleSettings is GET /api/settings/subtitles: the settings, whether
// downloads can happen (a subscription), and how the job stands.
func (s *Server) getSubtitleSettings(w http.ResponseWriter, r *http.Request) {
	if s.subtitleDLOff(w) {
		return
	}
	sd := s.opt.SubtitleDownloads
	st, err := sd.Settings(r.Context())
	if err != nil {
		s.internalError(w, "subtitle settings", err)
		return
	}
	v := SubtitleSettingsView{Settings: st, Subscribed: sd.Subscribed(), Provider: "OpenSubtitles", Languages: subtitleLanguages()}
	if c, err := sd.Store.SubtitleCounts(r.Context(), st.Languages); err == nil {
		v.Counts = &c
	} else {
		s.opt.Log.Warn("subtitle counts", "error", err)
	}
	if sd.Worker != nil {
		ws := sd.Worker.Status()
		v.Worker = &ws
	}
	writeJSON(w, http.StatusOK, v)
}

// putSubtitleSettings is PUT /api/settings/subtitles with the whole settings.
func (s *Server) putSubtitleSettings(w http.ResponseWriter, r *http.Request) {
	if s.subtitleDLOff(w) {
		return
	}
	var st subfetch.Settings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&st); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"languages": ["eng"], "auto": true, "sdh": "prefer|avoid|either", "forced": false, "sync": true}`)
		return
	}
	st, err := st.Clean()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sd := s.opt.SubtitleDownloads
	if err := sd.Save(r.Context(), st); err != nil {
		s.internalError(w, "save subtitle settings", err)
		return
	}
	if sd.Worker != nil {
		sd.Worker.Wake()
	}
	s.getSubtitleSettings(w, r)
}

// retrySubtitles is POST /api/settings/subtitles/retry: search again now for
// everything not found so far.
func (s *Server) retrySubtitles(w http.ResponseWriter, r *http.Request) {
	if s.subtitleDLOff(w) {
		return
	}
	sd := s.opt.SubtitleDownloads
	if err := sd.Store.ForgetSubtitleWants(r.Context(), 0); err != nil {
		s.internalError(w, "retry subtitles", err)
		return
	}
	if sd.Worker != nil {
		sd.Worker.Wake()
	}
	w.WriteHeader(http.StatusNoContent)
}

// subtitleTarget loads the file a request names, as a subtitle target.
func (s *Server) subtitleTarget(w http.ResponseWriter, r *http.Request) (catalog.SubtitleTarget, subfetch.Settings, bool) {
	sd := s.opt.SubtitleDownloads
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return catalog.SubtitleTarget{}, subfetch.Settings{}, false
	}
	st, err := sd.Settings(r.Context())
	if err != nil {
		s.internalError(w, "subtitle settings", err)
		return catalog.SubtitleTarget{}, st, false
	}
	t, err := sd.Store.SubtitleTarget(r.Context(), id, st.Languages)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Subtitles can be found for matched movies and episodes only (not personal or adult libraries)")
		return t, st, false
	}
	if err != nil {
		s.internalError(w, "load file", err)
		return t, st, false
	}
	return t, st, true
}

// searchSubtitles is GET /api/versions/{id}/subtitles/search?languages=eng,spa
// (default: the file's wanted languages): results scored for this file,
// best first, each with its reasons.
func (s *Server) searchSubtitles(w http.ResponseWriter, r *http.Request) {
	if s.subtitleDLOff(w) {
		return
	}
	t, st, ok := s.subtitleTarget(w, r)
	if !ok {
		return
	}
	langs := t.Languages
	if q := r.URL.Query().Get("languages"); q != "" {
		langs = nil
		for _, l := range strings.Split(q, ",") {
			if c := subtitles.Code(l); c != "" {
				langs = append(langs, c)
			}
		}
	}
	if len(langs) == 0 {
		writeError(w, http.StatusBadRequest, "Choose a language (Settings → Subtitles, or ?languages=eng)")
		return
	}
	res, err := s.opt.SubtitleDownloads.Fetcher.Search(r.Context(), t, langs, subfetch.Preferences{SDH: st.SDH})
	if err != nil {
		s.subtitleCacheError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": res, "min_auto_score": subfetch.MinAutoScore})
}

// downloadSubtitle is POST /api/versions/{id}/subtitles/downloads with a
// result from the search: it downloads, syncs when sync is on, saves it
// and returns the download.
func (s *Server) downloadSubtitle(w http.ResponseWriter, r *http.Request) {
	if s.subtitleDLOff(w) {
		return
	}
	t, st, ok := s.subtitleTarget(w, r)
	if !ok {
		return
	}
	var res subfetch.Scored
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&res); err != nil ||
		(cacheapi.SubtitleDownload{ID: res.ID}).Validate() != nil || subtitles.Code(res.Language) == "" {
		writeError(w, http.StatusBadRequest, "Send one result from the search")
		return
	}
	res.Language = subtitles.Code(res.Language)
	d, err := s.opt.SubtitleDownloads.Fetcher.Download(r.Context(), t, res, st.Sync, true)
	if err != nil {
		s.subtitleCacheError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// removeSubtitle is DELETE /api/versions/{id}/subtitles/downloads/{download}.
func (s *Server) removeSubtitle(w http.ResponseWriter, r *http.Request) {
	if s.subtitleDLOff(w) {
		return
	}
	vid, err1 := strconv.ParseInt(r.PathValue("id"), 10, 64)
	did, err2 := strconv.ParseInt(r.PathValue("download"), 10, 64)
	if err1 != nil || err2 != nil {
		http.NotFound(w, r)
		return
	}
	err := s.opt.SubtitleDownloads.Fetcher.Remove(r.Context(), vid, did)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such download")
		return
	}
	if err != nil {
		s.internalError(w, "remove subtitle", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) subtitleCacheError(w http.ResponseWriter, err error) {
	var e *cacheapi.Error
	switch {
	case errors.Is(err, subfetch.ErrNotSubscribed):
		writeError(w, http.StatusPaymentRequired, err.Error())
	case cacheapi.IsQuota(err):
		writeError(w, http.StatusTooManyRequests, "The CineVault Cache's subtitle downloads are used up for now; try again later.")
	case errors.As(err, &e) && e.Code == cacheapi.CodeSubtitlesUnavailable:
		writeError(w, http.StatusServiceUnavailable, "The CineVault Cache hasn't set up subtitle downloads yet.")
	case cacheapi.IsAuth(err) || cacheapi.IsInactive(err):
		writeError(w, http.StatusPaymentRequired, "The CineVault Cache subscription isn't active: "+err.Error())
	default:
		s.opt.Log.Warn("subtitles from the cache", "error", err)
		writeError(w, http.StatusBadGateway, "The CineVault Cache didn't answer; try again later.")
	}
}

// subtitleLanguages are the languages offered in pickers, by name.
func subtitleLanguages() []SubtitleLanguage {
	var out []SubtitleLanguage
	for _, c := range subtitles.Codes() {
		out = append(out, SubtitleLanguage{Code: c, Name: subtitles.Name(c)})
	}
	return out
}

// subtitleLanguageList reads a library's "subtitle_languages": null (the
// server's) or a list of languages; msg says what's wrong.
func subtitleLanguageList(raw json.RawMessage) ([]string, string) {
	if string(raw) == "null" {
		return nil, ""
	}
	var in []string
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, `"subtitle_languages" is null or a list like ["eng", "spa"]`
	}
	st, err := subfetch.Settings{Languages: in}.Clean()
	if err != nil {
		return nil, err.Error()
	}
	return st.Languages, ""
}
