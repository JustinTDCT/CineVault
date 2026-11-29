// Package tvdb reads a show's episode orders from TheTVDB (API v4), for
// shows whose files follow TVDB's numbering: DVD order, absolute order and
// others TMDb doesn't have.
//
// TheTVDB's terms ask that it's credited and limit commercial use without a
// licence, so its data stays on this server and is never sent to the
// CineVault Cache. It needs a key (CINEVAULT_TVDB_KEY, from
// thetvdb.com/api-information).
package tvdb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Name is how the source is credited.
const Name = "TheTVDB"

// ErrNotFound means TheTVDB has no such show or order.
var ErrNotFound = errors.New("TheTVDB has no such show or episode order")

// Client talks to TheTVDB. It logs in on first use and again when its token
// expires (a month).
type Client struct {
	BaseURL string // default https://api4.thetvdb.com/v4
	Key     string
	PIN     string // only for user-supported keys
	// KeyFunc and PINFunc, when set, give the key and PIN at each login
	// instead of Key and PIN (Settings → Metadata).
	KeyFunc, PINFunc func() string
	UserAgent        string
	HTTP             *http.Client

	mu       sync.Mutex
	token    string
	tokenAt  time.Time
	tokenFor string // the key and PIN the token was made with
}

// Episode is one episode in an order.
type Episode struct {
	ID       int
	Season   int
	Number   int
	Name     string
	Overview string
	Aired    string // "2005-03-26"
	Runtime  int    // minutes
	Image    string // full URL
}

// SeasonTypes lists the episode orders a show has: "official" (aired),
// "dvd", "absolute", "alternate", "regional".
func (c *Client) SeasonTypes(ctx context.Context, seriesID int) ([]string, error) {
	var out struct {
		Data struct {
			Seasons []struct {
				Type struct {
					Type string `json:"type"`
				} `json:"type"`
			} `json:"seasons"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/series/"+strconv.Itoa(seriesID)+"/extended", url.Values{"short": {"true"}}, &out); err != nil {
		return nil, err
	}
	var types []string
	seen := map[string]bool{}
	for _, s := range out.Data.Seasons {
		t := s.Type.Type
		if t != "" && !seen[t] {
			seen[t] = true
			types = append(types, t)
		}
	}
	return types, nil
}

// Episodes returns a show's episodes in one order, in English where TheTVDB
// has a translation.
func (c *Client) Episodes(ctx context.Context, seriesID int, seasonType string) ([]Episode, error) {
	eps, err := c.episodes(ctx, seriesID, seasonType, "eng")
	if errors.Is(err, ErrNotFound) {
		eps, err = c.episodes(ctx, seriesID, seasonType, "")
	}
	return eps, err
}

func (c *Client) episodes(ctx context.Context, seriesID int, seasonType, lang string) ([]Episode, error) {
	path := "/series/" + strconv.Itoa(seriesID) + "/episodes/" + url.PathEscape(seasonType)
	if lang != "" {
		path += "/" + lang
	}
	var all []Episode
	for page := 0; page < 50; page++ {
		var out struct {
			Data struct {
				Episodes []struct {
					ID           int    `json:"id"`
					SeasonNumber int    `json:"seasonNumber"`
					Number       int    `json:"number"`
					Name         string `json:"name"`
					Overview     string `json:"overview"`
					Aired        string `json:"aired"`
					Runtime      int    `json:"runtime"`
					Image        string `json:"image"`
				} `json:"episodes"`
			} `json:"data"`
			Links struct {
				Next *string `json:"next"`
			} `json:"links"`
		}
		if err := c.get(ctx, path, url.Values{"page": {strconv.Itoa(page)}}, &out); err != nil {
			return nil, err
		}
		for _, e := range out.Data.Episodes {
			img := e.Image
			if img != "" && !strings.HasPrefix(img, "http") {
				img = "https://artworks.thetvdb.com" + img
			}
			all = append(all, Episode{ID: e.ID, Season: e.SeasonNumber, Number: e.Number, Name: strings.TrimSpace(e.Name),
				Overview: strings.TrimSpace(e.Overview), Aired: e.Aired, Runtime: e.Runtime, Image: img})
		}
		if out.Links.Next == nil || *out.Links.Next == "" || len(out.Data.Episodes) == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return "https://api4.thetvdb.com/v4"
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// login gets a token, kept for 25 days (TheTVDB's last a month).
func (c *Client) login(ctx context.Context, fresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key, pin := c.Key, c.PIN
	if c.KeyFunc != nil {
		key = c.KeyFunc()
	}
	if c.PINFunc != nil {
		pin = c.PINFunc()
	}
	if !fresh && c.token != "" && c.tokenFor == key+"\x00"+pin && time.Since(c.tokenAt) < 25*24*time.Hour {
		return c.token, nil
	}
	if key == "" {
		return "", errors.New("no TheTVDB key; set CINEVAULT_TVDB_KEY")
	}
	body, _ := json.Marshal(map[string]string{"apikey": key, "pin": pin})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/login", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: %w", Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return "", errors.New("TheTVDB rejected the key (check CINEVAULT_TVDB_KEY)")
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s login answered %d", Name, resp.StatusCode)
	}
	var out struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.Data.Token == "" {
		return "", fmt.Errorf("%s: no token in the login answer", Name)
	}
	c.token, c.tokenAt, c.tokenFor = out.Data.Token, time.Now(), key+"\x00"+pin
	return c.token, nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.login(ctx, attempt > 0)
		if err != nil {
			return err
		}
		u := c.base() + path
		if len(q) > 0 {
			u += "?" + q.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.UserAgent)
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return fmt.Errorf("%s: %w", Name, err)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			resp.Body.Close()
			continue // the token expired: log in again
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return ErrNotFound
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("%s answered %d", Name, resp.StatusCode)
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
	}
	return fmt.Errorf("%s keeps refusing the token", Name)
}
