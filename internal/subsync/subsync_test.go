package subsync

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// lines makes n subtitle lines at random times, and speech that matches
// them moved by shift (and scaled by ratio).
func lines(n int, shift time.Duration, ratio float64) ([]Cue, []bool) {
	r := rand.New(rand.NewSource(1))
	var cues []Cue
	t := 10 * time.Second
	for i := 0; i < n; i++ {
		t += time.Duration(1+r.Intn(6)) * time.Second
		d := time.Duration(800+r.Intn(3000)) * time.Millisecond
		cues = append(cues, Cue{t, t + d})
		t += d
	}
	speech := make([]bool, int((t+time.Minute)/Step))
	for _, c := range cues {
		a := int((time.Duration(float64(c.Start)*ratio) + shift) / Step)
		b := int((time.Duration(float64(c.End)*ratio) + shift) / Step)
		for i := max(a, 0); i < b && i < len(speech); i++ {
			speech[i] = r.Intn(10) > 1 // speech isn't solid
		}
	}
	// Some noise outside lines.
	for i := range speech {
		if r.Intn(30) == 0 {
			speech[i] = true
		}
	}
	return cues, speech
}

func TestAlign(t *testing.T) {
	for _, c := range []struct {
		shift time.Duration
		ratio float64
	}{{2500 * time.Millisecond, 1}, {-7 * time.Second, 1}, {0, 25 / 23.976}, {1200 * time.Millisecond, 23.976 / 25}} {
		cues, speech := lines(300, c.shift, c.ratio)
		f := Align(cues, speech)
		if f.Ratio != c.ratio || (f.Offset-c.shift).Abs() > 2*Step || f.Gain < MinGain && c.shift != 0 {
			t.Errorf("shift %v ratio %v: got %+v", c.shift, c.ratio, f)
		}
	}
	cues, speech := lines(300, 0, 1)
	if f := Align(cues, speech); f.Offset != 0 || f.Ratio != 1 {
		t.Errorf("in time already: %+v", f)
	}
}

func TestShiftSRT(t *testing.T) {
	in := []byte("1\n00:00:01,000 --> 00:00:02,500\nHello\n\n2\n00:01:00.25 --> 00:01:01,000\n<i>There</i>\n")
	cues, err := ParseSRT(in)
	if err != nil || len(cues) != 2 || cues[1].Start != time.Minute+250*time.Millisecond {
		t.Fatalf("%+v %v", cues, err)
	}
	out := string(Shift(in, Fit{Ratio: 1, Offset: -1500 * time.Millisecond}))
	if !strings.Contains(out, "00:00:00,000 --> 00:00:01,000\nHello") || !strings.Contains(out, "00:00:58,750 --> 00:00:59,500\n<i>There</i>") {
		t.Errorf("%q", out)
	}
}

// TestSync runs the real FFmpeg on a made-up film: tones where people
// "speak", and a subtitle 3 seconds early.
func TestSync(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	r := rand.New(rand.NewSource(7))
	var srt strings.Builder
	var parts []string
	at := 3 * time.Second
	for i := 1; i <= 40; i++ {
		at += time.Duration(1000+r.Intn(3000)) * time.Millisecond
		d := time.Duration(1000+r.Intn(2000)) * time.Millisecond
		// The subtitle says 3 s earlier than the speech.
		fmt.Fprintf(&srt, "%d\n%s --> %s\nLine %d\n\n", i, formatTime(at-3*time.Second), formatTime(at+d-3*time.Second), i)
		parts = append(parts, fmt.Sprintf("between(t,%.3f,%.3f)", at.Seconds(), (at+d).Seconds()))
		at += d
	}
	total := at + 5*time.Second
	video := filepath.Join(dir, "film.mkv")
	expr := fmt.Sprintf("0.6*sin(2*PI*700*t)*(%s)", strings.Join(parts, "+"))
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=64x64:d="+fmt.Sprint(total.Seconds()),
		"-f", "lavfi", "-i", "aevalsrc=exprs='"+expr+"':s=8000:d="+fmt.Sprint(total.Seconds()), "-c:v", "mpeg4", "-c:a", "pcm_s16le", video)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("can't make the test film: %v %s", err, out)
	}
	synced, ms, err := Sync(context.Background(), ffmpeg, video, []byte(srt.String()))
	if err != nil {
		t.Fatal(err)
	}
	if ms < 2900 || ms > 3100 {
		t.Errorf("moved %d ms, want about 3000", ms)
	}
	if !strings.Contains(string(synced), "Line 1") {
		t.Error("text lost")
	}
	_ = os.Remove(video)
}
