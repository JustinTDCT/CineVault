// Package updates asks GitHub whether the branch this server was built from
// has moved on. It compares the build's commit with the branch's tip
// (GitHub's compare API, no key needed for a public repository), at most
// once per MinGap unless forced, and sends the last answer's ETag so an
// unchanged answer doesn't count against GitHub's limit (60 an hour for
// callers without a key). Nothing is sent but the two commit names.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Change is one commit the server doesn't have yet.
type Change struct {
	SHA   string    `json:"sha"`
	Title string    `json:"title"`
	When  time.Time `json:"when,omitzero"`
}

// Status is what the server knows about updates.
type Status struct {
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
	Branch  string `json:"branch"`
	Repo    string `json:"repo"`
	// Checking is false when the owner turned checking off.
	Checking  bool      `json:"checking"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
	// Available is true when the branch has commits this build hasn't.
	Available bool `json:"available"`
	Behind    int  `json:"behind"`
	// Changes are the newest first, at most 50.
	Changes []Change `json:"changes,omitempty"`
	// Unknown is set when the build doesn't say which commit it is (built
	// without make, or a commit GitHub doesn't know).
	Unknown string `json:"unknown,omitempty"`
	// Dirty is set when the build had uncommitted changes ("-dirty").
	Dirty bool   `json:"dirty,omitempty"`
	Error string `json:"error,omitempty"`
}

// Checker keeps the last answer.
type Checker struct {
	Repo    string // owner/name
	Branch  string
	Version string
	Commit  string
	// BaseURL is GitHub's API; tests point it elsewhere.
	BaseURL   string
	Client    *http.Client
	UserAgent string
	// MinGap is how long an answer is kept before GitHub is asked again.
	MinGap time.Duration
	// Enabled says whether checking is on (a setting).
	Enabled func() bool
	Now     func() time.Time

	mu    sync.Mutex
	last  Status
	etag  string
	asked time.Time
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Checker) base() Status {
	return Status{Version: c.Version, Commit: c.Commit, Branch: c.Branch, Repo: c.Repo, Checking: c.Enabled == nil || c.Enabled(),
		Dirty: strings.HasSuffix(c.Commit, "-dirty")}
}

// Status returns the last answer, asking GitHub first when it's older than
// MinGap (or always, when force is set). Checking off asks nothing.
func (c *Checker) Status(ctx context.Context, force bool) Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.base()
	if !b.Checking {
		return b
	}
	if sha := strings.TrimSuffix(c.Commit, "-dirty"); sha == "" || len(sha) < 7 {
		b.Unknown = "This build doesn't say which commit it came from (it wasn't built with make), so it can't be compared."
		return b
	}
	gap := c.MinGap
	if gap <= 0 {
		gap = 10 * time.Minute
	}
	if !force && !c.asked.IsZero() && c.now().Sub(c.asked) < gap {
		return c.withBase(b)
	}
	c.asked = c.now()
	got, err := c.ask(ctx)
	switch {
	case errors.Is(err, errNotModified):
		c.last.CheckedAt = c.asked
		c.last.Error = ""
	case errors.Is(err, errUnknownCommit):
		c.last = Status{CheckedAt: c.asked, Unknown: "GitHub doesn't know this build's commit (" + short(c.Commit) + "): it may be a local change that was never pushed."}
	case err != nil:
		c.last.CheckedAt = c.asked
		c.last.Error = err.Error()
	default:
		got.CheckedAt = c.asked
		c.last = got
	}
	return c.withBase(b)
}

func (c *Checker) withBase(b Status) Status {
	b.CheckedAt, b.Available, b.Behind, b.Changes, b.Unknown, b.Error =
		c.last.CheckedAt, c.last.Available, c.last.Behind, c.last.Changes, c.last.Unknown, c.last.Error
	if b.Unknown == "" && c.last.Unknown != "" {
		b.Unknown = c.last.Unknown
	}
	return b
}

var (
	errNotModified   = errors.New("not modified")
	errUnknownCommit = errors.New("unknown commit")
)

type compareAnswer struct {
	Status   string `json:"status"`
	BehindBy int    `json:"behind_by"`
	AheadBy  int    `json:"ahead_by"`
	Commits  []struct {
		SHA    string `json:"sha"`
		Commit struct {
			Message   string `json:"message"`
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	} `json:"commits"`
}

// ask compares the build's commit (base) with the branch (head): ahead_by
// is how many commits the branch has that the build doesn't.
func (c *Checker) ask(ctx context.Context) (Status, error) {
	base := c.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	url := fmt.Sprintf("%s/repos/%s/compare/%s...%s", strings.TrimRight(base, "/"), c.Repo, strings.TrimSuffix(c.Commit, "-dirty"), c.Branch)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Status{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if c.etag != "" {
		req.Header.Set("If-None-Match", c.etag)
	}
	client := c.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return Status{}, errors.New("couldn't reach GitHub")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotModified:
		return Status{}, errNotModified
	case http.StatusNotFound:
		return Status{}, errUnknownCommit
	case http.StatusForbidden, http.StatusTooManyRequests:
		return Status{}, errors.New("GitHub asked us to wait (too many checks from this address); trying again later")
	default:
		return Status{}, fmt.Errorf("GitHub answered %d", res.StatusCode)
	}
	var a compareAnswer
	if err := json.NewDecoder(res.Body).Decode(&a); err != nil {
		return Status{}, errors.New("couldn't read GitHub's answer")
	}
	c.etag = res.Header.Get("ETag")
	s := Status{Behind: a.AheadBy, Available: a.AheadBy > 0}
	// GitHub lists the commits oldest first; show the newest first.
	for i := len(a.Commits) - 1; i >= 0 && len(s.Changes) < 50; i-- {
		k := a.Commits[i]
		title, _, _ := strings.Cut(k.Commit.Message, "\n")
		s.Changes = append(s.Changes, Change{SHA: short(k.SHA), Title: strings.TrimSpace(title), When: k.Commit.Committer.Date})
	}
	return s, nil
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
