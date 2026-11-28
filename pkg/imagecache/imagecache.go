// Package imagecache keeps the pictures a server shows (posters, covers,
// backgrounds, photos) on its own disk, as Plex and Jellyfin do: each image
// is downloaded once from its source, smaller copies are made for card
// grids, and browsers load them from the server, never from the source. So
// art works without the internet once it's stored, sources don't see what
// people browse, and pages load faster.
//
// Pages get local URLs for remote images from Store.URL. A URL carries the
// remote address and an HMAC of it, so the server only fetches addresses it
// handed out itself: it isn't an open proxy.
//
// The CineVault server and the CineVault Cache both use it.
package imagecache

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif" // decoders for image.Decode
	"image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Widths are the sizes a page may ask for (?w=). Anything else is served at
// the original size.
var Widths = []int{185, 342, 500, 780, 1280}

// MaxBytes is the largest image fetched.
const MaxBytes = 25 << 20

// ErrNotImage: the source answered with something that isn't a picture.
var ErrNotImage = errors.New("not an image")

// Store keeps images under Dir. Secret signs local URLs; Prefix is where the
// Handler is mounted ("/api/images/"). Leave HTTP nil for the default
// client, which refuses loopback and link-local addresses, and private ones
// too unless AllowPrivate (a home server may use art from a LAN address;
// the CineVault Cache, on the internet, must not).
type Store struct {
	Dir          string
	Secret       []byte
	Prefix       string
	UserAgent    string
	AllowPrivate bool
	HTTP         *http.Client
	Log          *slog.Logger

	once    sync.Once
	client  *http.Client
	mu      sync.Mutex
	working map[string]*sync.Mutex // one fetch or resize per file at a time
}

// URL returns the local URL for a remote image: Prefix + the address and its
// signature. Anything that isn't an absolute http(s) URL (a local path, "")
// comes back as it is.
func (s *Store) URL(remote string) string {
	if !isRemote(remote) || s == nil || len(s.Secret) == 0 {
		return remote
	}
	return s.Prefix + base64.RawURLEncoding.EncodeToString([]byte(remote)) + "." + s.sign(remote)
}

// Remote returns the remote address behind one of this store's local URLs
// (with or without a ?w=), and false when it isn't one or the signature is
// wrong.
func (s *Store) Remote(local string) (string, bool) {
	if s == nil || !strings.HasPrefix(local, s.Prefix) {
		return "", false
	}
	tok := strings.TrimPrefix(local, s.Prefix)
	if i := strings.IndexByte(tok, '?'); i >= 0 {
		tok = tok[:i]
	}
	return s.decode(tok)
}

func (s *Store) decode(tok string) (string, bool) {
	enc, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || !isRemote(string(raw)) {
		return "", false
	}
	if !hmac.Equal([]byte(sig), []byte(s.sign(string(raw)))) {
		return "", false
	}
	return string(raw), true
}

func (s *Store) sign(remote string) string {
	m := hmac.New(sha256.New, s.Secret)
	m.Write([]byte(remote))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

func isRemote(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

// Handler serves local URLs: Prefix + token, with ?w= for a smaller copy.
// Images change address when they change, so they're cached for a year.
func (s *Store) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.URL.Path, s.Prefix)
		remote, ok := s.decode(tok)
		if !ok {
			http.NotFound(w, r)
			return
		}
		width, _ := strconv.Atoi(r.URL.Query().Get("w"))
		path, ctype, err := s.Get(r.Context(), remote, width)
		if err != nil {
			if s.Log != nil && !errors.Is(err, context.Canceled) {
				s.Log.Warn("image", "host", hostOf(remote), "error", err)
			}
			http.Error(w, "image unavailable", http.StatusBadGateway)
			return
		}
		f, err := os.Open(path)
		if err != nil {
			http.Error(w, "image unavailable", http.StatusInternalServerError)
			return
		}
		defer f.Close()
		h := w.Header()
		h.Set("Content-Type", ctype)
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		h.Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, "", time.Time{}, f)
	})
}

// Get returns a stored image's file and type, downloading it first when
// it isn't stored yet. A width from Widths gets a copy that wide at most
// (JPEG); one the original is no wider than, or an image Go can't decode
// (WebP), gets the original.
func (s *Store) Get(ctx context.Context, remote string, width int) (path, contentType string, err error) {
	orig := s.file(remote, 0)
	if err := s.ensure(ctx, remote, orig); err != nil {
		return "", "", err
	}
	if !validWidth(width) {
		return orig, sniff(orig), nil
	}
	small := s.file(remote, width)
	lock := s.lock(small)
	lock.Lock()
	defer lock.Unlock()
	if _, err := os.Stat(small); err == nil {
		return small, "image/jpeg", nil
	}
	ok, err := resize(orig, small, width)
	if err != nil || !ok {
		return orig, sniff(orig), nil
	}
	return small, "image/jpeg", nil
}

// Has reports whether a remote image is stored.
func (s *Store) Has(remote string) bool {
	_, err := os.Stat(s.file(remote, 0))
	return err == nil
}

// Warm downloads the images not stored yet, one at a time with a pause
// between them, so art works later without the internet. It stops when ctx
// ends and returns how many it fetched.
func (s *Store) Warm(ctx context.Context, remotes []string, pause time.Duration) int {
	n := 0
	seen := map[string]bool{}
	for _, u := range remotes {
		if !isRemote(u) || seen[u] || s.Has(u) {
			continue
		}
		seen[u] = true
		if err := s.ensure(ctx, u, s.file(u, 0)); err != nil {
			if ctx.Err() != nil {
				return n
			}
			if s.Log != nil {
				s.Log.Debug("warm image", "host", hostOf(u), "error", err)
			}
		} else {
			n++
		}
		select {
		case <-ctx.Done():
			return n
		case <-time.After(pause):
		}
	}
	return n
}

// Size is how much the store holds, in bytes and files.
func (s *Store) Size() (bytes int64, files int) {
	_ = filepath.WalkDir(s.Dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				bytes += info.Size()
				files++
			}
		}
		return nil
	})
	return bytes, files
}

// file is where an image (width 0) or its copy is kept: Dir/ab/abcdef….
func (s *Store) file(remote string, width int) string {
	sum := sha256.Sum256([]byte(remote))
	name := hex.EncodeToString(sum[:])
	if width > 0 {
		name += "-w" + strconv.Itoa(width) + ".jpg"
	}
	return filepath.Join(s.Dir, name[:2], name)
}

func (s *Store) lock(path string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.working == nil {
		s.working = map[string]*sync.Mutex{}
	}
	l, ok := s.working[path]
	if !ok {
		l = &sync.Mutex{}
		s.working[path] = l
	}
	return l
}

func (s *Store) ensure(ctx context.Context, remote, path string) error {
	lock := s.lock(path)
	lock.Lock()
	defer lock.Unlock()
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	data, err := s.fetch(ctx, remote)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".part-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (s *Store) fetch(ctx context.Context, remote string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, remote, nil)
	if err != nil {
		return nil, err
	}
	if s.UserAgent != "" {
		req.Header.Set("User-Agent", s.UserAgent)
	}
	req.Header.Set("Accept", "image/*")
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", hostOf(remote), resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, fmt.Errorf("image over %d MB", MaxBytes>>20)
	}
	if !strings.HasPrefix(http.DetectContentType(data), "image/") {
		return nil, ErrNotImage
	}
	return data, nil
}

func (s *Store) httpClient() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	s.once.Do(func() {
		dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil {
				return fmt.Errorf("bad address %q", host)
			}
			if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() ||
				(!s.AllowPrivate && ip.IsPrivate()) {
				return fmt.Errorf("refusing to fetch images from %s", ip)
			}
			return nil
		}}
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = http.ProxyFromEnvironment
		tr.DialContext = dialer.DialContext
		s.client = &http.Client{Timeout: 30 * time.Second, Transport: tr,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				return nil
			}}
	})
	return s.client
}

func validWidth(w int) bool {
	for _, x := range Widths {
		if x == w {
			return true
		}
	}
	return false
}

func sniff(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	return http.DetectContentType(head[:n])
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil {
		return p.Host
	}
	return ""
}

// resize writes a copy of src at most width wide as JPEG. It reports false
// when the original is narrow enough already or can't be decoded.
func resize(src, dst string, width int) (bool, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return false, nil // WebP and the like: the original is served
	}
	b := img.Bounds()
	if b.Dx() <= width {
		return false, nil
	}
	h := b.Dy() * width / b.Dx()
	if h < 1 {
		h = 1
	}
	out := scale(img, width, h)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 85}); err != nil {
		return false, err
	}
	tmp := dst + ".part"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return false, err
	}
	return true, os.Rename(tmp, dst)
}

// scale shrinks an image to w×h by averaging the source pixels each
// destination pixel covers (a box filter: sharp enough for shrinking).
func scale(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	sw, sh := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, (y+1)*sh/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, (x+1)*sw/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a, n uint32
			for sy := y0; sy < y1; sy++ {
				row := rgba.Pix[sy*rgba.Stride:]
				for sx := x0; sx < x1; sx++ {
					p := row[sx*4 : sx*4+4]
					r += uint32(p[0])
					g += uint32(p[1])
					bl += uint32(p[2])
					a += uint32(p[3])
					n++
				}
			}
			o := out.Pix[y*out.Stride+x*4:]
			o[0], o[1], o[2], o[3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n)
		}
	}
	return out
}
