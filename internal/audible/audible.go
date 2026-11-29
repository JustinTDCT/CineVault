// Package audible looks an audiobook up on Audible by its ASIN (Audible's
// product ID), for audiobook files that carry one in their name or tags.
//
// It uses Audible's catalogue API, which Amazon doesn't publish for outside
// use; its Conditions of Use don't allow unauthorised automated access. So
// it is off unless the server's owner turns it on (Settings → General), and
// what comes from it stays on this server and is never sent to the
// CineVault Cache.
package audible

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Name is how the source is credited.
const Name = "Audible"

// Client talks to Audible's catalogue. One Client is shared, so its limiter
// keeps every caller to one request a second.
type Client struct {
	BaseURL   string // default https://api.audible.com
	UserAgent string
	HTTP      *http.Client
	Every     time.Duration // default 1 s

	mu   sync.Mutex
	next time.Time
}

// Series is a series a book belongs to, with its place in it ("8", "1.5").
type Series struct {
	Title    string
	Sequence string
}

// Product is an audiobook on Audible.
type Product struct {
	ASIN       string
	Title      string
	Subtitle   string
	Authors    []string
	Narrators  []string
	Publisher  string
	Released   string // "2019-05-02"
	RuntimeMin int
	Summary    string // plain text
	CoverURL   string
	Series     []Series
	Genres     []string
}

// Year is the year it was released, or 0.
func (p Product) Year() int {
	if len(p.Released) >= 4 {
		y, _ := strconv.Atoi(p.Released[:4])
		return y
	}
	return 0
}

// ValidASIN matches an ASIN: ten letters and digits.
var ValidASIN = regexp.MustCompile(`^[0-9A-Z]{10}$`)

const groups = "contributors,media,product_attrs,product_desc,product_details,product_extended_attrs,series,category_ladders"

// Product returns the audiobook with this ASIN; false when Audible has none.
func (c *Client) Product(ctx context.Context, asin string) (Product, bool, error) {
	asin = strings.ToUpper(strings.TrimSpace(asin))
	if !ValidASIN.MatchString(asin) {
		return Product{}, false, nil
	}
	var out struct {
		Product rawProduct `json:"product"`
	}
	status, err := c.get(ctx, "/1.0/catalog/products/"+asin, url.Values{"response_groups": {groups}, "image_sizes": {"500,1215"}}, &out)
	if status == http.StatusNotFound {
		return Product{}, false, nil
	}
	if err != nil {
		return Product{}, false, err
	}
	p := out.Product.product()
	return p, p.Title != "", nil
}

type rawProduct struct {
	ASIN       string                  `json:"asin"`
	Title      string                  `json:"title"`
	Subtitle   string                  `json:"subtitle"`
	Authors    []struct{ Name string } `json:"authors"`
	Narrators  []struct{ Name string } `json:"narrators"`
	Publisher  string                  `json:"publisher_name"`
	Released   string                  `json:"release_date"`
	RuntimeMin int                     `json:"runtime_length_min"`
	Summary    string                  `json:"publisher_summary"`
	Images     map[string]string       `json:"product_images"`
	Series     []struct {
		Title    string `json:"title"`
		Sequence string `json:"sequence"`
	} `json:"series"`
	Ladders []struct {
		Root   string `json:"root"`
		Ladder []struct {
			Name string `json:"name"`
		} `json:"ladder"`
	} `json:"category_ladders"`
}

func (r rawProduct) product() Product {
	p := Product{ASIN: r.ASIN, Title: strings.TrimSpace(r.Title), Subtitle: r.Subtitle, Publisher: r.Publisher,
		Released: r.Released, RuntimeMin: r.RuntimeMin, Summary: plainText(r.Summary)}
	for _, a := range r.Authors {
		if n := strings.TrimSpace(a.Name); n != "" {
			p.Authors = append(p.Authors, n)
		}
	}
	for _, a := range r.Narrators {
		if n := strings.TrimSpace(a.Name); n != "" {
			p.Narrators = append(p.Narrators, n)
		}
	}
	for _, size := range []string{"1215", "500"} {
		if u := r.Images[size]; u != "" {
			p.CoverURL = u
			break
		}
	}
	for _, s := range r.Series {
		if t := strings.TrimSpace(s.Title); t != "" {
			p.Series = append(p.Series, Series{Title: t, Sequence: strings.TrimSpace(s.Sequence)})
		}
	}
	seen := map[string]bool{}
	for _, l := range r.Ladders {
		if l.Root != "" && l.Root != "Genres" {
			continue
		}
		// The most specific step of each ladder: "Science Fiction & Fantasy
		// / Science Fiction / Post-Apocalyptic" gives "Post-Apocalyptic".
		if n := len(l.Ladder); n > 0 {
			g := strings.TrimSpace(l.Ladder[n-1].Name)
			if g != "" && !seen[g] {
				seen[g] = true
				p.Genres = append(p.Genres, g)
			}
		}
	}
	return p
}

var (
	reTags   = regexp.MustCompile(`<[^>]*>`)
	reBreaks = regexp.MustCompile(`(?i)</p>|<br\s*/?>`)
	reBlank  = regexp.MustCompile(`\n{3,}`)
)

// plainText turns Audible's HTML summary into paragraphs of text.
func plainText(s string) string {
	s = reBreaks.ReplaceAllString(s, "\n\n")
	s = reTags.ReplaceAllString(s, "")
	r := strings.NewReplacer("&amp;", "&", "&quot;", `"`, "&#39;", "'", "&apos;", "'", "&lt;", "<", "&gt;", ">", "&nbsp;", " ")
	s = r.Replace(s)
	return strings.TrimSpace(reBlank.ReplaceAllString(s, "\n\n"))
}

const retries = 3

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) (int, error) {
	base := c.BaseURL
	if base == "" {
		base = "https://api.audible.com"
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
			return 0, fmt.Errorf("%s: %w", Name, err)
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
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, fmt.Errorf("%s answered %d", Name, resp.StatusCode)
		}
		return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
	}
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
