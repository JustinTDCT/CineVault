// Package acoustid identifies songs and music videos by their sound: it
// fingerprints a file with Chromaprint's fpcalc and looks the fingerprint
// up on AcoustID, which answers with MusicBrainz recording IDs. The same
// recording is the same content in any file format, so a recording ID
// lets an explicit or clean mark found on one copy apply to every copy
// (README: "Recordings and fingerprints").
//
// AcoustID is free for non-commercial use, at most 3 requests a second.
// Requests carry CineVault's application key and, required from
// 1 January 2027, the server owner's own user key (Settings → Metadata).
package acoustid

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Fingerprint is a file's Chromaprint fingerprint and its length.
type Fingerprint struct {
	Duration    float64 `json:"duration"`
	Fingerprint string  `json:"fingerprint"`
}

// Fpcalc runs Chromaprint's fpcalc.
type Fpcalc struct {
	// Path is fpcalc's path; "" finds it on PATH.
	Path string
}

// Available reports whether fpcalc can be run.
func (f Fpcalc) Available() bool {
	_, err := f.path()
	return err == nil
}

func (f Fpcalc) path() (string, error) {
	if f.Path != "" {
		return f.Path, nil
	}
	return exec.LookPath("fpcalc")
}

// Fingerprint fingerprints a file's first two minutes (fpcalc's default).
func (f Fpcalc) Fingerprint(ctx context.Context, file string) (Fingerprint, error) {
	p, err := f.path()
	if err != nil {
		return Fingerprint{}, errors.New("fpcalc isn't installed (Chromaprint: libchromaprint-tools)")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, p, "-json", file)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errOut.String())
		if msg == "" {
			msg = err.Error()
		}
		return Fingerprint{}, fmt.Errorf("fpcalc: %s", firstLine(msg))
	}
	var fp Fingerprint
	if err := json.Unmarshal(out.Bytes(), &fp); err != nil || fp.Fingerprint == "" || fp.Duration <= 0 {
		return Fingerprint{}, errors.New("fpcalc gave no fingerprint")
	}
	return fp, nil
}

// Client looks fingerprints up on AcoustID.
type Client struct {
	// AppKey is CineVault's application key; UserKey the owner's own.
	AppKey, UserKey func() string
	BaseURL         string // default https://api.acoustid.org/v2
	HTTP            *http.Client
	UserAgent       string

	mu   sync.Mutex
	last time.Time
}

// Ready reports whether the client has the keys a lookup needs: the
// application key, and the user key once AcoustID requires it.
func (c *Client) Ready(now time.Time) bool {
	if c == nil || c.AppKey == nil || c.AppKey() == "" {
		return false
	}
	return !UserKeyRequired(now) || (c.UserKey != nil && c.UserKey() != "")
}

// UserKeyRequired reports whether AcoustID requires a user key on
// lookups, as it does from 1 January 2027.
func UserKeyRequired(now time.Time) bool {
	return !now.Before(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
}

// Recording is one MusicBrainz recording a fingerprint matched.
type Recording struct {
	ID            string
	ReleaseGroups []string
}

// Match is a lookup's best result: its score and its recordings.
type Match struct {
	Score      float64
	Recordings []Recording
}

// ErrKey is a refused application or user key.
var ErrKey = errors.New("AcoustID refused the key")

// minGap keeps lookups under AcoustID's 3 requests a second.
const minGap = 350 * time.Millisecond

// Lookup looks a fingerprint up. ok is false when AcoustID knows no
// recording for it.
func (c *Client) Lookup(ctx context.Context, fp Fingerprint) (m Match, ok bool, err error) {
	if err := c.wait(ctx); err != nil {
		return m, false, err
	}
	form := url.Values{
		"client":      {c.AppKey()},
		"duration":    {strconv.Itoa(int(fp.Duration + 0.5))},
		"fingerprint": {fp.Fingerprint},
		// AcoustID joins meta values with "+", which is a space in a
		// form: send spaces, never a literal "+" (%2B).
		"meta":   {"recordings releasegroups compress"},
		"format": {"json"},
	}
	if c.UserKey != nil && c.UserKey() != "" {
		form.Set("user", c.UserKey())
	}
	base := c.BaseURL
	if base == "" {
		base = "https://api.acoustid.org/v2"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/lookup", strings.NewReader(form.Encode()))
	if err != nil {
		return m, false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return m, false, fmt.Errorf("AcoustID: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var data struct {
		Status string `json:"status"`
		Error  struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Results []struct {
			Score      float64 `json:"score"`
			Recordings []struct {
				ID            string `json:"id"`
				ReleaseGroups []struct {
					ID string `json:"id"`
				} `json:"releasegroups"`
			} `json:"recordings"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return m, false, fmt.Errorf("AcoustID answered %d", resp.StatusCode)
	}
	if data.Status != "ok" {
		msg := data.Error.Message
		if msg == "" {
			msg = fmt.Sprintf("status %d", resp.StatusCode)
		}
		if data.Error.Code == 4 || data.Error.Code == 6 || data.Error.Code == 21 || strings.Contains(strings.ToLower(msg), "key") {
			return m, false, fmt.Errorf("%w: %s", ErrKey, msg)
		}
		return m, false, fmt.Errorf("AcoustID: %s", msg)
	}
	for _, r := range data.Results {
		if len(r.Recordings) == 0 || r.Score <= m.Score {
			continue
		}
		m = Match{Score: r.Score}
		for _, rec := range r.Recordings {
			x := Recording{ID: rec.ID}
			for _, g := range rec.ReleaseGroups {
				x.ReleaseGroups = append(x.ReleaseGroups, g.ID)
			}
			m.Recordings = append(m.Recordings, x)
		}
	}
	return m, len(m.Recordings) > 0, nil
}

func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := minGap - time.Since(c.last); d > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
	c.last = time.Now()
	return nil
}

// MinScore is the lowest score a match is used at.
const MinScore = 0.8

// Pick chooses the recording for a file: the one the title is already
// matched to (a music video's recording), else one on the title's album
// (its release group), else the only one; "" when the match is weak or
// several fit and none is the title's.
func Pick(m Match, titleRecording, releaseGroup string) string {
	if m.Score < MinScore {
		return ""
	}
	if titleRecording != "" {
		for _, r := range m.Recordings {
			if r.ID == titleRecording {
				return r.ID
			}
		}
	}
	if releaseGroup != "" {
		var on []string
		for _, r := range m.Recordings {
			for _, g := range r.ReleaseGroups {
				if g == releaseGroup {
					on = append(on, r.ID)
					break
				}
			}
		}
		if len(on) == 1 {
			return on[0]
		}
	}
	if len(m.Recordings) == 1 {
		return m.Recordings[0].ID
	}
	return ""
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
