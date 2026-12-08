package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestChecker(t *testing.T) {
	asks, notModified := 0, 0
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asks++
		if !strings.HasSuffix(r.URL.Path, "/repos/me/cv/compare/abcdef1234...main") {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			notModified++
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Write([]byte(`{"status":"ahead","ahead_by":2,"behind_by":0,"commits":[
			{"sha":"1111111aaaa","commit":{"message":"Older fix\n\nbody","committer":{"date":"2026-12-08T10:00:00Z"}}},
			{"sha":"2222222bbbb","commit":{"message":"Newer feature","committer":{"date":"2026-12-08T11:00:00Z"}}}]}`))
	}))
	defer gh.Close()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	on := true
	c := &Checker{Repo: "me/cv", Branch: "main", Version: "v0.0.1.5", Commit: "abcdef1234", BaseURL: gh.URL,
		MinGap: 10 * time.Minute, Now: func() time.Time { return now }, Enabled: func() bool { return on }}
	s := c.Status(context.Background(), false)
	if !s.Available || s.Behind != 2 || len(s.Changes) != 2 || s.Changes[0].Title != "Newer feature" || s.Changes[1].Title != "Older fix" || s.Changes[0].SHA != "2222222" {
		t.Fatalf("status %+v", s)
	}
	// Within the gap: no new ask.
	now = now.Add(5 * time.Minute)
	if s = c.Status(context.Background(), false); asks != 1 || !s.Available {
		t.Fatalf("asked %d times, %+v", asks, s)
	}
	// Forced: asks with the ETag, keeps the answer on 304.
	if s = c.Status(context.Background(), true); asks != 2 || notModified != 1 || s.Behind != 2 || !s.CheckedAt.Equal(now) {
		t.Fatalf("forced: asks %d, 304s %d, %+v", asks, notModified, s)
	}
	// After the gap: asks again.
	now = now.Add(11 * time.Minute)
	c.Status(context.Background(), false)
	if asks != 3 {
		t.Fatalf("after the gap: asks %d", asks)
	}
	// Off: nothing asked, nothing shown.
	on = false
	if s = c.Status(context.Background(), true); asks != 3 || s.Checking || s.Available {
		t.Fatalf("off: asks %d, %+v", asks, s)
	}
	// A commit GitHub doesn't know.
	on = true
	u := &Checker{Repo: "me/cv", Branch: "main", Commit: "fffffff999", BaseURL: gh.URL}
	if s = u.Status(context.Background(), true); s.Unknown == "" || s.Available {
		t.Fatalf("unknown commit: %+v", s)
	}
	// Local edits: compared by the commit, marked dirty.
	dirty := &Checker{Repo: "me/cv", Branch: "main", Commit: "abcdef1234-dirty", BaseURL: gh.URL}
	if s = dirty.Status(context.Background(), true); !s.Dirty || !s.Available {
		t.Fatalf("dirty: %+v", s)
	}
	// A build without a commit.
	d := &Checker{Repo: "me/cv", Branch: "main", BaseURL: gh.URL}
	if s = d.Status(context.Background(), true); s.Unknown == "" {
		t.Fatalf("dev build: %+v", s)
	}
}
