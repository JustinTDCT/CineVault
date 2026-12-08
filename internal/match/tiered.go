package match

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/audible"
	"github.com/JustinTDCT/CineVault/internal/googlebooks"
)

// Tiered tries one source after another until one has the title: for
// audiobooks, Audible by the files' ASIN (when turned on), then Open
// Library, then Google Books; for books, Open Library (by ISBN, then by
// title), then Google Books.
type Tiered struct {
	Tiers []Finder
}

// active reports whether a tier is in use now (Audible can be turned off).
func active(f Finder) bool {
	if a, ok := f.(interface{ Active() bool }); ok {
		return a.Active()
	}
	return true
}

// Source names the sources in use: "Open Library or Google Books".
func (t Tiered) Source() string {
	var names []string
	for _, f := range t.Tiers {
		if active(f) {
			names = append(names, f.Source())
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// NeedsArtist is false: an exact ID needs no author. Tiers that search by
// title check for one themselves.
func (Tiered) NeedsArtist() bool { return false }

func (t Tiered) Find(ctx context.Context, it LookupItem) (Found, bool, error) {
	// A close match from one source waits while later ones are asked: one
	// of them may have the title outright.
	var review *ReviewError
	for _, f := range t.Tiers {
		if !active(f) {
			continue
		}
		found, ok, err := f.Find(ctx, it)
		var r *ReviewError
		if errors.As(err, &r) {
			if review == nil || r.Score > review.Score {
				review = r
			}
			continue
		}
		if err != nil {
			return Found{}, false, err
		}
		if ok {
			found.Source = f.Source()
			return found, true, nil
		}
	}
	if review != nil {
		return Found{}, false, review
	}
	return Found{}, false, nil
}

// Search lists every source's results, each marked with its source; their
// IDs carry the tier ("1:abc") for Get.
func (t Tiered) Search(ctx context.Context, it LookupItem) ([]Candidate, error) {
	out := []Candidate{}
	var firstErr error
	for i, f := range t.Tiers {
		if !active(f) {
			continue
		}
		cs, err := f.Search(ctx, it)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, c := range cs {
			c.ID = strconv.Itoa(i) + ":" + c.ID
			c.Subtitle = joinNonEmpty(" · ", c.Subtitle, f.Source())
			out = append(out, c)
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func (t Tiered) Get(ctx context.Context, it LookupItem, id string) (Found, bool, error) {
	tier, rest, ok := strings.Cut(id, ":")
	i, err := strconv.Atoi(tier)
	if !ok || err != nil || i < 0 || i >= len(t.Tiers) || !active(t.Tiers[i]) {
		return Found{}, false, nil
	}
	found, ok, err := t.Tiers[i].Get(ctx, it, rest)
	if ok {
		found.Source = t.Tiers[i].Source()
	}
	return found, ok, err
}

// GoogleBooksFinder finds books on Google Books: by ISBN, then by title and
// author. What it finds stays on this server (see package googlebooks).
type GoogleBooksFinder struct {
	GB interface {
		Search(ctx context.Context, title, author string) ([]googlebooks.Volume, error)
		ByISBN(ctx context.Context, isbn string) ([]googlebooks.Volume, error)
		Volume(ctx context.Context, id string) (googlebooks.Volume, bool, error)
	}
}

func (GoogleBooksFinder) Source() string    { return googlebooks.Name }
func (GoogleBooksFinder) NeedsArtist() bool { return true }

func (f GoogleBooksFinder) Find(ctx context.Context, it LookupItem) (Found, bool, error) {
	if it.ISBN != "" {
		vols, err := f.GB.ByISBN(ctx, it.ISBN)
		if err != nil {
			return Found{}, false, err
		}
		if len(vols) > 0 {
			return bookVolumeFound(vols[0]), true, nil
		}
	}
	if Normalize(it.Artist) == "" {
		return Found{}, false, nil
	}
	var seen []googlebooks.Volume
	for _, q := range searchTitles(it.Name) {
		vols, err := f.GB.Search(ctx, q, it.Artist)
		if err != nil {
			return Found{}, false, err
		}
		if v, ok := PickBookVolume(it, vols); ok {
			f := bookVolumeFound(v)
			f.Name = keepCasing(f.Name, bookMain(it.Name))
			return f, true, nil
		}
		seen = append(seen, vols...)
	}
	return Found{}, false, closest(seen,
		func(v googlebooks.Volume) bool { return v.ID != "" && anyArtist(v.Authors, it.Artist) },
		func(v googlebooks.Volume) float64 { return Similarity(bookMain(v.Title), bookMain(it.Name)) },
		func(v googlebooks.Volume) string { return withYear(v.Title, v.Year()) })
}

// PickBookVolume chooses a book's Google Books volume: the same title (subtitles aside) by
// an author the files name, in Google's order.
func PickBookVolume(it LookupItem, vols []googlebooks.Volume) (googlebooks.Volume, bool) {
	title := mainTitle(it.Name)
	for _, v := range vols {
		if v.ID == "" || (mainTitle(v.Title) != title && mainTitle(v.Title+": "+v.Subtitle) != title) {
			continue
		}
		for _, a := range v.Authors {
			if sameArtist(a, it.Artist) {
				return v, true
			}
		}
	}
	return googlebooks.Volume{}, false
}

func bookVolumeFound(v googlebooks.Volume) Found {
	authors := v.Authors
	if len(authors) > 2 {
		authors = authors[:2]
	}
	f := Found{GoogleBooksID: v.ID, Name: v.Title, Artist: strings.Join(authors, " & "), Year: v.Year(), ReleaseDate: FullDate(v.Published),
		Overview: plainText(v.Description), Genres: googlebooks.Genres(v.Categories, 4), CoverURL: v.CoverURL, Publisher: v.Publisher}
	if f.MinAge = v.MinAge(); f.MinAge != nil {
		f.MinAgeSource = "googlebooks"
	}
	return f
}

func (f GoogleBooksFinder) Search(ctx context.Context, it LookupItem) ([]Candidate, error) {
	var vols []googlebooks.Volume
	var err error
	if it.Artist == "" && it.ISBN != "" {
		vols, err = f.GB.ByISBN(ctx, it.ISBN)
	} else {
		vols, err = f.GB.Search(ctx, bookMain(it.Name), it.Artist)
	}
	if err != nil {
		return nil, err
	}
	out := []Candidate{}
	for _, v := range vols {
		out = append(out, Candidate{ID: v.ID, Title: v.Title, Subtitle: joinNonEmpty(" · ", strings.Join(v.Authors, " & "), v.Publisher),
			Year: v.Year(), PosterURL: v.CoverURL})
	}
	return out, nil
}

func (f GoogleBooksFinder) Get(ctx context.Context, _ LookupItem, id string) (Found, bool, error) {
	v, ok, err := f.GB.Volume(ctx, id)
	if err != nil || !ok {
		return Found{}, false, err
	}
	return bookVolumeFound(v), true, nil
}

// AudibleFinder finds an audiobook on Audible by the ASIN its files carry,
// only while the server's owner has it turned on (see package audible).
type AudibleFinder struct {
	A interface {
		Product(ctx context.Context, asin string) (audible.Product, bool, error)
	}
	// On reports whether Audible is turned on.
	On func() bool
}

func (AudibleFinder) Source() string    { return audible.Name }
func (AudibleFinder) NeedsArtist() bool { return false }

// Active is false while Audible is turned off.
func (f AudibleFinder) Active() bool { return f.A != nil && f.On != nil && f.On() }

func (f AudibleFinder) Find(ctx context.Context, it LookupItem) (Found, bool, error) {
	if it.ASIN == "" {
		return Found{}, false, nil
	}
	p, ok, err := f.A.Product(ctx, it.ASIN)
	if err != nil || !ok {
		return Found{}, false, err
	}
	return productFound(p), true, nil
}

func productFound(p audible.Product) Found {
	authors := p.Authors
	if len(authors) > 2 {
		authors = authors[:2]
	}
	narrators := p.Narrators
	if len(narrators) > 3 {
		narrators = narrators[:3]
	}
	f := Found{ASIN: p.ASIN, Name: p.Title, Artist: strings.Join(authors, " & "), Year: p.Year(), ReleaseDate: FullDate(p.Released), Overview: p.Summary,
		Genres: p.Genres, CoverURL: p.CoverURL, Publisher: p.Publisher, Narrator: strings.Join(narrators, ", ")}
	if len(f.Genres) > 4 {
		f.Genres = f.Genres[:4]
	}
	if len(p.Series) > 0 {
		f.Series = p.Series[0].Title
		f.SeriesIndex, _ = strconv.ParseFloat(p.Series[0].Sequence, 64)
	}
	return f
}

func (f AudibleFinder) Search(ctx context.Context, it LookupItem) ([]Candidate, error) {
	if it.ASIN == "" {
		return []Candidate{}, nil
	}
	p, ok, err := f.A.Product(ctx, it.ASIN)
	if err != nil || !ok {
		return []Candidate{}, err
	}
	return []Candidate{{ID: p.ASIN, Title: p.Title, Subtitle: joinNonEmpty(" · ", strings.Join(p.Authors, " & "), strings.Join(p.Narrators, ", ")),
		Year: p.Year(), PosterURL: p.CoverURL}}, nil
}

func (f AudibleFinder) Get(ctx context.Context, _ LookupItem, id string) (Found, bool, error) {
	p, ok, err := f.A.Product(ctx, id)
	if err != nil || !ok {
		return Found{}, false, err
	}
	return productFound(p), true, nil
}

var (
	reHTMLTag   = regexp.MustCompile(`<[^>]*>`)
	reHTMLBreak = regexp.MustCompile(`(?i)</p>|<br\s*/?>`)
	reBlankRuns = regexp.MustCompile(`\n{3,}`)
)

// plainText turns a description with HTML into paragraphs of text.
func plainText(s string) string {
	if !strings.Contains(s, "<") && !strings.Contains(s, "&") {
		return strings.TrimSpace(s)
	}
	s = reHTMLBreak.ReplaceAllString(s, "\n\n")
	s = reHTMLTag.ReplaceAllString(s, "")
	s = strings.NewReplacer("&amp;", "&", "&quot;", `"`, "&#39;", "'", "&apos;", "'", "&lt;", "<", "&gt;", ">", "&nbsp;", " ").Replace(s)
	return strings.TrimSpace(reBlankRuns.ReplaceAllString(s, "\n\n"))
}

// keepCasing returns the files' own title for a source's title in capitals
// ("RESURGENT" for "Resurgent") when they're the same words.
func keepCasing(source, files string) string {
	if source == "" || source != strings.ToUpper(source) || source == strings.ToLower(source) {
		return source
	}
	if Normalize(source) == Normalize(files) && files != strings.ToUpper(files) {
		return files
	}
	return source
}
