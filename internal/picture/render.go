package picture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Renderer makes JPEGs of pictures with ffmpeg: thumbnails for the grid,
// and full-size copies of formats browsers can't show (HEIC, TIFF, BMP),
// each turned the way its EXIF orientation says. They're kept in Dir and
// made again when the file changes.
type Renderer struct {
	FFmpeg string // "" for "ffmpeg"
	Dir    string

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// ErrCantShow is a picture ffmpeg can't read (most camera RAW files).
var ErrCantShow = errors.New("this picture can't be shown here")

// orient is the ffmpeg filter that turns a picture upright.
func orient(o int) string {
	switch o {
	case 2:
		return "hflip"
	case 3:
		return "hflip,vflip"
	case 4:
		return "vflip"
	case 5:
		return "transpose=0"
	case 6:
		return "transpose=1"
	case 7:
		return "transpose=3"
	case 8:
		return "transpose=2"
	}
	return ""
}

func (r *Renderer) lock(key string) func() {
	r.mu.Lock()
	if r.locks == nil {
		r.locks = map[string]*sync.Mutex{}
	}
	l := r.locks[key]
	if l == nil {
		l = &sync.Mutex{}
		r.locks[key] = l
	}
	r.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// JPEG returns a JPEG of the picture at most size pixels on its long side
// (0: full size), upright. The file is made on first use and kept.
func (r *Renderer) JPEG(ctx context.Context, versionID int64, path string, orientation, size int) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("%d-%d-%d-%d.jpg", versionID, size, st.Size(), st.ModTime().Unix())
	out := filepath.Join(r.Dir, strconv.FormatInt(versionID%256, 16), name)
	defer r.lock(out)()
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	var filters []string
	if f := orient(orientation); f != "" {
		filters = append(filters, f)
	}
	if size > 0 {
		filters = append(filters, fmt.Sprintf("scale=w=%d:h=%d:force_original_aspect_ratio=decrease:flags=lanczos", size, size))
	}
	args := []string{"-nostdin", "-v", "error", "-noautorotate", "-i", path, "-frames:v", "1"}
	if len(filters) > 0 {
		args = append(args, "-vf", strings.Join(filters, ","))
	}
	tmp := out + ".tmp"
	args = append(args, "-q:v", "3", "-f", "mjpeg", "-y", tmp)
	bin := r.FFmpeg
	if bin == "" {
		bin = "ffmpeg"
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if b, err := exec.CommandContext(ctx, bin, args...).CombinedOutput(); err != nil {
		os.Remove(tmp)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w (%s)", ErrCantShow, strings.TrimSpace(firstLine(string(b))))
	}
	if err := os.Rename(tmp, out); err != nil {
		return "", err
	}
	return out, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
