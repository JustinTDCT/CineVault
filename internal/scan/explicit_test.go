package scan

import (
	"testing"

	"github.com/JustinTDCT/CineVault/internal/mediainfo"
)

func TestExplicitMark(t *testing.T) {
	tags := func(c string, kv ...string) mediainfo.Info {
		i := mediainfo.Info{Container: c, Tags: map[string]string{}}
		for n := 0; n+1 < len(kv); n += 2 {
			i.Tags[kv[n]] = kv[n+1]
		}
		return i
	}
	is := func(b *bool) string {
		if b == nil {
			return "nil"
		}
		if *b {
			return "explicit"
		}
		return "clean"
	}
	for _, c := range []struct {
		edition string
		info    mediainfo.Info
		path    string
		want    string
	}{
		{"explicit", tags("mp4"), "/m/Song.mp4", "explicit"},
		{"clean", tags("mp4", "rating", "1"), "/m/Song.mp4", "clean"},
		{"standard", tags("m4a", "rating", "1"), "/m/01 Song.m4a", "explicit"},
		{"standard", tags("m4a", "rating", "2"), "/m/01 Song.m4a", "clean"},
		{"standard", tags("flac", "rating", "1"), "/m/01 Song.flac", "nil"}, // a star rating, not iTunes'
		{"standard", tags("flac", "itunesadvisory", "4"), "/m/01 Song.flac", "explicit"},
		{"standard", tags("mp3", "itunesadvisory", "0"), "/m/01 Song.mp3", "nil"},
		{"standard", tags("mp3", "title", "Song (Explicit Version)"), "/m/01.mp3", "explicit"},
		{"standard", tags("mp4"), "/m/Artist - Song [Clean].mp4", "clean"},
		{"standard", tags("mp4"), "/m/Artist - Clean Bandit.mp4", "nil"},
		{"standard", tags("mp4"), "/m/Artist - Explicit Content.mp4", "nil"},
	} {
		if got := is(ExplicitMark(c.edition, c.info, c.path)); got != c.want {
			t.Errorf("%s %v %s: %s, want %s", c.edition, c.info.Tags, c.path, got, c.want)
		}
	}
}

func TestComicAge(t *testing.T) {
	for r, want := range map[string]int{"Everyone": 0, "Teen": 13, "Mature 17+": 17, "Adults Only 18+": 18, "Everyone 10+": 10} {
		if got := ComicAge(r); got == nil || *got != want {
			t.Errorf("%s: %v, want %d", r, got, want)
		}
	}
	for _, r := range []string{"", "Unknown", "Rating Pending", "Spicy"} {
		if got := ComicAge(r); got != nil {
			t.Errorf("%q: %d, want none", r, *got)
		}
	}
}
