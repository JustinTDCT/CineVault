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
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/analysis"
	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/progress"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

type fakeLibraries struct {
	rated      []string
	libs       []catalog.Library
	lastEdit   catalog.TitleEdit
	lastBrowse string
	lastQuery  catalog.BrowseQuery
	lastKeep   catalog.Keep
	retried    []int64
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
	}, Credits: &catalog.TitleCredits{Song: "Take On Me", Artist: "a-ha", Director: "Steve Barron"},
		CacheExtra: &catalog.CacheExtra{Awards: "6 MTV VMAs"}}}, nil
}

func (f *fakeLibraries) BrowseTitles(ctx context.Context, id int64, q catalog.BrowseQuery) ([]catalog.Title, bool, error) {
	f.lastBrowse = fmt.Sprintf("%d %v %s %d %d", id, q.ByArtist, q.From, q.Offset, q.Limit)
	f.lastQuery = q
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

func (f *fakeLibraries) LibraryLetters(_ context.Context, id int64, q catalog.BrowseQuery) ([]catalog.LetterCount, error) {
	return []catalog.LetterCount{{Letter: "#", Count: 2}, {Letter: "A", Count: 40}}, nil
}

func (f *fakeLibraries) LibraryFacets(_ context.Context, id int64, _ catalog.BrowseQuery) (catalog.Facets, error) {
	return catalog.Facets{Genres: []catalog.FacetCount{{Value: "Horror", Count: 3}}, Ratings: []catalog.FacetCount{{Value: "R", Count: 2}},
		YearMin: 1979, YearMax: 1986}, nil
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
		IsDir:     func(p string) bool { return strings.HasPrefix(p, "/home/jdube/") },
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}), store
}

func send(t *testing.T, s *Server, method, target, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(method, target, strings.NewReader(body)))
	return rec.Code, rec.Body.String()
}

func TestEditLibraryFolders(t *testing.T) {
	store := &fakeLibraries{libs: []catalog.Library{
		{ID: 1, Name: "Movies", MediaType: "movie", Paths: []string{"/mnt/a/movies"}},
		{ID: 2, Name: "Shows", MediaType: "tv", Paths: []string{"/mnt/a/tv"}},
	}}
	dirs := map[string]bool{"/mnt/b/movies": true, "/mnt/a": true, "/mnt/a/tv/kids": true, "/mnt/c": true, "/mnt/c/x": true, "/mnt/a/tv": true}
	s := New(Options{Libraries: store, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), IsDir: func(p string) bool { return dirs[p] }})

	// A second folder, a new name; the first folder is kept though it
	// isn't reachable right now.
	code, body := send(t, s, "PATCH", "/api/libraries/1", `{"name": " Films ", "paths": ["/mnt/a/movies", "/mnt/b/movies/", "/mnt/b/movies"]}`)
	if code != 200 || store.libs[0].Name != "Films" || !slices.Equal(store.libs[0].Paths, []string{"/mnt/a/movies", "/mnt/b/movies"}) {
		t.Fatalf("edit: %d %s %+v", code, body, store.libs[0])
	}
	// Taking a folder away.
	if code, body := send(t, s, "PATCH", "/api/libraries/1", `{"paths": ["/mnt/b/movies"]}`); code != 200 || len(store.libs[0].Paths) != 1 {
		t.Fatalf("remove: %d %s", code, body)
	}
	bad := map[string]string{
		`{"paths": []}`:                     "at least one folder",
		`{"paths": ["movies"]}`:             "full paths",
		`{"paths": ["/mnt/gone"]}`:          "not found",
		`{"paths": ["/mnt/a/tv"]}`:          "already a folder of Shows",
		`{"paths": ["/mnt/a/tv/kids"]}`:     "inside /mnt/a/tv, a folder of Shows",
		`{"paths": ["/mnt/a"]}`:             "holds /mnt/a/tv, a folder of Shows",
		`{"paths": ["/mnt/c", "/mnt/c/x"]}`: "/mnt/c/x is inside /mnt/c",
		`{"name": "  "}`:                    "needs a name",
		`{"name": "Shows"}`:                 "already a library named",
	}
	for req, want := range bad {
		code, body := send(t, s, "PATCH", "/api/libraries/1", req)
		if code < 400 || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s (want %q)", req, code, body, want)
		}
	}
	if store.libs[0].Name != "Films" || !slices.Equal(store.libs[0].Paths, []string{"/mnt/b/movies"}) {
		t.Errorf("a refused change was saved: %+v", store.libs[0])
	}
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
		`{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`:  "already a folder of Movies",
		`{"name":"","media_type":"movie","paths":["/home/jdube/movies"]}`:        "name is required",
		`{"name":"X","media_type":"podcast","paths":["/home/jdube/movies"]}`:     "media_type",
		`{"name":"X","media_type":"movie","paths":[]}`:                           "at least one folder",
		`{"name":"X","media_type":"movie","paths":["movies"]}`:                   "full paths",
		`{"name":"X","media_type":"movie","paths":["/nope"]}`:                    "Folder not found",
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

// runJob sends a request that queues a job, waits for it to finish and
// returns it as GET /api/jobs lists it, with its result as JSON.
func runJob(t *testing.T, s *Server, method, target string) (Job, string) {
	t.Helper()
	code, body := send(t, s, method, target, "")
	var queued Job
	if err := json.Unmarshal([]byte(body), &queued); err != nil || code != http.StatusAccepted || queued.ID == 0 {
		t.Fatalf("%s %s: code=%d body=%s", method, target, code, body)
	}
	s.waitJobs()
	_, body = send(t, s, "GET", "/api/jobs", "")
	var jobs []Job
	if err := json.Unmarshal([]byte(body), &jobs); err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.ID == queued.ID {
			res, _ := json.MarshalIndent(j.Result, "", "  ")
			return j, string(res)
		}
	}
	t.Fatalf("job %d not listed: %s", queued.ID, body)
	return Job{}, ""
}

func TestLibraryTitlesAndScan(t *testing.T) {
	s, _ := libServer(nil)
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)

	code, body := send(t, s, "GET", "/api/libraries", "")
	if code != http.StatusOK || !strings.Contains(body, `"Movies"`) {
		t.Errorf("list: code=%d body=%s", code, body)
	}

	j, body := runJob(t, s, "POST", "/api/libraries/1/scan")
	var res scanResponse
	if err := json.Unmarshal([]byte(body), &res); err != nil || j.State != "done" || j.Kind != "scan" || j.LibraryName != "Movies" || res.Added != 2 || res.Library.Name != "Movies" {
		t.Errorf("scan: %+v %s", j, body)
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
	if page.Facets != nil {
		t.Error("facets on a later page")
	}

	// Sorted by date added, newest first, with filters: no letters, but the
	// count, the filters and the region reach the store.
	code, body = send(t, s, "GET", "/api/libraries/1/browse?sort=added&order=desc&genre=Horror&genre=Sci-Fi&rating=R&year_from=1979&year_to=1990", "")
	page = BrowsePage{}
	q := store.lastQuery
	if err := json.Unmarshal([]byte(body), &page); err != nil || code != http.StatusOK || page.Letters != nil || page.Total != 42 ||
		page.Facets == nil || len(page.Facets.Genres) != 1 || page.Facets.YearMax != 1986 {
		t.Errorf("sorted page: code=%d %+v", code, page)
	}
	if q.Sort != "added" || !q.Desc || len(q.Genres) != 2 || q.Ratings[0] != "R" || q.YearFrom != 1979 || q.YearTo != 1990 ||
		q.Region != "US" || q.Subscribed {
		t.Errorf("query = %+v", q)
	}
	for _, q := range []string{"from=AB", "from=1", "offset=-1", "limit=0", "limit=201", "limit=x",
		"sort=colour", "order=up", "sort=added&from=B", "year_from=12", "year_to=x"} {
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

// Jobs run one at a time in order; asking again for one that's waiting or
// running gives the same job; progress shows while it runs; a job can be
// stopped.
func TestJobsQueue(t *testing.T) {
	started, release := make(chan string, 4), make(chan struct{})
	s, _ := libServer(func(ctx context.Context, lib catalog.Library) (scan.Result, error) {
		progress.Report(ctx, "Reading files", 3, 10)
		started <- lib.Name
		select {
		case <-release:
		case <-ctx.Done():
			return scan.Result{}, ctx.Err()
		}
		return scan.Result{Added: 1}, nil
	})
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)
	send(t, s, "POST", "/api/libraries", `{"name":"TV","media_type":"tv","paths":["/home/jdube/tv"]}`)
	send(t, s, "POST", "/api/libraries", `{"name":"Kids","media_type":"movie","paths":["/home/jdube/kids"]}`)

	jobOf := func(body string) Job {
		var j Job
		if err := json.Unmarshal([]byte(body), &j); err != nil {
			t.Fatal(err)
		}
		return j
	}
	_, b1 := send(t, s, "POST", "/api/libraries/1/scan", "")
	first := jobOf(b1)
	if name := <-started; name != "Movies" {
		t.Fatalf("started %s", name)
	}
	_, again := send(t, s, "POST", "/api/libraries/1/scan", "")
	if jobOf(again).ID != first.ID {
		t.Errorf("a second scan of the same library made a new job: %s", again)
	}
	_, b2 := send(t, s, "POST", "/api/libraries/2/scan", "")
	_, b3 := send(t, s, "POST", "/api/libraries/3/scan", "")
	second, third := jobOf(b2), jobOf(b3)
	if second.State != "queued" {
		t.Errorf("second = %+v", second)
	}
	_, body := send(t, s, "GET", "/api/jobs", "")
	var jobs []Job
	if err := json.Unmarshal([]byte(body), &jobs); err != nil || len(jobs) != 3 || jobs[0].State != "running" ||
		jobs[0].Step != "Reading files" || jobs[0].Done != 3 || jobs[0].Total != 10 || jobs[1].State != "queued" {
		t.Fatalf("jobs = %s", body)
	}
	// Deleting a library drops its waiting job, and isn't allowed while
	// its own job runs.
	if code, _ := send(t, s, "DELETE", "/api/libraries/1", ""); code != http.StatusConflict {
		t.Errorf("delete during its scan: %d", code)
	}
	if code, _ := send(t, s, "DELETE", "/api/libraries/3", ""); code != http.StatusOK {
		t.Errorf("delete with a waiting scan: %d", code)
	}
	_ = third
	release <- struct{}{} // Movies finishes
	if name := <-started; name != "TV" {
		t.Fatalf("started %s", name)
	}
	if code, _ := send(t, s, "DELETE", "/api/jobs/"+strconv.FormatInt(second.ID, 10), ""); code != http.StatusNoContent {
		t.Errorf("stop: %d", code)
	}
	s.waitJobs()
	_, body = send(t, s, "GET", "/api/jobs", "")
	jobs = nil
	if err := json.Unmarshal([]byte(body), &jobs); err != nil || len(jobs) != 2 || jobs[0].State != "done" || jobs[1].State != "stopped" {
		t.Errorf("after = %s", body)
	}
	if code, _ := send(t, s, "DELETE", "/api/jobs/99", ""); code != http.StatusNotFound {
		t.Errorf("stop unknown: %d", code)
	}
}

func TestScanRunsMatchWhenConfigured(t *testing.T) {
	s, _ := libServer(nil)
	s.opt.Match = func(context.Context, int64) (match.Result, error) {
		return match.Result{Matched: 1, Messages: []string{}}, nil
	}
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)

	_, body := runJob(t, s, "POST", "/api/libraries/1/scan")
	var res scanResponse
	if err := json.Unmarshal([]byte(body), &res); err != nil || res.Match == nil || res.Match.Matched != 1 {
		t.Errorf("scan: %s", body)
	}
	if j, body := runJob(t, s, "POST", "/api/libraries/1/match"); j.Kind != "match" || !strings.Contains(body, `"matched": 1`) {
		t.Errorf("match: %+v %s", j, body)
	}
}

func TestMatchErrorsAreReportedNotFatal(t *testing.T) {
	s, _ := libServer(nil)
	s.opt.Match = func(context.Context, int64) (match.Result, error) {
		return match.Result{}, errors.New("TMDb rejected the API token")
	}
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)
	j, body := runJob(t, s, "POST", "/api/libraries/1/scan")
	if j.State != "done" || !strings.Contains(body, "rejected the API token") || !strings.Contains(body, `"added": 2`) {
		t.Errorf("scan should succeed and report the match error: %+v %s", j, body)
	}
}

func TestMatchWithoutTMDb(t *testing.T) {
	s, _ := libServer(nil)
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)
	if code, body := send(t, s, "POST", "/api/libraries/1/match", ""); code != http.StatusServiceUnavailable || !strings.Contains(body, "CINEVAULT_TMDB_TOKEN") {
		t.Errorf("code=%d body=%s", code, body)
	}
	if _, body := runJob(t, s, "POST", "/api/libraries/1/scan"); !strings.Contains(body, `"match": null`) {
		t.Errorf("scan without TMDb: %s", body)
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

func (f *fakeLibraries) RateTitles(_ context.Context, id int64, q catalog.BrowseQuery, region, rating string) (int, error) {
	f.rated = append(f.rated, fmt.Sprintf("%d %s %s %s", id, q.Artist, region, rating))
	return 2, nil
}

func (f *fakeLibraries) SetLibrarySubtitleLanguages(_ context.Context, id int64, langs []string) (catalog.Library, error) {
	for i := range f.libs {
		if f.libs[i].ID == id {
			f.libs[i].SubtitleLanguages = langs
			return f.libs[i], nil
		}
	}
	return catalog.Library{}, catalog.ErrNotFound
}

func (f *fakeLibraries) SetLibraryOnHome(_ context.Context, id int64, on bool) (catalog.Library, error) {
	for i := range f.libs {
		if f.libs[i].ID == id {
			f.libs[i].OnHome = on
			return f.libs[i], nil
		}
	}
	return catalog.Library{}, catalog.ErrNotFound
}

func (f *fakeLibraries) SetUnratedMinAge(_ context.Context, id int64, age *int) (catalog.Library, error) {
	for i := range f.libs {
		if f.libs[i].ID == id {
			f.libs[i].UnratedMinAge = age
			return f.libs[i], nil
		}
	}
	return catalog.Library{}, catalog.ErrNotFound
}

func (f *fakeLibraries) SpaceUsed(context.Context) (catalog.SpaceUsed, error) {
	out := catalog.SpaceUsed{Libraries: []catalog.LibrarySpace{}}
	for _, l := range f.libs {
		out.Libraries = append(out.Libraries, catalog.LibrarySpace{LibraryID: l.ID, Titles: 1, Files: 2, Bytes: 3000})
		out.Files += 2
		out.Bytes += 3000
	}
	return out, nil
}

func (f *fakeLibraries) SetLibraryFolders(_ context.Context, id int64, name string, paths []string) (catalog.Library, error) {
	for _, l := range f.libs {
		if l.ID != id && l.Name == name {
			return catalog.Library{}, catalog.ErrConflict
		}
	}
	for i := range f.libs {
		if f.libs[i].ID == id {
			f.libs[i].Name, f.libs[i].Paths = name, paths
			return f.libs[i], nil
		}
	}
	return catalog.Library{}, catalog.ErrNotFound
}

func (f *fakeLibraries) SetLibraryAnalysis(_ context.Context, id int64, set map[string]*bool) (catalog.Library, error) {
	for i := range f.libs {
		if f.libs[i].ID == id {
			if f.libs[i].Analysis == nil {
				f.libs[i].Analysis = analysis.Overrides{}
			}
			for k, v := range set {
				if v == nil {
					delete(f.libs[i].Analysis, k)
				} else {
					f.libs[i].Analysis[k] = *v
				}
			}
			return f.libs[i], nil
		}
	}
	return catalog.Library{}, catalog.ErrNotFound
}

func (f *fakeLibraries) SetRetryNotFoundDays(_ context.Context, id int64, days int) (catalog.Library, error) {
	for i := range f.libs {
		if f.libs[i].ID == id {
			f.libs[i].RetryNotFoundDays = days
			return f.libs[i], nil
		}
	}
	return catalog.Library{}, catalog.ErrNotFound
}

func (f *fakeLibraries) LibrariesDueForRetry(context.Context) ([]catalog.Library, error) {
	var out []catalog.Library
	for _, l := range f.libs {
		if l.RetryNotFoundDays > 0 {
			out = append(out, l)
		}
	}
	return out, nil
}

func (f *fakeLibraries) RetryNotFound(_ context.Context, id int64, _ int) (int, error) {
	f.retried = append(f.retried, id)
	return 2, nil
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
	send(t, s, "POST", "/api/libraries", `{"name":"TV","media_type":"tv","paths":["/home/jdube/tv"]}`)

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

// "Not found" titles are looked up again on each library's schedule, as a
// match job.
func TestRetryNotFound(t *testing.T) {
	s, store := libServer(nil)
	matched := 0
	s.opt.Match = func(context.Context, int64) (match.Result, error) {
		matched++
		return match.Result{Matched: 2, Messages: []string{}}, nil
	}
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)
	send(t, s, "POST", "/api/libraries", `{"name":"Books","media_type":"book","paths":["/home/jdube/books"]}`)

	for _, bad := range []string{`{"retry_not_found_days":-1}`, `{"retry_not_found_days":400}`, `{}`} {
		if code, _ := send(t, s, "PATCH", "/api/libraries/1", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, body := send(t, s, "PATCH", "/api/libraries/1", `{"retry_not_found_days":7}`); code != 200 || !strings.Contains(body, `"retry_not_found_days": 7`) {
		t.Fatalf("patch: %d %s", code, body)
	}
	send(t, s, "PATCH", "/api/libraries/2", `{"retry_not_found_days":7}`) // no matcher for books here: skipped

	s.RetryNotFound(context.Background())
	s.waitJobs()
	if len(store.retried) != 1 || store.retried[0] != 1 || matched != 1 {
		t.Errorf("retried %v, matched %d", store.retried, matched)
	}
	_, body := send(t, s, "GET", "/api/jobs", "")
	if !strings.Contains(body, `"kind": "match"`) || !strings.Contains(body, `"library_name": "Movies"`) {
		t.Errorf("jobs: %s", body)
	}
}

// Rating many titles: the browse filters choose them, the rating must have
// an age, and a library can say what its unrated titles count as.
func TestRateTitlesAndUnratedSetting(t *testing.T) {
	lib := &fakeLibraries{libs: []catalog.Library{{ID: 1, Name: "Books", MediaType: "book"}}}
	s := New(Options{Libraries: lib, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), IsDir: func(string) bool { return true }})
	send := func(method, path, body string) (int, string) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	if code, body := send("POST", "/api/libraries/1/rate?artist=Stephen+King", `{"rating": "18+"}`); code != 200 || !strings.Contains(body, `"rated": 2`) ||
		len(lib.rated) != 1 || lib.rated[0] != "1 Stephen King US 18+" {
		t.Fatalf("rate: %d %s %v", code, body, lib.rated)
	}
	for _, bad := range []string{`{"rating": "spooky"}`, `{}`} {
		if code, _ := send("POST", "/api/libraries/1/rate", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, body := send("PATCH", "/api/libraries/1", `{"unrated_min_age": 0}`); code != 200 || !strings.Contains(body, `"unrated_min_age": 0`) {
		t.Errorf("all ages: %d %s", code, body)
	}
	if code, body := send("PATCH", "/api/libraries/1", `{"unrated_min_age": null}`); code != 200 || !strings.Contains(body, `"unrated_min_age": null`) {
		t.Errorf("hidden: %d %s", code, body)
	}
	if code, _ := send("PATCH", "/api/libraries/1", `{"unrated_min_age": 30}`); code != 400 {
		t.Errorf("age 30: %d", code)
	}
}

func TestSpaceUsed(t *testing.T) {
	s, _ := libServer(nil)
	send(t, s, "POST", "/api/libraries", `{"name":"Movies","media_type":"movie","paths":["/home/jdube/movies"]}`)
	if code, body := send(t, s, "GET", "/api/libraries/usage", ""); code != 200 || !strings.Contains(body, `"bytes": 3000`) || !strings.Contains(body, `"library_id": 1`) {
		t.Fatalf("usage: %d %s", code, body)
	}
}

// A library is set up with its settings before its first scan.
func TestCreateLibraryWithSettings(t *testing.T) {
	s, store := libServer(nil)
	code, body := send(t, s, "POST", "/api/libraries", `{"name": "Music", "media_type": "music", "paths": ["/home/jdube/music"],
		"prefer_local_metadata": true, "retry_not_found_days": 30, "unrated_min_age": 13, "analysis": {"fingerprint": false, "loudness": null}}`)
	if code != http.StatusCreated {
		t.Fatalf("%d %s", code, body)
	}
	l := store.libs[0]
	if !l.PreferLocalMetadata || l.RetryNotFoundDays != 30 || l.UnratedMinAge == nil || *l.UnratedMinAge != 13 || len(l.Analysis) != 1 || l.Analysis["fingerprint"] {
		t.Errorf("stored %+v", l)
	}
	for req, want := range map[string]string{
		`{"name": "A", "media_type": "movie", "paths": ["/home/jdube/a"], "analysis": {"fingerprint": false}}`: "isn't for movie",
		`{"name": "B", "media_type": "music", "paths": ["/home/jdube/b"], "retry_not_found_days": 999}`:        "retry_not_found_days",
		`{"name": "C", "media_type": "music", "paths": ["/home/jdube/c"], "unrated_min_age": 40}`:              "unrated_min_age",
	} {
		if code, body := send(t, s, "POST", "/api/libraries", req); code != 400 || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s", req, code, body)
		}
	}
	if len(store.libs) != 1 {
		t.Errorf("a refused library was made: %d", len(store.libs))
	}
}
