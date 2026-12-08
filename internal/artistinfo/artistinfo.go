// Package artistinfo finds an artist's photo and a short bio for the
// artist page (Music spec, decision 1): MusicBrainz names the artist's
// Wikidata entry; Wikidata's image (from Wikimedia Commons) is the photo,
// and the opening of the artist's Wikipedia article is the bio. All free,
// no keys.
package artistinfo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
)

// Info is what was found; any part may be empty.
type Info struct {
	MBID      string
	Wikidata  string
	Bio       string
	BioURL    string
	PhotoURL  string
	PhotoFrom string // "commons" or "wikipedia"
}

// MusicBrainz is what's needed from the MusicBrainz client.
type MusicBrainz interface {
	SearchArtist(ctx context.Context, name string) ([]musicbrainz.Artist, error)
	ArtistByID(ctx context.Context, id string) (musicbrainz.Artist, bool, error)
}

// Finder looks artists up.
type Finder struct {
	MB        MusicBrainz
	HTTP      *http.Client
	UserAgent string
	// Where Wikidata and Wikipedia are (tests change them).
	WikidataURL  string
	WikipediaURL string
	// Lang is the Wikipedia to read ("en").
	Lang string
}

// ErrUnknown: MusicBrainz has no artist by that name.
var ErrUnknown = errors.New("MusicBrainz doesn't know this artist")

// Find looks the artist up by MusicBrainz ID when one is known (from their
// albums), else by name.
func (f *Finder) Find(ctx context.Context, name, mbid string) (Info, error) {
	if mbid == "" {
		as, err := f.MB.SearchArtist(ctx, name)
		if err != nil {
			return Info{}, err
		}
		for _, a := range as {
			if a.Score >= 90 && sameName(a.Name, name) {
				mbid = a.ID
				break
			}
		}
		if mbid == "" {
			return Info{}, ErrUnknown
		}
	}
	a, ok, err := f.MB.ArtistByID(ctx, mbid)
	if err != nil {
		return Info{}, err
	}
	out := Info{MBID: mbid}
	if !ok {
		return out, ErrUnknown
	}
	out.Wikidata = a.Wikidata
	if a.Wikidata == "" {
		return out, nil
	}
	image, article, err := f.wikidata(ctx, a.Wikidata)
	if err != nil {
		return out, err
	}
	if image != "" {
		out.PhotoURL = "https://commons.wikimedia.org/wiki/Special:FilePath/" + url.PathEscape(strings.ReplaceAll(image, " ", "_")) + "?width=800"
		out.PhotoFrom = "commons"
	}
	if article != "" {
		bio, link, photo, err := f.wikipedia(ctx, article)
		if err != nil {
			return out, err
		}
		out.Bio, out.BioURL = bio, link
		if out.PhotoURL == "" && photo != "" {
			out.PhotoURL, out.PhotoFrom = photo, "wikipedia"
		}
	}
	return out, nil
}

// sameName: the same name, ignoring case, spaces and punctuation ("AC/DC",
// "ACDC").
func sameName(a, b string) bool {
	key := func(s string) string {
		var out strings.Builder
		for _, r := range strings.ToLower(s) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out.WriteRune(r)
			}
		}
		return out.String()
	}
	return key(a) != "" && key(a) == key(b)
}

func (f *Finder) lang() string {
	if f.Lang != "" {
		return f.Lang
	}
	return "en"
}

func (f *Finder) getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	ua := f.UserAgent
	if ua == "" {
		ua = "CineVault (https://github.com/JustinTDCT/CineVault)"
	}
	req.Header.Set("User-Agent", ua) // Wikimedia asks for one
	req.Header.Set("Accept", "application/json")
	hc := f.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", req.URL.Host, res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out)
}

var errNotFound = errors.New("not found")

// wikidata reads an entity's image (P18) and its Wikipedia article title.
func (f *Finder) wikidata(ctx context.Context, q string) (image, article string, err error) {
	base := f.WikidataURL
	if base == "" {
		base = "https://www.wikidata.org"
	}
	var e struct {
		Entities map[string]struct {
			Claims map[string][]struct {
				Mainsnak struct {
					Datavalue struct {
						Value json.RawMessage `json:"value"`
					} `json:"datavalue"`
				} `json:"mainsnak"`
			} `json:"claims"`
			Sitelinks map[string]struct {
				Title string `json:"title"`
			} `json:"sitelinks"`
		} `json:"entities"`
	}
	err = f.getJSON(ctx, strings.TrimRight(base, "/")+"/wiki/Special:EntityData/"+url.PathEscape(q)+".json", &e)
	if errors.Is(err, errNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("Wikidata: %w", err)
	}
	for _, ent := range e.Entities {
		if c := ent.Claims["P18"]; len(c) > 0 {
			_ = json.Unmarshal(c[0].Mainsnak.Datavalue.Value, &image)
		}
		article = ent.Sitelinks[f.lang()+"wiki"].Title
		break
	}
	return image, article, nil
}

// wikipedia reads an article's summary: its opening, link and picture.
func (f *Finder) wikipedia(ctx context.Context, title string) (bio, link, photo string, err error) {
	base := f.WikipediaURL
	if base == "" {
		base = "https://" + f.lang() + ".wikipedia.org"
	}
	var s struct {
		Type        string `json:"type"`
		Extract     string `json:"extract"`
		ContentURLs struct {
			Desktop struct {
				Page string `json:"page"`
			} `json:"desktop"`
		} `json:"content_urls"`
		OriginalImage struct {
			Source string `json:"source"`
		} `json:"originalimage"`
	}
	err = f.getJSON(ctx, strings.TrimRight(base, "/")+"/api/rest_v1/page/summary/"+url.PathEscape(strings.ReplaceAll(title, " ", "_")), &s)
	if errors.Is(err, errNotFound) {
		return "", "", "", nil
	}
	if err != nil {
		return "", "", "", fmt.Errorf("Wikipedia: %w", err)
	}
	if s.Type == "disambiguation" {
		return "", "", "", nil
	}
	return strings.TrimSpace(s.Extract), s.ContentURLs.Desktop.Page, s.OriginalImage.Source, nil
}
