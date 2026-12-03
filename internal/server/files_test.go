package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

type fakeMover struct {
	got    catalog.MoveRequest
	undone [2]int64
	apart  [2]int64
}

func (f *fakeMover) MoveFiles(_ context.Context, req catalog.MoveRequest) (catalog.MoveResult, error) {
	f.got = req
	if req.EditionTypeID == "deluxe" {
		return catalog.MoveResult{}, catalog.MoveRefused{Reason: "That edition isn't on the Edition List for this kind of title."}
	}
	into := req.IntoTitleID
	if into == 0 {
		into = 99
	}
	return catalog.MoveResult{BatchID: 7, TitleID: into, Removed: len(req.VersionIDs) == 0}, nil
}
func (f *fakeMover) UndoMove(_ context.Context, batch, title int64) (catalog.MoveResult, error) {
	f.undone = [2]int64{batch, title}
	if batch == 8 {
		return catalog.MoveResult{}, catalog.MoveRefused{Reason: "That change can't be undone any more."}
	}
	return catalog.MoveResult{TitleID: 2}, nil
}
func (f *fakeMover) MergeOffers(_ context.Context, id int64) ([]catalog.MergeOffer, error) {
	return []catalog.MergeOffer{{Keep: catalog.MergeSide{TitleID: 1, Name: "Aliens"}, Lose: catalog.MergeSide{TitleID: id, Name: "Aliens"}}}, nil
}
func (f *fakeMover) MoveTargets(_ context.Context, id int64, q string) ([]catalog.MoveTarget, error) {
	return []catalog.MoveTarget{{TitleID: 1, Name: "Aliens", Editions: []string{"Theatrical"}}}, nil
}
func (f *fakeMover) KeepApart(_ context.Context, a, b int64) error {
	f.apart = [2]int64{a, b}
	return nil
}

func TestMoveFiles(t *testing.T) {
	f := &fakeMover{}
	s := New(Options{Libraries: &fakeLibraries{}, Files: f, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})

	// Only the edition: "into" left out keeps the files in this title.
	if code, body := send(t, s, "POST", "/api/titles/2/files/move", `{"version_ids":[5],"edition":"directors_cut"}`); code != 200 ||
		f.got.IntoTitleID != 2 || f.got.EditionTypeID != "directors_cut" || len(f.got.VersionIDs) != 1 || !strings.Contains(body, `"batch_id": 7`) {
		t.Fatalf("set edition: %d %s %+v", code, body, f.got)
	}
	// Split off: into 0.
	if code, body := send(t, s, "POST", "/api/titles/2/files/move", `{"version_ids":[5],"into":0}`); code != 200 || f.got.IntoTitleID != 0 ||
		!strings.Contains(body, `"title_id": 99`) {
		t.Errorf("split: %d %s", code, body)
	}
	// Merge: all files into another title.
	if code, body := send(t, s, "POST", "/api/titles/2/files/move", `{"into":1,"edition":"directors_cut"}`); code != 200 ||
		f.got.IntoTitleID != 1 || len(f.got.VersionIDs) != 0 || !strings.Contains(body, `"removed": true`) {
		t.Errorf("merge: %d %s", code, body)
	}
	for body, want := range map[string]int{
		`{"edition":"deluxe"}`: http.StatusConflict,
		`{"into":-1}`:          http.StatusBadRequest,
		`{"what":1}`:           http.StatusBadRequest,
	} {
		if code, _ := send(t, s, "POST", "/api/titles/2/files/move", body); code != want {
			t.Errorf("%s: %d, want %d", body, code, want)
		}
	}

	if code, body := send(t, s, "GET", "/api/titles/2/merge-offers", ""); code != 200 || !strings.Contains(body, `"keep"`) {
		t.Errorf("offers: %d %s", code, body)
	}
	if code, body := send(t, s, "GET", "/api/titles/2/move-targets?q=ali", ""); code != 200 || !strings.Contains(body, "Theatrical") {
		t.Errorf("targets: %d %s", code, body)
	}
	if code, body := send(t, s, "GET", "/api/titles/2/move-targets", ""); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Errorf("targets with no search: %d %s", code, body)
	}
	if code, _ := send(t, s, "POST", "/api/titles/2/keep-apart", `{"other":1}`); code != http.StatusNoContent || f.apart != [2]int64{2, 1} {
		t.Errorf("keep apart: %d %v", code, f.apart)
	}
	if code, _ := send(t, s, "POST", "/api/titles/2/keep-apart", `{"other":2}`); code != http.StatusBadRequest {
		t.Errorf("keep apart from itself: %d", code)
	}
	if code, body := send(t, s, "POST", "/api/titles/1/moves/7/undo", ""); code != 200 || f.undone != [2]int64{7, 1} || !strings.Contains(body, `"title_id": 2`) {
		t.Errorf("undo: %d %s", code, body)
	}
	if code, _ := send(t, s, "POST", "/api/titles/1/moves/8/undo", ""); code != http.StatusConflict {
		t.Errorf("undo too late: %d", code)
	}

	off := New(Options{Libraries: &fakeLibraries{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if code, _ := send(t, off, "GET", "/api/titles/2/merge-offers", ""); code != http.StatusServiceUnavailable {
		t.Errorf("without a mover: %d", code)
	}
}

// Members with Edit on a library may move its files.
func TestFileMovesAreTitleEdits(t *testing.T) {
	for c, want := range map[string]bool{
		"POST /api/titles/5/files/move":      true,
		"POST /api/titles/5/keep-apart":      true,
		"POST /api/titles/5/moves/3/undo":    true,
		"POST /api/titles/5/moves/3":         false,
		"GET /api/titles/5/merge-offers":     false,
		"POST /api/titles/5/report":          false,
		"DELETE /api/titles/5/files/move":    false,
		"POST /api/titles/5/files/move/more": false,
	} {
		method, path, _ := strings.Cut(c, " ")
		if got := titleEditRoute(httptest.NewRequest(method, path, nil)); got != want {
			t.Errorf("%s: %v", c, got)
		}
	}
}
