package imagecache

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pngBytes(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 200, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func source(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	big := pngBytes(1000, 1500)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/poster.png":
			w.Write(big)
		case "/small.png":
			w.Write(pngBytes(100, 150))
		case "/page.html":
			w.Write([]byte("<html>not an image</html>"))
		case "/move":
			http.Redirect(w, r, "/small.png", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func newStore(t *testing.T) *Store {
	// The test source is on 127.0.0.1, so the store uses a plain client.
	return &Store{Dir: t.TempDir(), Secret: []byte("secret"), Prefix: "/api/images/", HTTP: http.DefaultClient}
}

func TestURLs(t *testing.T) {
	s := newStore(t)
	remote := "https://image.tmdb.org/t/p/w500/abc.jpg"
	local := s.URL(remote)
	if !strings.HasPrefix(local, "/api/images/") || strings.Contains(local, "tmdb.org") {
		t.Fatalf("local URL %q", local)
	}
	if got, ok := s.Remote(local + "?w=342"); !ok || got != remote {
		t.Errorf("back to remote: %q %v", got, ok)
	}
	if _, ok := s.Remote(local[:len(local)-2] + "xx"); ok {
		t.Error("a tampered signature was accepted")
	}
	other := &Store{Secret: []byte("other"), Prefix: "/api/images/"}
	if _, ok := other.Remote(local); ok {
		t.Error("another server's URL was accepted")
	}
	for _, keep := range []string{"", "/api/art/7", "/api/versions/3/cover", "data:image/png;base64,xx"} {
		if s.URL(keep) != keep {
			t.Errorf("%q was rewritten", keep)
		}
	}
	var none *Store
	if none.URL(remote) != remote {
		t.Error("a nil store rewrote a URL")
	}
}

func TestServeFetchesOnceAndResizes(t *testing.T) {
	src, hits := source(t)
	s := newStore(t)
	h := s.Handler()
	get := func(u string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", u, nil))
		return rec
	}

	local := s.URL(src.URL + "/poster.png")
	rec := get(local)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("original: %d %v", rec.Code, rec.Header())
	}
	rec = get(local + "?w=342")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("small copy: %d %v", rec.Code, rec.Header())
	}
	img, err := jpeg.Decode(rec.Body)
	if err != nil || img.Bounds().Dx() != 342 || img.Bounds().Dy() != 513 {
		t.Errorf("small copy size: %v %v", img.Bounds(), err)
	}
	get(local + "?w=342")
	get(local + "?w=999") // not a size: the original
	if hits.Load() != 1 {
		t.Errorf("source asked %d times, want once", hits.Load())
	}
	if !s.Has(src.URL + "/poster.png") {
		t.Error("not stored")
	}
	if b, n := s.Size(); n != 2 || b == 0 {
		t.Errorf("size: %d bytes in %d files", b, n)
	}

	// A narrow original is served as it is; redirects are followed.
	if rec := get(s.URL(src.URL+"/move") + "?w=342"); rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("narrow, redirected: %d %v", rec.Code, rec.Header())
	}
	for name, u := range map[string]string{
		"not an image": s.URL(src.URL + "/page.html"),
		"missing":      s.URL(src.URL + "/gone.png"),
	} {
		if rec := get(u); rec.Code != http.StatusBadGateway {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := get("/api/images/" + "aGVsbG8.bad"); rec.Code != http.StatusNotFound {
		t.Errorf("unsigned: %d", rec.Code)
	}
}

func TestRefusesInternalAddresses(t *testing.T) {
	src, hits := source(t)
	s := &Store{Dir: t.TempDir(), Secret: []byte("k"), Prefix: "/i/"}
	if _, _, err := s.Get(context.Background(), src.URL+"/poster.png", 0); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Errorf("loopback fetched: %v", err)
	}
	if hits.Load() != 0 {
		t.Error("the loopback source was reached")
	}
}

func TestWarm(t *testing.T) {
	src, hits := source(t)
	s := newStore(t)
	n := s.Warm(context.Background(), []string{src.URL + "/poster.png", src.URL + "/poster.png", src.URL + "/gone.png", "/api/art/3", ""}, time.Millisecond)
	if n != 1 || hits.Load() != 2 || !s.Has(src.URL+"/poster.png") {
		t.Errorf("warmed %d, %d requests", n, hits.Load())
	}
	if again := s.Warm(context.Background(), []string{src.URL + "/poster.png"}, time.Millisecond); again != 0 || hits.Load() != 2 {
		t.Errorf("warm again: %d, %d requests", again, hits.Load())
	}
}
