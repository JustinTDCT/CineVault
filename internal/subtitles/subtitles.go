// Package subtitles finds a video's subtitle tracks (inside the file and in
// files beside it), names them for people ("English · SDH"), and turns text
// tracks into WebVTT for the player. Picture-based tracks (Blu-ray PGS, DVD)
// can't be WebVTT; the player has them burned into the converted picture
// instead (transcode.Job.BurnSubtitle).
package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Track is one subtitle track a video can show.
type Track struct {
	// ID is "s<n>" for the file's n-th subtitle stream (FFmpeg's 0:s:n) or
	// "x<n>" for the n-th subtitle file beside it.
	ID    string `json:"id"`
	Label string `json:"label"`
	// Language is an ISO 639-2 code ("eng") when known.
	Language string `json:"language,omitempty"`
	Codec    string `json:"codec"`
	// Text tracks are shown as WebVTT; the rest must be burned in.
	Text       bool `json:"text"`
	Forced     bool `json:"forced,omitempty"`
	Default    bool `json:"default,omitempty"`
	SDH        bool `json:"sdh,omitempty"`
	Commentary bool `json:"commentary,omitempty"`
	External   bool `json:"external,omitempty"`
	// Downloaded tracks came through Settings → Subtitles; DownloadID
	// removes one.
	Downloaded bool  `json:"downloaded,omitempty"`
	DownloadID int64 `json:"download_id,omitempty"`

	stream int    // embedded: index among subtitle streams
	path   string // external: the subtitle file
	title  string
}

// Stream is the embedded track's index among the file's subtitle streams,
// or -1 for a file beside the video.
func (t Track) Stream() int {
	if t.External {
		return -1
	}
	return t.stream
}

// textCodecs can be turned into WebVTT.
var textCodecs = map[string]bool{"subrip": true, "srt": true, "ass": true, "ssa": true, "webvtt": true, "mov_text": true, "text": true}

// External subtitle file types, and FFmpeg's name for each.
var externalExt = map[string]string{".srt": "subrip", ".ass": "ass", ".ssa": "ssa", ".vtt": "webvtt"}

var videoExt = map[string]bool{".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true, ".webm": true, ".ts": true, ".m2ts": true, ".wmv": true, ".mpg": true, ".mpeg": true}

// Finder lists tracks and makes WebVTT files, cached in Dir.
type Finder struct {
	FFmpeg  string
	FFprobe string
	Dir     string

	mu      sync.Mutex
	running map[string]*job
}

type job struct {
	done chan struct{}
	err  error
}

// List returns a video's subtitle tracks: those inside the file first, in
// their order, then files beside it, then extra (downloads kept elsewhere).
func (f *Finder) List(ctx context.Context, video string, extra ...Track) ([]Track, error) {
	inside, err := f.embedded(ctx, video)
	if err != nil {
		return nil, err
	}
	out := append(inside, Beside(video)...)
	out = append(out, extra...)
	label(out)
	return out, nil
}

// Downloaded is a downloaded subtitle file kept outside the video's folder.
func Downloaded(id, path, language string, forced, sdh bool) Track {
	return Track{ID: id, External: true, Downloaded: true, path: path, Codec: externalExt[strings.ToLower(filepath.Ext(path))],
		Text: true, Language: language, Forced: forced, SDH: sdh}
}

// Path is a file track's path ("" for one inside the video).
func (t Track) Path() string { return t.path }

func (f *Finder) embedded(ctx context.Context, video string) ([]Track, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, orDefault(f.FFprobe, "ffprobe"), "-v", "error", "-print_format", "json",
		"-show_streams", "-select_streams", "s", video).Output()
	if err != nil {
		return nil, fmt.Errorf("read the file's subtitle tracks: %w", err)
	}
	return parseStreams(out)
}

// parseStreams reads ffprobe's JSON for the subtitle streams.
func parseStreams(data []byte) ([]Track, error) {
	var p struct {
		Streams []struct {
			CodecName   string            `json:"codec_name"`
			Tags        map[string]string `json:"tags"`
			Disposition map[string]int    `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("ffprobe output: %w", err)
	}
	var out []Track
	for i, s := range p.Streams {
		tags := map[string]string{}
		for k, v := range s.Tags {
			tags[strings.ToLower(k)] = strings.TrimSpace(v)
		}
		t := Track{
			ID: "s" + strconv.Itoa(i), Codec: s.CodecName, Text: textCodecs[s.CodecName],
			Language: Code(tags["language"]), title: tags["title"], stream: i,
			Forced: s.Disposition["forced"] == 1, Default: s.Disposition["default"] == 1,
			SDH:        s.Disposition["hearing_impaired"] == 1,
			Commentary: s.Disposition["comment"] == 1,
		}
		lt := strings.ToLower(t.title)
		t.Forced = t.Forced || strings.Contains(lt, "forced")
		t.SDH = t.SDH || strings.Contains(lt, "sdh") || strings.Contains(lt, "hearing") || hasWord(lt, "cc")
		t.Commentary = t.Commentary || strings.Contains(lt, "comment")
		out = append(out, t)
	}
	return out, nil
}

// Beside lists subtitle files that belong to a video: in its folder, named
// after it ("Alien (1979).en.forced.srt"), and in a Subs or Subtitles folder
// beside it, by name or in a folder named after it ("Subs/Alien (1979)/2_English.srt").
// When the video is the only one in its folder, every subtitle file in its
// Subs folder is its.
func Beside(video string) []Track {
	dir, base := filepath.Dir(video), strings.TrimSuffix(filepath.Base(video), filepath.Ext(video))
	entries, _ := os.ReadDir(dir)
	videos := 0
	for _, e := range entries {
		if !e.IsDir() && videoExt[strings.ToLower(filepath.Ext(e.Name()))] {
			videos++
		}
	}
	var paths []string
	add := func(folder string, all bool) {
		es, _ := os.ReadDir(folder)
		for _, e := range es {
			name := e.Name()
			if e.IsDir() || externalExt[strings.ToLower(filepath.Ext(name))] == "" {
				continue
			}
			if all || strings.HasPrefix(strings.ToLower(name), strings.ToLower(base)+".") {
				paths = append(paths, filepath.Join(folder, name))
			}
		}
	}
	add(dir, false)
	for _, e := range entries {
		if !e.IsDir() || (!strings.EqualFold(e.Name(), "subs") && !strings.EqualFold(e.Name(), "subtitles")) {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		add(sub, videos == 1)
		add(filepath.Join(sub, base), true)
	}
	sort.Strings(paths)
	var out []Track
	seen := map[string]bool{}
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true
		t := fromName(p, base)
		t.ID = "x" + strconv.Itoa(len(out))
		out = append(out, t)
	}
	return out
}

// fromName reads a subtitle file's language and kind from the words in its
// name: "Alien.en.sdh.srt", "2_English.srt", "Alien.forced.srt".
func fromName(path, base string) Track {
	ext := strings.ToLower(filepath.Ext(path))
	t := Track{External: true, path: path, Codec: externalExt[ext], Text: true}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.HasPrefix(strings.ToLower(name), strings.ToLower(base)) {
		name = name[len(base):]
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == ' ' || r == '[' || r == ']' || r == '(' || r == ')'
	}) {
		switch {
		case w == "forced" || w == "foreign":
			t.Forced = true
		case w == "sdh" || w == "cc" || w == "hi":
			t.SDH = true
		case w == "default":
			t.Default = true
		case strings.HasPrefix(w, "comment"):
			t.Commentary = true
		case t.Language == "" && Code(w) != "":
			t.Language = Code(w)
		}
	}
	return t
}

// label gives each track a name people read in the player: the language,
// then Forced, SDH or Commentary, then the track's own title when it says
// more. Tracks that would read the same are numbered.
func label(ts []Track) {
	count := map[string]int{}
	for i := range ts {
		t := &ts[i]
		parts := []string{Name(t.Language)}
		if parts[0] == "" {
			parts[0] = "Unknown language"
		}
		if t.Forced {
			parts = append(parts, "Forced")
		}
		if t.SDH {
			parts = append(parts, "SDH")
		}
		if t.Commentary {
			parts = append(parts, "Commentary")
		}
		if extra := extraTitle(t.title, parts); extra != "" {
			if t.Commentary && strings.Contains(strings.ToLower(extra), "comment") {
				parts = parts[:len(parts)-1] // "Commentary with …" says it already
			}
			parts = append(parts, extra)
		}
		t.Label = strings.Join(parts, " · ")
		count[sameKey(*t)]++
	}
	// Tracks that read the same are numbered, among those inside the file
	// or among the files beside it (the player says which is which).
	n := map[string]int{}
	for i := range ts {
		if k := sameKey(ts[i]); count[k] > 1 {
			n[k]++
			ts[i].Label = fmt.Sprintf("%s (%d)", ts[i].Label, n[k])
		}
	}
}

// extraTitle is a track title worth showing: not just its language or the
// words already in the label.
func extraTitle(title string, said []string) string {
	t := strings.TrimSpace(title)
	if t == "" {
		return ""
	}
	rest := strings.ToLower(t)
	for _, s := range said {
		rest = strings.ReplaceAll(rest, strings.ToLower(s), "")
	}
	for _, w := range []string{"subtitles", "subtitle", "subs", "full", "sdh", "forced", "cc", "commentary", "english", "[", "]", "(", ")", "-", "·", ".", ","} {
		rest = strings.ReplaceAll(rest, w, "")
	}
	if strings.TrimSpace(rest) == "" || Code(t) != "" {
		return ""
	}
	return t
}

func sameKey(t Track) string { return fmt.Sprint(t.External, t.Label) }

// Languages are the languages a file already has subtitles in, leaving out
// forced-only and commentary tracks.
func Languages(ts []Track) map[string]bool {
	out := map[string]bool{}
	for _, t := range ts {
		if t.Language != "" && !t.Forced && !t.Commentary {
			out[t.Language] = true
		}
	}
	return out
}

func hasWord(s, w string) bool {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return !(r >= 'a' && r <= 'z') }) {
		if f == w {
			return true
		}
	}
	return false
}

// ErrNotText means the track is picture-based and has to be burned in.
var ErrNotText = errors.New("this subtitle track is made of pictures; it can only be burned into the video")

// VTT returns the path of a track as WebVTT, making it on first use. The
// cache name includes the video's size (and a subtitle file's size and
// time), so a replaced file gets new subtitles. Reading a track inside a
// big file means reading the whole file once.
func (f *Finder) VTT(ctx context.Context, versionID, size int64, video string, t Track) (string, error) {
	if !t.Text {
		return "", ErrNotText
	}
	key := fmt.Sprintf("v%d-%d-%s", versionID, size, t.ID)
	if t.External {
		st, err := os.Stat(t.path)
		if err != nil {
			return "", err
		}
		key += fmt.Sprintf("-%d-%d", st.Size(), st.ModTime().Unix())
	}
	out := filepath.Join(f.Dir, key+".vtt")
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		return out, nil
	}
	f.mu.Lock()
	if f.running == nil {
		f.running = map[string]*job{}
	}
	j, busy := f.running[key]
	if !busy {
		j = &job{done: make(chan struct{})}
		f.running[key] = j
		// The work carries on if the player stops waiting, so the next
		// request finds it done.
		go func() {
			j.err = f.convert(context.WithoutCancel(ctx), video, t, out)
			f.mu.Lock()
			delete(f.running, key)
			f.mu.Unlock()
			close(j.done)
		}()
	}
	f.mu.Unlock()
	select {
	case <-j.done:
		return out, j.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (f *Finder) convert(ctx context.Context, video string, t Track, out string) error {
	if err := os.MkdirAll(f.Dir, 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	if t.External {
		if !isUTF8(t.path) {
			// Older .srt files are often Windows-1252, not UTF-8.
			args = append(args, "-sub_charenc", "CP1252")
		}
		args = append(args, "-i", t.path, "-map", "0:s:0")
	} else {
		args = append(args, "-i", video, "-map", "0:s:"+strconv.Itoa(t.stream))
	}
	tmp := out + ".tmp"
	args = append(args, "-c:s", "webvtt", "-f", "webvtt", tmp)
	if msg, err := exec.CommandContext(ctx, orDefault(f.FFmpeg, "ffmpeg"), args...).CombinedOutput(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("make WebVTT: %v %s", err, strings.TrimSpace(string(msg)))
	}
	return os.Rename(tmp, out)
}

func isUTF8(path string) bool {
	b, err := os.ReadFile(path)
	return err != nil || utf8.Valid(b)
}

// Find returns the track with id among tracks.
func Find(tracks []Track, id string) (Track, bool) {
	for _, t := range tracks {
		if t.ID == id {
			return t, true
		}
	}
	return Track{}, false
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
