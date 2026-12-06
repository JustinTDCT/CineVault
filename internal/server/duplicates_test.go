package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/dupes"
)

type fakeDups struct {
	groups    []catalog.DupGroup
	decided   map[string]catalog.DupDecision
	forgotten []int64
	runs      int
}

func (f *fakeDups) DupHashes(context.Context, []int64) ([]dupes.File, int, error) { return nil, 3, nil }
func (f *fakeDups) StartDupRun(context.Context, []int64) (int64, error) {
	f.runs++
	return int64(f.runs), nil
}
func (f *fakeDups) FinishDupRun(context.Context, int64, int, int, int, []dupes.Group, error) error {
	return nil
}
func (f *fakeDups) LatestDupRun(context.Context) (*catalog.DupRun, error) { return nil, nil }
func (f *fakeDups) DupGroups(context.Context) ([]catalog.DupGroup, error) {
	out := append([]catalog.DupGroup(nil), f.groups...)
	for i := range out {
		if d, ok := f.decided[out[i].Key]; ok {
			out[i].Decision = &d
		}
	}
	return out, nil
}
func (f *fakeDups) DecideDup(_ context.Context, g catalog.DupGroup, d catalog.DupDecision) error {
	f.decided[g.Key] = d
	return nil
}
func (f *fakeDups) ForgetDupDecision(_ context.Context, key string) error {
	delete(f.decided, key)
	return nil
}
func (f *fakeDups) LibraryFolders(context.Context, int64) ([]string, error) {
	return []string{"/media/movies"}, nil
}
func (f *fakeDups) ForgetDeletedFile(_ context.Context, v, _ int64) error {
	f.forgotten = append(f.forgotten, v)
	return nil
}

type dupMover struct{ moves []catalog.MoveRequest }

func (m *dupMover) MoveFiles(_ context.Context, r catalog.MoveRequest) (catalog.MoveResult, error) {
	m.moves = append(m.moves, r)
	return catalog.MoveResult{TitleID: r.IntoTitleID}, nil
}
func (m *dupMover) UndoMove(context.Context, int64, int64) (catalog.MoveResult, error) {
	return catalog.MoveResult{}, nil
}
func (m *dupMover) MergeOffers(context.Context, int64) ([]catalog.MergeOffer, error) {
	return nil, nil
}
func (m *dupMover) MoveTargets(context.Context, int64, string) ([]catalog.MoveTarget, error) {
	return nil, nil
}
func (m *dupMover) KeepApart(context.Context, int64, int64) error { return nil }

func dupFile(v, title int64, path string) catalog.DupFile {
	return catalog.DupFile{VersionID: v, TitleID: title, TitleName: "Alien", MediaType: "movie", LibraryID: 1, Path: path}
}

func TestDuplicateActions(t *testing.T) {
	same := catalog.DupGroup{Key: "same:1:2:3", Kind: "same", Keep: 1, CanMerge: true, CanDelete: true, VersionIDs: []int64{1, 2, 3},
		Files: []catalog.DupFile{dupFile(1, 10, "/media/movies/Alien 4K.mkv"), dupFile(2, 11, "/media/movies/Alien.mkv"), dupFile(3, 12, "/media/movies/Alien copy.mkv")}}
	cut := catalog.DupGroup{Key: "cut:4:5", Kind: "cut", Keep: 4, CanMerge: true, VersionIDs: []int64{4, 5},
		Files: []catalog.DupFile{dupFile(4, 20, "/media/movies/a.mkv"), dupFile(5, 21, "/media/movies/b.mkv")}}
	outside := catalog.DupGroup{Key: "picture:6:7", Kind: "picture", Keep: 6, CanDelete: true, MergeNote: "Pictures are each their own item.",
		VersionIDs: []int64{6, 7}, Files: []catalog.DupFile{dupFile(6, 30, "/media/movies/x.jpg"), dupFile(7, 31, "/elsewhere/x.jpg")}}
	store := &fakeDups{groups: []catalog.DupGroup{same, cut, outside}, decided: map[string]catalog.DupDecision{}}
	mover := &dupMover{}
	var removed []string
	s := New(Options{Duplicates: store, Files: mover, RemoveFile: func(p string) error {
		if strings.Contains(p, "copy") {
			return &os.PathError{Op: "remove", Path: p, Err: syscall.EROFS}
		}
		removed = append(removed, p)
		return nil
	}})
	s.dupsWait = &struct{}{}
	h := s.Handler()
	do := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}

	if code, _ := do("POST", "/api/duplicates/run", `{"library_ids": [1]}`); code != 202 || store.runs != 1 {
		t.Errorf("run: %d", code)
	}

	// Delete: the others merged into the kept title first; one can't be
	// removed (read-only), so the group says to delete it by hand.
	code, body := do("POST", "/api/duplicates/decide", `{"key": "same:1:2:3", "action": "delete", "keep_version_id": 1}`)
	if code != 200 {
		t.Fatalf("delete: %d %s", code, body)
	}
	if len(mover.moves) != 2 || mover.moves[0].IntoTitleID != 10 {
		t.Errorf("moves %+v", mover.moves)
	}
	if len(removed) != 1 || removed[0] != "/media/movies/Alien.mkv" || len(store.forgotten) != 1 || store.forgotten[0] != 2 {
		t.Errorf("removed %v forgotten %v", removed, store.forgotten)
	}
	dec := store.decided["same:1:2:3"]
	if dec.State != "delete_failed" || len(dec.Failures) != 1 || dec.Failures[0].Error != "read-only file system" ||
		!strings.Contains(dec.Note, "filed under Alien instead") {
		t.Errorf("decision %+v", dec)
	}
	var g catalog.DupGroup
	if json.Unmarshal([]byte(body), &g) != nil || g.Decision == nil || g.Decision.State != "delete_failed" {
		t.Errorf("answer %s", body)
	}

	// Cuts are never deleted; Merge files them together.
	if code, _ := do("POST", "/api/duplicates/decide", `{"key": "cut:4:5", "action": "delete"}`); code != 400 {
		t.Errorf("deleting a cut: %d", code)
	}
	if code, _ := do("POST", "/api/duplicates/decide", `{"key": "cut:4:5", "action": "merge"}`); code != 200 || store.decided["cut:4:5"].Action != "merge" {
		t.Errorf("merging cuts: %d", code)
	}
	// Pictures can't be merged; a file outside its library's folders is
	// never deleted.
	if code, _ := do("POST", "/api/duplicates/decide", `{"key": "picture:6:7", "action": "merge"}`); code != 400 {
		t.Errorf("merging pictures: %d", code)
	}
	do("POST", "/api/duplicates/decide", `{"key": "picture:6:7", "action": "delete", "keep_version_id": 6}`)
	if d := store.decided["picture:6:7"]; d.State != "delete_failed" || !strings.Contains(d.Failures[0].Error, "isn't inside") || len(removed) != 1 {
		t.Errorf("outside the library: %+v %v", d, removed)
	}
	// Keep must be one of the group's; unknown groups and actions refused.
	if code, _ := do("POST", "/api/duplicates/decide", `{"key": "same:1:2:3", "action": "ignore", "keep_version_id": 99}`); code != 400 {
		t.Errorf("keep not in group: %d", code)
	}
	if code, _ := do("POST", "/api/duplicates/decide", `{"key": "nope", "action": "ignore"}`); code != 404 {
		t.Errorf("unknown group: %d", code)
	}
	if code, _ := do("POST", "/api/duplicates/decide", `{"key": "cut:4:5", "action": "burn"}`); code != 400 {
		t.Errorf("bad action: %d", code)
	}
	// Show again.
	if code, _ := do("POST", "/api/duplicates/forget", `{"key": "cut:4:5"}`); code != 200 || len(store.decided) != 2 {
		t.Errorf("forget: %d %v", code, store.decided)
	}
	if code, body := do("GET", "/api/duplicates", ""); code != 200 || !strings.Contains(body, `"running": false`) {
		t.Errorf("page: %d %s", code, body)
	}
}

func TestInsideAny(t *testing.T) {
	folders := []string{"/media/movies", "/data/films/"}
	for path, want := range map[string]bool{
		"/media/movies/a.mkv":       true,
		"/data/films/x/y.mkv":       true,
		"/media/movies":             false,
		"/media/movies/../tv/a.mkv": false,
		"/media/moviesextra/a.mkv":  false,
		"/elsewhere/a.mkv":          false,
	} {
		if got := insideAny(path, folders); got != want {
			t.Errorf("%s: %v", path, got)
		}
	}

}
