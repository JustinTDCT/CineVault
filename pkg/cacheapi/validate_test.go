package cacheapi

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

func compact(b []byte) string {
	var buf bytes.Buffer
	if json.Compact(&buf, b) != nil {
		return string(b)
	}
	return buf.String()
}

func aliens(t *testing.T) Record {
	t.Helper()
	var r Record
	readGolden(t, "record_aliens.json", &r)
	return r
}

func TestRecordValidateRejects(t *testing.T) {
	cases := []struct {
		name   string
		change func(r *Record)
		want   string
	}{
		{"unknown kind", func(r *Record) { r.Key.Kind = "film" }, "unknown kind"},
		{"zero version", func(r *Record) { r.RecordVersion = 0 }, "record_version"},
		{"unknown edition", func(r *Record) { r.Editions[0].Edition = "rogue_cut" }, "not in the Edition List"},
		{"edition for another media type", func(r *Record) { r.Editions[0].Edition = "deluxe" }, "doesn't apply to movie"},
		{"out of order", func(r *Record) { r.Editions[0], r.Editions[2] = r.Editions[2], r.Editions[0] }, "out of Edition List order"},
		{"listed twice", func(r *Record) { r.Editions[1] = r.Editions[0] }, "listed twice"},
		{"runtime without a source", func(r *Record) { r.Editions[0].RuntimeSources = nil }, "runtime without a source"},
		{"unknown fact", func(r *Record) { r.Editions[0].Facts["rating"] = Fact{Status: FactSingle} }, "unknown fact"},
		{"unknown fact status", func(r *Record) { r.Editions[0].Facts[FactExists] = Fact{Status: "disputed"} }, "unknown status"},
		{"fact from an unknown source", func(r *Record) { r.Editions[0].Facts[FactExists] = Fact{Status: FactSingle, Sources: []string{"s9"}} }, "unknown source"},
		{"runtime fact without a runtime", func(r *Record) {
			r.Editions[0].RuntimeMin, r.Editions[0].RuntimeSources = 0, nil
		}, "runtime fact without a runtime"},
		{"withdrawn with facts", func(r *Record) { r.Editions[1].Facts = map[string]Fact{FactExists: {Status: FactSingle}} }, "carries facts"},
		{"sources without a runtime", func(r *Record) { r.Editions[0].RuntimeMin = 0 }, "without a runtime"},
		{"unknown source", func(r *Record) { r.Editions[2].RuntimeSources = []string{"s9"} }, "unknown source"},
		{"difference without a source", func(r *Record) { r.Editions[2].DifferenceFull[0].Sources = nil }, "no source"},
		{"bad change", func(r *Record) { r.Editions[2].DifferenceFull[0].Change = "moved" }, "unknown change"},
		{"bad confidence", func(r *Record) { r.Editions[0].Confidence = "sure" }, "unknown confidence"},
		{"withdrawn with facts", func(r *Record) { r.Editions[1].DifferenceShort = "x" }, "carries facts"},
		{"withdrawn record with editions", func(r *Record) { r.Status = StatusWithdrawn }, "withdrawn record"},
		{"base without license", func(r *Record) { r.Base.License = "" }, "license"},
		{"duplicate source", func(r *Record) { r.Sources[1].ID = "s1" }, "listed twice"},
	}
	if err := aliens(t).Validate(); err != nil {
		t.Fatalf("golden record invalid: %v", err)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := aliens(t)
			c.change(&r)
			err := r.Validate()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Validate() = %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestTVDefaultEdition(t *testing.T) {
	r := Record{
		Key: Key{Kind: KindTV, TMDbID: 1399}, Status: StatusReady, RecordVersion: 1,
		Editions: []Edition{{Edition: "broadcast", Status: EditionPublished, Confidence: ConfidenceHigh}},
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	r.Editions[0].Edition = "theatrical" // movie only
	if err := r.Validate(); err == nil {
		t.Error("theatrical accepted for a TV show")
	}
}

func TestRequestLimits(t *testing.T) {
	items := make([]SyncItem, MaxSyncItems+1)
	for i := range items {
		items[i] = SyncItem{Kind: KindMovie, TMDbID: i + 1}
	}
	if err := (SyncRequest{Items: items}).Validate(); err == nil {
		t.Error("oversized sync accepted")
	}
	if err := (SyncRequest{Items: items[:MaxSyncItems]}).Validate(); err != nil {
		t.Error(err)
	}
	if err := (SyncRequest{}).Validate(); err == nil {
		t.Error("empty sync accepted")
	}
	keys := make([]Key, MaxRecordKeys+1)
	for i := range keys {
		keys[i] = Key{Kind: KindMovie, TMDbID: i + 1}
	}
	if err := (RecordsRequest{Keys: keys}).Validate(); err == nil {
		t.Error("oversized records request accepted")
	}
}

func TestReportValidate(t *testing.T) {
	ok := Report{Key: Key{Kind: KindMovie, TMDbID: 679}, Edition: "special_edition", Field: FieldRuntime, Message: "148 min"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []Report{
		{Key: ok.Key, Field: "plot", Message: "x"},
		{Key: ok.Key, Field: FieldOther, Message: "  "},
		{Key: ok.Key, Edition: "rogue_cut", Field: FieldOther, Message: "x"},
		{Key: ok.Key, Field: FieldOther, Message: strings.Repeat("é", MaxReportMessage+1)},
	}
	for i, r := range bad {
		if r.Validate() == nil {
			t.Errorf("bad report %d accepted", i)
		}
	}
}

func TestKeyPath(t *testing.T) {
	k := Key{Kind: KindMovie, TMDbID: 679}
	if k.Path() != "movie/tmdb/679" || k.String() != "movie:679" {
		t.Errorf("Path %q, String %q", k.Path(), k.String())
	}
}

func TestMusicVideoKeys(t *testing.T) {
	const id = "4a1b6c7e-2d3f-4e5a-9b8c-7d6e5f4a3b2c"
	k := Key{Kind: KindMusicVideo, MBID: id}
	if err := k.Validate(); err != nil {
		t.Fatal(err)
	}
	if k.Path() != "musicvideo/mb/"+id || k.String() != "musicvideo:"+id || k.Provider() != ProviderMusicBrainz || k.ProviderID() != id {
		t.Errorf("path %q string %q provider %q", k.Path(), k.String(), k.Provider())
	}
	if KeyFor(KindMusicVideo, id) != k || KeyFor(KindMovie, "679") != (Key{Kind: KindMovie, TMDbID: 679}) {
		t.Error("KeyFor doesn't invert ProviderID")
	}
	for _, bad := range []Key{
		{Kind: KindMusicVideo},
		{Kind: KindMusicVideo, MBID: "4A1B6C7E-2D3F-4E5A-9B8C-7D6E5F4A3B2C"}, // uppercase
		{Kind: KindMusicVideo, MBID: id, TMDbID: 5},
		{Kind: KindMusicVideo, MBID: "not-a-uuid"},
		{Kind: KindMovie, TMDbID: 679, MBID: id},
	} {
		if bad.Validate() == nil {
			t.Errorf("%+v passed", bad)
		}
	}
}

func TestCreditsValidation(t *testing.T) {
	var golden Record
	readGolden(t, "record_musicvideo.json", &golden)
	clone := func() Record {
		r := golden
		c := *golden.Credits
		c.Sources = map[string][]string{}
		for k, v := range golden.Credits.Sources {
			c.Sources[k] = v
		}
		r.Credits = &c
		return r
	}
	for name, mod := range map[string]func(*Record){
		"director without a source": func(r *Record) { delete(r.Credits.Sources, CreditDirector) },
		"unknown source":            func(r *Record) { r.Credits.Sources[CreditLabel] = []string{"s9"} },
		"sources for an empty value": func(r *Record) {
			r.Credits.Label = ""
		},
		"no artist":         func(r *Record) { r.Credits.Artist = " " },
		"credits on a film": func(r *Record) { r.Key = Key{Kind: KindMovie, TMDbID: 679} },
		"no credits":        func(r *Record) { r.Credits = nil },
		"bad confidence":    func(r *Record) { r.Credits.Confidence = "certain" },
	} {
		r := clone()
		mod(&r)
		if r.Validate() == nil {
			t.Errorf("%s: passed", name)
		}
	}
	r := clone()
	r.Credits.Director, r.Credits.Label = "", ""
	delete(r.Credits.Sources, CreditDirector)
	delete(r.Credits.Sources, CreditLabel)
	if err := r.Validate(); err != nil {
		t.Errorf("MusicBrainz facts only: %v", err)
	}
}

func TestNewKindKeys(t *testing.T) {
	const rg = "1d0e3a7f-6c2b-4e8a-9f1d-2b3c4d5e6f70"
	for _, c := range []struct {
		key                       Key
		path, provider, mediaType string
	}{
		{Key{Kind: KindAlbum, MBID: rg}, "album/mb/" + rg, ProviderMusicBrainz, "music"},
		{Key{Kind: KindBook, OLID: "OL45883W"}, "book/ol/OL45883W", ProviderOpenLibrary, "book"},
		{Key{Kind: KindAudiobook, OLID: "OL45883W"}, "audiobook/ol/OL45883W", ProviderOpenLibrary, "audiobook"},
		{Key{Kind: KindComic, CVID: 18166}, "comic/cv/18166", ProviderComicVine, "comic"},
	} {
		k := c.key
		if err := k.Validate(); err != nil {
			t.Errorf("%+v: %v", k, err)
		}
		if k.Path() != c.path || k.Provider() != c.provider || k.MediaType() != c.mediaType {
			t.Errorf("%+v: path %q provider %q media type %q", k, k.Path(), k.Provider(), k.MediaType())
		}
		if KeyFor(k.Kind, k.ProviderID()) != k {
			t.Errorf("%+v: KeyFor doesn't invert ProviderID", k)
		}
		if KindForMediaType(c.mediaType) != k.Kind && k.Kind != KindAudiobook {
			t.Errorf("%s: KindForMediaType gave %q", c.mediaType, KindForMediaType(c.mediaType))
		}
		if SyncItemFor(k, 2).Key() != k || ChangedFor(k, 2).Key() != k || ContributeItemFor(k, nil).Key() != k {
			t.Errorf("%+v: item constructors lose the key", k)
		}
	}
	if KindForMediaType("audiobook") != KindAudiobook || KindForMediaType("music") != KindAlbum || KindForMediaType("x") != "" {
		t.Error("KindForMediaType")
	}
	for _, bad := range []Key{
		{Kind: KindAlbum},
		{Kind: KindAlbum, MBID: rg, OLID: "OL1W"},
		{Kind: KindBook, OLID: "OL45883M"}, // an edition, not a work
		{Kind: KindBook, OLID: "45883W"},
		{Kind: KindBook, OLID: "OLW"},
		{Kind: KindAudiobook, OLID: "OL1W", TMDbID: 3},
		{Kind: KindComic},
		{Kind: KindComic, CVID: -4},
		{Kind: KindComic, CVID: 4, MBID: rg},
		{Kind: KindMovie, TMDbID: 679, CVID: 2},
		{Kind: "podcast", TMDbID: 1},
	} {
		if bad.Validate() == nil {
			t.Errorf("%+v passed", bad)
		}
	}
}

func TestValidateRichRecord(t *testing.T) {
	var r Record
	readGolden(t, "record_rich.json", &r)
	bad := r
	bad.Ratings = &Ratings{Scores: []Score{{Source: "imdb", Value: 11, Max: 10}}}
	if bad.Validate() == nil {
		t.Error("a score above its scale passed")
	}
	bad = r
	bad.Ratings = &Ratings{Scores: []Score{{Source: "imdb", Value: 8, Max: 10}, {Source: "imdb", Value: 8, Max: 10}}}
	if bad.Validate() == nil {
		t.Error("a score source listed twice passed")
	}
	bad = r
	bad.Artwork = &Artwork{Images: []Image{{Kind: ArtLogo, URL: "http://x/y.png", Source: "fanart"}}}
	if bad.Validate() == nil {
		t.Error("an http image passed")
	}
	w := Record{Key: r.Key, Status: StatusWithdrawn, RecordVersion: 2, Details: r.Details}
	if w.Validate() == nil {
		t.Error("a withdrawn record with details passed")
	}
}

// min_age: 0 to 21, not on films or shows, in records and contributions.
func TestMinAge(t *testing.T) {
	age := func(n int) *int { return &n }
	book := Record{Key: Key{Kind: KindBook, OLID: "OL81613W"}, Status: StatusReady, RecordVersion: 1,
		Details: &Details{Title: "It", MinAge: age(18)}}
	if err := book.Validate(); err != nil {
		t.Errorf("book with min_age 18: %v", err)
	}
	book.Details.MinAge = age(0)
	if err := book.Validate(); err != nil {
		t.Errorf("book for all ages: %v", err)
	}
	book.Details.MinAge = age(22)
	if err := book.Validate(); err == nil {
		t.Error("min_age 22 passed")
	}
	film := Record{Key: Key{Kind: KindMovie, TMDbID: 679}, Status: StatusReady, RecordVersion: 1,
		Details: &Details{Title: "Aliens", MinAge: age(17)}}
	if err := film.Validate(); err == nil {
		t.Error("a film with min_age passed")
	}
	c := ContributeRequest{Install: "K3VQ7TZ2MXN4P6RBYC5HWJ8DLE9FGA2S",
		Items: []ContributeItem{{Kind: KindComic, CVID: 18166, MinAge: age(17)}}}
	if err := c.Validate(); err != nil {
		t.Errorf("comic contribution: %v", err)
	}
	c.Items[0].MinAge = age(-1)
	if err := c.Validate(); err == nil {
		t.Error("min_age -1 passed")
	}
}

// Recording marks: albums and music videos only, MusicBrainz IDs, once each.
func TestRecordingMarks(t *testing.T) {
	ok := RecordingMark{MBID: "8f2e1d0c-3b4a-4c5d-9e6f-7a8b9c0d1e2f", Explicit: true}
	album := ContributeItem{Kind: KindAlbum, MBID: "1d0e3a7f-6c2b-4e8a-9f1d-2b3c4d5e6f70", Recordings: []RecordingMark{ok}}
	c := ContributeRequest{Install: "K3VQ7TZ2MXN4P6RBYC5HWJ8DLE9FGA2S", Items: []ContributeItem{album}}
	if err := c.Validate(); err != nil {
		t.Errorf("album marks: %v", err)
	}
	for name, marks := range map[string][]RecordingMark{
		"not an MBID": {{MBID: "nope"}},
		"twice":       {ok, ok},
	} {
		c.Items[0].Recordings = marks
		if err := c.Validate(); err == nil {
			t.Errorf("%s passed", name)
		}
	}
	book := Record{Key: Key{Kind: KindBook, OLID: "OL81613W"}, Status: StatusReady, RecordVersion: 1,
		Details: &Details{Title: "It", Recordings: []RecordingMark{ok}}}
	if err := book.Validate(); err == nil {
		t.Error("a book with recordings passed")
	}
}

func TestSubtitleSearchValidate(t *testing.T) {
	movie := SubtitleSearch{Key: Key{Kind: KindMovie, TMDbID: 679}, Languages: []string{"eng"}, Hash: "8e245d9679d31e12", Size: 100}
	if err := movie.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(s *SubtitleSearch){
		"episode on a movie":  func(s *SubtitleSearch) { s.Episode = 2 },
		"no languages":        func(s *SubtitleSearch) { s.Languages = nil },
		"two-letter language": func(s *SubtitleSearch) { s.Languages = []string{"en"} },
		"short hash":          func(s *SubtitleSearch) { s.Hash = "8e245d" },
		"upper-case hash":     func(s *SubtitleSearch) { s.Hash = "8E245D9679D31E12" },
		"hash without size":   func(s *SubtitleSearch) { s.Size = 0 },
		"bad imdb":            func(s *SubtitleSearch) { s.IMDbID = "123" },
		"album":               func(s *SubtitleSearch) { s.Key = Key{Kind: KindAlbum, MBID: "8f6bd1e4-fbe1-4f50-aa9b-94c450ec0f11"} },
		"too many languages": func(s *SubtitleSearch) {
			s.Languages = []string{"eng", "spa", "fra", "deu", "ita", "por", "nld", "swe", "nor", "dan", "fin"}
		},
	}
	for name, change := range bad {
		s := movie
		s.Languages = append([]string(nil), movie.Languages...)
		change(&s)
		if s.Validate() == nil {
			t.Errorf("%s: no error", name)
		}
	}
	show := SubtitleSearch{Key: Key{Kind: KindTV, TMDbID: 1399}, Season: 0, Episode: 3, Languages: []string{"eng"}}
	if err := show.Validate(); err != nil {
		t.Errorf("special: %v", err)
	}
	show.Episode = 0
	if show.Validate() == nil {
		t.Error("show with no episode")
	}
	for id, ok := range map[string]bool{"os-8451200": true, "os-": false, "../x": false, "OS-1": false} {
		if (SubtitleDownload{ID: id}.Validate() == nil) != ok {
			t.Errorf("id %q", id)
		}
	}
}
