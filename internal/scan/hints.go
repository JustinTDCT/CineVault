package scan

import (
	"bufio"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// IDs are provider IDs that file names or hint files give for a movie or
// show, so it's matched exactly instead of by searching (decision 0003).
type IDs struct {
	TMDb int
	IMDb string // "tt0372784"
	TVDB int
	// Title and Year come from a .plexmatch file, overriding the names.
	Title string
	Year  int
	// ASIN and ISBN come from an audiobook's metadata.opf.
	ASIN string
	ISBN string
}

// Any reports whether there's a provider ID.
func (i IDs) Any() bool { return i.TMDb > 0 || i.IMDb != "" || i.TVDB > 0 }

// fill takes what i lacks from o.
func (i IDs) fill(o IDs) IDs {
	if i.TMDb == 0 {
		i.TMDb = o.TMDb
	}
	if i.IMDb == "" {
		i.IMDb = o.IMDb
	}
	if i.TVDB == 0 {
		i.TVDB = o.TVDB
	}
	if i.Title == "" {
		i.Title, i.Year = o.Title, o.Year
	}
	return i
}

// reNameID finds an ID in a name, in the forms Plex, Jellyfin and Emby use:
// {tmdb-272}, [tmdbid-272], [tmdbid=272], {imdb-tt0372784}, [imdbid-tt…],
// (imdb:tt…), {tvdb-79168}, [tvdbid-79168].
var reNameID = regexp.MustCompile(`(?i)[\[{(]\s*(tmdb|tmdbid|imdb|imdbid|tvdb|tvdbid)\s*[-=:]\s*(tt\d{5,10}|\d{1,10})\s*[\]})]`)

var reIMDb = regexp.MustCompile(`^tt\d{5,10}$`)

// NameIDs reads provider IDs from one file or folder name.
func NameIDs(name string) IDs {
	var ids IDs
	for _, m := range reNameID.FindAllStringSubmatch(name, -1) {
		v := strings.ToLower(m[2])
		switch strings.ToLower(m[1]) {
		case "tmdb", "tmdbid":
			if n, err := strconv.Atoi(v); err == nil && ids.TMDb == 0 {
				ids.TMDb = n
			}
		case "imdb", "imdbid":
			if !strings.HasPrefix(v, "tt") {
				v = "tt" + v // Plex also takes {imdb-0372784}
			}
			if reIMDb.MatchString(v) && ids.IMDb == "" {
				ids.IMDb = v
			}
		case "tvdb", "tvdbid":
			if n, err := strconv.Atoi(v); err == nil && ids.TVDB == 0 {
				ids.TVDB = n
			}
		}
	}
	return ids
}

// stripNameIDs removes ID tags from a name, so they aren't read as part of
// the title.
func stripNameIDs(name string) string {
	return reNameID.ReplaceAllString(name, " ")
}

// hintFiles reads the hint files beside media files: .plexmatch files and
// Kodi-style .nfo files. It caches what it reads for one scan.
type hintFiles struct {
	mu    sync.Mutex
	cache map[string]IDs
}

func (h *hintFiles) read(path string, parse func(io.Reader) IDs) IDs {
	if h == nil {
		return readHint(path, parse)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cache == nil {
		h.cache = map[string]IDs{}
	}
	if ids, ok := h.cache[path]; ok {
		return ids
	}
	ids := readHint(path, parse)
	h.cache[path] = ids
	return ids
}

func readHint(path string, parse func(io.Reader) IDs) IDs {
	f, err := os.Open(path)
	if err != nil {
		return IDs{}
	}
	defer f.Close()
	return parse(io.LimitReader(f, 1<<20))
}

// PathIDs gathers the IDs for a media file, nearest first:
//  1. tags in the file name, then in each folder name up to the library root
//  2. a .plexmatch file in the file's folder or a folder above it
//  3. an .nfo file: <file>.nfo or movie.nfo beside it, or tvshow.nfo in a
//     folder above it
//
// show is true for TV libraries, where a show's IDs sit on its folder and
// an episode's own .nfo names the episode, not the show.
func (h *hintFiles) PathIDs(root, path string, show bool) IDs {
	var ids IDs
	if !show {
		ids = NameIDs(filepath.Base(path))
	}
	dirs := foldersUp(root, filepath.Dir(path))
	for _, d := range dirs {
		ids = ids.fill(NameIDs(filepath.Base(d)))
	}
	for _, d := range dirs {
		ids = ids.fill(h.read(filepath.Join(d, ".plexmatch"), parsePlexmatch))
	}
	if !show {
		base := strings.TrimSuffix(path, filepath.Ext(path))
		ids = ids.fill(h.read(base+".nfo", parseNFO))
		ids = ids.fill(h.read(filepath.Join(filepath.Dir(path), "movie.nfo"), parseNFO))
	} else {
		for _, d := range dirs {
			ids = ids.fill(h.read(filepath.Join(d, "tvshow.nfo"), parseNFO))
		}
	}
	return ids
}

// foldersUp lists dir and the folders above it, up to (not including) root.
func foldersUp(root, dir string) []string {
	root = filepath.Clean(root)
	var out []string
	for d := filepath.Clean(dir); d != root && len(d) > len(root); d = filepath.Dir(d) {
		out = append(out, d)
	}
	return out
}

// parsePlexmatch reads a .plexmatch file: "key: value" lines (title, year,
// tmdbid, imdbid, tvdbid, guid: tmdb://272).
func parsePlexmatch(r io.Reader) IDs {
	var ids IDs
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "title", "show":
			ids.Title = v
		case "year":
			ids.Year, _ = strconv.Atoi(v)
		case "tmdbid":
			ids = ids.fill(NameIDs("{tmdb-" + v + "}"))
		case "imdbid":
			ids = ids.fill(NameIDs("{imdb-" + v + "}"))
		case "tvdbid":
			ids = ids.fill(NameIDs("{tvdb-" + v + "}"))
		case "guid":
			if src, id, ok := strings.Cut(v, "://"); ok {
				ids = ids.fill(NameIDs("{" + src + "-" + id + "}"))
			}
		}
	}
	return ids
}

var (
	reNFOIMDb  = regexp.MustCompile(`imdb\.com/title/(tt\d{5,10})`)
	reNFOTMDb  = regexp.MustCompile(`themoviedb\.org/(?:movie|tv)/(\d+)`)
	reNFOTVDB  = regexp.MustCompile(`thetvdb\.com/.*?(?:id=|series/)(\d+)`)
	reNFOBareT = regexp.MustCompile(`\b(tt\d{7,10})\b`)
)

// parseNFO reads a Kodi-style .nfo file: <uniqueid type="tmdb">, <tmdbid>,
// <imdbid>, <imdb_id>, <tvdbid>, <id>, or a plain line with a site link.
// An episode's .nfo (<episodedetails>) names the episode, so it's ignored.
func parseNFO(r io.Reader) IDs {
	data, err := io.ReadAll(r)
	if err != nil {
		return IDs{}
	}
	var doc struct {
		XMLName xml.Name
		Unique  []struct {
			Type  string `xml:"type,attr"`
			Value string `xml:",chardata"`
		} `xml:"uniqueid"`
		TMDb   string `xml:"tmdbid"`
		IMDb   string `xml:"imdbid"`
		IMDb2  string `xml:"imdb_id"`
		TVDB   string `xml:"tvdbid"`
		ID     string `xml:"id"`
		Title  string `xml:"title"`
		Year   string `xml:"year"`
		Rating string `xml:"rating"`
	}
	var ids IDs
	if xml.Unmarshal(data, &doc) == nil && doc.XMLName.Local != "" {
		if doc.XMLName.Local == "episodedetails" {
			return IDs{}
		}
		for _, u := range doc.Unique {
			ids = ids.fill(NameIDs("{" + strings.TrimSpace(u.Type) + "-" + strings.TrimSpace(u.Value) + "}"))
		}
		ids = ids.fill(NameIDs("{tmdb-" + strings.TrimSpace(doc.TMDb) + "}"))
		ids = ids.fill(NameIDs("{imdb-" + strings.TrimSpace(doc.IMDb+doc.IMDb2) + "}"))
		ids = ids.fill(NameIDs("{tvdb-" + strings.TrimSpace(doc.TVDB) + "}"))
		if id := strings.TrimSpace(doc.ID); reIMDb.MatchString(id) {
			ids = ids.fill(IDs{IMDb: id})
		} else if n, err := strconv.Atoi(id); err == nil && doc.XMLName.Local == "tvshow" {
			ids = ids.fill(IDs{TVDB: n}) // Kodi's tvshow.nfo <id> is TVDB's
		}
	}
	text := string(data)
	if m := reNFOIMDb.FindStringSubmatch(text); m != nil {
		ids = ids.fill(IDs{IMDb: m[1]})
	} else if m := reNFOBareT.FindStringSubmatch(text); m != nil && ids.IMDb == "" {
		ids = ids.fill(IDs{IMDb: m[1]})
	}
	if m := reNFOTMDb.FindStringSubmatch(text); m != nil {
		n, _ := strconv.Atoi(m[1])
		ids = ids.fill(IDs{TMDb: n})
	}
	if m := reNFOTVDB.FindStringSubmatch(text); m != nil {
		n, _ := strconv.Atoi(m[1])
		ids = ids.fill(IDs{TVDB: n})
	}
	ids.Title, ids.Year = "", 0 // .nfo titles are a tool's guess; names win
	return ids
}

// FileIDs are source IDs a book, album or comic's own files carry: an
// audiobook's ASIN, an EPUB's ISBN, the MusicBrainz IDs Picard writes, the
// Comic Vine link ComicTagger writes. Looked up before any search.
type FileIDs struct {
	ASIN           string
	ISBN           string
	MBReleaseGroup string // MUSICBRAINZ_RELEASEGROUPID
	MBRelease      string // MUSICBRAINZ_ALBUMID (a release)
	CVVolume       int    // comicvine.gamespot.com/…/4050-<id>
	CVIssue        int    // …/4000-<id>, or ComicTagger's "[Issue ID 123]"
}

// Any reports whether there's an ID.
func (f FileIDs) Any() bool {
	return f.ASIN != "" || f.ISBN != "" || f.MBReleaseGroup != "" || f.MBRelease != "" || f.CVVolume > 0 || f.CVIssue > 0
}

var reMBID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// mbid returns a MusicBrainz ID from a tag ("" if it isn't one); multi-
// valued tags ("id1/id2") give the first.
func mbid(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(tag, "/;"); i > 0 {
		tag = strings.TrimSpace(tag[:i])
	}
	if reMBID.MatchString(tag) {
		return tag
	}
	return ""
}

var (
	reCVWeb   = regexp.MustCompile(`comicvine\.gamespot\.com/[^\s]*?/40(50|00)-(\d+)`)
	reCVNotes = regexp.MustCompile(`(?i)\[(?:CVDB|Issue ID)\s*(\d+)\]`)
)

// ComicVineIDs reads Comic Vine IDs from ComicInfo.xml's Web and Notes.
func ComicVineIDs(web, notes string) (volume, issue int) {
	for _, m := range reCVWeb.FindAllStringSubmatch(web+" "+notes, -1) {
		n, _ := strconv.Atoi(m[2])
		if m[1] == "50" && volume == 0 {
			volume = n
		} else if m[1] == "00" && issue == 0 {
			issue = n
		}
	}
	if issue == 0 {
		if m := reCVNotes.FindStringSubmatch(notes); m != nil {
			issue, _ = strconv.Atoi(m[1])
		}
	}
	return volume, issue
}

// bookOPF reads the ASIN and ISBN from an OPF file beside an audiobook
// (metadata.opf, as Audiobookshelf and Calibre write it).
func parseOPF(r io.Reader) IDs {
	var doc struct {
		IDs []struct {
			Scheme string `xml:"scheme,attr"`
			Value  string `xml:",chardata"`
		} `xml:"metadata>identifier"`
	}
	data, err := io.ReadAll(r)
	if err != nil || xml.Unmarshal(data, &doc) != nil {
		return IDs{}
	}
	var ids IDs
	for _, id := range doc.IDs {
		v := strings.TrimSpace(id.Value)
		switch strings.ToLower(id.Scheme) {
		case "asin", "audible_asin", "mobi-asin", "amazon":
			if ids.ASIN == "" && reBareASIN.MatchString(strings.ToUpper(v)) {
				ids.ASIN = strings.ToUpper(v)
			}
		case "isbn":
			if ids.ISBN == "" {
				ids.ISBN = CleanISBN(v)
			}
		}
	}
	return ids
}

// OPFIDs reads metadata.opf in an audiobook's folder, if there is one.
func (h *hintFiles) OPFIDs(dir string) IDs {
	return h.read(filepath.Join(dir, "metadata.opf"), parseOPF)
}
