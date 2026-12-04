package subtitles

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseStreamsAndLabels(t *testing.T) {
	data := []byte(`{"streams": [
		{"codec_name": "subrip", "tags": {"language": "eng"}, "disposition": {"default": 1}},
		{"codec_name": "subrip", "tags": {"language": "eng", "title": "English (SDH)"}, "disposition": {}},
		{"codec_name": "hdmv_pgs_subtitle", "tags": {"language": "fre", "title": "Forced"}, "disposition": {"forced": 1}},
		{"codec_name": "ass", "tags": {"language": "eng", "title": "Commentary with James Cameron"}},
		{"codec_name": "subrip", "tags": {"language": "eng"}},
		{"codec_name": "dvd_subtitle", "tags": {}}
	]}`)
	ts, err := parseStreams(data)
	if err != nil {
		t.Fatal(err)
	}
	label(ts)
	want := []struct {
		id, label string
		text      bool
	}{
		{"s0", "English (1)", true},
		{"s1", "English · SDH", true},
		{"s2", "French · Forced", false},
		{"s3", "English · Commentary with James Cameron", true},
		{"s4", "English (2)", true},
		{"s5", "Unknown language", false},
	}
	for i, w := range want {
		if ts[i].ID != w.id || ts[i].Label != w.label || ts[i].Text != w.text {
			t.Errorf("track %d: %s %q text=%v, want %s %q text=%v", i, ts[i].ID, ts[i].Label, ts[i].Text, w.id, w.label, w.text)
		}
	}
	if ts[2].Stream() != 2 || ts[2].Language != "fra" {
		t.Errorf("french: stream %d language %q", ts[2].Stream(), ts[2].Language)
	}
}

func TestBeside(t *testing.T) {
	dir := t.TempDir()
	touch := func(p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	video := filepath.Join(dir, "Alien (1979).mkv")
	touch(video)
	touch(filepath.Join(dir, "Alien (1979).en.srt"))
	touch(filepath.Join(dir, "Alien (1979).en.forced.srt"))
	touch(filepath.Join(dir, "Alien (1979).spa.sdh.ass"))
	touch(filepath.Join(dir, "Aliens (1986).en.srt")) // another film's
	touch(filepath.Join(dir, "Subs", "3_French.srt"))
	touch(filepath.Join(dir, "notes.txt"))
	ts := Beside(video)
	label(ts)
	got := map[string]bool{}
	for _, tr := range ts {
		got[tr.Label] = true
		if !tr.External || !tr.Text || tr.Stream() != -1 {
			t.Errorf("%+v", tr)
		}
	}
	for _, l := range []string{"English", "English · Forced", "Spanish · SDH", "French"} {
		if !got[l] {
			t.Errorf("missing %q in %v", l, got)
		}
	}
	if len(ts) != 4 {
		t.Errorf("%d tracks: %v", len(ts), got)
	}

	// With two videos in the folder, Subs only counts files named after this one.
	touch(filepath.Join(dir, "Aliens (1986).mkv"))
	if n := len(Beside(video)); n != 3 {
		t.Errorf("two videos: %d tracks", n)
	}
}

func TestCode(t *testing.T) {
	for in, want := range map[string]string{"en": "eng", "eng": "eng", "English": "eng", "ger": "deu", "pt-BR": "por", "und": "", "xyz": "", "nob": "nor"} {
		if got := Code(in); got != want {
			t.Errorf("Code(%q) = %q, want %q", in, got, want)
		}
	}
	if Name("deu") != "German" || Name("abc") != "ABC" {
		t.Error(Name("deu"), Name("abc"))
	}
}

// TestVTT makes WebVTT from a track inside a file and from a Windows-1252
// file beside it, with the real FFmpeg (skipped without it).
func TestVTT(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("no ffprobe")
	}
	dir := t.TempDir()
	srt := filepath.Join(dir, "in.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:02,500\nHello there\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "Film (2000).mkv")
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=64x64:d=3",
		"-i", srt, "-map", "0", "-map", "1", "-c:v", "mpeg4", "-c:s", "srt", "-metadata:s:s:0", "language=ger", video).CombinedOutput(); err != nil {
		t.Skipf("can't make a test file: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "Film (2000).es.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nSe\xf1al\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &Finder{FFmpeg: ffmpeg, FFprobe: ffprobe, Dir: filepath.Join(dir, "cache")}
	ts, err := f.List(context.Background(), video)
	if err != nil || len(ts) != 2 || ts[0].Label != "German" || ts[1].Label != "Spanish" {
		t.Fatalf("tracks %+v %v", ts, err)
	}
	for i, want := range []string{"00:01.000 --> 00:02.500\nHello there", "Señal"} {
		p, err := f.VTT(context.Background(), 1, 100, video, ts[i])
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		if !strings.HasPrefix(string(b), "WEBVTT") || !strings.Contains(string(b), want) {
			t.Errorf("track %d: %q", i, b)
		}
	}
	if _, err := f.VTT(context.Background(), 1, 100, video, Track{ID: "s9", Codec: "hdmv_pgs_subtitle"}); err != ErrNotText {
		t.Errorf("picture track: %v", err)
	}
}

func TestLabelsNumberOnlyWithinASource(t *testing.T) {
	ts := []Track{{ID: "s0", Language: "eng"}, {ID: "x0", Language: "eng", External: true}}
	label(ts)
	if ts[0].Label != "English" || ts[1].Label != "English" {
		t.Errorf("%q %q", ts[0].Label, ts[1].Label)
	}
}
