package server

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// maxFolders caps one listing.
const maxFolders = 2000

// folderPlaces are where the folder picker offers to start, when they exist.
var folderPlaces = []string{"/mnt", "/media", "/srv", "/home", "/"}

type folderList struct {
	Path string `json:"path"`
	// Parent is "" at the root.
	Parent  string   `json:"parent"`
	Folders []string `json:"folders"`
	// More: the listing was cut at maxFolders.
	More bool `json:"more,omitempty"`
	// Places are shortcuts: common mount folders that exist.
	Places []string `json:"places"`
}

// listFolders is GET /api/folders?path=/mnt: the folders inside a folder on
// the server, for picking a library's folder. Names only, never files;
// hidden folders are left out. No path starts at /mnt (or / without it).
func (s *Server) listFolders(w http.ResponseWriter, r *http.Request) {
	isDir := s.opt.IsDir
	places := []string{}
	for _, p := range folderPlaces {
		if isDir(p) {
			places = append(places, p)
		}
	}
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		path = "/"
		if len(places) > 0 {
			path = places[0]
		}
	}
	if !filepath.IsAbs(path) {
		writeError(w, http.StatusBadRequest, "path must start with /")
		return
	}
	path = filepath.Clean(path)
	entries, err := os.ReadDir(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusNotFound, "folder not found on the server: "+path)
		return
	case errors.Is(err, fs.ErrPermission):
		writeError(w, http.StatusForbidden, "CineVault isn't allowed to open "+path)
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, "can't open "+path+": "+err.Error())
		return
	}
	out := folderList{Path: path, Folders: []string{}, Places: places}
	if path != "/" {
		out.Parent = filepath.Dir(path)
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		dir := e.IsDir()
		if !dir && e.Type()&fs.ModeSymlink != 0 {
			dir = isDir(filepath.Join(path, name)) // a link to a folder
		}
		if !dir {
			continue
		}
		if len(out.Folders) == maxFolders {
			out.More = true
			break
		}
		out.Folders = append(out.Folders, name)
	}
	slices.SortFunc(out.Folders, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	writeJSON(w, http.StatusOK, out)
}
