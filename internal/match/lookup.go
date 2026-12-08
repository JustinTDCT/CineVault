package match

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/comicvine"
	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
	"github.com/JustinTDCT/CineVault/internal/openlibrary"
	"github.com/JustinTDCT/CineVault/internal/progress"
)

// LookupItem is an album, book, audiobook or comic series waiting for a
// lookup: its name and artist (or author) as shown, and the year the files
// give.
type LookupItem struct {
	ID        int64
	MediaType string
	Name      string
	Artist    string
	Year      int
	// ASIN and ISBN are exact IDs the files carry (audiobooks and ebooks),
	// looked up before any search; so are an album's MusicBrainz IDs and a
	// comic's Comic Vine IDs.
	ASIN           string
	ISBN           string
	MBReleaseGroup string
	MBRelease      string
	CVVolume       int
	CVIssue        int
}

func (it LookupItem) label() string {
	if it.Artist != "" {
		return it.Artist + " – " + it.Name
	}
	return it.Name
}

// Found is what a lookup found. Empty fields leave the title's own.
type Found struct {
	MBReleaseGroupID string // albums
	// Albums: MusicBrainz's release group type ("album · live") and the
	// album artist's MusicBrainz ID.
	ReleaseType   string
	ArtistMBID    string
	OLWorkID      string // books and audiobooks
	ComicVineID   int    // comic series
	GoogleBooksID string // books and audiobooks Open Library doesn't have
	ASIN          string // audiobooks found on Audible

	// Source is where it was found ("Open Library", "Google Books"), set by
	// Tiered; empty for a single source.
	Source string

	Name   string
	Artist string // an album's artist, a book's author
	Year   int
	// ReleaseDate is the full date ("1997-05-21") when the source knows the
	// day; "" when it only knows a year or month.
	ReleaseDate string
	Overview    string
	Genres      []string
	CoverURL    string
	Publisher   string
	// Books and audiobooks, when the source knows them.
	Series      string
	SeriesIndex float64
	Narrator    string
	// MinAge is the youngest age the source says it suits, and which
	// source ("googlebooks", "openlibrary"); nil when it doesn't say.
	MinAge       *int
	MinAgeSource string
}

// LookupStore is what the lookup matchers need from the database.
type LookupStore interface {
	// LookupItems returns a library's titles that are unmatched or failed
	// with an error; with all, every title that isn't locked.
	LookupItems(ctx context.Context, libraryID int64, all bool) ([]LookupItem, error)
	// SaveLookup stores a match. Locks and the library's preference for its
	// files' metadata decide which fields change.
	SaveLookup(ctx context.Context, titleID int64, f Found) error
	SaveMatchFailure(ctx context.Context, titleID int64, status, message string) error
}

// Finder looks one title up at one source.
type Finder interface {
	// Source names the service, for messages: "MusicBrainz".
	Source() string
	// NeedsArtist: without an artist (or author) a match would be a guess.
	NeedsArtist() bool
	// Find returns the match, or false when the source has none.
	Find(ctx context.Context, it LookupItem) (Found, bool, error)
	// Search lists what the source has for a name (and artist or author),
	// for a person to choose from (Fix Match), best first.
	Search(ctx context.Context, it LookupItem) ([]Candidate, error)
	// Get returns the match for the candidate with this ID, from the same
	// search, or false when the search no longer has it.
	Get(ctx context.Context, it LookupItem, id string) (Found, bool, error)
}

// LookupMatcher matches a library's titles with a Finder.
type LookupMatcher struct {
	Store  LookupStore
	Finder Finder
}

// MatchLibrary matches every unmatched title in the library.
func (m LookupMatcher) MatchLibrary(ctx context.Context, libraryID int64) (Result, error) {
	return m.run(ctx, libraryID, false)
}

// RematchLibrary matches every title again, matched or not (locked ones
// excepted), for example after the source's data improved.
func (m LookupMatcher) RematchLibrary(ctx context.Context, libraryID int64) (Result, error) {
	return m.run(ctx, libraryID, true)
}

func (m LookupMatcher) run(ctx context.Context, libraryID int64, all bool) (Result, error) {
	res := Result{Messages: []string{}}
	items, err := m.Store.LookupItems(ctx, libraryID, all)
	if err != nil {
		return res, fmt.Errorf("load titles to match: %w", err)
	}
	src := m.Finder.Source()
	for i, it := range items {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		progress.Report(ctx, "Matching on "+src, i, len(items))
		fail := func(status, msg string) error {
			if status == "error" {
				res.Errors++
			} else {
				res.NotFound++
			}
			res.Messages = append(res.Messages, it.label()+": "+msg)
			return m.Store.SaveMatchFailure(ctx, it.ID, status, msg)
		}
		if m.Finder.NeedsArtist() && Normalize(it.Artist) == "" && !it.hasIDs() {
			if err := fail("not_found", "no artist or author in the tags or file names"); err != nil {
				return res, err
			}
			continue
		}
		f, ok, err := m.Finder.Find(ctx, it)
		if errors.Is(err, comicvine.ErrBadKey) {
			return res, err // every other title would fail the same way
		}
		var review *ReviewError
		if errors.As(err, &review) {
			res.Review++
			res.Messages = append(res.Messages, it.label()+": "+review.Error())
			if serr := m.Store.SaveMatchFailure(ctx, it.ID, "review", review.Error()); serr != nil {
				return res, serr
			}
			continue
		}
		if err != nil {
			if serr := fail("error", err.Error()); serr != nil {
				return res, serr
			}
			continue
		}
		if !ok {
			if err := fail("not_found", "no match on "+src); err != nil {
				return res, err
			}
			continue
		}
		if err := m.Store.SaveLookup(ctx, it.ID, f); err != nil {
			return res, fmt.Errorf("save match for %s: %w", it.label(), err)
		}
		res.Matched++
	}
	return res, nil
}

// sameArtist reports whether two artist or author names name the same act,
// ignoring case, punctuation and spacing ("J.R.R. Tolkien" and "J. R. R.
// Tolkien", or "Herbert, Frank" and "Frank Herbert"), allowing joint credits ("Queen & David Bowie") and, for people,
// a surname match ("Tolkien" and "J.R.R. Tolkien").
func sameArtist(a, b string) bool {
	na, nb := Normalize(firstLast(a)), Normalize(firstLast(b))
	if na == "" || nb == "" {
		return false
	}
	squash := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	sa, sb := squash(na), squash(nb)
	if strings.Contains(sa, sb) || strings.Contains(sb, sa) {
		return true
	}
	fa, fb := strings.Fields(na), strings.Fields(nb)
	return len(fa) > 1 && len(fb) > 1 && fa[len(fa)-1] == fb[len(fb)-1] && fa[0][0] == fb[0][0]
}

// firstLast turns "Herbert, Frank" (how book files often list authors)
// into "Frank Herbert"; other names are returned as they are.
func firstLast(s string) string {
	last, first, ok := strings.Cut(s, ",")
	if !ok || strings.Contains(first, ",") || strings.TrimSpace(first) == "" || strings.Contains(last, "&") {
		return s
	}
	return strings.TrimSpace(first) + " " + strings.TrimSpace(last)
}

// searchTitles are the titles to search a book by: its main title (before
// a subtitle or bracket, or after the series), the same without a leading
// article (Open Library files "The Oracle" as "Oracle"), and then the whole
// name.
func searchTitles(name string) []string {
	var out []string
	add := func(t string) {
		if t = strings.TrimSpace(t); t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	main := bookMain(name)
	add(main)
	add(withoutArticle(main))
	add(name)
	return out
}

// withoutArticle drops a leading "The", "A" or "An".
func withoutArticle(s string) string {
	for _, a := range []string{"the ", "a ", "an "} {
		if len(s) > len(a) && strings.EqualFold(s[:len(a)], a) {
			return strings.TrimSpace(s[len(a):])
		}
	}
	return s
}

// mainTitle is a book title without its subtitle: "Dune: Deluxe Edition"
// and "Dune" compare equal.
func mainTitle(s string) string {
	return Normalize(bookMain(s))
}

// seriesFirst is a name that puts the series before the title: "The
// Borrowed World, Book 10 - The Reset Roadhouse", "The Mad Mick, Book 6 -
// Ultraviolent".
var seriesFirst = regexp.MustCompile(`(?i)^.+?,?\s+(?:book|vol\.?|volume|part)\s+[\w.]+\s+[-–—]\s+(.+)$`)

// bookMain is a book's own title: before a subtitle or bracket ("Dune:
// Deluxe Edition"), or after the series ("The Borrowed World, Book 10 - The
// Reset Roadhouse").
func bookMain(name string) string {
	if m := seriesFirst.FindStringSubmatch(name); m != nil {
		return strings.TrimSpace(m[1])
	}
	if i := strings.IndexAny(name, ":("); i > 0 {
		return strings.TrimSpace(name[:i])
	}
	return name
}

// AlbumFinder matches albums to MusicBrainz release groups, with genres and
// the Cover Art Archive's front cover.
type AlbumFinder struct {
	MB interface {
		SearchReleaseGroups(ctx context.Context, artist, album string) ([]musicbrainz.ReleaseGroup, error)
		ReleaseGroup(ctx context.Context, id string) (musicbrainz.ReleaseGroup, bool, error)
		ReleaseGroupOfRelease(ctx context.Context, releaseID string) (musicbrainz.ReleaseGroup, bool, error)
		ReleaseGroupGenres(ctx context.Context, id string, max int) ([]string, error)
		CoverArtURL(ctx context.Context, releaseGroupID string) (string, error)
	}
}

func (AlbumFinder) Source() string    { return "MusicBrainz" }
func (AlbumFinder) NeedsArtist() bool { return true }

func (f AlbumFinder) Find(ctx context.Context, it LookupItem) (Found, bool, error) {
	// Picard's tags name the album exactly.
	if it.MBReleaseGroup != "" {
		g, ok, err := f.MB.ReleaseGroup(ctx, it.MBReleaseGroup)
		if err != nil {
			return Found{}, false, err
		}
		if ok {
			return f.found(ctx, g)
		}
	}
	if it.MBRelease != "" {
		g, ok, err := f.MB.ReleaseGroupOfRelease(ctx, it.MBRelease)
		if err != nil {
			return Found{}, false, err
		}
		if ok {
			return f.found(ctx, g)
		}
	}
	if Normalize(it.Artist) == "" {
		return Found{}, false, nil
	}
	groups, err := f.searchGroups(ctx, it)
	if err != nil {
		return Found{}, false, err
	}
	g, ok := PickReleaseGroup(it, groups)
	if base := AlbumBaseName(it.Name); !ok && base != it.Name {
		plain := it
		plain.Name = base
		g, ok = PickReleaseGroup(plain, groups)
	}
	if !ok {
		name := AlbumBaseName(it.Name)
		return Found{}, false, closest(groups,
			func(g musicbrainz.ReleaseGroup) bool { return g.ID != "" && sameArtist(g.Artist, it.Artist) },
			func(g musicbrainz.ReleaseGroup) float64 {
				return max(Similarity(g.Title, it.Name), Similarity(g.Title, name)) - yearPenalty(it.Year, yearOf(g.FirstReleaseDate))
			},
			func(g musicbrainz.ReleaseGroup) string {
				return g.Artist + " – " + withYear(g.Title, yearOf(g.FirstReleaseDate))
			})
	}
	return f.found(ctx, g)
}

// searchGroups searches by the album's name and, when it ends in an
// edition note ("Fumbling Towards Ecstasy (Legacy Edition)"), by the name
// without it too: MusicBrainz lists editions under the album's own title.
func (f AlbumFinder) searchGroups(ctx context.Context, it LookupItem) ([]musicbrainz.ReleaseGroup, error) {
	groups, err := f.MB.SearchReleaseGroups(ctx, it.Artist, it.Name)
	if err != nil {
		return nil, err
	}
	base := AlbumBaseName(it.Name)
	if base == it.Name {
		return groups, nil
	}
	more, err := f.MB.SearchReleaseGroups(ctx, it.Artist, base)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, g := range groups {
		seen[g.ID] = true
	}
	for _, g := range more {
		if !seen[g.ID] {
			groups = append(groups, g)
		}
	}
	return groups, nil
}

// editionNote matches a trailing bracket that names an edition rather than
// being part of the title: "(Legacy Edition)", "[Deluxe]", "(2011
// Remaster)", "(Expanded)", "(25th Anniversary Edition)".
var editionNote = regexp.MustCompile(`(?i)\s*[(\[][^()\[\]]*\b(edition|deluxe|remaster(ed)?|expanded|anniversary|bonus|reissue|legacy|special|collector'?s|version|super|limited)\b[^()\[\]]*[)\]]\s*$`)

// AlbumBaseName is an album's name without trailing edition notes.
func AlbumBaseName(name string) string {
	base := name
	for {
		next := strings.TrimSpace(editionNote.ReplaceAllString(base, ""))
		if next == base || next == "" {
			return base
		}
		base = next
	}
}

func (f AlbumFinder) found(ctx context.Context, g musicbrainz.ReleaseGroup) (Found, bool, error) {
	out := Found{MBReleaseGroupID: g.ID, Name: g.Title, Artist: g.Artist, Year: yearOf(g.FirstReleaseDate), ReleaseDate: FullDate(g.FirstReleaseDate),
		ReleaseType: g.Type(), ArtistMBID: g.ArtistID}
	var err error
	if out.Genres, err = f.MB.ReleaseGroupGenres(ctx, g.ID, 4); err != nil {
		return Found{}, false, err
	}
	if out.CoverURL, err = f.MB.CoverArtURL(ctx, g.ID); err != nil {
		return Found{}, false, err
	}
	return out, true, nil
}

func (f AlbumFinder) Search(ctx context.Context, it LookupItem) ([]Candidate, error) {
	groups, err := f.searchGroups(ctx, it)
	if err != nil {
		return nil, err
	}
	out := []Candidate{}
	for _, g := range groups {
		if g.ID == "" {
			continue
		}
		kind := g.PrimaryType
		if len(g.SecondaryTypes) > 0 {
			kind = strings.TrimSpace(kind + " · " + strings.Join(g.SecondaryTypes, ", "))
		}
		out = append(out, Candidate{ID: g.ID, Title: g.Title, Subtitle: joinNonEmpty(" · ", g.Artist, kind),
			Year: yearOf(g.FirstReleaseDate), PosterURL: "https://coverartarchive.org/release-group/" + g.ID + "/front-250"})
	}
	return out, nil
}

func (f AlbumFinder) Get(ctx context.Context, it LookupItem, id string) (Found, bool, error) {
	groups, err := f.searchGroups(ctx, it)
	if err != nil {
		return Found{}, false, err
	}
	for _, g := range groups {
		if g.ID == id {
			return f.found(ctx, g)
		}
	}
	return Found{}, false, nil
}

// PickReleaseGroup chooses an album's release group: a search result
// scoring at least minScore with the album's title and artist. Among those:
// the year the files give, then a studio album (before an EP, a
// compilation or live album, then a single), then the score, then the
// earliest.
func PickReleaseGroup(it LookupItem, groups []musicbrainz.ReleaseGroup) (musicbrainz.ReleaseGroup, bool) {
	title := Normalize(it.Name)
	var ok []musicbrainz.ReleaseGroup
	for _, g := range groups {
		if g.Score < minScore || g.ID == "" || Normalize(g.Title) != title || !sameArtist(g.Artist, it.Artist) {
			continue
		}
		ok = append(ok, g)
	}
	if len(ok) == 0 {
		return musicbrainz.ReleaseGroup{}, false
	}
	kind := func(g musicbrainz.ReleaseGroup) int {
		switch {
		case g.PrimaryType == "Album" && len(g.SecondaryTypes) == 0:
			return 0
		case g.PrimaryType == "EP" && len(g.SecondaryTypes) == 0:
			return 1
		case g.PrimaryType == "Album" || g.PrimaryType == "EP":
			return 2
		case g.PrimaryType == "Single":
			return 3
		}
		return 4
	}
	sort.SliceStable(ok, func(i, j int) bool {
		a, b := ok[i], ok[j]
		if it.Year > 0 {
			if ya, yb := yearOf(a.FirstReleaseDate) == it.Year, yearOf(b.FirstReleaseDate) == it.Year; ya != yb {
				return ya
			}
		}
		if ka, kb := kind(a), kind(b); ka != kb {
			return ka < kb
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return dateKey(a.FirstReleaseDate) < dateKey(b.FirstReleaseDate)
	})
	return ok[0], true
}

func dateKey(d string) string {
	if d == "" {
		return "9999"
	}
	return d
}

// BookFinder matches books and audiobooks to Open Library works, with the
// work's description, subjects and cover.
type BookFinder struct {
	OL interface {
		Search(ctx context.Context, title, author string) ([]openlibrary.Work, error)
		SearchISBN(ctx context.Context, isbn string) ([]openlibrary.Work, error)
		WorkDetails(ctx context.Context, id string) (openlibrary.Details, error)
	}
}

func (BookFinder) Source() string    { return "Open Library" }
func (BookFinder) NeedsArtist() bool { return true }

func (f BookFinder) Find(ctx context.Context, it LookupItem) (Found, bool, error) {
	// An ISBN from the file names the book exactly.
	if it.ISBN != "" {
		works, err := f.OL.SearchISBN(ctx, it.ISBN)
		if err != nil {
			return Found{}, false, err
		}
		for _, w := range works {
			if w.ID != "" {
				return f.found(ctx, w)
			}
		}
	}
	if Normalize(it.Artist) == "" {
		return Found{}, false, nil
	}
	// Search by the main title first ("Beowulf", not "Beowulf: A Translation
	// and Commentary, together with Sellic Spell"), then by the whole name.
	var w openlibrary.Work
	ok := false
	var seen []openlibrary.Work
	for _, q := range searchTitles(it.Name) {
		works, err := f.OL.Search(ctx, q, it.Artist)
		if err != nil {
			return Found{}, false, err
		}
		if w, ok = PickWork(it, works); ok {
			break
		}
		seen = append(seen, works...)
	}
	if !ok {
		return Found{}, false, closest(seen,
			func(w openlibrary.Work) bool { return w.ID != "" && anyArtist(w.Authors, it.Artist) },
			func(w openlibrary.Work) float64 { return Similarity(bookMain(w.Title), bookMain(it.Name)) },
			func(w openlibrary.Work) string { return withYear(w.Title, w.FirstPublishYear) })
	}
	return f.found(ctx, w)
}

func (f BookFinder) found(ctx context.Context, w openlibrary.Work) (Found, bool, error) {
	d, err := f.OL.WorkDetails(ctx, w.ID)
	if err != nil {
		return Found{}, false, err
	}
	found := Found{OLWorkID: w.ID, Name: w.Title, Artist: bookAuthors(w), Year: w.FirstPublishYear,
		Overview: d.Description, Genres: openlibrary.Genres(d.Subjects, 4), CoverURL: w.CoverURL()}
	if found.MinAge = openlibrary.MinAge(d.Subjects); found.MinAge != nil {
		found.MinAgeSource = "openlibrary"
	}
	return found, true, nil
}

// bookAuthors names a work's first two authors: "J.R.R. Tolkien & Christopher Tolkien".
func bookAuthors(w openlibrary.Work) string {
	authors := w.Authors
	if len(authors) > 2 {
		authors = authors[:2]
	}
	return strings.Join(authors, " & ")
}

func (f BookFinder) Search(ctx context.Context, it LookupItem) ([]Candidate, error) {
	works, err := f.OL.Search(ctx, it.Name, it.Artist)
	if err != nil {
		return nil, err
	}
	out := []Candidate{}
	for _, w := range works {
		if w.ID == "" {
			continue
		}
		note := ""
		if w.EditionCount > 0 {
			note = fmt.Sprintf("%d editions", w.EditionCount)
		}
		out = append(out, Candidate{ID: w.ID, Title: w.Title, Subtitle: joinNonEmpty(" · ", bookAuthors(w), note),
			Year: w.FirstPublishYear, PosterURL: w.CoverURL()})
	}
	return out, nil
}

func (f BookFinder) Get(ctx context.Context, it LookupItem, id string) (Found, bool, error) {
	works, err := f.OL.Search(ctx, it.Name, it.Artist)
	if err != nil {
		return Found{}, false, err
	}
	for _, w := range works {
		if w.ID == id {
			return f.found(ctx, w)
		}
	}
	return Found{}, false, nil
}

// PickWork chooses a book's work: the same title (subtitles aside) by an
// author the files name. Among those, the work with the most editions is
// the book itself rather than a study guide or an excerpt; then the
// earliest.
func PickWork(it LookupItem, works []openlibrary.Work) (openlibrary.Work, bool) {
	title := mainTitle(it.Name)
	var ok []openlibrary.Work
	for _, w := range works {
		if w.ID == "" || mainTitle(w.Title) != title {
			continue
		}
		for _, a := range w.Authors {
			if sameArtist(a, it.Artist) {
				ok = append(ok, w)
				break
			}
		}
	}
	if len(ok) == 0 {
		return openlibrary.Work{}, false
	}
	sort.SliceStable(ok, func(i, j int) bool {
		if ok[i].EditionCount != ok[j].EditionCount {
			return ok[i].EditionCount > ok[j].EditionCount
		}
		yi, yj := ok[i].FirstPublishYear, ok[j].FirstPublishYear
		return yi > 0 && (yj == 0 || yi < yj)
	})
	return ok[0], true
}

// ComicFinder matches comic series to Comic Vine volumes.
type ComicFinder struct {
	CV interface {
		SearchVolumes(ctx context.Context, name string) ([]comicvine.Volume, error)
		Volume(ctx context.Context, id int) (comicvine.Volume, bool, error)
		VolumeOfIssue(ctx context.Context, issueID int) (int, error)
	}
}

func (ComicFinder) Source() string    { return "Comic Vine" }
func (ComicFinder) NeedsArtist() bool { return false }

func (f ComicFinder) Find(ctx context.Context, it LookupItem) (Found, bool, error) {
	// ComicInfo.xml's Comic Vine link names the series (or an issue of it).
	volume := it.CVVolume
	if volume == 0 && it.CVIssue > 0 {
		v, err := f.CV.VolumeOfIssue(ctx, it.CVIssue)
		if err != nil {
			return Found{}, false, err
		}
		volume = v
	}
	if volume > 0 {
		v, ok, err := f.CV.Volume(ctx, volume)
		if err != nil {
			return Found{}, false, err
		}
		if ok {
			return volumeFound(v), true, nil
		}
	}
	// "Aliens - Book One" is the series "Aliens": try the name as it is,
	// then without a trailing book or volume number.
	var v comicvine.Volume
	ok := false
	var seen []comicvine.Volume
	for _, name := range seriesNames(it.Name) {
		vols, err := f.CV.SearchVolumes(ctx, name)
		if err != nil {
			return Found{}, false, err
		}
		try := it
		try.Name = name
		if v, ok = PickVolume(try, vols); ok {
			break
		}
		seen = append(seen, vols...)
	}
	if !ok {
		names := seriesNames(it.Name)
		return Found{}, false, closest(seen,
			func(v comicvine.Volume) bool { return v.ID > 0 },
			func(v comicvine.Volume) float64 {
				s := 0.0
				for _, n := range names {
					s = max(s, Similarity(v.Name, n))
				}
				return s - yearPenalty(it.Year, v.StartYear)
			},
			func(v comicvine.Volume) string { return withYear(v.Name, v.StartYear) })
	}
	return volumeFound(v), true, nil
}

func volumeFound(v comicvine.Volume) Found {
	overview := v.Description
	if overview == "" {
		overview = v.Deck
	}
	return Found{ComicVineID: v.ID, Name: v.Name, Year: v.StartYear, Publisher: v.Publisher, Overview: overview,
		CoverURL: v.ImageURL}
}

func (f ComicFinder) Search(ctx context.Context, it LookupItem) ([]Candidate, error) {
	vols, err := f.CV.SearchVolumes(ctx, it.Name)
	if err != nil {
		return nil, err
	}
	out := []Candidate{}
	for _, v := range vols {
		if v.ID <= 0 {
			continue
		}
		issues := ""
		if v.IssueCount > 0 {
			issues = fmt.Sprintf("%d issues", v.IssueCount)
		}
		overview := v.Deck
		if overview == "" {
			overview = v.Description
		}
		out = append(out, Candidate{ID: strconv.Itoa(v.ID), Title: v.Name, Subtitle: joinNonEmpty(" · ", v.Publisher, issues),
			Year: v.StartYear, Overview: overview, PosterURL: v.ImageURL})
	}
	return out, nil
}

func (f ComicFinder) Get(ctx context.Context, it LookupItem, id string) (Found, bool, error) {
	vols, err := f.CV.SearchVolumes(ctx, it.Name)
	if err != nil {
		return Found{}, false, err
	}
	for _, v := range vols {
		if strconv.Itoa(v.ID) == id {
			return volumeFound(v), true, nil
		}
	}
	return Found{}, false, nil
}

// reVolumeSuffix is a trailing "- Book One", ": Vol. 2", "Volume 3" or
// "Book 4" on a comic series' name.
var reVolumeSuffix = regexp.MustCompile(`(?i)\s*[-:,]?\s*\b(book|vol\.?|volume|part|tpb)\s*(\d+|one|two|three|four|five|six|seven|eight|nine|ten)\s*$`)

// seriesNames are the names to search a comic series by: the name, then the
// name without a trailing book or volume number.
func seriesNames(name string) []string {
	short := strings.TrimSpace(reVolumeSuffix.ReplaceAllString(name, ""))
	if short == "" || short == name {
		return []string{name}
	}
	return []string{name, short}
}

// PickVolume chooses a series' volume: the same name. When the files give a
// year, the volume must start that year (many series restart under the same
// name); otherwise the one with the most issues, then the earliest.
func PickVolume(it LookupItem, vols []comicvine.Volume) (comicvine.Volume, bool) {
	name := Normalize(it.Name)
	var ok []comicvine.Volume
	for _, v := range vols {
		if v.ID <= 0 || Normalize(v.Name) != name || (it.Year > 0 && v.StartYear != it.Year) {
			continue
		}
		ok = append(ok, v)
	}
	if len(ok) == 0 {
		return comicvine.Volume{}, false
	}
	sort.SliceStable(ok, func(i, j int) bool {
		if ok[i].IssueCount != ok[j].IssueCount {
			return ok[i].IssueCount > ok[j].IssueCount
		}
		return ok[i].StartYear < ok[j].StartYear
	})
	return ok[0], true
}

// anyArtist reports whether one of a candidate's authors is the files'.
func anyArtist(authors []string, artist string) bool {
	for _, a := range authors {
		if sameArtist(a, artist) {
			return true
		}
	}
	return false
}

// hasIDs reports whether the files gave an exact ID, which needs no artist.
func (it LookupItem) hasIDs() bool {
	return it.ASIN != "" || it.ISBN != "" || it.MBReleaseGroup != "" || it.MBRelease != "" || it.CVVolume > 0 || it.CVIssue > 0
}
