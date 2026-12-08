// Package comicvine matches comic series to Comic Vine volumes
// (https://comicvine.gamespot.com): the series' first year, publisher,
// description and cover. It needs a free API key. Comic Vine asks for a
// unique User-Agent and limits each key to 200 requests an hour per
// resource, so requests are spaced 2 seconds apart.
package comicvine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrBadKey means Comic Vine rejected the API key; every other request
// would fail the same way.
var ErrBadKey = errors.New("Comic Vine rejected the API key (check CINEVAULT_COMICVINE_KEY)")

// Client talks to Comic Vine.
type Client struct {
	BaseURL string // default https://comicvine.gamespot.com/api
	APIKey  string
	// KeyFunc, when set, gives the key at each request (Settings → Metadata).
	KeyFunc   func() string
	UserAgent string
	HTTP      *http.Client
	Every     time.Duration // default 2 s

	mu   sync.Mutex
	next time.Time
}

// Volume is a comic series.
type Volume struct {
	ID          int
	Name        string
	StartYear   int
	Publisher   string
	Deck        string // a one-line summary
	Description string // plain text
	ImageURL    string
	IssueCount  int
}

// SearchVolumes looks a series up by name.
func (c *Client) SearchVolumes(ctx context.Context, name string) ([]Volume, error) {
	q := url.Values{
		"resources":  {"volume"},
		"query":      {name},
		"limit":      {"20"},
		"field_list": {"id,name,start_year,publisher,deck,description,image,count_of_issues"},
	}
	var out struct {
		Results []struct {
			ID        int    `json:"id"`
			Name      string `json:"name"`
			StartYear string `json:"start_year"`
			Publisher *struct {
				Name string `json:"name"`
			} `json:"publisher"`
			Deck        string `json:"deck"`
			Description string `json:"description"`
			Image       *struct {
				MediumURL   string `json:"medium_url"`
				OriginalURL string `json:"original_url"`
			} `json:"image"`
			CountOfIssues int `json:"count_of_issues"`
		} `json:"results"`
	}
	if err := c.get(ctx, "/search/", q, &out); err != nil {
		return nil, err
	}
	vols := make([]Volume, 0, len(out.Results))
	for _, r := range out.Results {
		v := Volume{ID: r.ID, Name: r.Name, Deck: strings.TrimSpace(r.Deck), Description: PlainText(r.Description), IssueCount: r.CountOfIssues}
		v.StartYear, _ = strconv.Atoi(strings.TrimSpace(r.StartYear))
		if r.Publisher != nil {
			v.Publisher = r.Publisher.Name
		}
		if r.Image != nil {
			v.ImageURL = r.Image.MediumURL
			if v.ImageURL == "" {
				v.ImageURL = r.Image.OriginalURL
			}
		}
		vols = append(vols, v)
	}
	return vols, nil
}

var (
	reTags   = regexp.MustCompile(`(?s)<[^>]*>`)
	reBlocks = regexp.MustCompile(`(?i)</(p|h[1-6]|li|div)>|<br\s*/?>`)
	reBlank  = regexp.MustCompile(`\n{3,}`)
)

// PlainText turns Comic Vine's HTML description into plain text: the first
// part, before any heading such as "Collected Editions" or an issue list,
// at most 1,500 characters.
func PlainText(s string) string {
	if i := strings.Index(strings.ToLower(s), "<h"); i > 0 {
		s = s[:i]
	}
	s = reBlocks.ReplaceAllString(s, "\n\n")
	s = html.UnescapeString(reTags.ReplaceAllString(s, ""))
	s = reBlank.ReplaceAllString(strings.TrimSpace(s), "\n\n")
	if r := []rune(s); len(r) > 1500 {
		s = strings.TrimSpace(string(r[:1500])) + "…"
	}
	return s
}

func (c *Client) wait(ctx context.Context) error {
	every := c.Every
	if every == 0 {
		every = 2 * time.Second
	}
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(every)
	c.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	if err := c.wait(ctx); err != nil {
		return err
	}
	base := c.BaseURL
	if base == "" {
		base = "https://comicvine.gamespot.com/api"
	}
	key := c.APIKey
	if c.KeyFunc != nil {
		key = c.KeyFunc()
	}
	q.Set("api_key", key)
	q.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		// The URL holds the key; say only which service failed.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("Comic Vine: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrBadKey
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("Comic Vine: %w", err)
	}
	var status struct {
		StatusCode int    `json:"status_code"`
		Error      string `json:"error"`
	}
	if json.Unmarshal(body, &status) == nil && status.StatusCode != 0 && status.StatusCode != 1 {
		switch status.StatusCode {
		case 100:
			return ErrBadKey
		case 101:
			return errNotFound
		case 107:
			return errors.New("Comic Vine's hourly limit is used up; try again in an hour")
		}
		return fmt.Errorf("Comic Vine: %s", status.Error)
	}
	if resp.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Comic Vine answered %d", resp.StatusCode)
	}
	return json.Unmarshal(body, out)
}

type rawVolume struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	StartYear string `json:"start_year"`
	Publisher *struct {
		Name string `json:"name"`
	} `json:"publisher"`
	Deck        string `json:"deck"`
	Description string `json:"description"`
	Image       *struct {
		MediumURL   string `json:"medium_url"`
		OriginalURL string `json:"original_url"`
	} `json:"image"`
	CountOfIssues int `json:"count_of_issues"`
}

func (r rawVolume) volume() Volume {
	v := Volume{ID: r.ID, Name: r.Name, Deck: strings.TrimSpace(r.Deck), Description: PlainText(r.Description), IssueCount: r.CountOfIssues}
	v.StartYear, _ = strconv.Atoi(strings.TrimSpace(r.StartYear))
	if r.Publisher != nil {
		v.Publisher = r.Publisher.Name
	}
	if r.Image != nil {
		v.ImageURL = r.Image.MediumURL
		if v.ImageURL == "" {
			v.ImageURL = r.Image.OriginalURL
		}
	}
	return v
}

// Volume returns a series by its Comic Vine ID (4050-…); false when
// there's none.
func (c *Client) Volume(ctx context.Context, id int) (Volume, bool, error) {
	var out struct {
		Results rawVolume `json:"results"`
	}
	err := c.get(ctx, "/volume/4050-"+strconv.Itoa(id)+"/", url.Values{
		"field_list": {"id,name,start_year,publisher,deck,description,image,count_of_issues"}}, &out)
	if errors.Is(err, errNotFound) {
		return Volume{}, false, nil
	}
	if err != nil {
		return Volume{}, false, err
	}
	return out.Results.volume(), out.Results.ID > 0, nil
}

// VolumeOfIssue returns the series ID of an issue (4000-…, the ID
// ComicTagger writes); 0 when there's none.
func (c *Client) VolumeOfIssue(ctx context.Context, issueID int) (int, error) {
	var out struct {
		Results struct {
			Volume *struct {
				ID int `json:"id"`
			} `json:"volume"`
		} `json:"results"`
	}
	err := c.get(ctx, "/issue/4000-"+strconv.Itoa(issueID)+"/", url.Values{"field_list": {"volume"}}, &out)
	if errors.Is(err, errNotFound) {
		return 0, nil
	}
	if err != nil || out.Results.Volume == nil {
		return 0, err
	}
	return out.Results.Volume.ID, nil
}

var errNotFound = errors.New("Comic Vine has nothing with that ID")

// IssueDate is one issue of a volume with its dates: StoreDate the day it
// went on sale, CoverDate the month printed on it ("1988-03-01"); either
// may be "".
type IssueDate struct {
	Number    string
	StoreDate string
	CoverDate string
}

// VolumeIssues lists a series' issues with their dates, 100 per request.
func (c *Client) VolumeIssues(ctx context.Context, volumeID int) ([]IssueDate, error) {
	var out []IssueDate
	for offset := 0; ; offset += 100 {
		var page struct {
			Total   int `json:"number_of_total_results"`
			Results []struct {
				IssueNumber string `json:"issue_number"`
				StoreDate   string `json:"store_date"`
				CoverDate   string `json:"cover_date"`
			} `json:"results"`
		}
		err := c.get(ctx, "/issues/", url.Values{
			"filter":     {"volume:" + strconv.Itoa(volumeID)},
			"field_list": {"issue_number,store_date,cover_date"},
			"limit":      {"100"},
			"offset":     {strconv.Itoa(offset)},
		}, &page)
		if errors.Is(err, errNotFound) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		for _, r := range page.Results {
			out = append(out, IssueDate{Number: strings.TrimSpace(r.IssueNumber), StoreDate: strings.TrimSpace(r.StoreDate), CoverDate: strings.TrimSpace(r.CoverDate)})
		}
		if len(page.Results) < 100 || offset+100 >= page.Total || offset >= 2000 {
			return out, nil
		}
	}
}
