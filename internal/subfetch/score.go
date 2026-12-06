// Package subfetch downloads subtitles a file is missing through the
// CineVault Cache (Subtitle downloads spec): it fingerprints the file,
// asks the cache, scores the results against the file's own name (which
// never leaves the server), and writes the best one beside the video or in
// the data folder. A background job does this for new files; Find
// subtitles… does it by hand.
package subfetch

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

// Hash is a file's OpenSubtitles fingerprint: its size plus the first and
// last 64 KB read as little-endian 64-bit words, summed with overflow, as 16
// lowercase hex digits. Files under 128 KB have none.
func Hash(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	const chunk = 64 << 10
	size := st.Size()
	if size < 2*chunk {
		return "", size, fmt.Errorf("file is too small to fingerprint")
	}
	sum := uint64(size)
	buf := make([]byte, chunk)
	for _, off := range []int64{0, size - chunk} {
		if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
			return "", size, err
		}
		for i := 0; i < chunk; i += 8 {
			sum += binary.LittleEndian.Uint64(buf[i:])
		}
	}
	return fmt.Sprintf("%016x", sum), size, nil
}

// Release is what a file or release name says about the copy.
type Release struct {
	Group      string // the release group, lowercase ("amiable")
	Source     string // bluray, web, hdtv, dvd
	Resolution string // 2160p, 1080p, 720p, 480p
}

var (
	fileExt      = regexp.MustCompile(`(?i)^\.(mkv|mp4|m4v|avi|mov|webm|ts|m2ts|wmv|mpe?g|srt|ass|ssa|vtt|sub|idx)$`)
	resolutionRe = regexp.MustCompile(`(?i)\b(2160|1080|720|576|480)[pi]\b|\b(4k|uhd)\b`)
	groupRe      = regexp.MustCompile(`-([A-Za-z0-9]+)(?:\[[^\]]*\])?$`)
	sources      = []struct {
		re   *regexp.Regexp
		name string
	}{
		{regexp.MustCompile(`(?i)\b(blu-?ray|bd-?rip|br-?rip|bdremux|remux|bd25|bd50)\b`), "bluray"},
		{regexp.MustCompile(`(?i)\b(web-?dl|web-?rip|webrip|web|amzn|nf|dsnp|hmax|atvp)\b`), "web"},
		{regexp.MustCompile(`(?i)\b(hdtv|pdtv|dsr)\b`), "hdtv"},
		{regexp.MustCompile(`(?i)\b(dvd-?rip|dvd5|dvd9|dvd)\b`), "dvd"},
	}
)

// ParseRelease reads a release or file name ("Aliens.1986.SE.1080p.BluRay.x264-AMIABLE").
func ParseRelease(name string) Release {
	name = filepath.Base(name)
	if ext := filepath.Ext(name); fileExt.MatchString(ext) {
		name = strings.TrimSuffix(name, ext) // ".mkv", not "H.264-NTb"'s ".264-NTb"
	}
	spaced := strings.NewReplacer(".", " ", "_", " ").Replace(name)
	var r Release
	if m := resolutionRe.FindStringSubmatch(spaced); m != nil {
		switch {
		case m[1] != "":
			r.Resolution = m[1] + "p"
		default:
			r.Resolution = "2160p"
		}
	}
	for _, s := range sources {
		if s.re.MatchString(spaced) {
			r.Source = s.name
			break
		}
	}
	if m := groupRe.FindStringSubmatch(strings.TrimSpace(name)); m != nil && !strings.EqualFold(m[1], "dl") {
		r.Group = strings.ToLower(m[1])
	}
	return r
}

// Preferences change the score.
type Preferences struct {
	// SDH is "prefer", "avoid" or "either".
	SDH string
}

// Scored is a search result with its score and the reasons for it.
type Scored struct {
	cacheapi.SubtitleResult
	Score   int      `json:"score"`
	Reasons []string `json:"reasons"`
}

// MinAutoScore is the score a result needs to be downloaded automatically.
const MinAutoScore = 60

// Score rates a result for a file (spec §5).
func Score(r cacheapi.SubtitleResult, file Release, p Preferences) Scored {
	s := Scored{SubtitleResult: r, Reasons: []string{}}
	add := func(n int, why string) {
		s.Score += n
		s.Reasons = append(s.Reasons, why)
	}
	if r.HashMatch {
		add(100, "Made for this exact file")
	}
	rel := ParseRelease(r.Release)
	if file.Group != "" && rel.Group == file.Group {
		add(40, "Same release group")
	}
	if file.Source != "" && rel.Source == file.Source {
		add(20, "Same source ("+sourceName[file.Source]+")")
	}
	if file.Resolution != "" && rel.Resolution == file.Resolution {
		add(10, "Same resolution")
	}
	if r.Trusted {
		add(10, "Trusted uploader")
	}
	if r.MachineTranslated || r.AITranslated {
		add(-30, "Machine translated")
	}
	switch {
	case p.SDH == "prefer" && r.SDH, p.SDH == "avoid" && !r.SDH:
		add(15, map[bool]string{true: "SDH, as preferred", false: "Not SDH, as preferred"}[r.SDH])
	case p.SDH == "prefer" && !r.SDH, p.SDH == "avoid" && r.SDH:
		add(-15, map[bool]string{true: "SDH, not preferred", false: "Not SDH"}[r.SDH])
	}
	if !r.HashMatch && s.Score < 40 {
		s.Reasons = append(s.Reasons, "Same film, different release")
	}
	return s
}

var sourceName = map[string]string{"bluray": "Blu-ray", "web": "web", "hdtv": "TV", "dvd": "DVD"}

// Best returns the highest-scored result in a language, forced or not;
// ties go to the one downloaded more. ok is false when there's none.
func Best(rs []Scored, language string, forced bool) (Scored, bool) {
	var best Scored
	ok := false
	for _, r := range rs {
		if r.Language != language || r.Forced != forced {
			continue
		}
		if !ok || r.Score > best.Score || (r.Score == best.Score && r.Downloads > best.Downloads) {
			best, ok = r, true
		}
	}
	return best, ok
}
