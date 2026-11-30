// Package googlebooks looks books up on Google Books
// (https://developers.google.com/books): a fallback for books and
// audiobooks Open Library doesn't have, such as self-published ones.
//
// Its terms (https://developers.google.com/books/terms) ask that Google
// Books is credited wherever its data shows, and don't allow charging users
// without Google's permission; so what comes from here stays on this server
// and is never sent to the CineVault Cache. A key is optional; without one
// requests share a small anonymous quota.
package googlebooks

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/JustinTDCT/CineVault/pkg/agerating"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Name is how the source is credited.
const Name = "Google Books"

// Client talks to the Google Books API. One Client is shared, so its
// limiter keeps every caller to one request a second.
type Client struct {
	BaseURL string // default https://www.googleapis.com/books/v1
	Key     string // optional API key
	// KeyFunc, when set, gives the key at each request (Settings → Metadata).
	KeyFunc   func() string
	UserAgent string
	HTTP      *http.Client
	Every     time.Duration // default 1 s

	mu   sync.Mutex
	next time.Time
}

// Volume is a book on Google Books.
type Volume struct {
	ID          string
	Title       string
	Subtitle    string
	Authors     []string
	Publisher   string
	Published   string // "2019", "2019-05-02"
	Description string
	Categories  []string
	CoverURL    string
	ISBNs       []string
	// Mature is Google Books' maturityRating "MATURE".
	Mature bool
}

// MinAge is the youngest age a book suits, from Google Books
// (agerating.GoogleBooks); nil when nothing says.
func (v Volume) MinAge() *int { return agerating.GoogleBooks(v.Mature, v.Categories) }

// Year is the year it was published, or 0.
func (v Volume) Year() int {
	if len(v.Published) >= 4 {
		y, _ := strconv.Atoi(v.Published[:4])
		return y
	}
	return 0
}

// Search looks a book up by title and author.
func (c *Client) Search(ctx context.Context, title, author string) ([]Volume, error) {
	q := "intitle:" + quote(title)
	if author != "" {
		q += " inauthor:" + quote(author)
	}
	return c.volumes(ctx, q)
}

// ByISBN looks a book up by its ISBN.
func (c *Client) ByISBN(ctx context.Context, isbn string) ([]Volume, error) {
	return c.volumes(ctx, "isbn:"+isbn)
}

// Volume returns one book by its ID; false when Google Books has none.
func (c *Client) Volume(ctx context.Context, id string) (Volume, bool, error) {
	var raw rawVolume
	status, err := c.get(ctx, "/volumes/"+url.PathEscape(id), nil, &raw)
	if status == http.StatusNotFound {
		return Volume{}, false, nil
	}
	if err != nil {
		return Volume{}, false, err
	}
	return raw.volume(), raw.ID != "", nil
}

func quote(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), `"`, "")
	if strings.Contains(s, " ") {
		return `"` + s + `"`
	}
	return s
}

func (c *Client) volumes(ctx context.Context, q string) ([]Volume, error) {
	var out struct {
		Items []rawVolume `json:"items"`
	}
	if _, err := c.get(ctx, "/volumes", url.Values{"q": {q}, "maxResults": {"20"}, "printType": {"books"}}, &out); err != nil {
		return nil, err
	}
	vols := make([]Volume, 0, len(out.Items))
	for _, it := range out.Items {
		if it.ID != "" && it.Info.Title != "" {
			vols = append(vols, it.volume())
		}
	}
	return vols, nil
}

type rawVolume struct {
	ID   string `json:"id"`
	Info struct {
		Title         string   `json:"title"`
		Subtitle      string   `json:"subtitle"`
		Authors       []string `json:"authors"`
		Publisher     string   `json:"publisher"`
		PublishedDate string   `json:"publishedDate"`
		Description   string   `json:"description"`
		Categories    []string `json:"categories"`
		Maturity      string   `json:"maturityRating"`
		ImageLinks    struct {
			Thumbnail      string `json:"thumbnail"`
			SmallThumbnail string `json:"smallThumbnail"`
		} `json:"imageLinks"`
		Identifiers []struct {
			Type       string `json:"type"`
			Identifier string `json:"identifier"`
		} `json:"industryIdentifiers"`
	} `json:"volumeInfo"`
}

func (r rawVolume) volume() Volume {
	i := r.Info
	v := Volume{ID: r.ID, Title: i.Title, Subtitle: i.Subtitle, Authors: i.Authors, Publisher: i.Publisher,
		Published: i.PublishedDate, Description: i.Description, Categories: i.Categories, Mature: i.Maturity == "MATURE"}
	cover := i.ImageLinks.Thumbnail
	if cover == "" {
		cover = i.ImageLinks.SmallThumbnail
	}
	v.CoverURL = CoverURL(cover)
	for _, id := range i.Identifiers {
		if id.Type == "ISBN_13" || id.Type == "ISBN_10" {
			v.ISBNs = append(v.ISBNs, id.Identifier)
		}
	}
	return v
}

// CoverURL turns a thumbnail link into a larger cover over HTTPS, without
// the page-curl effect.
func CoverURL(thumb string) string {
	if thumb == "" {
		return ""
	}
	u, err := url.Parse(thumb)
	if err != nil {
		return ""
	}
	u.Scheme = "https"
	q := u.Query()
	q.Del("edge")
	q.Set("zoom", "1")
	q.Set("fife", "w800")
	u.RawQuery = q.Encode()
	return u.String()
}

// Genres picks a volume's categories as genres: "Fiction / Thrillers /
// Suspense" gives "Thrillers", at most max.
func Genres(categories []string, max int) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range categories {
		parts := strings.Split(c, "/")
		g := strings.TrimSpace(parts[len(parts)-1])
		if len(parts) > 1 && strings.EqualFold(g, "General") {
			g = strings.TrimSpace(parts[len(parts)-2])
		}
		if g == "" || seen[strings.ToLower(g)] {
			continue
		}
		seen[strings.ToLower(g)] = true
		out = append(out, g)
		if len(out) == max {
			break
		}
	}
	return out
}

const retries = 3

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) (int, error) {
	base := c.BaseURL
	if base == "" {
		base = "https://www.googleapis.com/books/v1"
	}
	if q == nil {
		q = url.Values{}
	}
	if key := c.key(); key != "" {
		q.Set("key", key)
	}
	u := strings.TrimRight(base, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	for attempt := 0; ; attempt++ {
		if err := c.wait(ctx); err != nil {
			return 0, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return 0, err
		}
		if c.UserAgent != "" {
			req.Header.Set("User-Agent", c.UserAgent)
		}
		req.Header.Set("Accept", "application/json")
		hc := c.HTTP
		if hc == nil {
			hc = &http.Client{Timeout: 30 * time.Second}
		}
		resp, err := hc.Do(req)
		if err != nil {
			return 0, fmt.Errorf("%s: %s", Name, strings.ReplaceAll(err.Error(), c.keyInURL(), "key=…"))
		}
		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt < retries {
			resp.Body.Close()
			select {
			case <-time.After((2 * time.Second) << attempt):
			case <-ctx.Done():
				return 0, ctx.Err()
			}
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			return resp.StatusCode, fmt.Errorf("%s: daily quota used up; set CINEVAULT_GOOGLE_BOOKS_KEY for more", Name)
		}
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, fmt.Errorf("%s answered %d", Name, resp.StatusCode)
		}
		return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
	}
}

// keyInURL is the key as it appears in an error's URL, to hide it.
func (c *Client) keyInURL() string {
	if c.key() == "" {
		return "\x00"
	}
	return "key=" + url.QueryEscape(c.key())
}

func (c *Client) wait(ctx context.Context) error {
	every := c.Every
	if every == 0 {
		every = time.Second
	}
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(every)
	c.mu.Unlock()
	select {
	case <-time.After(time.Until(at)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// key is the API key: KeyFunc's at call time, else Key.
func (c *Client) key() string {
	if c.KeyFunc != nil {
		return c.KeyFunc()
	}
	return c.Key
}
