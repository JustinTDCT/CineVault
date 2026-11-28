package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/match"
)

type fakeFix struct {
	titles  map[int64]match.FixTitle
	applied string
	after   chan struct{}
	err     error
}

func (f *fakeFix) Title(_ context.Context, id int64) (match.FixTitle, error) {
	t, ok := f.titles[id]
	if !ok {
		return t, match.ErrNoTitle
	}
	return t, nil
}
func (f *fakeFix) Source(mt string) string {
	if mt == "comic" {
		return ""
	}
	return "TMDb"
}
func (f *fakeFix) Search(_ context.Context, t match.FixTitle, name, artist string, year int) ([]match.Candidate, error) {
	if f.err != nil {
		return nil, f.err
	}
	return []match.Candidate{{ID: "679", Title: name, Year: year, Current: t.MatchID == "679"}}, nil
}
func (f *fakeFix) Apply(_ context.Context, t match.FixTitle, name, artist string, year int, id string) error {
	if t.Locked {
		return match.ErrLocked
	}
	if id == "gone" {
		return match.ErrGone
	}
	f.applied = name + "|" + artist + "|" + id
	return nil
}
func (f *fakeFix) Refresh(_ context.Context, t match.FixTitle) (match.Result, error) {
	return match.Result{Matched: 1, Messages: []string{}}, nil
}

func fixServer() (*Server, *fakeFix) {
	f := &fakeFix{titles: map[int64]match.FixTitle{
		1: {ID: 1, MediaType: "movie", Name: "Aliens", Year: 1991, MatchID: "679"},
		2: {ID: 2, MediaType: "movie", Name: "Locked", Locked: true},
		3: {ID: 3, MediaType: "comic", Name: "Aliens"},
	}, after: make(chan struct{}, 4)}
	return New(Options{Libraries: &fakeLibraries{}, Fix: f, AfterMatch: func() { f.after <- struct{}{} },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}), f
}

func TestFixMatchSearch(t *testing.T) {
	s, f := fixServer()
	code, body := send(t, s, "GET", "/api/titles/1/match", "")
	var res fixMatchResponse
	if err := json.Unmarshal([]byte(body), &res); err != nil || code != http.StatusOK || res.Name != "Aliens" || res.Year != 1991 ||
		res.Source != "TMDb" || len(res.Candidates) != 1 || !res.Candidates[0].Current {
		t.Fatalf("default search: %d %s", code, body)
	}
	code, body = send(t, s, "GET", "/api/titles/1/match?name=Aliens&year=1986", "")
	res = fixMatchResponse{}
	if json.Unmarshal([]byte(body), &res); code != http.StatusOK || res.Year != 1986 || res.Candidates[0].Year != 1986 {
		t.Errorf("search with a year: %d %s", code, body)
	}
	if code, body := send(t, s, "GET", "/api/titles/1/match?name=Aliens&year=1986", ""); code != 200 || !strings.Contains(body, `"candidates"`) {
		t.Errorf("again: %d", code)
	}
	for path, want := range map[string]int{
		"/api/titles/1/match?name=x&year=abc": http.StatusBadRequest,
		"/api/titles/9/match":                 http.StatusNotFound,
		"/api/titles/x/match":                 http.StatusBadRequest,
		"/api/titles/3/match":                 http.StatusServiceUnavailable,
	} {
		if code, _ := send(t, s, "GET", path, ""); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}
	f.err = errors.New("TMDb returned HTTP 503")
	if code, body := send(t, s, "GET", "/api/titles/1/match", ""); code != http.StatusBadGateway || !strings.Contains(body, "503") {
		t.Errorf("source down: %d %s", code, body)
	}
}

func TestFixMatchApplyAndRefresh(t *testing.T) {
	s, f := fixServer()
	if code, body := send(t, s, "POST", "/api/titles/1/match", `{"id":"679","name":"Aliens","year":1986}`); code != http.StatusNoContent || f.applied != "Aliens||679" {
		t.Fatalf("apply: %d %s %q", code, body, f.applied)
	}
	<-f.after
	if code, _ := send(t, s, "POST", "/api/titles/1/match", `{"id":"5"}`); code != http.StatusNoContent || f.applied != "Aliens||5" {
		t.Errorf("apply without a search: %d %q", code, f.applied)
	}
	<-f.after
	for body, want := range map[string]int{
		`{"id":"gone","name":"x"}`: http.StatusConflict,
		`{"name":"x"}`:             http.StatusBadRequest,
		`{"id":"1","what":1}`:      http.StatusBadRequest,
	} {
		if code, _ := send(t, s, "POST", "/api/titles/1/match", body); code != want {
			t.Errorf("%s: %d, want %d", body, code, want)
		}
	}
	if code, body := send(t, s, "POST", "/api/titles/2/match", `{"id":"1"}`); code != http.StatusConflict || !strings.Contains(body, "locked") {
		t.Errorf("locked: %d %s", code, body)
	}
	code, body := send(t, s, "POST", "/api/titles/1/refresh", "")
	if code != http.StatusOK || !strings.Contains(body, `"matched": 1`) {
		t.Errorf("refresh: %d %s", code, body)
	}
	<-f.after
	if code, _ := send(t, New(Options{Libraries: &fakeLibraries{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}), "GET", "/api/titles/1/match", ""); code != http.StatusServiceUnavailable {
		t.Errorf("no fixer: %d", code)
	}
}
