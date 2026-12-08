// Package musicbrainz matches music videos to MusicBrainz recordings
// (https://musicbrainz.org). Its core data is CC0. MusicBrainz asks for at
// most one request a second and a User-Agent naming the application.
package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Client searches MusicBrainz. One Client is shared, so its limiter keeps
// every caller to one request a second.
type Client struct {
	BaseURL   string // default https://musicbrainz.org/ws/2
	UserAgent string
	HTTP      *http.Client
	Every     time.Duration // default 1.1 s
	// CoverArtBase is the Cover Art Archive's address; default
	// https://coverartarchive.org (tests point it at a fake).
	CoverArtBase string
	// Backoff is the first wait after a 503, MusicBrainz's "slow down"; it
	// doubles on each retry. Default 2 s.
	Backoff time.Duration

	mu   sync.Mutex
	next time.Time
}

// Recording is a search result.
type Recording struct {
	ID               string
	Title            string
	Artist           string // as credited, with join phrases
	Score            int    // MusicBrainz's search score, 0 to 100
	FirstReleaseDate string
	Releases         []Release
}

// Release is a release a recording is on.
type Release struct {
	Title          string
	Status         string // Official, Promotion, Bootleg…
	Date           string
	PrimaryType    string // Album, Single, EP…
	SecondaryTypes []string
	GroupDate      string // the release group's first release date
	Artist         string // the release's artist credit ("Various Artists"); empty when not given
}

// SearchRecordings looks a song up by title and artist.
func (c *Client) SearchRecordings(ctx context.Context, artist, title string) ([]Recording, error) {
	q := fmt.Sprintf(`recording:"%s"`, escape(title))
	if artist != "" {
		q += fmt.Sprintf(` AND artist:"%s"`, escape(artist))
	}
	var out struct {
		Recordings []struct {
			ID               string `json:"id"`
			Title            string `json:"title"`
			Score            int    `json:"score"`
			FirstReleaseDate string `json:"first-release-date"`
			ArtistCredit     []struct {
				Name       string `json:"name"`
				JoinPhrase string `json:"joinphrase"`
			} `json:"artist-credit"`
			Releases []struct {
				Title        string `json:"title"`
				Status       string `json:"status"`
				Date         string `json:"date"`
				ArtistCredit []struct {
					Name       string `json:"name"`
					JoinPhrase string `json:"joinphrase"`
				} `json:"artist-credit"`
				ReleaseGroup struct {
					PrimaryType      string   `json:"primary-type"`
					SecondaryTypes   []string `json:"secondary-types"`
					FirstReleaseDate string   `json:"first-release-date"`
				} `json:"release-group"`
			} `json:"releases"`
		} `json:"recordings"`
	}
	// Every compilation's copy of a song can be its own recording, all
	// scoring 100, so ask for as many as MusicBrainz gives: the album
	// recording has to be among them.
	if err := c.get(ctx, "/recording", url.Values{"query": {q}, "limit": {"100"}}, &out); err != nil {
		return nil, err
	}
	recs := make([]Recording, 0, len(out.Recordings))
	for _, r := range out.Recordings {
		rec := Recording{ID: r.ID, Title: r.Title, Score: r.Score, FirstReleaseDate: r.FirstReleaseDate}
		var b strings.Builder
		for _, a := range r.ArtistCredit {
			b.WriteString(a.Name + a.JoinPhrase)
		}
		rec.Artist = strings.TrimSpace(b.String())
		for _, rel := range r.Releases {
			var ra strings.Builder
			for _, a := range rel.ArtistCredit {
				ra.WriteString(a.Name + a.JoinPhrase)
			}
			rec.Releases = append(rec.Releases, Release{Title: rel.Title, Status: rel.Status, Date: rel.Date,
				PrimaryType: rel.ReleaseGroup.PrimaryType, SecondaryTypes: rel.ReleaseGroup.SecondaryTypes,
				GroupDate: rel.ReleaseGroup.FirstReleaseDate, Artist: strings.TrimSpace(ra.String())})
		}
		recs = append(recs, rec)
	}
	return recs, nil
}

// Album picks the release to name for a recording, by AlbumRank then
// AlbumDate: the artist's own official album or EP first, then their single,
// then their compilations; anything by other artists ("Various Artists") or
// unofficial last. The same rule as the CineVault Cache's.
func (r Recording) Album() (Release, bool) {
	if len(r.Releases) == 0 {
		return Release{}, false
	}
	rels := append([]Release(nil), r.Releases...)
	sort.SliceStable(rels, func(i, j int) bool {
		if a, b := AlbumRank(rels[i], r.Artist, r.Title), AlbumRank(rels[j], r.Artist, r.Title); a != b {
			return a < b
		}
		return AlbumDate(rels[i]) < AlbumDate(rels[j])
	})
	return rels[0], true
}

// AlbumRank orders releases for naming a song's album; lower is better. An
// album or EP named after the song itself counts as a single: MusicBrainz
// often types a one-song release as an EP (3 Doors Down's "It's Not My
// Time" EP, January 2008, months before the album).
func AlbumRank(rel Release, artist, song string) int {
	n := 0
	if rel.Artist != "" && !SameArtist(rel.Artist, artist) {
		n += 20
	}
	if rel.Status != "Official" {
		n += 10
	}
	switch rel.PrimaryType {
	case "Album", "EP":
		switch {
		case len(rel.SecondaryTypes) > 0: // compilation, live, soundtrack…
			n += 2
		case song != "" && sameTitle(rel.Title, song):
			n++
		}
	case "Single":
		n++
	default:
		n += 3
	}
	return n
}

// AlbumDate is a release's date for sorting. A date given only as a year
// or month sorts after the exact dates within it ("1994" after
// "1994-01-25"), and a missing date sorts last.
func AlbumDate(rel Release) string {
	d := rel.GroupDate
	if d == "" {
		d = rel.Date
	}
	switch len(d) {
	case 4:
		return d + "-99-99"
	case 7:
		return d + "-99"
	case 10:
		return d
	}
	return "9999"
}

// sameTitle compares titles ignoring case, punctuation and typographic
// apostrophes ("It’s Not My Time" and "It's not my time").
func sameTitle(a, b string) bool {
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

// SameArtist reports whether two artist credits name the same act, allowing
// for joint credits ("Queen" and "Queen & David Bowie").
func SameArtist(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return false
	}
	return strings.Contains(a, b) || strings.Contains(b, a)
}

// escape quotes a value for MusicBrainz's Lucene search syntax.
func escape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

func (c *Client) wait(ctx context.Context) error {
	every := c.Every
	if every == 0 {
		every = 1100 * time.Millisecond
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

// retries is how many times a 503 is retried (about a minute in all) before the title is marked
// "error" (the next scan or Match tries it again).
const retries = 5

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	base := c.BaseURL
	if base == "" {
		base = "https://musicbrainz.org/ws/2"
	}
	q.Set("fmt", "json")
	u := strings.TrimRight(base, "/") + path + "?" + q.Encode()
	backoff := c.Backoff
	if backoff == 0 {
		backoff = 2 * time.Second
	}
	for attempt := 0; ; attempt++ {
		if err := c.wait(ctx); err != nil {
			return err
		}
		wait, err := c.try(ctx, u, out)
		if wait == 0 || attempt == retries {
			return err
		}
		if wait < 0 {
			wait = min(backoff<<attempt, 30*time.Second) // 2, 4, 8, 16, 30 s: about a minute in all
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// try makes one request. A 503 returns how long to wait before retrying:
// MusicBrainz's Retry-After (at most 30 s), or -1 for the caller's backoff.
func (c *Client) try(ctx context.Context, u string, out any) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, fmt.Errorf("MusicBrainz: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusServiceUnavailable {
		return retryAfter(resp.Header.Get("Retry-After")), fmt.Errorf("MusicBrainz answered 503 (rate limited)")
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest {
		return 0, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("MusicBrainz answered %d", resp.StatusCode)
	}
	return 0, json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// retryAfter reads a Retry-After header in seconds; -1 when absent or odd.
func retryAfter(h string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(h))
	if err != nil || n <= 0 {
		return -1
	}
	if n > 30 {
		n = 30
	}
	return time.Duration(n) * time.Second
}

// ReleaseGroup is an album (or EP, single...) as a search result: every
// release of it (original, deluxe, remaster) belongs to the group.
type ReleaseGroup struct {
	ID               string
	Title            string
	Artist           string // as credited, with join phrases
	Score            int
	PrimaryType      string // Album, EP, Single…
	SecondaryTypes   []string
	FirstReleaseDate string
	// ArtistID is the first credited artist's MusicBrainz ID.
	ArtistID string
}

// Type is the release group's type in lower case, with its secondary
// types: "album", "ep", "album · live", "album · compilation"; "" unknown.
func (g ReleaseGroup) Type() string {
	parts := []string{}
	if g.PrimaryType != "" {
		parts = append(parts, strings.ToLower(g.PrimaryType))
	}
	for _, t := range g.SecondaryTypes {
		parts = append(parts, strings.ToLower(t))
	}
	return strings.Join(parts, " · ")
}

// SearchReleaseGroups looks an album up by title and artist.
func (c *Client) SearchReleaseGroups(ctx context.Context, artist, album string) ([]ReleaseGroup, error) {
	q := fmt.Sprintf(`releasegroup:"%s"`, escape(album))
	if artist != "" {
		q += fmt.Sprintf(` AND artist:"%s"`, escape(artist))
	}
	var out struct {
		ReleaseGroups []struct {
			ID               string   `json:"id"`
			Title            string   `json:"title"`
			Score            int      `json:"score"`
			PrimaryType      string   `json:"primary-type"`
			SecondaryTypes   []string `json:"secondary-types"`
			FirstReleaseDate string   `json:"first-release-date"`
			ArtistCredit     []struct {
				Name       string `json:"name"`
				JoinPhrase string `json:"joinphrase"`
				Artist     struct {
					ID string `json:"id"`
				} `json:"artist"`
			} `json:"artist-credit"`
		} `json:"release-groups"`
	}
	if err := c.get(ctx, "/release-group", url.Values{"query": {q}, "limit": {"25"}}, &out); err != nil {
		return nil, err
	}
	groups := make([]ReleaseGroup, 0, len(out.ReleaseGroups))
	for _, g := range out.ReleaseGroups {
		var b strings.Builder
		for _, a := range g.ArtistCredit {
			b.WriteString(a.Name + a.JoinPhrase)
		}
		rg := ReleaseGroup{ID: g.ID, Title: g.Title, Artist: strings.TrimSpace(b.String()), Score: g.Score,
			PrimaryType: g.PrimaryType, SecondaryTypes: g.SecondaryTypes, FirstReleaseDate: g.FirstReleaseDate}
		if len(g.ArtistCredit) > 0 {
			rg.ArtistID = g.ArtistCredit[0].Artist.ID
		}
		groups = append(groups, rg)
	}
	return groups, nil
}

// ReleaseGroupGenres returns an album's genres as MusicBrainz users voted
// them, most votes first, at most max.
func (c *Client) ReleaseGroupGenres(ctx context.Context, id string, max int) ([]string, error) {
	var out struct {
		Genres []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"genres"`
	}
	if err := c.get(ctx, "/release-group/"+url.PathEscape(id), url.Values{"inc": {"genres"}}, &out); err != nil {
		return nil, err
	}
	sort.SliceStable(out.Genres, func(i, j int) bool { return out.Genres[i].Count > out.Genres[j].Count })
	var genres []string
	for _, g := range out.Genres {
		if len(genres) == max {
			break
		}
		genres = append(genres, titleCase(g.Name))
	}
	return genres, nil
}

// mbGenres are a MusicBrainz entity's voted genres.
type mbGenres []struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (gs mbGenres) top(max int) []string {
	sort.SliceStable(gs, func(i, j int) bool { return gs[i].Count > gs[j].Count })
	var out []string
	for _, g := range gs {
		if len(out) == max {
			break
		}
		out = append(out, titleCase(g.Name))
	}
	return out
}

// RecordingInfo is what a recording lookup gives for filling in a music
// video: its own genres, its first credited artist, and the release group
// of its earliest official album (else of its earliest release).
type RecordingInfo struct {
	Genres         []string
	ArtistID       string
	ReleaseGroupID string
}

// Recording looks a recording up for its genres, artist and album.
func (c *Client) Recording(ctx context.Context, id string, max int) (RecordingInfo, error) {
	var out struct {
		Genres       mbGenres `json:"genres"`
		ArtistCredit []struct {
			Artist struct {
				ID string `json:"id"`
			} `json:"artist"`
		} `json:"artist-credit"`
		Releases []struct {
			Status       string `json:"status"`
			Date         string `json:"date"`
			ReleaseGroup struct {
				ID          string `json:"id"`
				PrimaryType string `json:"primary-type"`
			} `json:"release-group"`
		} `json:"releases"`
	}
	if err := c.get(ctx, "/recording/"+url.PathEscape(id), url.Values{"inc": {"genres artists releases release-groups"}}, &out); err != nil {
		return RecordingInfo{}, err
	}
	info := RecordingInfo{Genres: out.Genres.top(max)}
	if len(out.ArtistCredit) > 0 {
		info.ArtistID = out.ArtistCredit[0].Artist.ID
	}
	best, bestKey := "", ""
	for _, r := range out.Releases {
		if r.ReleaseGroup.ID == "" {
			continue
		}
		// Official albums first, then the earliest date.
		key := "1"
		if r.Status == "Official" && r.ReleaseGroup.PrimaryType == "Album" {
			key = "0"
		}
		d := r.Date
		if d == "" {
			d = "9999"
		}
		key += d
		if best == "" || key < bestKey {
			best, bestKey = r.ReleaseGroup.ID, key
		}
	}
	info.ReleaseGroupID = best
	return info, nil
}

// ArtistGenres returns an artist's genres, most votes first, at most max.
func (c *Client) ArtistGenres(ctx context.Context, id string, max int) ([]string, error) {
	var out struct {
		Genres mbGenres `json:"genres"`
	}
	if err := c.get(ctx, "/artist/"+url.PathEscape(id), url.Values{"inc": {"genres"}}, &out); err != nil {
		return nil, err
	}
	return out.Genres.top(max), nil
}

// ReleaseGroupDate returns an album's first release date as MusicBrainz has
// it ("1997-05-21", "1997-05" or "1997"; "" when unknown).
func (c *Client) ReleaseGroupDate(ctx context.Context, id string) (string, error) {
	var out struct {
		FirstReleaseDate string `json:"first-release-date"`
	}
	if err := c.get(ctx, "/release-group/"+url.PathEscape(id), url.Values{}, &out); err != nil {
		return "", err
	}
	return out.FirstReleaseDate, nil
}

// CoverImage is one image the Cover Art Archive has for an album: the full
// image, a smaller one for lists, and whether it's the front cover.
type CoverImage struct {
	URL      string
	ThumbURL string
	Front    bool
	Types    []string // Front, Back, Booklet, Medium…
}

// ReleaseGroupImages lists what the Cover Art Archive (coverartarchive.org,
// run with MusicBrainz) has for an album's release group: the images of
// the release it picks for the group. None is not an error.
func (c *Client) ReleaseGroupImages(ctx context.Context, releaseGroupID string) ([]CoverImage, error) {
	base := c.CoverArtBase
	if base == "" {
		base = "https://coverartarchive.org"
	}
	u := strings.TrimRight(base, "/") + "/release-group/" + url.PathEscape(releaseGroupID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Cover Art Archive: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return []CoverImage{}, nil
	default:
		return nil, fmt.Errorf("Cover Art Archive answered %d", resp.StatusCode)
	}
	var out struct {
		Images []struct {
			Image      string            `json:"image"`
			Front      bool              `json:"front"`
			Types      []string          `json:"types"`
			Thumbnails map[string]string `json:"thumbnails"`
		} `json:"images"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("Cover Art Archive: %w", err)
	}
	imgs := []CoverImage{}
	for _, im := range out.Images {
		if im.Image == "" {
			continue
		}
		ci := CoverImage{URL: httpsURL(im.Image), Front: im.Front, Types: im.Types}
		for _, k := range []string{"500", "large", "250", "small"} {
			if t := im.Thumbnails[k]; t != "" {
				ci.ThumbURL = httpsURL(t)
				break
			}
		}
		if ci.ThumbURL == "" {
			ci.ThumbURL = ci.URL
		}
		imgs = append(imgs, ci)
	}
	return imgs, nil
}

// httpsURL upgrades the archive's http:// links, which browsers block on an
// https page.
func httpsURL(u string) string {
	if strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

// CoverArtURL returns the front cover of an album from the Cover Art Archive,
// 500 px, or "" when it has none. The URL redirects to the image on
// archive.org.
func (c *Client) CoverArtURL(ctx context.Context, releaseGroupID string) (string, error) {
	imgs, err := c.ReleaseGroupImages(ctx, releaseGroupID)
	if err != nil {
		return "", err
	}
	for _, im := range imgs {
		if im.Front {
			return "https://coverartarchive.org/release-group/" + releaseGroupID + "/front-500", nil
		}
	}
	return "", nil
}

// titleCase capitalises each word of a MusicBrainz genre ("hard rock" →
// "Hard Rock"), leaving words with capitals as they are ("UK garage").
func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if w == strings.ToLower(w) {
			r := []rune(w)
			r[0] = unicode.ToUpper(r[0])
			words[i] = string(r)
		}
	}
	return strings.Join(words, " ")
}

// ErrNotFound means MusicBrainz has nothing with that ID.
var ErrNotFound = errors.New("MusicBrainz has nothing with that ID")

type rawGroup struct {
	ID               string   `json:"id"`
	Title            string   `json:"title"`
	PrimaryType      string   `json:"primary-type"`
	SecondaryTypes   []string `json:"secondary-types"`
	FirstReleaseDate string   `json:"first-release-date"`
	ArtistCredit     []struct {
		Name       string `json:"name"`
		JoinPhrase string `json:"joinphrase"`
		Artist     struct {
			ID string `json:"id"`
		} `json:"artist"`
	} `json:"artist-credit"`
}

func (g rawGroup) group() ReleaseGroup {
	var b strings.Builder
	for _, a := range g.ArtistCredit {
		b.WriteString(a.Name + a.JoinPhrase)
	}
	out := ReleaseGroup{ID: g.ID, Title: g.Title, Artist: strings.TrimSpace(b.String()), Score: 100,
		PrimaryType: g.PrimaryType, SecondaryTypes: g.SecondaryTypes, FirstReleaseDate: g.FirstReleaseDate}
	if len(g.ArtistCredit) > 0 {
		out.ArtistID = g.ArtistCredit[0].Artist.ID
	}
	return out
}

// Artist is an artist as MusicBrainz knows them.
type Artist struct {
	ID       string
	Name     string
	Score    int
	Wikidata string // Q-number, from the artist's links; "" none
}

// SearchArtist finds artists by name, best first.
func (c *Client) SearchArtist(ctx context.Context, name string) ([]Artist, error) {
	var out struct {
		Artists []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Score int    `json:"score"`
		} `json:"artists"`
	}
	if err := c.get(ctx, "/artist", url.Values{"query": {fmt.Sprintf(`artist:"%s"`, escape(name))}, "limit": {"5"}}, &out); err != nil {
		return nil, err
	}
	as := make([]Artist, 0, len(out.Artists))
	for _, a := range out.Artists {
		as = append(as, Artist{ID: a.ID, Name: a.Name, Score: a.Score})
	}
	return as, nil
}

// ArtistByID returns an artist with their Wikidata link; false when
// MusicBrainz has none with that ID.
func (c *Client) ArtistByID(ctx context.Context, id string) (Artist, bool, error) {
	var a struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Relations []struct {
			Type string `json:"type"`
			URL  struct {
				Resource string `json:"resource"`
			} `json:"url"`
		} `json:"relations"`
	}
	err := c.get(ctx, "/artist/"+url.PathEscape(id), url.Values{"inc": {"url-rels"}}, &a)
	if errors.Is(err, ErrNotFound) {
		return Artist{}, false, nil
	}
	if err != nil {
		return Artist{}, false, err
	}
	out := Artist{ID: a.ID, Name: a.Name, Score: 100}
	for _, r := range a.Relations {
		if r.Type == "wikidata" {
			if i := strings.LastIndex(r.URL.Resource, "/"); i >= 0 {
				out.Wikidata = r.URL.Resource[i+1:]
			}
		}
	}
	return out, a.ID != "", nil
}

// ReleaseGroup returns an album by its release group ID (the
// MUSICBRAINZ_RELEASEGROUPID tag Picard writes); false when there's none.
func (c *Client) ReleaseGroup(ctx context.Context, id string) (ReleaseGroup, bool, error) {
	var g rawGroup
	err := c.get(ctx, "/release-group/"+url.PathEscape(id), url.Values{"inc": {"artist-credits"}}, &g)
	if errors.Is(err, ErrNotFound) {
		return ReleaseGroup{}, false, nil
	}
	if err != nil {
		return ReleaseGroup{}, false, err
	}
	return g.group(), g.ID != "", nil
}

// ReleaseGroupOfRelease returns the album a release belongs to (the
// MUSICBRAINZ_ALBUMID tag is a release); false when there's none.
func (c *Client) ReleaseGroupOfRelease(ctx context.Context, releaseID string) (ReleaseGroup, bool, error) {
	var r struct {
		Group rawGroup `json:"release-group"`
	}
	err := c.get(ctx, "/release/"+url.PathEscape(releaseID), url.Values{"inc": {"release-groups artist-credits"}}, &r)
	if errors.Is(err, ErrNotFound) {
		return ReleaseGroup{}, false, nil
	}
	if err != nil {
		return ReleaseGroup{}, false, err
	}
	return r.Group.group(), r.Group.ID != "", nil
}
