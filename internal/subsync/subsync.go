// Package subsync lines a downloaded subtitle up with a video's audio
// (Subtitle downloads spec §7), the way ffsubsync does: FFmpeg reads the
// audio, speech is found in 20 ms steps, and the subtitle's timing is moved
// to where its lines best cover speech. It tries the usual frame-rate
// mix-ups (23.976, 24, 25 fps) as well as plain offsets, and leaves the
// subtitle alone unless the fit is clearly better.
package subsync

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Step is the length of one audio frame.
const Step = 20 * time.Millisecond

const sampleRate = 8000
const frameSamples = sampleRate * int(Step/time.Millisecond) / 1000

// MaxShift is the largest offset tried either way.
const MaxShift = 90 * time.Second

// Speech reads a video's first audio track and says, for each 20 ms frame,
// whether someone seems to be speaking: voice frequencies only, louder than
// the film's quiet parts.
func Speech(ctx context.Context, ffmpeg, video string) ([]bool, error) {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-i", video,
		"-map", "0:a:0", "-vn", "-sn", "-dn", "-af", "highpass=f=200,lowpass=f=3400",
		"-ac", "1", "-ar", strconv.Itoa(sampleRate), "-f", "s16le", "pipe:1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	energies, readErr := frameEnergies(bufio.NewReaderSize(out, 1<<16))
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("read the audio: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	if readErr != nil {
		return nil, readErr
	}
	return voiced(energies), nil
}

// frameEnergies reads 16-bit samples and returns each frame's log energy.
func frameEnergies(r io.Reader) ([]float64, error) {
	var out []float64
	buf := make([]byte, frameSamples*2)
	for {
		_, err := io.ReadFull(r, buf)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		var sum float64
		for i := 0; i < len(buf); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(buf[i:])))
			sum += v * v
		}
		out = append(out, math.Log10(1+sum/float64(frameSamples)))
	}
}

// voiced marks frames louder than the quiet parts: above a point between
// the 40th and 95th percentile of the film's own loudness.
func voiced(e []float64) []bool {
	if len(e) == 0 {
		return nil
	}
	sorted := append([]float64(nil), e...)
	sort.Float64s(sorted)
	lo, hi := sorted[len(sorted)*40/100], sorted[len(sorted)*95/100]
	cut := lo + 0.35*(hi-lo)
	out := make([]bool, len(e))
	for i, v := range e {
		out[i] = v > cut
	}
	return out
}

// Cue is one subtitle line's time.
type Cue struct{ Start, End time.Duration }

// Fit is how a subtitle should move: each time becomes time×Ratio + Offset.
type Fit struct {
	Ratio  float64
	Offset time.Duration
	// Gain is how much better the fit covers speech than leaving it alone,
	// as a share of the subtitle's length (0.05 is 5 points better).
	Gain float64
}

// ratios are the frame-rate mix-ups tried: the subtitle timed for one rate,
// the video at another.
var ratios = []float64{1, 25 / 23.976, 23.976 / 25, 24 / 23.976, 23.976 / 24, 25.0 / 24, 24.0 / 25}

// Align finds the move that best fits cues to speech.
func Align(cues []Cue, speech []bool) Fit {
	// s is +1 for speech and -1 for quiet; P its running total, so a cue's
	// score at any offset is one subtraction.
	n := len(speech)
	P := make([]int, n+1)
	for i, v := range speech {
		d := -1
		if v {
			d = 1
		}
		P[i+1] = P[i] + d
	}
	at := func(i int) int {
		switch {
		case i <= 0:
			return 0
		case i >= n:
			return P[n]
		}
		return P[i]
	}
	frames := func(d time.Duration) int { return int(d / Step) }
	// Each ratio's cue frames, worked out once.
	type span struct{ a, b int }
	scaled := func(ratio float64) []span {
		out := make([]span, 0, len(cues))
		for _, c := range cues {
			a, b := frames(time.Duration(float64(c.Start)*ratio)), frames(time.Duration(float64(c.End)*ratio))
			if b > a {
				out = append(out, span{a, b})
			}
		}
		return out
	}
	score := func(spans []span, off int) (s, length int) {
		for _, c := range spans {
			a, b := c.a+off, c.b+off
			// Outside the audio counts as quiet.
			outside := 0
			if a < 0 {
				outside += min(b, 0) - a
			}
			if b > n {
				outside += b - max(a, n)
			}
			s += at(b) - at(a) - outside
			length += b - a
		}
		return s, length
	}
	plain := scaled(1)
	base, length := score(plain, 0)
	if length == 0 {
		return Fit{Ratio: 1}
	}
	best := Fit{Ratio: 1}
	bestScore := base
	limit := frames(MaxShift)
	for _, r := range ratios {
		spans := plain
		if r != 1 {
			spans = scaled(r)
		}
		for off := -limit; off <= limit; off++ {
			s, _ := score(spans, off)
			// The plain ratio and earlier tries win ties.
			if s > bestScore {
				bestScore, best = s, Fit{Ratio: r, Offset: time.Duration(off) * Step}
			}
		}
	}
	best.Gain = float64(bestScore-base) / float64(2*length)
	return best
}

// MinGain is how much better a fit must be to move the subtitle.
const MinGain = 0.04

// Sync lines an SRT subtitle up with a video. It returns the subtitle,
// moved or not, and the move's offset in milliseconds (0 when unchanged).
func Sync(ctx context.Context, ffmpeg, video string, srt []byte) ([]byte, int, error) {
	cues, err := ParseSRT(srt)
	if err != nil {
		return srt, 0, err
	}
	if len(cues) < 5 {
		return srt, 0, errors.New("too few lines to sync")
	}
	speech, err := Speech(ctx, ffmpeg, video)
	if err != nil {
		return srt, 0, err
	}
	fit := Align(cues, speech)
	if fit.Gain < MinGain || (fit.Ratio == 1 && fit.Offset.Abs() < 100*time.Millisecond) {
		return srt, 0, nil
	}
	return Shift(srt, fit), int(fit.Offset / time.Millisecond), nil
}

var srtTime = regexp.MustCompile(`(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})\s*-->\s*(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})`)

func parseTime(h, m, s, ms string) time.Duration {
	hh, _ := strconv.Atoi(h)
	mm, _ := strconv.Atoi(m)
	ss, _ := strconv.Atoi(s)
	for len(ms) < 3 {
		ms += "0"
	}
	mi, _ := strconv.Atoi(ms)
	return time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute + time.Duration(ss)*time.Second + time.Duration(mi)*time.Millisecond
}

// ParseSRT reads the times of an SRT subtitle's lines.
func ParseSRT(b []byte) ([]Cue, error) {
	var out []Cue
	for _, m := range srtTime.FindAllSubmatch(b, -1) {
		out = append(out, Cue{Start: parseTime(string(m[1]), string(m[2]), string(m[3]), string(m[4])),
			End: parseTime(string(m[5]), string(m[6]), string(m[7]), string(m[8]))})
	}
	if len(out) == 0 {
		return nil, errors.New("no subtitle lines found")
	}
	return out, nil
}

func formatTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// Shift rewrites an SRT subtitle's times by a fit, leaving the rest as it was.
func Shift(b []byte, f Fit) []byte {
	move := func(d time.Duration) time.Duration { return time.Duration(float64(d)*f.Ratio) + f.Offset }
	return srtTime.ReplaceAllFunc(b, func(m []byte) []byte {
		p := srtTime.FindSubmatch(m)
		a := parseTime(string(p[1]), string(p[2]), string(p[3]), string(p[4]))
		z := parseTime(string(p[5]), string(p[6]), string(p[7]), string(p[8]))
		return []byte(formatTime(move(a)) + " --> " + formatTime(move(z)))
	})
}
