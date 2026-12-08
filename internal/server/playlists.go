package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Playlists (Music spec, decision 2) work like channels: a person's own,
// shared with everyone or picked people (guests only when picked), or
// server-wide (made by an admin, hidden per person). A playlist shows only
// the songs the person may play.

// PlaylistsPage is GET /api/playlists.
type PlaylistsPage struct {
	Playlists []catalog.Playlist `json:"playlists"`
	Offered   []catalog.Playlist `json:"offered"`
	Hidden    []catalog.Playlist `json:"hidden"`
}

// sortPlaylists works out each playlist's place for the person, like
// channelsFor.
func (s *Server) sortPlaylists(r *http.Request, all []catalog.Playlist) PlaylistsPage {
	id, admin, guest := me(r)
	return sortPlaylistsFor(all, id, admin, guest)
}

func sortPlaylistsFor(all []catalog.Playlist, id int64, admin, guest bool) PlaylistsPage {
	page := PlaylistsPage{Playlists: []catalog.Playlist{}, Offered: []catalog.Playlist{}, Hidden: []catalog.Playlist{}}
	for _, p := range all {
		p = forPerson(p, id, admin, guest)
		switch {
		case p.Hidden:
			page.Hidden = append(page.Hidden, p)
		case p.Mine || p.Added || p.Scope == catalog.ChannelServer:
			page.Playlists = append(page.Playlists, p)
		case offeredTo(p, id, guest):
			page.Offered = append(page.Offered, p)
		}
	}
	return page
}

func forPerson(p catalog.Playlist, id int64, admin, guest bool) catalog.Playlist {
	p.Mine = id == 0 || p.OwnerID == id
	p.Editable = p.Mine || (p.Scope == catalog.ChannelServer && admin)
	p.Hidden = p.Scope == catalog.ChannelServer && p.Member == "hidden"
	p.Added = !p.Mine && p.Scope == catalog.ChannelShared && p.Member == "added" && offeredTo(p, id, guest)
	if p.Picks == nil {
		p.Picks = []int64{}
	}
	return p
}

func offeredTo(p catalog.Playlist, id int64, guest bool) bool {
	return p.Scope == catalog.ChannelShared && (slices.Contains(p.Picks, id) || (p.ShareWith == "everyone" && !guest))
}

// canSee: the person has the playlist, or is offered it.
func canSee(p catalog.Playlist, id int64, guest bool) bool {
	return p.Mine || p.Scope == catalog.ChannelServer || offeredTo(p, id, guest)
}

// withCovers fills up to 4 album covers per playlist.
func (s *Server) withCovers(r *http.Request, ps ...[]catalog.Playlist) {
	var ids []int64
	for _, list := range ps {
		for _, p := range list {
			ids = append(ids, p.CoverIDs...)
		}
	}
	if len(ids) == 0 {
		return
	}
	titles, err := s.opt.Music.TitlesInOrder(r.Context(), ids)
	if err != nil {
		return
	}
	s.localTitles(titles)
	cover := map[int64]string{}
	for _, t := range titles {
		switch {
		case t.PosterURL != "":
			cover[t.ID] = t.PosterURL
		case t.CoverVersionID != 0:
			cover[t.ID] = "/api/versions/" + strconv.FormatInt(t.CoverVersionID, 10) + "/cover"
		}
	}
	for _, list := range ps {
		for i := range list {
			list[i].Covers = []string{}
			for _, id := range list[i].CoverIDs {
				if c := cover[id]; c != "" {
					list[i].Covers = append(list[i].Covers, c)
				}
			}
		}
	}
}

func (s *Server) listPlaylists(w http.ResponseWriter, r *http.Request) {
	if s.musicOff(w) {
		return
	}
	all, err := s.opt.Music.Playlists(r.Context())
	if err != nil {
		s.internalError(w, "list playlists", err)
		return
	}
	page := s.sortPlaylists(r, all)
	s.withCovers(r, page.Playlists, page.Offered, page.Hidden)
	writeJSON(w, http.StatusOK, page)
}

// playlist is the request's playlist, when the person may see it.
func (s *Server) playlist(w http.ResponseWriter, r *http.Request) (catalog.Playlist, bool) {
	if s.musicOff(w) {
		return catalog.Playlist{}, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad playlist ID")
		return catalog.Playlist{}, false
	}
	p, err := s.opt.Music.Playlist(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such playlist")
		return p, false
	}
	if err != nil {
		s.internalError(w, "load the playlist", err)
		return p, false
	}
	who, admin, guest := me(r)
	p = forPerson(p, who, admin, guest)
	if !canSee(p, who, guest) {
		writeError(w, http.StatusNotFound, "No such playlist")
		return p, false
	}
	return p, true
}

func (s *Server) editablePlaylist(w http.ResponseWriter, r *http.Request) (catalog.Playlist, bool) {
	p, ok := s.playlist(w, r)
	if ok && !p.Editable {
		writeError(w, http.StatusForbidden, "Only the person who made this playlist can change it. Make a copy to change your own.")
		return p, false
	}
	return p, ok
}

// PlaylistView is GET /api/playlists/{id}: the playlist and its entries;
// an entry the person can't play here has no song.
type PlaylistView struct {
	Playlist    catalog.Playlist       `json:"playlist"`
	Items       []catalog.PlaylistItem `json:"items"`
	Unavailable int                    `json:"unavailable"`
}

func (s *Server) playlistView(w http.ResponseWriter, r *http.Request, p catalog.Playlist) {
	items, err := s.opt.Music.PlaylistItems(r.Context(), p.ID)
	if err != nil {
		s.internalError(w, "list the playlist", err)
		return
	}
	view := PlaylistView{Playlist: p, Items: items}
	if len(items) > 0 {
		q, err := s.songQuery(r)
		if err != nil {
			s.internalError(w, "read access", err)
			return
		}
		ids := make([]int64, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.TrackID)
		}
		q.TrackIDs, q.Limit = ids, 1000
		songs, _, err := s.opt.Music.Songs(r.Context(), q)
		if err != nil {
			s.internalError(w, "list the playlist's songs", err)
			return
		}
		s.localSongs(songs)
		byTrack := map[int64]*catalog.Song{}
		for i := range songs {
			byTrack[songs[i].TrackID] = &songs[i]
		}
		for i := range view.Items {
			if sg := byTrack[view.Items[i].TrackID]; sg != nil {
				view.Items[i].Song = sg
			} else {
				view.Unavailable++
			}
		}
	}
	if view.Items == nil {
		view.Items = []catalog.PlaylistItem{}
	}
	list := []catalog.Playlist{view.Playlist}
	s.withCovers(r, list)
	view.Playlist = list[0]
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) getPlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := s.playlist(w, r)
	if ok {
		s.playlistView(w, r, p)
	}
}

// playlistBody is what POST /api/playlists and PUT /api/playlists/{id} take.
type playlistBody struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Scope       string  `json:"scope"`
	ShareWith   string  `json:"share_with"`
	Picks       []int64 `json:"picks"`
	// New playlists: songs to start with.
	TrackIDs []int64 `json:"track_ids"`
}

// edit checks a body and makes the playlist's settings from it.
func playlistEdit(w http.ResponseWriter, r *http.Request, b playlistBody) (catalog.PlaylistEdit, bool) {
	b.Name, b.Description = strings.TrimSpace(b.Name), strings.TrimSpace(b.Description)
	if b.Name == "" || len(b.Name) > 100 {
		writeError(w, http.StatusBadRequest, "Give the playlist a name (up to 100 characters).")
		return catalog.PlaylistEdit{}, false
	}
	if len(b.Description) > 2000 {
		writeError(w, http.StatusBadRequest, "The description is too long (2,000 characters at most).")
		return catalog.PlaylistEdit{}, false
	}
	who, admin, guest := me(r)
	e := catalog.PlaylistEdit{Name: b.Name, Description: b.Description, OwnerID: who, Scope: b.Scope, ShareWith: b.ShareWith, Picks: b.Picks}
	switch e.Scope {
	case "", catalog.ChannelPersonal:
		e.Scope = catalog.ChannelPersonal
	case catalog.ChannelShared:
		if guest {
			writeError(w, http.StatusForbidden, "Guests keep their playlists to themselves.")
			return e, false
		}
	case catalog.ChannelServer:
		if !admin {
			writeError(w, http.StatusForbidden, "Only an admin can make a playlist for everyone on this server.")
			return e, false
		}
		e.OwnerID = 0
	default:
		writeError(w, http.StatusBadRequest, "scope is personal, shared or server.")
		return e, false
	}
	if e.ShareWith != "picked" {
		e.ShareWith = "everyone"
	}
	return e, true
}

func (s *Server) savePlaylist(w http.ResponseWriter, r *http.Request) {
	if s.musicOff(w) {
		return
	}
	var body playlistBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Send the playlist as JSON: name, description, scope…")
		return
	}
	e, ok := playlistEdit(w, r, body)
	if !ok {
		return
	}
	var id int64
	if r.PathValue("id") != "" {
		old, ok := s.editablePlaylist(w, r)
		if !ok {
			return
		}
		id = old.ID
		if old.Scope == catalog.ChannelServer {
			e.OwnerID = 0
		} else if e.Scope != catalog.ChannelServer {
			e.OwnerID = old.OwnerID
		}
	}
	id, err := s.opt.Music.SavePlaylist(r.Context(), id, e)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such playlist")
		return
	}
	if err != nil {
		s.internalError(w, "save the playlist", err)
		return
	}
	if r.PathValue("id") == "" && len(body.TrackIDs) > 0 {
		if _, err := s.opt.Music.AddPlaylistItems(r.Context(), id, body.TrackIDs, -1); err != nil {
			s.internalError(w, "add songs", err)
			return
		}
	}
	s.playlistSaved(w, r, id)
}

// playlistSaved answers the playlist as it is now.
func (s *Server) playlistSaved(w http.ResponseWriter, r *http.Request, id int64) {
	p, err := s.opt.Music.Playlist(r.Context(), id)
	if err != nil {
		s.internalError(w, "load the playlist", err)
		return
	}
	who, admin, guest := me(r)
	s.playlistView(w, r, forPerson(p, who, admin, guest))
}

func (s *Server) deletePlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := s.editablePlaylist(w, r)
	if !ok {
		return
	}
	if err := s.opt.Music.DeletePlaylist(r.Context(), p.ID); err != nil {
		s.internalError(w, "delete the playlist", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) addPlaylistItems(w http.ResponseWriter, r *http.Request) {
	p, ok := s.editablePlaylist(w, r)
	if !ok {
		return
	}
	var body struct {
		TrackIDs []int64 `json:"track_ids"`
		Position *int    `json:"position"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil || len(body.TrackIDs) == 0 || len(body.TrackIDs) > 5000 {
		writeError(w, http.StatusBadRequest, `Send {"track_ids": [...]} (up to 5,000), and "position" to put them somewhere other than the end.`)
		return
	}
	pos := -1
	if body.Position != nil {
		pos = *body.Position
	}
	if _, err := s.opt.Music.AddPlaylistItems(r.Context(), p.ID, body.TrackIDs, pos); err != nil {
		s.internalError(w, "add songs", err)
		return
	}
	s.playlistSaved(w, r, p.ID)
}

func (s *Server) removePlaylistItem(w http.ResponseWriter, r *http.Request) {
	p, ok := s.editablePlaylist(w, r)
	if !ok {
		return
	}
	item, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil || item <= 0 {
		writeError(w, http.StatusBadRequest, "Bad entry ID")
		return
	}
	found, err := s.opt.Music.RemovePlaylistItem(r.Context(), p.ID, item)
	if err != nil {
		s.internalError(w, "remove the song", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "That song isn't in this playlist.")
		return
	}
	s.playlistSaved(w, r, p.ID)
}

func (s *Server) orderPlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := s.editablePlaylist(w, r)
	if !ok {
		return
	}
	var body struct {
		ItemIDs []int64 `json:"item_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"item_ids": [...]} in the new order.`)
		return
	}
	if err := s.opt.Music.OrderPlaylist(r.Context(), p.ID, body.ItemIDs); err != nil {
		s.internalError(w, "reorder the playlist", err)
		return
	}
	s.playlistSaved(w, r, p.ID)
}

func (s *Server) copyPlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := s.playlist(w, r)
	if !ok {
		return
	}
	who, _, _ := me(r)
	name := p.Name + " (copy)"
	if len(name) > 100 {
		name = name[:100]
	}
	id, err := s.opt.Music.CopyPlaylist(r.Context(), p.ID, catalog.PlaylistEdit{Name: name, Description: p.Description,
		OwnerID: who, Scope: catalog.ChannelPersonal, ShareWith: "everyone"})
	if err != nil {
		s.internalError(w, "copy the playlist", err)
		return
	}
	s.playlistSaved(w, r, id)
}

func (s *Server) playlistMember(w http.ResponseWriter, r *http.Request) {
	p, ok := s.playlist(w, r)
	if !ok {
		return
	}
	var body struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil ||
		(body.State != "" && body.State != "added" && body.State != "hidden") {
		writeError(w, http.StatusBadRequest, `Send {"state": "added", "hidden" or ""}.`)
		return
	}
	if p.Mine {
		writeError(w, http.StatusBadRequest, "That's your own playlist.")
		return
	}
	if err := s.opt.Music.SetPlaylistMember(r.Context(), p.ID, body.State); err != nil {
		s.internalError(w, "change your playlists", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) playlistPeople(w http.ResponseWriter, r *http.Request) {
	if s.musicOff(w) {
		return
	}
	people, err := s.opt.Music.ChannelPeople(r.Context())
	if err != nil {
		s.internalError(w, "list people", err)
		return
	}
	id, _, _ := me(r)
	out := []catalog.ChannelPerson{}
	for _, p := range people {
		if p.ID != id {
			out = append(out, p)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- M3U import ----

// M3UEntry is one song line of an M3U, with what #EXTINF said about it.
type M3UEntry struct {
	Path   string
	Artist string
	Title  string
}

// ParseM3U reads an M3U or M3U8 playlist: file lines, with "#EXTINF:secs,
// Artist - Title" before them when present.
func ParseM3U(text string) []M3UEntry {
	var out []M3UEntry
	var pending M3UEntry
	sc := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(text, "\uFEFF")))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
		case strings.HasPrefix(strings.ToUpper(line), "#EXTINF:"):
			pending = M3UEntry{}
			if i := strings.Index(line, ","); i >= 0 {
				info := strings.TrimSpace(line[i+1:])
				if a, t, ok := strings.Cut(info, " - "); ok {
					pending.Artist, pending.Title = strings.TrimSpace(a), strings.TrimSpace(t)
				} else {
					pending.Title = info
				}
			}
		case strings.HasPrefix(line, "#"):
		default:
			e := pending
			e.Path = line
			if strings.HasPrefix(strings.ToLower(e.Path), "file://") {
				e.Path = strings.TrimPrefix(e.Path[len("file://"):], "localhost")
			}
			out = append(out, e)
			pending = M3UEntry{}
		}
	}
	return out
}

// ImportResult is POST /api/playlists/import's answer.
type ImportResult struct {
	PlaylistView
	Matched int      `json:"matched"`
	Missed  []string `json:"missed"`
}

func (s *Server) importPlaylist(w http.ResponseWriter, r *http.Request) {
	if s.musicOff(w) {
		return
	}
	var body struct {
		Name string `json:"name"`
		M3U  string `json:"m3u"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&body); err != nil || strings.TrimSpace(body.M3U) == "" {
		writeError(w, http.StatusBadRequest, `Send {"name", "m3u": the file's text} (4 MB at most).`)
		return
	}
	entries := ParseM3U(body.M3U)
	if len(entries) == 0 {
		writeError(w, http.StatusBadRequest, "That file has no songs in it.")
		return
	}
	if len(entries) > 5000 {
		writeError(w, http.StatusBadRequest, "That playlist is too long (5,000 songs at most).")
		return
	}
	e, ok := playlistEdit(w, r, playlistBody{Name: body.Name})
	if !ok {
		return
	}
	paths := make([]string, 0, len(entries))
	names := make([]string, 0, len(entries))
	for _, en := range entries {
		p := strings.ReplaceAll(en.Path, "\\", "/")
		paths = append(paths, en.Path, p)
		names = append(names, strings.ToLower(path.Base(p)))
	}
	ctx := r.Context()
	byPath, err := s.opt.Music.TracksByPath(ctx, paths)
	if err != nil {
		s.internalError(w, "match the playlist", err)
		return
	}
	byName, err := s.opt.Music.TracksByFileName(ctx, names)
	if err != nil {
		s.internalError(w, "match the playlist", err)
		return
	}
	var ids []int64
	var missed []string
	for _, en := range entries {
		p := strings.ReplaceAll(en.Path, "\\", "/")
		id := byPath[en.Path]
		if id == 0 {
			id = byPath[p]
		}
		if id == 0 {
			if c := byName[strings.ToLower(path.Base(p))]; len(c) == 1 {
				id = c[0]
			}
		}
		if id == 0 && en.Title != "" {
			if id, err = s.opt.Music.TrackByArtistTitle(ctx, en.Artist, en.Title); err != nil {
				s.internalError(w, "match the playlist", err)
				return
			}
		}
		if id == 0 {
			label := en.Path
			if en.Title != "" {
				label = strings.Trim(en.Artist+" – "+en.Title, " –")
			}
			missed = append(missed, label)
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "None of the playlist's songs are in your music libraries.")
		return
	}
	id, err := s.opt.Music.SavePlaylist(ctx, 0, e)
	if err == nil {
		_, err = s.opt.Music.AddPlaylistItems(ctx, id, ids, -1)
	}
	if err != nil {
		s.internalError(w, "save the playlist", err)
		return
	}
	// Answer the new playlist with what matched and what didn't.
	rec := &captureWriter{header: http.Header{}}
	s.playlistSaved(rec, r, id)
	var view PlaylistView
	if err := json.Unmarshal(rec.body, &view); err != nil {
		s.internalError(w, "load the playlist", err)
		return
	}
	if missed == nil {
		missed = []string{}
	}
	writeJSON(w, http.StatusOK, ImportResult{PlaylistView: view, Matched: len(ids), Missed: missed})
}

// captureWriter keeps a handler's answer to use inside another.
type captureWriter struct {
	header http.Header
	code   int
	body   []byte
}

func (c *captureWriter) Header() http.Header  { return c.header }
func (c *captureWriter) WriteHeader(code int) { c.code = code }
func (c *captureWriter) Write(b []byte) (int, error) {
	c.body = append(c.body, b...)
	return len(b), nil
}
