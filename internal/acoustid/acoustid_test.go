package acoustid

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPick(t *testing.T) {
	m := Match{Score: 0.95, Recordings: []Recording{
		{ID: "a", ReleaseGroups: []string{"rg-single"}},
		{ID: "b", ReleaseGroups: []string{"rg-album", "rg-best-of"}},
	}}
	for _, c := range []struct {
		m            Match
		title, group string
		want         string
	}{
		{m, "a", "rg-album", "a"}, // the title's own recording first
		{m, "", "rg-album", "b"},  // else the one on its album
		{m, "", "rg-unknown", ""}, // two, neither on the album
		{Match{Score: 0.95, Recordings: m.Recordings[:1]}, "", "", "a"},
		{Match{Score: 0.5, Recordings: m.Recordings[:1]}, "", "", ""}, // weak
	} {
		if got := Pick(c.m, c.title, c.group); got != c.want {
			t.Errorf("Pick(%v, %q, %q) = %q, want %q", c.m.Score, c.title, c.group, got, c.want)
		}
	}
}

func TestLookup(t *testing.T) {
	var got, raw []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		raw = append(raw, string(b))
		r.Body = io.NopCloser(strings.NewReader(string(b)))
		_ = r.ParseForm()
		got = append(got, fmt.Sprintf("%s %s %s %s %s", r.URL.Path, r.Form.Get("client"), r.Form.Get("user"), r.Form.Get("duration"), r.Form.Get("meta")))
		switch r.Form.Get("fingerprint") {
		case "known":
			fmt.Fprint(w, `{"status":"ok","results":[{"id":"t1","score":0.62,"recordings":[{"id":"low"}]},
				{"id":"t2","score":0.97,"recordings":[{"id":"rec","releasegroups":[{"id":"rg"}]}]}]}`)
		case "badkey":
			fmt.Fprint(w, `{"status":"error","error":{"code":4,"message":"invalid API key"}}`)
		default:
			fmt.Fprint(w, `{"status":"ok","results":[]}`)
		}
	}))
	defer srv.Close()
	c := &Client{AppKey: func() string { return "app" }, UserKey: func() string { return "mine" }, BaseURL: srv.URL}
	start := time.Now()
	m, ok, err := c.Lookup(context.Background(), Fingerprint{Duration: 241.6, Fingerprint: "known"})
	if err != nil || !ok || m.Score != 0.97 || len(m.Recordings) != 1 || m.Recordings[0].ID != "rec" || m.Recordings[0].ReleaseGroups[0] != "rg" {
		t.Fatalf("known: %+v %v %v", m, ok, err)
	}
	if _, ok, err := c.Lookup(context.Background(), Fingerprint{Duration: 10, Fingerprint: "other"}); ok || err != nil {
		t.Errorf("unknown: %v %v", ok, err)
	}
	if _, _, err := c.Lookup(context.Background(), Fingerprint{Duration: 10, Fingerprint: "badkey"}); !errors.Is(err, ErrKey) {
		t.Errorf("bad key: %v", err)
	}
	if time.Since(start) < 2*minGap {
		t.Error("three lookups weren't spaced out")
	}
	if got[0] != "/lookup app mine 242 recordings releasegroups compress" {
		t.Errorf("request %q", got[0])
	}
	// On the wire the meta values are joined by "+", as AcoustID expects;
	// a literal "+" (%2B) is one value it doesn't know.
	if !strings.Contains(raw[0], "meta=recordings+releasegroups+compress") || strings.Contains(raw[0], "%2B") {
		t.Errorf("body %q", raw[0])
	}
}

func TestReady(t *testing.T) {
	before, after := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	app := func() string { return "app" }
	none := func() string { return "" }
	if !(&Client{AppKey: app, UserKey: none}).Ready(before) {
		t.Error("app key alone, 2026: not ready")
	}
	if (&Client{AppKey: app, UserKey: none}).Ready(after) {
		t.Error("app key alone, 2027: ready")
	}
	if !(&Client{AppKey: app, UserKey: app}).Ready(after) || (&Client{AppKey: none, UserKey: app}).Ready(before) {
		t.Error("keys")
	}
}

func TestFpcalc(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fpcalc")
	script := "#!/bin/sh\nif [ \"$2\" = \"/bad\" ]; then echo 'ERROR: Could not open the input file' >&2; exit 2; fi\n" +
		"echo '{\"duration\": 241.6, \"fingerprint\": \"AQAAx\"}'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f := Fpcalc{Path: fake}
	fp, err := f.Fingerprint(context.Background(), "/song.flac")
	if err != nil || fp.Fingerprint != "AQAAx" || fp.Duration != 241.6 {
		t.Errorf("fingerprint %+v %v", fp, err)
	}
	if _, err := f.Fingerprint(context.Background(), "/bad"); err == nil || err.Error() != "fpcalc: ERROR: Could not open the input file" {
		t.Errorf("bad file: %v", err)
	}
	if (Fpcalc{Path: ""}).Available() && os.Getenv("PATH") == "" {
		t.Error("found without a PATH")
	}
}

type memStore struct {
	jobs  []Job
	saved map[int64][2]string
}

func (m *memStore) FingerprintDue(context.Context, int) ([]Job, error) { return m.jobs, nil }
func (m *memStore) SaveFingerprint(_ context.Context, id int64, rec, state string) error {
	m.saved[id] = [2]string{rec, state}
	return nil
}

func TestWorker(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fpcalc")
	script := "#!/bin/sh\ncase \"$2\" in\n*broken*) echo 'ERROR: decoding failed' >&2; exit 2;;\n" +
		"*known*) echo '{\"duration\": 200, \"fingerprint\": \"known\"}';;\n*) echo '{\"duration\": 200, \"fingerprint\": \"other\"}';;\nesac\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("fingerprint") == "known" {
			fmt.Fprint(w, `{"status":"ok","results":[{"score":0.99,"recordings":[{"id":"rec-a","releasegroups":[{"id":"rg"}]},{"id":"rec-b"}]}]}`)
			return
		}
		fmt.Fprint(w, `{"status":"ok","results":[]}`)
	}))
	defer srv.Close()
	st := &memStore{saved: map[int64][2]string{}, jobs: []Job{
		{VersionID: 1, Path: "/m/known.flac", ReleaseGroup: "rg"},
		{VersionID: 2, Path: "/m/other.flac"},
		{VersionID: 3, Path: "/m/broken.flac"},
	}}
	on := true
	w := &Worker{Store: st, Fpcalc: Fpcalc{Path: fake},
		Client:  &Client{AppKey: func() string { return "app" }, UserKey: func() string { return "mine" }, BaseURL: srv.URL},
		Enabled: func(context.Context) bool { return on }}
	n, err := w.RunOnce(context.Background(), 10)
	if err != nil || n != 3 {
		t.Fatalf("ran %d %v", n, err)
	}
	want := map[int64][2]string{1: {"rec-a", StateMatched}, 2: {"", StateNotFound}, 3: {"", StateFailed}}
	for id, wv := range want {
		if st.saved[id] != wv {
			t.Errorf("file %d: %v, want %v", id, st.saved[id], wv)
		}
	}
	if s := w.Status(); s.Done != 3 || s.LastError != "fpcalc: ERROR: decoding failed" {
		t.Errorf("status %+v", s)
	}
	on = false
	if n, _ := w.RunOnce(context.Background(), 10); n != 0 || w.Why(context.Background(), time.Now()) != "turned off" {
		t.Error("ran while turned off")
	}
}
