package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

func TestParseTaken(t *testing.T) {
	for in, want := range map[string]string{"1985": "year", "1985-07": "month", "1985-07-04": "day", "1985-07-04T14:30": "time", " 2001-02-03 04:05 ": "time"} {
		if _, p, ok := ParseTaken(in); !ok || p != want {
			t.Errorf("%q: %q %v", in, p, ok)
		}
	}
	for _, bad := range []string{"", "July", "85", "1985-13", "3000"} {
		if _, _, ok := ParseTaken(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestMapSettings(t *testing.T) {
	if m := (MapSettings{}).Resolved(); m.Tiles != "off" || m.URL != "" {
		t.Errorf("default %+v", m)
	}
	if m := (MapSettings{Tiles: "osm", URL: "x"}).Resolved(); !strings.Contains(m.URL, "tile.openstreetmap.org/{z}/{x}/{y}") || m.Attribution == "" {
		t.Errorf("osm %+v", m)
	}
}

func TestUploadFolderProblem(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "Uploads"), 0o755)
	lib := catalog.Library{MediaType: "picture", Paths: []string{root}}
	if msg := uploadFolderProblem(lib, filepath.Join(root, "Uploads")); msg != "" {
		t.Errorf("fine folder: %s", msg)
	}
	if msg := uploadFolderProblem(lib, "/elsewhere"); !strings.Contains(msg, "inside") {
		t.Errorf("outside: %s", msg)
	}
	if msg := uploadFolderProblem(lib, filepath.Join(root, "Missing")); !strings.Contains(msg, "no folder") {
		t.Errorf("missing: %s", msg)
	}
	if msg := uploadFolderProblem(catalog.Library{MediaType: "movie", Paths: []string{root}}, root); msg == "" {
		t.Error("only Pictures libraries")
	}
	if uploadFolderProblem(lib, "") != "" {
		t.Error("clearing is fine")
	}
}
