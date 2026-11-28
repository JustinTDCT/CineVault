package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

type fakeLibraries struct {
	libs       []catalog.Library
	lastEdit   catalog.TitleEdit
	lastBrowse string
	lastKeep   catalog.Keep
	kept       catalog.Kept
}

func (f *fakeLibraries) CreateLibrary(_ context.Context, l catalog.Library) (catalog.Library, error) {
	for _, x := range f.libs {
		if x.Name == l.Name {
			return l, catalog.ErrConflict
		}
	}
	l.ID = int64(len(f.libs) + 1)
	f.libs = append(f.libs, l)
	return l, nil
}
func (f *fakeLibraries) Libraries(context.Context) ([]catalog.Library, error) { return f.libs, nil }
func (f *fakeLibraries) Library(_ context.Context, id int64) (catalog.Library, error) {
	for _, l := range f.libs {
		if l.ID == id {
			return l, nil
		}
	}
	return catalog.Library{}, catalog.ErrNotFound
}
func (f *fakeLibraries) LibraryTitles(_ context.Context, id int64) ([]catalog.Title, error) {
	return []catalog.Title{{ID: 1, LibraryID: id, Name: "Alien", Year: 1979, Editions: []catalog.Edition{
		{EditionTypeID: "directors_cut"}, {EditionTypeID: "remastered"},
	}, Credits: &catalog.TitleCredits{Song: "Take On Me", Artist: "a-ha", Director: "Steve Barron"}}}, nil
}

func (f *fakeLibraries) BrowseTitles(ctx context.Context, id int64, byArtist bool, from string, offset, limit int) ([]catalog.Title, bool, error) {
	f.lastBrowse = fmt.Sprintf("%d %v %s %d %d", id, byArtist, from, offset, limit)
	ts, _ := f.LibraryTitles(ctx, id)
	return ts, true, nil
}

func (f *fakeLibraries) Title(ctx context.Context, id int64) (catalog.Title, error) {
	if id != 1 {
		return catalog.Title{}, catalog.ErrNotFound
	}
	ts, _ := f.LibraryTitles(ctx, 1)
	return ts[0], nil
}

func (f *fakeLibraries) LibraryLetters(_ context.Context, id int64, byArtist bool) ([]catalog.LetterCount, error) {
	return []catalog.LetterCount{{Letter: "#", Count: 2}, {Letter: "A", Count: 40}}, nil
}

func (f *fakeLibraries) TitleEpisodes(_ context.Context, id int64) ([]catalog.Season, error) {
	if id != 7 {
		return nil, catalog.ErrNotFound
	}
	return []catalog.Season{{Number: 1, Name: "Season 1", Episodes: []catalog.Episode{
		{ID: 70, Season: 1, Number: 1, Name: "Countdown", Versions: []catalog.Version{{ID: 700}}},
		{ID: 71, Season: 1, Number: 2, Name: "Red Coast", Versions: []catalog.Version{}},
	}}}, nil
}

func (f *fakeLibraries) AlbumTracks(_ context.Context, id int64) ([]catalog.AlbumEdition, error) {
	if id != 7 {
		return nil, catalog.ErrNotFound
	}
	return []catalog.AlbumEdition{{EditionID: 1, Tracks: []catalog.Track{{ID: 5, Disc: 1, Number: 1, Name: "When I'm Gone", Versions: []catalog.Version{{ID: 50}}}}}}, nil
}

func (f *fakeLibraries) Progress(_ context.Context, id int64) (catalog.Progress, bool, error) {
	if id == 7 {
		return catalog.Progress{VersionID: 50, PositionSeconds: 812.5}, true, nil
	}
	return catalog.Progress{}, false, nil
}

func (f *fakeLibraries) SaveProgress(_ context.Context, id int64, p catalog.Progress) (catalog.Progress, error) {
	if id != 7 || p.VersionID != 50 {
		return p, catalog.ErrNotFound
	}
	return p, nil
}

func TestProgress(t *testing.T) {
	s, _ := libServer(nil)
	if code, body := send(t, s, "GET", "/api/titles/7/progress", ""); code != 200 || !strings.Contains(body, `"position_seconds": 812.5`) {
		t.Errorf("get: %d %s", code, body)
	}
	if code, body := send(t, s, "GET", "/api/titles/8/progress", ""); code != 200 || !strings.Contains(body, `"version_id": 0`) {
		t.Errorf("never played: %d %s", code, body)
	}
	for body, want := range map[string]int{
		`{"version_id":50,"position_seconds":100}`: 200,
		`{"version_id":51,"position_seconds":100}`: 404,
		`{"version_id":50,"position_seconds":-1}`:  400,
		`nope`: 400,
	} {
		if code, _ := send(t, s, "PUT", "/api/titles/7/progress", body); code != want {
			t.Errorf("put %s: %d, want %d", body, code, want)
		}
	}
}

func TestAlbumTracks(t *testing.T) {
	s, _ := libServer(nil)
	code, body := send(t, s, "GET", "/api/titles/7/tracks", "")
	if code != http.StatusOK || !strings.Contains(body, `"When I'm Gone"`) || !strings.Contains(body, `"edition_id": 1`) {
		t.Fatalf("code=%d body=%s", code, body)
	}
	if code, _ := send(t, s, "GET", "/api/titles/8/tracks", ""); code != http.StatusNotFound {
		t.Errorf("missing: %d", code)
	}
}

func TestTitleEpisodes(t *testing.T) {
	s, _ := libServer(nil)
	code, body := send(t, s, "GET", "/api/titles/7/episodes", "")
	var seasons []catalog.Season
	if err := json.Unmarshal([]byte(body), &seasons); code != http.StatusOK || err != nil || len(seasons) != 1 || seasons[0].Episodes[0].Name != "Countdown" {
		t.Fatalf("code=%d body=%s", code, body)
	}
	if !strings.Contains(body, `"versions": []`) {
		t.Errorf("an episode without files should list no versions as [], got %s", body)
	}
	for target, want := range map[string]int{"/api/titles/8/episodes": 404, "/api/titles/x/episodes": 400} {
		if code, _ := send(t, s, "GET", target, ""); code != want {
			t.Errorf("%s: %d, want %d", target, code, want)
		}
	}
}

func libServer(scanFn func(context.Context, catalog.Library) (scan.Result, error)) (*Server, *fakeLibraries) {
	store := &fakeLibraries{}
	if scanFn == nil {
		scanFn = func(context.Context, catalog.Library) (scan.Result, error) {
			return scan.Result{FilesSeen: 2, Added: 2, Errors: []scan.FileError{}}, nil
		}
	}
	return New(Options{
		Libraries: store,
		Scan:      scanFn,
		IsDir:     func(p string) bool { return p == "/home/jdube/movies" },
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}), store
}

func send(t *testing.T, s *Server, method, target, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(method, target, strings.NewReader(body)))
	return rec.Code, rec.Body.String()
}

func TestCreateLibrary(t *testing.T) {
	s, store := libServer(nil)
	code, body := send(t, s, "POST", "/api/libraries", `{"name":" Movies ","media_type":"movie","paths":["/home/jdube/movies/"]}`)
	if code != http.StatusCreated {
		t.Fatalf("code=%d body=%s", code, body)
	}
	if store.libs[0].Name != "Movies" || store.libs[0].Paths[0] != "/home/jdube/movies" {
		t.Errorf("stored %+v; name should be trimmed and path cleaned", store.libs[0])
	}

	bad := map[string]string{
		`{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`:  "already exists",
		`{"name":"","media_type":"movie","paths":["/home/jdube/movies"]}`:        "name is required",
		`{"name":"X","media_type":"podcast","paths":["/home/jdube/movies"]}`:     "media_type",
		`{"name":"X","media_type":"movie","paths":[]}`:                           "at least one folder",
		`{"name":"X","media_type":"movie","paths":["movies"]}`:                   "absolute",
		`{"name":"X","media_type":"movie","paths":["/nope"]}`:                    "folder not found",
		`{"name":"X","media_type":"movie","paths":["/home/jdube/movies"],"x":1}`: "must be JSON",
		`not json`: "must be JSON",
	}
	for req, want := range bad {
		code, body := send(t, s, "POST", "/api/libraries", req)
		if code < 400 || !strings.Contains(body, want) {
			t.Errorf("%s: code=%d body=%s (want %q)", req, code, body, want)
		}
	}
	if len(store.libs) != 1 {
		t.Errorf("%d libraries stored, want 1", len(store.libs))
	}
}

func TestLibraryTitlesAndScan(t *testing.T) {
	s, _ := libServer(nil)
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)

	code, body := send(t, s, "GET", "/api/libraries", "")
	if code != http.StatusOK || !strings.Contains(body, `"Movies"`) {
		t.Errorf("list: code=%d body=%s", code, body)
	}

	code, body = send(t, s, "POST", "/api/libraries/1/scan", "")
	var res scanResponse
	if err := json.Unmarshal([]byte(body), &res); err != nil || code != http.StatusOK || res.Added != 2 || res.Library.Name != "Movies" {
		t.Errorf("scan: code=%d body=%s", code, body)
	}

	code, body = send(t, s, "GET", "/api/libraries/1/titles", "")
	if code != http.StatusOK || !strings.Contains(body, `"directors_cut"`) {
		t.Errorf("titles: code=%d body=%s", code, body)
	}

	for target, want := range map[string]int{
		"/api/libraries/99/titles": http.StatusNotFound,
		"/api/libraries/x/titles":  http.StatusBadRequest,
		"/api/libraries/0/titles":  http.StatusBadRequest,
	} {
		if code, _ := send(t, s, "GET", target, ""); code != want {
			t.Errorf("%s: code=%d want %d", target, code, want)
		}
	}
}

func TestBrowseLibrary(t *testing.T) {
	s, store := libServer(nil)
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)

	code, body := send(t, s, "GET", "/api/libraries/1/browse", "")
	var page BrowsePage
	if err := json.Unmarshal([]byte(body), &page); err != nil || code != http.StatusOK || len(page.Titles) != 1 || !page.More ||
		len(page.Letters) != 2 || page.Total != 42 || store.lastBrowse != "1 false  0 60" {
		t.Errorf("first page: code=%d %s %+v", code, store.lastBrowse, page)
	}
	if page.Titles[0].Credits != nil {
		t.Error("credits sent without a subscription")
	}
	code, body = send(t, s, "GET", "/api/libraries/1/browse?from=b&offset=60&limit=100", "")
	page = BrowsePage{}
	if err := json.Unmarshal([]byte(body), &page); err != nil || code != http.StatusOK || page.Letters != nil || page.Total != 0 ||
		store.lastBrowse != "1 false B 60 100" {
		t.Errorf("later page: code=%d %s %+v", code, store.lastBrowse, page)
	}
	for _, q := range []string{"from=AB", "from=1", "offset=-1", "limit=0", "limit=201", "limit=x"} {
		if code, _ := send(t, s, "GET", "/api/libraries/1/browse?"+q, ""); code != http.StatusBadRequest {
			t.Errorf("%s: code=%d, want 400", q, code)
		}
	}
	if code, _ := send(t, s, "GET", "/api/libraries/99/browse", ""); code != http.StatusNotFound {
		t.Errorf("no such library: %d", code)
	}
	if code, body := send(t, s, "GET", "/api/titles/1", ""); code != http.StatusOK || !strings.Contains(body, `"Alien"`) || strings.Contains(body, "Take On Me") {
		t.Errorf("one title: %d %s", code, body)
	}
	for path, want := range map[string]int{"/api/titles/2": http.StatusNotFound, "/api/titles/x": http.StatusBadRequest} {
		if code, _ := send(t, s, "GET", path, ""); code != want {
			t.Errorf("%s: %d", path, code)
		}
	}
}

func TestOnlyOneScanAtATime(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s, _ := libServer(func(context.Context, catalog.Library) (scan.Result, error) {
		close(started)
		<-release
		return scan.Result{}, nil
	})
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); send(t, s, "POST", "/api/libraries/1/scan", "") }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first scan never started")
	}
	if code, body := send(t, s, "POST", "/api/libraries/1/scan", ""); code != http.StatusConflict {
		t.Errorf("second scan: code=%d body=%s", code, body)
	}
	close(release)
	wg.Wait()
}

func TestScanRunsMatchWhenConfigured(t *testing.T) {
	s, _ := libServer(nil)
	s.opt.Match = func(context.Context, int64) (match.Result, error) {
		return match.Result{Matched: 1, Messages: []string{}}, nil
	}
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)

	code, body := send(t, s, "POST", "/api/libraries/1/scan", "")
	var res scanResponse
	if err := json.Unmarshal([]byte(body), &res); err != nil || code != http.StatusOK || res.Match == nil || res.Match.Matched != 1 {
		t.Errorf("scan: code=%d body=%s", code, body)
	}
	code, body = send(t, s, "POST", "/api/libraries/1/match", "")
	if code != http.StatusOK || !strings.Contains(body, `"matched": 1`) {
		t.Errorf("match: code=%d body=%s", code, body)
	}
}

func TestMatchErrorsAreReportedNotFatal(t *testing.T) {
	s, _ := libServer(nil)
	s.opt.Match = func(context.Context, int64) (match.Result, error) {
		return match.Result{}, errors.New("TMDb rejected the API token")
	}
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)
	code, body := send(t, s, "POST", "/api/libraries/1/scan", "")
	if code != http.StatusOK || !strings.Contains(body, "rejected the API token") || !strings.Contains(body, `"added": 2`) {
		t.Errorf("scan should succeed and report the match error: code=%d body=%s", code, body)
	}
}

func TestMatchWithoutTMDb(t *testing.T) {
	s, _ := libServer(nil)
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)
	if code, body := send(t, s, "POST", "/api/libraries/1/match", ""); code != http.StatusServiceUnavailable || !strings.Contains(body, "CINEVAULT_TMDB_TOKEN") {
		t.Errorf("code=%d body=%s", code, body)
	}
	code, body := send(t, s, "POST", "/api/libraries/1/scan", "")
	if code != http.StatusOK || !strings.Contains(body, `"match": null`) {
		t.Errorf("scan without TMDb: code=%d body=%s", code, body)
	}
}

func (f *fakeLibraries) EditTitle(_ context.Context, id int64, e catalog.TitleEdit) error {
	if id != 1 {
		return catalog.ErrNotFound
	}
	f.lastEdit = e
	return nil
}

func (f *fakeLibraries) SetTitleLocks(_ context.Context, id int64, l catalog.TitleLocks) (catalog.TitleLocks, error) {
	if id != 1 {
		return l, catalog.ErrNotFound
	}
	return l, nil
}

func (f *fakeLibraries) SetPosterOverlays(_ context.Context, id int64, layout []byte) (catalog.Library, error) {
	for i := range f.libs {
		if f.libs[i].ID == id {
			f.libs[i].PosterOverlays = layout
			return f.libs[i], nil
		}
	}
	return catalog.Library{}, catalog.ErrNotFound
}

func TestPosterOverlays(t *testing.T) {
	s, store := libServer(nil)
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)
	code, body := send(t, s, "PUT", "/api/libraries/1/overlays", `{"right":[{"type":"ratings","options":{"tmdb":true}}]}`)
	if code != 200 || !strings.Contains(body, `"ratings"`) || !strings.Contains(string(store.libs[0].PosterOverlays), `"tmdb":true`) {
		t.Fatalf("save: %d %s", code, body)
	}
	if code, body := send(t, s, "PUT", "/api/libraries/1/overlays", "null"); code != 200 || store.libs[0].PosterOverlays != nil || !strings.Contains(body, `"poster_overlays": null`) {
		t.Errorf("back to default: %d %s", code, body)
	}
	for _, bad := range []string{`{"middle":[]}`, `{"top":[{"type":"logo"}]}`, `{"top":[{"type":"year","extra":1}]}`, `[1]`, `nope`} {
		if code, _ := send(t, s, "PUT", "/api/libraries/1/overlays", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := send(t, s, "PUT", "/api/libraries/9/overlays", "null"); code != http.StatusNotFound {
		t.Errorf("no library: %d", code)
	}
}

func (f *fakeLibraries) SetPreferLocalMetadata(_ context.Context, id int64, prefer bool) (catalog.Library, error) {
	for i := range f.libs {
		if f.libs[i].ID == id {
			f.libs[i].PreferLocalMetadata = prefer
			return f.libs[i], nil
		}
	}
	return catalog.Library{}, catalog.ErrNotFound
}

func (f *fakeLibraries) DeleteLibrary(_ context.Context, id int64, keep catalog.Keep) (catalog.Deleted, error) {
	for i := range f.libs {
		if f.libs[i].ID == id {
			f.libs = append(f.libs[:i], f.libs[i+1:]...)
			f.lastKeep = keep
			out := catalog.Deleted{Titles: 3}
			if keep.Details {
				out.Kept = 2
				f.kept.Titles += 2
			}
			return out, nil
		}
	}
	return catalog.Deleted{}, catalog.ErrNotFound
}

func (f *fakeLibraries) Kept(context.Context) (catalog.Kept, error) {
	k := f.kept
	if k.Overlays == nil {
		k.Overlays = []catalog.KeptOverlay{}
	}
	return k, nil
}

func (f *fakeLibraries) ForgetKept(context.Context) error {
	f.kept = catalog.Kept{}
	return nil
}

func TestDeleteLibrary(t *testing.T) {
	s, store := libServer(nil)
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)
	send(t, s, "POST", "/api/libraries", `{"name":"TV","media_type":"tv","paths":["/home/jdube/movies"]}`)

	// No body: nothing kept.
	if code, body := send(t, s, "DELETE", "/api/libraries/2", ""); code != 200 || !strings.Contains(body, `"titles": 3`) || store.lastKeep.Any() {
		t.Fatalf("delete: %d %s keep=%+v", code, body, store.lastKeep)
	}
	if code, _ := send(t, s, "DELETE", "/api/libraries/2", ""); code != http.StatusNotFound {
		t.Errorf("again: %d", code)
	}
	for _, bad := range []string{`{"keep":{"everything":true}}`, `nope`, `{"keep":1}`} {
		if code, _ := send(t, s, "DELETE", "/api/libraries/1", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if len(store.libs) != 1 {
		t.Fatalf("a bad request deleted: %+v", store.libs)
	}

	// Not during a scan.
	s.scanning.Lock()
	if code, _ := send(t, s, "DELETE", "/api/libraries/1", ""); code != http.StatusConflict {
		t.Errorf("during scan: %d", code)
	}
	s.scanning.Unlock()

	code, body := send(t, s, "DELETE", "/api/libraries/1", `{"keep":{"details":true,"progress":true}}`)
	if code != 200 || !strings.Contains(body, `"kept": 2`) || !store.lastKeep.Details || !store.lastKeep.Progress || store.lastKeep.Art {
		t.Fatalf("keep: %d %s %+v", code, body, store.lastKeep)
	}
	if code, body := send(t, s, "GET", "/api/kept", ""); code != 200 || !strings.Contains(body, `"titles": 2`) || !strings.Contains(body, `"overlays": []`) {
		t.Errorf("kept: %d %s", code, body)
	}
	if code, _ := send(t, s, "DELETE", "/api/kept", ""); code != http.StatusNoContent || store.kept.Titles != 0 {
		t.Errorf("forget: %d", code)
	}
}
