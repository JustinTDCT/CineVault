package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestListFolders(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"Movies", "TV Shows", "audiobooks", ".hidden", "Movies/Alien (1979)"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "Movies"), filepath.Join(root, "Films")); err != nil {
		t.Fatal(err)
	}
	s := New(Options{Libraries: &fakeLibraries{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	get := func(path string) (int, folderList) {
		t.Helper()
		code, body := send(t, s, "GET", "/api/folders?path="+url.QueryEscape(path), "")
		var out folderList
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatal(err)
			}
		}
		return code, out
	}
	code, l := get(root + "/")
	if code != 200 || l.Path != root || l.Parent != filepath.Dir(root) {
		t.Fatalf("%d %+v", code, l)
	}
	want := []string{"audiobooks", "Films", "Movies", "TV Shows"}
	if len(l.Folders) != len(want) {
		t.Fatalf("folders = %v", l.Folders)
	}
	for i := range want {
		if l.Folders[i] != want[i] {
			t.Errorf("folders = %v, want %v", l.Folders, want)
		}
	}
	if code, l := get("/"); code != 200 || l.Parent != "" || l.Path != "/" {
		t.Errorf("root: %d %+v", code, l)
	}
	if code, _ := get(filepath.Join(root, "nope")); code != http.StatusNotFound {
		t.Errorf("missing: %d", code)
	}
	if code, _ := get("relative/path"); code != http.StatusBadRequest {
		t.Errorf("relative: %d", code)
	}
	if code, _ := get(filepath.Join(root, "notes.txt")); code != http.StatusBadRequest {
		t.Errorf("file: %d", code)
	}
	if code, l := get(""); code != 200 || l.Path == "" || len(l.Places) == 0 {
		t.Errorf("start: %d %+v", code, l)
	}
}
