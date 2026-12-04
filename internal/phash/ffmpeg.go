package phash

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// QuickFrames is how many frames a quick hash takes, spread from 10% to
// 90% of the file.
const QuickFrames = 9

// MaxDeepSamples caps a deep scan's frames: a file longer than this many
// seconds is sampled less often than once a second.
const MaxDeepSamples = 4 * 3600

// FFmpeg reads frames with ffmpeg, at low priority.
type FFmpeg struct {
	Path string // the ffmpeg binary; "" for "ffmpeg"
}

var scale = fmt.Sprintf("scale=%d:%d:flags=area,format=gray", Size, Size)

func (f FFmpeg) command(ctx context.Context, args ...string) *exec.Cmd {
	bin := f.Path
	if bin == "" {
		bin = "ffmpeg"
	}
	// nice keeps playback and scans ahead of hashing on a busy server.
	if nice, err := exec.LookPath("nice"); err == nil {
		return exec.CommandContext(ctx, nice, append([]string{"-n", "15", bin}, args...)...)
	}
	return exec.CommandContext(ctx, bin, args...)
}

// Quick hashes QuickFrames frames spread through a file of this length;
// a frame that can't be read or is blank is 0.
func (f FFmpeg) Quick(ctx context.Context, path string, duration float64) ([]uint64, error) {
	if duration <= 0 {
		return nil, errors.New("the file's length isn't known")
	}
	out := make([]uint64, QuickFrames)
	read := 0
	for i := range out {
		t := duration * float64(i+1) / float64(QuickFrames+1)
		g, err := f.frame(ctx, path, t)
		if err != nil && t > 1 && ctx.Err() == nil {
			g, err = f.frame(ctx, path, t-1) // a frame a second earlier
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil {
			out[i] = Hash(g)
			read++
		}
	}
	if read == 0 {
		return nil, errors.New("no frame could be read")
	}
	return out, nil
}

// Still hashes a picture (its first frame, for an animated GIF).
func (f FFmpeg) Still(ctx context.Context, path string) (uint64, error) {
	g, err := f.frame(ctx, path, -1)
	if err != nil {
		return 0, fmt.Errorf("the picture can't be read: %s", firstLine(err.Error()))
	}
	return Hash(g), nil
}

func (f FFmpeg) frame(ctx context.Context, path string, t float64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	args := []string{"-nostdin", "-v", "error"}
	if t >= 0 {
		args = append(args, "-ss", strconv.FormatFloat(t, 'f', 3, 64))
	}
	args = append(args, "-i", path, "-map", "0:v:0", "-frames:v", "1", "-an", "-sn", "-dn", "-vf", scale, "-f", "rawvideo", "-")
	cmd := f.command(ctx, args...)
	b, err := cmd.Output()
	if len(b) < Size*Size {
		if err == nil {
			err = errors.New("no frame")
		}
		return nil, err
	}
	return b[:Size*Size], nil
}

// DeepStep is how many seconds apart a deep scan's frames are for a file
// of this length: 1, or more for files longer than MaxDeepSamples seconds.
func DeepStep(duration float64) float64 {
	if duration <= MaxDeepSamples {
		return 1
	}
	return duration / MaxDeepSamples
}

// Deep hashes a frame every step seconds from the start of the file, in
// one pass that decodes the whole video (with the GPU when ffmpeg can).
// Slow: about as long as decoding the file.
func (f FFmpeg) Deep(ctx context.Context, path string, duration, step float64) ([]uint64, error) {
	limit := 30*time.Minute + 2*time.Duration(duration*float64(time.Second))
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	vf := "fps=1/" + strconv.FormatFloat(step, 'f', 4, 64) + "," + scale
	cmd := f.command(ctx, "-nostdin", "-v", "error", "-hwaccel", "auto", "-i", path,
		"-map", "0:v:0", "-an", "-sn", "-dn", "-vf", vf, "-f", "rawvideo", "-")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	r := bufio.NewReaderSize(pipe, 64<<10)
	var out []uint64
	buf := make([]byte, Size*Size)
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			break
		}
		out = append(out, Hash(buf))
	}
	werr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(out) == 0 {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" && werr != nil {
			msg = werr.Error()
		}
		return nil, fmt.Errorf("no frames: %s", firstLine(msg))
	}
	return out, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// Pack and Unpack store hashes as bytes (8 big-endian bytes each).
func Pack(h []uint64) []byte {
	b := make([]byte, 8*len(h))
	for i, v := range h {
		for k := 0; k < 8; k++ {
			b[i*8+k] = byte(v >> (56 - 8*k))
		}
	}
	return b
}

func Unpack(b []byte) []uint64 {
	out := make([]uint64, len(b)/8)
	for i := range out {
		var v uint64
		for k := 0; k < 8; k++ {
			v = v<<8 | uint64(b[i*8+k])
		}
		out[i] = v
	}
	return out
}
