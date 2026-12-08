package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/JustinTDCT/CineVault/internal/artistinfo"
	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Music (Music spec): the Songs view, artist pages, song plays and
// playlists. Free; everything follows the person's library access and age
// limit.

// MusicStore keeps what music needs; nil turns these pages off.
type MusicStore interface {
	Songs(ctx context.Context, q catalog.SongQuery) ([]catalog.Song, int, error)
	RecordSongPlay(ctx context.Context, userID, versionID int64, seconds float64) error
	ArtistAlbumIDs(ctx context.Context, libraryID int64, name string, f catalog.TitleFilter) ([]catalog.ArtistAlbum, []int64, error)
	ArtistMBID(ctx context.Context, name string) (string, error)
	AlbumsToFill(ctx context.Context, name string) ([]catalog.AlbumToFill, error)
	SetAlbumType(ctx context.Context, titleID int64, releaseType, artistMBID string) error
	ArtistFolders(ctx context.Context, name string) ([]string, error)
	Artist(ctx context.Context, name string) (catalog.ArtistInfo, error)
	ArtistByID(ctx context.Context, id int64) (catalog.ArtistInfo, error)
	SaveArtist(ctx context.Context, a catalog.ArtistInfo) error
	TitlesInOrder(ctx context.Context, ids []int64) ([]catalog.Title, error)

	Playlists(ctx context.Context) ([]catalog.Playlist, error)
	Playlist(ctx context.Context, id int64) (catalog.Playlist, error)
	SavePlaylist(ctx context.Context, id int64, e catalog.PlaylistEdit) (int64, error)
	DeletePlaylist(ctx context.Context, id int64) error
	SetPlaylistMember(ctx context.Context, id int64, state string) error
	PlaylistItems(ctx context.Context, id int64) ([]catalog.PlaylistItem, error)
	AddPlaylistItems(ctx context.Context, id int64, trackIDs []int64, position int) (int, error)
	RemovePlaylistItem(ctx context.Context, id, itemID int64) (bool, error)
	OrderPlaylist(ctx context.Context, id int64, itemIDs []int64) error
	CopyPlaylist(ctx context.Context, id int64, e catalog.PlaylistEdit) (int64, error)
	TracksByPath(ctx context.Context, paths []string) (map[string]int64, error)
	TracksByFileName(ctx context.Context, names []string) (map[string][]int64, error)
	TrackByArtistTitle(ctx context.Context, artist, name string) (int64, error)
	ChannelPeople(ctx context.Context) ([]catalog.ChannelPerson, error)
}

// ArtistFinder finds an artist's photo and bio (artistinfo.Finder).
type ArtistFinder interface {
	Find(ctx context.Context, name, mbid string) (artistinfo.Info, error)
}

// AlbumTyper reads an album's type and artist ID from MusicBrainz by its
// release group; false when MusicBrainz has none.
type AlbumTyper func(ctx context.Context, releaseGroupID string) (releaseType, artistMBID string, ok bool, err error)

func (s *Server) musicRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/libraries/{id}/songs", s.librarySongs)
	mux.HandleFunc("GET /api/libraries/{id}/artists/{name}", s.artistPage)
	mux.HandleFunc("GET /api/artists/{id}/photo", s.artistPhoto)
	mux.HandleFunc("POST /api/versions/{id}/played", s.songPlayed)
	mux.HandleFunc("GET /api/playlists", s.listPlaylists)
	mux.HandleFunc("POST /api/playlists", s.savePlaylist)
	mux.HandleFunc("GET /api/playlists/people", s.playlistPeople)
	mux.HandleFunc("POST /api/playlists/import", s.importPlaylist)
	mux.HandleFunc("GET /api/playlists/{id}", s.getPlaylist)
	mux.HandleFunc("PUT /api/playlists/{id}", s.savePlaylist)
	mux.HandleFunc("DELETE /api/playlists/{id}", s.deletePlaylist)
	mux.HandleFunc("POST /api/playlists/{id}/items", s.addPlaylistItems)
	mux.HandleFunc("DELETE /api/playlists/{id}/items/{item}", s.removePlaylistItem)
	mux.HandleFunc("PUT /api/playlists/{id}/order", s.orderPlaylist)
	mux.HandleFunc("POST /api/playlists/{id}/copy", s.copyPlaylist)
	mux.HandleFunc("PUT /api/playlists/{id}/member", s.playlistMember)
}

func (s *Server) musicOff(w http.ResponseWriter) bool {
	if s.opt.Music == nil {
		writeError(w, http.StatusServiceUnavailable, "Music isn't available on this server.")
		return true
	}
	return false
}

// songQuery is the person's song query: their access, their plays.
func (s *Server) songQuery(r *http.Request) (catalog.SongQuery, error) {
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		return catalog.SongQuery{}, err
	}
	v := requestViewer(r)
	id, _, _ := me(r)
	return catalog.SongQuery{Access: f, UserID: id, ExplicitOK: v.All || v.RatingAllowed(catalog.RatingExplicit)}, nil
}

// localSongs points songs' covers at this server.
func (s *Server) localSongs(ss []catalog.Song) {
	for i := range ss {
		ss[i].PosterURL = s.img(ss[i].PosterURL)
	}
}

// musicLibrary is the request's library, when it's a music one.
func (s *Server) musicLibrary(w http.ResponseWriter, r *http.Request) (catalog.Library, bool) {
	if s.musicOff(w) {
		return catalog.Library{}, false
	}
	lib, ok := s.library(w, r)
	if !ok {
		return lib, false
	}
	if lib.MediaType != "music" {
		writeError(w, http.StatusBadRequest, "That isn't a music library.")
		return lib, false
	}
	if requestViewer(r).Level(lib.ID) == catalog.AccessNone {
		writeError(w, http.StatusNotFound, "library not found")
		return lib, false
	}
	return lib, true
}

// SongsPage is GET /api/libraries/{id}/songs.
type SongsPage struct {
	Songs []catalog.Song `json:"songs"`
	Total int            `json:"total"`
}

func (s *Server) librarySongs(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.musicLibrary(w, r)
	if !ok {
		return
	}
	q, err := s.songQuery(r)
	if err != nil {
		s.internalError(w, "read access", err)
		return
	}
	v := r.URL.Query()
	q.LibraryID = lib.ID
	q.Sort, q.Desc, q.Search, q.Artist = v.Get("sort"), v.Get("desc") == "true" || v.Get("desc") == "1", v.Get("q"), v.Get("artist")
	q.TitleID, _ = strconv.ParseInt(v.Get("title"), 10, 64)
	q.Offset, _ = strconv.Atoi(v.Get("offset"))
	q.Limit, _ = strconv.Atoi(v.Get("limit"))
	if q.Limit <= 0 {
		q.Limit = 200
	}
	switch q.Sort {
	case "", catalog.SongSortName, catalog.SongSortArtist, catalog.SongSortAlbum, catalog.SongSortYear, catalog.SongSortAdded,
		catalog.SongSortLength, catalog.SongSortPlays, catalog.SongSortRandom, "track":
	default:
		writeError(w, http.StatusBadRequest, "sort is name, artist, album, year, added, length, plays, random or track.")
		return
	}
	songs, total, err := s.opt.Music.Songs(r.Context(), q)
	if err != nil {
		s.internalError(w, "list songs", err)
		return
	}
	s.localSongs(songs)
	writeJSON(w, http.StatusOK, SongsPage{Songs: songs, Total: total})
}

// songPlayed is POST /api/versions/{id}/played {"seconds"}: a song play
// for the person (the player sends it at half the song or 4 minutes).
func (s *Server) songPlayed(w http.ResponseWriter, r *http.Request) {
	if s.musicOff(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad file ID")
		return
	}
	var body struct {
		Seconds float64 `json:"seconds"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body)
	if s.opt.Accounts != nil {
		if ok, err := s.versionVisible(r, id); err != nil {
			s.internalError(w, "check access", err)
			return
		} else if !ok {
			writeError(w, http.StatusNotFound, "No such file")
			return
		}
	}
	who, _, _ := me(r)
	if who != 0 {
		if err := s.opt.Music.RecordSongPlay(r.Context(), who, id, max(0, min(body.Seconds, 24*3600))); err != nil {
			s.internalError(w, "count the play", err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Artist pages ----

// ArtistSection is one group of an artist's albums.
type ArtistSection struct {
	ID     string          `json:"id"`
	Label  string          `json:"label"`
	Albums []catalog.Title `json:"albums"`
}

// ArtistPage is GET /api/libraries/{id}/artists/{name}.
type ArtistPage struct {
	Name       string          `json:"name"`
	ArtistID   int64           `json:"artist_id"`
	PhotoURL   string          `json:"photo_url,omitempty"`
	PhotoFrom  string          `json:"photo_from,omitempty"`
	Bio        string          `json:"bio,omitempty"`
	BioURL     string          `json:"bio_url,omitempty"`
	Sections   []ArtistSection `json:"sections"`
	AppearsOn  []catalog.Title `json:"appears_on"`
	MostPlayed []catalog.Song  `json:"most_played"`
	Songs      int             `json:"songs"`
	LookingUp  bool            `json:"looking_up"`
}

// The artist page's sections, in order (decision 1).
var artistSections = []struct{ id, label string }{
	{"albums", "Albums"}, {"eps", "EPs & singles"}, {"live", "Live"}, {"compilations", "Compilations"}, {"other", "Soundtracks & other"},
}

// sectionOf files an album by its MusicBrainz type; unknown types are
// albums.
func sectionOf(releaseType string) string {
	parts := strings.Split(releaseType, " · ")
	secondary := parts[1:]
	has := func(t string) bool {
		for _, s := range secondary {
			if s == t {
				return true
			}
		}
		return false
	}
	switch {
	case has("live"):
		return "live"
	case has("compilation"):
		return "compilations"
	case len(secondary) > 0:
		return "other" // soundtrack, remix, DJ-mix, demo, spokenword…
	case parts[0] == "ep" || parts[0] == "single":
		return "eps"
	case parts[0] == "" || parts[0] == "album":
		return "albums"
	}
	return "other" // broadcast, other
}

func (s *Server) artistPage(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.musicLibrary(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		s.internalError(w, "read access", err)
		return
	}
	own, appears, err := s.opt.Music.ArtistAlbumIDs(r.Context(), lib.ID, name, f)
	if err != nil {
		s.internalError(w, "list the artist's albums", err)
		return
	}
	if len(own) == 0 && len(appears) == 0 {
		writeError(w, http.StatusNotFound, "No albums by that artist here.")
		return
	}
	ids := make([]int64, 0, len(own)+len(appears))
	for _, a := range own {
		ids = append(ids, a.Title.ID)
	}
	ids = append(ids, appears...)
	titles, err := s.opt.Music.TitlesInOrder(r.Context(), ids)
	if err != nil {
		s.internalError(w, "load albums", err)
		return
	}
	s.listTitles(r, titles)
	byID := map[int64]catalog.Title{}
	for _, t := range titles {
		byID[t.ID] = t
	}
	page := ArtistPage{Name: name, AppearsOn: []catalog.Title{}, MostPlayed: []catalog.Song{}}
	sections := map[string][]catalog.Title{}
	for _, a := range own {
		t, ok := byID[a.Title.ID]
		if !ok {
			continue
		}
		if page.Name == name && t.Artist != "" {
			page.Name = t.Artist // as the albums spell it
		}
		page.Songs += a.Songs
		k := sectionOf(a.ReleaseType)
		sections[k] = append(sections[k], t)
	}
	for _, sec := range artistSections {
		if len(sections[sec.id]) > 0 {
			page.Sections = append(page.Sections, ArtistSection{ID: sec.id, Label: sec.label, Albums: sections[sec.id]})
		}
	}
	if page.Sections == nil {
		page.Sections = []ArtistSection{}
	}
	for _, id := range appears {
		if t, ok := byID[id]; ok {
			page.AppearsOn = append(page.AppearsOn, t)
		}
	}
	q, err := s.songQuery(r)
	if err != nil {
		s.internalError(w, "read access", err)
		return
	}
	if q.UserID != 0 {
		q.LibraryID, q.Artist, q.Sort, q.Desc, q.Limit = lib.ID, name, catalog.SongSortPlays, true, 10
		played, _, err := s.opt.Music.Songs(r.Context(), q)
		if err != nil {
			s.internalError(w, "list most played", err)
			return
		}
		for _, sg := range played {
			if sg.Plays > 0 {
				page.MostPlayed = append(page.MostPlayed, sg)
			}
		}
		s.localSongs(page.MostPlayed)
	}
	info, err := s.opt.Music.Artist(r.Context(), page.Name)
	if err != nil {
		s.internalError(w, "load the artist", err)
		return
	}
	page.ArtistID, page.Bio, page.BioURL, page.PhotoFrom = info.ID, info.Bio, info.BioURL, info.PhotoFrom
	switch info.PhotoFrom {
	case "folder":
		page.PhotoURL = "/api/artists/" + strconv.FormatInt(info.ID, 10) + "/photo"
	case "commons", "wikipedia":
		page.PhotoURL = s.img(info.PhotoURL)
	}
	page.LookingUp = s.lookUpArtist(info)
	writeJSON(w, http.StatusOK, page)
}

// artistLookups are the artists being looked up now (name key → true).
var artistLookups sync.Map

// lookUpArtist starts looking the artist up when it's due (never looked
// up, a month ago, or a day after an error), and reports whether a look-up
// is under way.
func (s *Server) lookUpArtist(a catalog.ArtistInfo) bool {
	key := strings.ToLower(a.Name)
	if _, busy := artistLookups.Load(key); busy {
		return true
	}
	due := a.LookedUpAt == nil || time.Since(*a.LookedUpAt) > 30*24*time.Hour ||
		(a.LookupError != "" && time.Since(*a.LookedUpAt) > 24*time.Hour)
	if !due {
		return false
	}
	if _, busy := artistLookups.LoadOrStore(key, true); busy {
		return true
	}
	go func() {
		defer artistLookups.Delete(key)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		s.lookUpArtistNow(ctx, a)
	}()
	return true
}

// lookUpArtistNow fills in the artist's album types, finds a photo in
// their folder, and their photo and bio online.
func (s *Server) lookUpArtistNow(ctx context.Context, a catalog.ArtistInfo) {
	log := s.opt.Log.With("artist", a.Name)
	if s.opt.AlbumTyper != nil {
		albums, err := s.opt.Music.AlbumsToFill(ctx, a.Name)
		if err != nil {
			log.Warn("music: albums to fill", "error", err)
		}
		for _, al := range albums {
			rt, artistID, _, err := s.opt.AlbumTyper(ctx, al.MBReleaseGroupID)
			if err != nil {
				log.Info("music: album type", "title_id", al.TitleID, "error", err)
				break // MusicBrainz is busy or away: next time
			}
			if err := s.opt.Music.SetAlbumType(ctx, al.TitleID, rt, artistID); err != nil {
				log.Warn("music: save album type", "error", err)
			}
		}
	}
	out := a
	out.LookupError, out.PhotoFrom, out.PhotoPath, out.PhotoURL = "", "", "", ""
	if folders, err := s.opt.Music.ArtistFolders(ctx, a.Name); err == nil {
		if p := artistPhotoIn(folders, a.Name); p != "" {
			out.PhotoFrom, out.PhotoPath = "folder", p
		}
	}
	if s.opt.Artists != nil {
		mbid, _ := s.opt.Music.ArtistMBID(ctx, a.Name)
		if mbid == "" {
			mbid = a.MBID
		}
		info, err := s.opt.Artists.Find(ctx, a.Name, mbid)
		switch {
		case errors.Is(err, artistinfo.ErrUnknown):
			out.LookupError = err.Error()
		case err != nil:
			out.LookupError = err.Error()
			log.Info("music: artist look-up", "error", err)
		}
		if info.MBID != "" {
			out.MBID = info.MBID
		}
		out.Wikidata, out.Bio, out.BioURL = info.Wikidata, info.Bio, info.BioURL
		if out.PhotoFrom == "" && info.PhotoURL != "" {
			out.PhotoFrom, out.PhotoURL = info.PhotoFrom, info.PhotoURL
		}
	}
	if err := s.opt.Music.SaveArtist(ctx, out); err != nil {
		log.Warn("music: save artist", "error", err)
	}
}

var discFolder = regexp.MustCompile(`(?i)^(cd|disc|disk)[ _-]*\d+$`)

// Photo file names looked for in an artist's folder.
var artistPhotoNames = []string{"artist.jpg", "artist.jpeg", "artist.png", "folder.jpg", "folder.jpeg", "folder.png", "photo.jpg", "photo.png"}

// artistPhotoIn finds a photo in the artist's folder: the folder above an
// album's (past a "CD 1" folder), when that folder is named for the artist.
func artistPhotoIn(files []string, artist string) string {
	seen := map[string]bool{}
	for _, f := range files {
		album := filepath.Dir(f)
		if discFolder.MatchString(filepath.Base(album)) {
			album = filepath.Dir(album)
		}
		dir := filepath.Dir(album)
		if seen[dir] || !sameName(filepath.Base(dir), artist) {
			continue
		}
		seen[dir] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, want := range artistPhotoNames {
			for _, e := range entries {
				if !e.IsDir() && strings.EqualFold(e.Name(), want) {
					return filepath.Join(dir, e.Name())
				}
			}
		}
	}
	return ""
}

// sameName: equal ignoring case, spaces and punctuation.
func sameName(a, b string) bool {
	key := func(s string) string {
		var out strings.Builder
		for _, r := range strings.ToLower(s) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out.WriteRune(r)
			}
		}
		return out.String()
	}
	return key(a) != "" && key(a) == key(b)
}

// artistPhoto serves a photo from the artist's folder.
func (s *Server) artistPhoto(w http.ResponseWriter, r *http.Request) {
	if s.musicOff(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad artist ID")
		return
	}
	a, err := s.opt.Music.ArtistByID(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) || (err == nil && (a.PhotoFrom != "folder" || a.PhotoPath == "")) {
		writeError(w, http.StatusNotFound, "No photo")
		return
	}
	if err != nil {
		s.internalError(w, "load the artist", err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, a.PhotoPath)
}
