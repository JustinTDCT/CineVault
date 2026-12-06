package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/auth"
	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// memAccounts is an in-memory AccountStore.
type memAccounts struct {
	mu       sync.Mutex
	users    []catalog.User
	secrets  map[int64][2]string // password, PIN hashes
	devices  map[string]catalog.Session
	profiles map[string]catalog.Session
	access   map[int64]catalog.UserAccess
	gates    map[int64]gate  // title → library and rating
	versions map[int64]int64 // version → title
	explicit map[int64]bool  // versions marked explicit
}

func newMemAccounts() *memAccounts {
	return &memAccounts{secrets: map[int64][2]string{}, devices: map[string]catalog.Session{}, profiles: map[string]catalog.Session{}}
}

func (m *memAccounts) CountUsers(context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.users), nil
}

func (m *memAccounts) CreateUser(_ context.Context, n catalog.NewUser) (catalog.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if (n.Email != "" && u.Email == n.Email) || (n.Kind == catalog.UserOwner && u.Kind == catalog.UserOwner) {
			return catalog.User{}, catalog.ErrConflict
		}
	}
	u := catalog.User{ID: int64(len(m.users) + 1), Kind: n.Kind, Name: n.Name, Email: n.Email,
		IsAdmin: n.IsAdmin || n.Kind == catalog.UserOwner, HasPIN: n.PINHash != "", ParentID: n.ParentID, ExpiresAt: n.ExpiresAt,
		SwitchNeedsPIN: true}
	m.users = append(m.users, u)
	m.secrets[u.ID] = [2]string{n.PasswordHash, n.PINHash}
	return u, nil
}

func (m *memAccounts) find(id int64) int {
	for i, u := range m.users {
		if u.ID == id {
			return i
		}
	}
	return -1
}

func (m *memAccounts) User(_ context.Context, id int64) (catalog.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.find(id); i >= 0 {
		return m.users[i], nil
	}
	return catalog.User{}, catalog.ErrNotFound
}

func (m *memAccounts) Users(context.Context) ([]catalog.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]catalog.User{}, m.users...), nil
}

func (m *memAccounts) UserForSignIn(_ context.Context, email string) (catalog.User, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Email == email {
			return u, m.secrets[u.ID][0], nil
		}
	}
	return catalog.User{}, "", catalog.ErrNotFound
}

func (m *memAccounts) Secrets(_ context.Context, id int64) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.secrets[id]
	return s[0], s[1], nil
}

func (m *memAccounts) UpdateUser(_ context.Context, id int64, up catalog.UserUpdate) (catalog.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.find(id)
	if up.Name != nil {
		m.users[i].Name = *up.Name
	}
	if up.IsAdmin != nil {
		m.users[i].IsAdmin = *up.IsAdmin
	}
	if up.SwitchNeedsPIN != nil {
		m.users[i].SwitchNeedsPIN = *up.SwitchNeedsPIN
	}
	if up.Disabled != nil {
		m.users[i].Disabled = *up.Disabled
		if *up.Disabled {
			for k, d := range m.devices {
				if d.UserID == id {
					delete(m.devices, k)
				}
			}
		}
	}
	return m.users[i], nil
}

func (m *memAccounts) SetPassword(_ context.Context, id int64, hash string, keep []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.secrets[id]
	s[0] = hash
	m.secrets[id] = s
	for k, d := range m.devices {
		if d.UserID == id && k != string(keep) {
			delete(m.devices, k)
		}
	}
	return nil
}

func (m *memAccounts) SetPIN(_ context.Context, id int64, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.secrets[id]
	s[1] = hash
	m.secrets[id] = s
	m.users[m.find(id)].HasPIN = hash != ""
	return nil
}

func (m *memAccounts) DeleteUser(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.find(id)
	m.users = append(m.users[:i], m.users[i+1:]...)
	return nil
}

func (m *memAccounts) CreateDeviceSession(_ context.Context, sum []byte, uid int64, exp time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.devices[string(sum)] = catalog.Session{UserID: uid, LastSeenAt: time.Now(), ExpiresAt: exp}
	return nil
}

func (m *memAccounts) DeviceSession(_ context.Context, sum []byte) (catalog.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d, ok := m.devices[string(sum)]; ok && time.Now().Before(d.ExpiresAt) {
		return d, nil
	}
	return catalog.Session{}, catalog.ErrNotFound
}

func (m *memAccounts) CreateProfileSession(_ context.Context, sum, dev []byte, uid int64, exp time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.profiles[string(sum)] = catalog.Session{UserID: uid, LastSeenAt: time.Now(), ExpiresAt: exp, DeviceSum: dev}
	return nil
}

func (m *memAccounts) ProfileSession(_ context.Context, sum []byte) (catalog.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.profiles[string(sum)]
	if _, dev := m.devices[string(p.DeviceSum)]; ok && dev && time.Now().Before(p.ExpiresAt) {
		return p, nil
	}
	return catalog.Session{}, catalog.ErrNotFound
}

func (m *memAccounts) TouchSessions(context.Context, []byte, []byte, time.Time, time.Time) error {
	return nil
}

func (m *memAccounts) DeleteProfileSession(_ context.Context, sum []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.profiles, string(sum))
	return nil
}

func (m *memAccounts) DeleteDeviceSession(_ context.Context, sum []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.devices, string(sum))
	return nil
}

// Phase 2: access, kept in the fake as a map; titles and versions come
// from gates set by the test.
func (m *memAccounts) UserAccess(_ context.Context, id int64) (catalog.UserAccess, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.access[id]
	if a.Levels == nil {
		a.Levels = map[int64]string{}
	}
	return a, nil
}

func (m *memAccounts) SetUserAccess(_ context.Context, id int64, a catalog.UserAccess) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.access == nil {
		m.access = map[int64]catalog.UserAccess{}
	}
	m.access[id] = a
	return nil
}

func (m *memAccounts) RatingsInUse(context.Context, string, bool) ([]string, error) {
	return []string{"G", "PG", "PG-13", "R"}, nil
}

func (m *memAccounts) TitleGate(_ context.Context, id int64, _ string, _ bool) (int64, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.gates[id]
	if !ok {
		return 0, "", catalog.ErrNotFound
	}
	return g.lib, g.rating, nil
}

func (m *memAccounts) VersionTitle(_ context.Context, id int64) (int64, bool, error) {
	if t, ok := m.versions[id]; ok {
		return t, m.explicit[id], nil
	}
	return 0, false, catalog.ErrNotFound
}

type gate struct {
	lib    int64
	rating string
}

// client is a browser with its own cookies.
type client struct {
	t   *testing.T
	srv *httptest.Server
	c   *http.Client
}

func newClient(t *testing.T, srv *httptest.Server) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, srv: srv, c: &http.Client{Jar: jar}}
}

func (c *client) do(method, path string, body any) (int, string) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.srv.URL+path, rd)
	req.Header.Set("Origin", c.srv.URL)
	resp, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func accountsServer(t *testing.T) (*httptest.Server, *memAccounts) {
	store := newMemAccounts()
	code := "K7QM-2XRP"
	s := New(Options{
		Libraries: &fakeLibraries{libs: []catalog.Library{{ID: 1, Name: "Movies", MediaType: "movie"}}},
		Accounts:  &Accounts{Store: store, SetupCode: func() string { return code }, SetupDone: func() { code = "" }},
		IsDir:     func(string) bool { return true },
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, store
}

func TestAccountsFlow(t *testing.T) {
	srv, _ := accountsServer(t)
	owner := newClient(t, srv)

	// Nothing works before sign-in, except the state and health.
	if code, body := owner.do("GET", "/api/libraries", nil); code != 401 || !strings.Contains(body, "signin_required") {
		t.Fatalf("libraries before setup: %d %s", code, body)
	}
	if code, body := owner.do("GET", "/api/auth/state", nil); code != 200 || !strings.Contains(body, `"setup_needed": true`) {
		t.Fatalf("state: %d %s", code, body)
	}

	// Setup needs the code from the log, and good details.
	form := map[string]any{"code": "wrong", "name": "Justin", "email": "Justin@Example.com", "password": "a long enough password", "pin": "4821"}
	if code, _ := owner.do("POST", "/api/auth/setup", form); code != 403 {
		t.Fatalf("wrong code: %d", code)
	}
	form["code"] = "k7qm 2xrp"
	form["pin"] = "12"
	if code, body := owner.do("POST", "/api/auth/setup", form); code != 400 || !strings.Contains(body, "PIN") {
		t.Fatalf("short PIN: %d %s", code, body)
	}
	form["pin"] = "4821"
	if code, body := owner.do("POST", "/api/auth/setup", form); code != 201 || !strings.Contains(body, `"kind": "owner"`) {
		t.Fatalf("setup: %d %s", code, body)
	}
	// The owner is signed in and chosen straight away; setup is closed.
	if code, _ := owner.do("GET", "/api/libraries", nil); code != 200 {
		t.Fatalf("owner after setup: %d", code)
	}
	if code, _ := newClient(t, srv).do("POST", "/api/auth/setup", form); code != 409 {
		t.Fatalf("second setup: %d", code)
	}

	// The owner adds a member.
	if code, body := owner.do("POST", "/api/users", map[string]any{"name": "Sam", "email": "sam@example.com",
		"password": "another long password", "pin": "1357"}); code != 201 {
		t.Fatalf("add member: %d %s", code, body)
	}
	if code, _ := owner.do("POST", "/api/users", map[string]any{"name": "Sam 2", "email": "sam@example.com",
		"password": "another long password", "pin": "1357"}); code != 409 {
		t.Fatalf("duplicate email: %d", code)
	}

	// Another device: sign in, then "Who's watching?" with a PIN.
	tv := newClient(t, srv)
	if code, _ := tv.do("POST", "/api/auth/login", map[string]any{"email": "justin@example.com", "password": "nope nope nope"}); code != 401 {
		t.Fatalf("wrong password: %d", code)
	}
	if code, _ := tv.do("POST", "/api/auth/login", map[string]any{"email": "justin@example.com", "password": "a long enough password"}); code != 200 {
		t.Fatalf("sign in: %d", code)
	}
	if code, body := tv.do("GET", "/api/libraries", nil); code != 401 || !strings.Contains(body, "profile_required") {
		t.Fatalf("before choosing: %d %s", code, body)
	}
	code, body := tv.do("GET", "/api/auth/profiles", nil)
	if code != 200 || !strings.Contains(body, `"Justin"`) || !strings.Contains(body, `"Sam"`) {
		t.Fatalf("profiles: %d %s", code, body)
	}
	if code, _ := tv.do("POST", "/api/auth/profile", map[string]any{"user_id": 2, "pin": "0000"}); code != 401 {
		t.Fatalf("wrong PIN: %d", code)
	}
	if code, _ := tv.do("POST", "/api/auth/profile", map[string]any{"user_id": 2, "pin": "1357"}); code != 200 {
		t.Fatalf("Sam's PIN: %d", code)
	}
	// Sam isn't an admin: he can browse and save progress, not change settings.
	if code, _ := tv.do("GET", "/api/libraries", nil); code != 200 {
		t.Fatalf("Sam browses: %d", code)
	}
	if code, _ := tv.do("POST", "/api/libraries", map[string]any{"name": "X", "media_type": "movie", "paths": []string{"/x"}}); code != 403 {
		t.Fatalf("Sam adds a library: %d", code)
	}
	if code, _ := tv.do("GET", "/api/users", nil); code != 403 {
		t.Fatalf("Sam lists accounts: %d", code)
	}
	if code, body := tv.do("GET", "/api/me", nil); code != 200 || !strings.Contains(body, `"Sam"`) {
		t.Fatalf("me: %d %s", code, body)
	}

	// Switching goes back to the picker; the device stays signed in.
	if code, _ := tv.do("POST", "/api/auth/switch", nil); code != 204 {
		t.Fatalf("switch: %d", code)
	}
	if code, body := tv.do("GET", "/api/libraries", nil); code != 401 || !strings.Contains(body, "profile_required") {
		t.Fatalf("after switch: %d %s", code, body)
	}
	// Five wrong PINs lock that profile on this device.
	for i := range 5 {
		code, _ := tv.do("POST", "/api/auth/profile", map[string]any{"user_id": 1, "pin": "9999"})
		if (i < 4 && code != 401) || (i == 4 && code != 429) {
			t.Fatalf("wrong PIN %d: %d", i+1, code)
		}
	}
	if code, _ := tv.do("POST", "/api/auth/profile", map[string]any{"user_id": 1, "pin": "4821"}); code != 429 {
		t.Fatalf("right PIN while locked: %d", code)
	}

	// Signing out ends the device.
	if code, _ := tv.do("POST", "/api/auth/logout", nil); code != 204 {
		t.Fatalf("sign out: %d", code)
	}
	if code, body := tv.do("GET", "/api/auth/profiles", nil); code != 401 || !strings.Contains(body, "signin_required") {
		t.Fatalf("after sign out: %d %s", code, body)
	}

	// A write from another site is refused.
	req, _ := http.NewRequest("POST", srv.URL+"/api/auth/switch", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := owner.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("cross-site write: %d", resp.StatusCode)
	}
}

func TestManageAccounts(t *testing.T) {
	srv, store := accountsServer(t)
	owner := newClient(t, srv)
	owner.do("POST", "/api/auth/setup", map[string]any{"code": "K7QM-2XRP", "name": "Justin", "email": "j@example.com",
		"password": "a long enough password", "pin": "4821"})
	owner.do("POST", "/api/users", map[string]any{"name": "Ann", "email": "ann@example.com", "password": "a long enough password", "pin": "1111", "is_admin": true})
	owner.do("POST", "/api/users", map[string]any{"name": "Sam", "email": "sam@example.com", "password": "a long enough password", "pin": "2222"})

	ann := newClient(t, srv)
	ann.do("POST", "/api/auth/login", map[string]any{"email": "ann@example.com", "password": "a long enough password"})
	ann.do("POST", "/api/auth/profile", map[string]any{"user_id": 2, "pin": "1111"})
	// An admin manages members, not the owner, and can't make admins.
	if code, _ := ann.do("PATCH", "/api/users/3", map[string]any{"name": "Samuel"}); code != 200 {
		t.Fatalf("admin renames member: %d", code)
	}
	if code, _ := ann.do("PUT", "/api/users/1/pin", map[string]any{"pin": "0000"}); code != 403 {
		t.Fatalf("admin resets owner's PIN: %d", code)
	}
	if code, _ := ann.do("PATCH", "/api/users/3", map[string]any{"is_admin": true}); code != 403 {
		t.Fatalf("admin makes an admin: %d", code)
	}
	if code, _ := ann.do("POST", "/api/users", map[string]any{"name": "X", "email": "x@example.com", "password": "a long enough password", "pin": "3333", "is_admin": true}); code != 403 {
		t.Fatalf("admin adds an admin: %d", code)
	}
	if code, _ := ann.do("DELETE", "/api/users/1", nil); code != 403 {
		t.Fatalf("admin removes the owner: %d", code)
	}
	// Turning an account off signs it out.
	sam := newClient(t, srv)
	sam.do("POST", "/api/auth/login", map[string]any{"email": "sam@example.com", "password": "a long enough password"})
	if code, _ := owner.do("PATCH", "/api/users/3", map[string]any{"disabled": true}); code != 200 {
		t.Fatalf("disable: %d", code)
	}
	if code, _ := sam.do("GET", "/api/auth/profiles", nil); code != 401 {
		t.Fatalf("disabled account still signed in: %d", code)
	}
	if code, _ := sam.do("POST", "/api/auth/login", map[string]any{"email": "sam@example.com", "password": "a long enough password"}); code != 401 {
		t.Fatalf("disabled account signs in: %d", code)
	}

	// Changing your own PIN needs the current one.
	if code, _ := ann.do("PUT", "/api/me/pin", map[string]any{"current": "9999", "pin": "5555"}); code != 403 {
		t.Fatalf("wrong current PIN: %d", code)
	}
	if code, _ := ann.do("PUT", "/api/me/pin", map[string]any{"current": "1111", "pin": "5555"}); code != 204 {
		t.Fatalf("change PIN: %d", code)
	}
	if !store.users[1].HasPIN {
		t.Error("PIN lost")
	}
	// A profile with no PIN can't be chosen (only children may have none).
	_ = store.SetPIN(context.Background(), 2, "")
	ann.do("POST", "/api/auth/switch", nil)
	if code, body := ann.do("POST", "/api/auth/profile", map[string]any{"user_id": 2}); code != 403 || !strings.Contains(body, "no PIN") {
		t.Fatalf("no PIN: %d %s", code, body)
	}
}

func TestMemberAllowed(t *testing.T) {
	cases := map[string]bool{
		"GET /api/libraries":              true,
		"GET /api/home":                   true,
		"GET /api/titles/5":               true,
		"GET /api/folders":                false,
		"GET /api/settings/display":       false,
		"GET /api/titles/5/match":         false,
		"GET /api/users":                  false,
		"POST /api/playback":              true,
		"DELETE /api/playback/abc":        true,
		"PUT /api/titles/5/progress":      true,
		"PUT /api/titles/5/watched":       true,
		"PUT /api/titles/5/watchlist":     true,
		"DELETE /api/titles/5/continue":   true,
		"GET /api/titles/5/plays":         true,
		"GET /api/me/plays":               true,
		"GET /api/duplicates":             false,
		"POST /api/duplicates/decide":     false,
		"DELETE /api/titles/5":            false,
		"POST /api/titles/5/report":       true,
		"PUT /api/me/pin":                 true,
		"PATCH /api/titles/5":             false,
		"POST /api/libraries/1/scan":      false,
		"PUT /api/settings/home":          false,
		"DELETE /api/libraries/1":         false,
		"PUT /api/collections/1/choice":   true,
		"PUT /api/collections/1/orders/2": false,
		"POST /api/collections":           false,
		"GET /api/libraries/usage":        false,
		"PUT /api/libraries/1/overlays":   false,
		"POST /api/titles/5/art/upload":   false,
		"PUT /api/titles/5/episode-order": false,
	}
	for c, want := range cases {
		method, path, _ := strings.Cut(c, " ")
		r := httptest.NewRequest(method, path, nil)
		if got := memberAllowed(r); got != want {
			t.Errorf("%s: %v", c, got)
		}
	}
}

// Phase 2: a member's libraries and age limit, enforced on lists, title and
// file addresses and playback, and Edit on a library letting them change
// its titles.
func TestAccessLimits(t *testing.T) {
	srv, store := accountsServer(t)
	owner := newClient(t, srv)
	owner.do("POST", "/api/auth/setup", map[string]any{"code": "K7QM-2XRP", "name": "Justin", "email": "j@example.com",
		"password": "a long enough password", "pin": "4821"})
	owner.do("POST", "/api/users", map[string]any{"name": "Kid", "email": "kid@example.com", "password": "a long enough password", "pin": "2468"})
	store.gates = map[int64]gate{1: {lib: 1, rating: "PG"}}
	store.versions = map[int64]int64{5: 1}

	kid := newClient(t, srv)
	kid.do("POST", "/api/auth/login", map[string]any{"email": "kid@example.com", "password": "a long enough password"})
	kid.do("POST", "/api/auth/profile", map[string]any{"user_id": 2, "pin": "2468"})

	// No limits yet: everything shows.
	if code, body := kid.do("GET", "/api/libraries", nil); code != 200 || !strings.Contains(body, "Movies") {
		t.Fatalf("libraries: %d %s", code, body)
	}
	// The owner sets a PG-13 limit and hides the library.
	if code, body := owner.do("PUT", "/api/users/2/access", map[string]any{"libraries": map[string]string{"1": "none"}, "age_limit": "PG-13"}); code != 200 ||
		!strings.Contains(body, `"applies": true`) || !strings.Contains(body, `"PG-13"`) {
		t.Fatalf("set access: %d %s", code, body)
	}
	if code, body := kid.do("GET", "/api/libraries", nil); code != 200 || strings.Contains(body, "Movies") {
		t.Fatalf("hidden library listed: %d %s", code, body)
	}
	for _, p := range []string{"/api/libraries/1/browse", "/api/libraries/1/titles", "/api/titles/1", "/api/versions/5/file"} {
		if code, _ := kid.do("GET", p, nil); code != 404 {
			t.Errorf("%s with the library hidden: %d", p, code)
		}
	}
	// Library visible again; the title's rating decides.
	owner.do("PUT", "/api/users/2/access", map[string]any{"age_limit": "PG-13"})
	if code, _ := kid.do("GET", "/api/titles/1", nil); code != 200 {
		t.Fatalf("PG title under a PG-13 limit: %d", code)
	}
	store.gates[1] = gate{lib: 1, rating: "R"}
	if code, _ := kid.do("GET", "/api/titles/1", nil); code != 404 {
		t.Fatalf("R title under a PG-13 limit: %d", code)
	}
	if code, _ := kid.do("POST", "/api/playback", map[string]any{"version_id": 5, "caps": map[string]any{}}); code != 404 {
		t.Fatalf("playing an R file: %d", code)
	}
	// Unrated: hidden unless allowed.
	store.gates[1] = gate{lib: 1, rating: ""}
	if code, _ := kid.do("GET", "/api/titles/1", nil); code != 404 {
		t.Fatalf("unrated, not allowed: %d", code)
	}
	owner.do("PUT", "/api/users/2/access", map[string]any{"age_limit": "PG-13", "allow_unrated": true})
	if code, _ := kid.do("GET", "/api/titles/1", nil); code != 200 {
		t.Fatalf("unrated, allowed: %d", code)
	}
	// An explicit file in a title they can see: not for a PG-13 limit
	// (explicit counts as 18).
	store.explicit = map[int64]bool{5: true}
	if code, _ := kid.do("GET", "/api/versions/5/file", nil); code != 404 {
		t.Fatalf("explicit file for PG-13: %d", code)
	}
	if code, _ := kid.do("POST", "/api/playback", map[string]any{"version_id": 5, "caps": map[string]any{}}); code != 404 {
		t.Fatalf("playing an explicit file for PG-13: %d", code)
	}
	store.explicit = nil

	// Edit on the library lets them change its titles; View doesn't.
	if code, _ := kid.do("PATCH", "/api/titles/1", map[string]any{"name": "Alien"}); code != 403 {
		t.Fatalf("edit with view: %d", code)
	}
	owner.do("PUT", "/api/users/2/access", map[string]any{"libraries": map[string]string{"1": "edit"}, "age_limit": "PG-13", "allow_unrated": true})
	if code, body := kid.do("PATCH", "/api/titles/1", map[string]any{"name": "Alien"}); code == 403 || code == 404 {
		t.Fatalf("edit with edit: %d %s", code, body)
	}
	// Still no library settings, and no changing their own limits.
	if code, _ := kid.do("POST", "/api/libraries/1/scan", nil); code != 403 {
		t.Fatalf("scan with edit: %d", code)
	}
	if code, _ := kid.do("PUT", "/api/users/2/access", map[string]any{}); code != 403 {
		t.Fatalf("own access: %d", code)
	}
	if code, body := kid.do("GET", "/api/me/access", nil); code != 200 || !strings.Contains(body, `"age_limit": "PG-13"`) {
		t.Fatalf("me/access: %d %s", code, body)
	}
	// A limit CineVault can't read is refused; the owner can't be limited.
	if code, _ := owner.do("PUT", "/api/users/2/access", map[string]any{"age_limit": "Banana"}); code != 400 {
		t.Fatalf("unknown limit: %d", code)
	}
	if code, body := owner.do("GET", "/api/users/1/access", nil); code != 200 || !strings.Contains(body, `"applies": false`) {
		t.Fatalf("owner's access: %d %s", code, body)
	}
}

// Phase 3: children have no sign-in and need a grown-up's PIN to leave;
// guests sign in on their own devices, stay off the household's list, see
// only what's shared with them, and stop at their end date.
func TestChildrenAndGuests(t *testing.T) {
	srv, store := accountsServer(t)
	owner := newClient(t, srv)
	owner.do("POST", "/api/auth/setup", map[string]any{"code": "K7QM-2XRP", "name": "Justin", "email": "j@example.com",
		"password": "a long enough password", "pin": "4821"})
	// A child: no email or password, PIN optional, the owner as parent.
	code, body := owner.do("POST", "/api/users", map[string]any{"kind": "child", "name": "Mia"})
	if code != 201 || !strings.Contains(body, `"kind": "child"`) || !strings.Contains(body, `"parent_id": 1`) {
		t.Fatalf("add child: %d %s", code, body)
	}
	if code, _ := owner.do("POST", "/api/users", map[string]any{"kind": "child", "name": "Max", "is_admin": true}); code != 403 {
		t.Fatalf("admin child: %d", code)
	}
	if code, _ := owner.do("PUT", "/api/users/2/password", map[string]any{"password": "a long enough password"}); code != 400 {
		t.Fatalf("child password: %d", code)
	}
	// A guest: email and password, no PIN, an end date.
	if code, body := owner.do("POST", "/api/users", map[string]any{"kind": "guest", "name": "Bob", "email": "bob@example.com",
		"password": "a long enough password", "expires": "2099-12-31"}); code != 201 || !strings.Contains(body, `"expires_at"`) {
		t.Fatalf("add guest: %d %s", code, body)
	}
	if code, _ := owner.do("PUT", "/api/users/3/access", map[string]any{"libraries": map[string]string{"1": "edit"}}); code != 400 {
		t.Fatalf("guest with edit: %d", code)
	}
	if code, body := owner.do("GET", "/api/users/3/access", nil); code != 200 || !strings.Contains(body, `"default_level": "none"`) {
		t.Fatalf("guest default: %d %s", code, body)
	}

	// The household device lists the child, not the guest; the child needs no PIN.
	owner.do("POST", "/api/auth/switch", nil)
	if _, body := owner.do("GET", "/api/auth/profiles", nil); !strings.Contains(body, "Mia") || strings.Contains(body, "Bob") {
		t.Fatalf("household profiles: %s", body)
	}
	if code, _ := owner.do("POST", "/api/auth/profile", map[string]any{"user_id": 2}); code != 200 {
		t.Fatalf("choose child: %d", code)
	}
	// The child can't change her PIN, sign the device out, or leave without a grown-up.
	if code, _ := owner.do("PUT", "/api/me/pin", map[string]any{"pin": "1111"}); code != 403 {
		t.Fatalf("child PIN change: %d", code)
	}
	if code, _ := owner.do("POST", "/api/auth/logout", nil); code != 403 {
		t.Fatalf("child signs out: %d", code)
	}
	if code, _ := owner.do("POST", "/api/auth/switch", map[string]any{"pin": "0000"}); code != 403 {
		t.Fatalf("leave with a wrong PIN: %d", code)
	}
	if code, _ := owner.do("POST", "/api/auth/switch", map[string]any{"pin": "4821"}); code != 204 {
		t.Fatalf("leave with the owner's PIN: %d", code)
	}
	// With Require PIN to switch users off, she can leave on her own.
	owner.do("POST", "/api/auth/profile", map[string]any{"user_id": 1, "pin": "4821"})
	if code, _ := owner.do("PATCH", "/api/users/1", map[string]any{"switch_needs_pin": false}); code != 400 {
		t.Fatalf("switch PIN on an adult: %d", code)
	}
	if code, body := owner.do("PATCH", "/api/users/2", map[string]any{"switch_needs_pin": false}); code != 200 || !strings.Contains(body, `"switch_needs_pin": false`) {
		t.Fatalf("turn off the child's switch PIN: %d %s", code, body)
	}
	owner.do("POST", "/api/auth/switch", nil)
	owner.do("POST", "/api/auth/profile", map[string]any{"user_id": 2})
	if code, _ := owner.do("POST", "/api/auth/switch", nil); code != 204 {
		t.Fatalf("leave without a PIN when it isn't needed: %d", code)
	}

	// The guest signs in on their own device: only themselves, no PIN, no libraries.
	bob := newClient(t, srv)
	if code, _ := bob.do("POST", "/api/auth/login", map[string]any{"email": "bob@example.com", "password": "a long enough password"}); code != 200 {
		t.Fatalf("guest signs in: %d", code)
	}
	if _, body := bob.do("GET", "/api/auth/profiles", nil); !strings.Contains(body, "Bob") || strings.Contains(body, "Justin") || strings.Contains(body, "Mia") {
		t.Fatalf("guest profiles: %s", body)
	}
	if code, _ := bob.do("POST", "/api/auth/profile", map[string]any{"user_id": 3}); code != 200 {
		t.Fatalf("guest chooses himself: %d", code)
	}
	if code, body := bob.do("GET", "/api/libraries", nil); code != 200 || strings.Contains(body, "Movies") {
		t.Fatalf("guest sees an unshared library: %d %s", code, body)
	}
	owner.do("POST", "/api/auth/profile", map[string]any{"user_id": 1, "pin": "4821"})
	owner.do("PUT", "/api/users/3/access", map[string]any{"libraries": map[string]string{"1": "view"}})
	if _, body := bob.do("GET", "/api/libraries", nil); !strings.Contains(body, "Movies") {
		t.Fatalf("guest doesn't see a shared library: %s", body)
	}
	// Past the end date, signing in is refused.
	past := time.Now().Add(-time.Hour)
	store.users[2].ExpiresAt = &past
	if code, body := newClient(t, srv).do("POST", "/api/auth/login", map[string]any{"email": "bob@example.com", "password": "a long enough password"}); code != 403 || !strings.Contains(body, "ended") {
		t.Fatalf("expired guest signs in: %d %s", code, body)
	}
}

// Phase 4: everyone but a child keeps their own Home layout, starting from
// the server's default; requests carry the profile as their person.
func TestOwnHomeLayout(t *testing.T) {
	store := newMemAccounts()
	code := "K7QM-2XRP"
	def := catalog.HomeLayout{Rows: []catalog.HomeRow{{ID: catalog.HomeRecent, On: true}}}
	own := map[int64]*catalog.HomeLayout{}
	s := New(Options{
		Libraries: &fakeLibraries{libs: []catalog.Library{{ID: 1, Name: "Movies", MediaType: "movie"}}},
		Accounts:  &Accounts{Store: store, SetupCode: func() string { return code }, SetupDone: func() { code = "" }},
		HomeLayout: &HomeSettings{
			Get: func(context.Context) (catalog.HomeLayout, error) { return def, nil },
			Set: func(_ context.Context, l catalog.HomeLayout) error { def = l; return nil },
			GetFor: func(ctx context.Context, id int64) (*catalog.HomeLayout, error) {
				if p := catalog.Person(ctx); p == nil || *p != id {
					t.Errorf("layout for %d read as %v", id, p)
				}
				return own[id], nil
			},
			SetFor: func(_ context.Context, id int64, l *catalog.HomeLayout) error { own[id] = l; return nil },
		},
		IsDir: func(string) bool { return true },
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	owner := newClient(t, srv)
	owner.do("POST", "/api/auth/setup", map[string]any{"code": "K7QM-2XRP", "name": "Justin", "email": "j@example.com",
		"password": "a long enough password", "pin": "4821"})
	owner.do("POST", "/api/users", map[string]any{"name": "Sam", "email": "sam@example.com", "password": "a long enough password", "pin": "2468"})
	owner.do("POST", "/api/users", map[string]any{"kind": "child", "name": "Mia"})

	if code, body := owner.do("GET", "/api/me/home", nil); code != 200 || !strings.Contains(body, `"own": false`) {
		t.Fatalf("owner's home: %d %s", code, body)
	}
	if code, body := owner.do("PUT", "/api/me/home", map[string]any{"rows": []map[string]any{{"id": "continue", "on": true}}}); code != 200 || !strings.Contains(body, `"own": true`) {
		t.Fatalf("save own: %d %s", code, body)
	}
	if own[1] == nil || def.Rows[0].ID != catalog.HomeRecent {
		t.Fatalf("saved to the wrong place: own %v default %v", own[1], def)
	}

	// Sam, a member, starts on the default and can save and reset his own.
	owner.do("POST", "/api/auth/switch", nil)
	owner.do("POST", "/api/auth/profile", map[string]any{"user_id": 2, "pin": "2468"})
	if _, body := owner.do("GET", "/api/me/home", nil); !strings.Contains(body, `"own": false`) || !strings.Contains(body, `"recent"`) {
		t.Fatalf("sam's home: %s", body)
	}
	if code, _ := owner.do("PUT", "/api/me/home", map[string]any{"rows": []map[string]any{{"id": "spotlight", "on": true}}}); code != 200 || own[2] == nil {
		t.Fatalf("sam saves: %d", code)
	}
	if code, body := owner.do("DELETE", "/api/me/home", nil); code != 200 || own[2] != nil || !strings.Contains(body, `"own": false`) {
		t.Fatalf("sam resets: %d %s", code, body)
	}
	if code, _ := owner.do("PUT", "/api/settings/home", map[string]any{"rows": []map[string]any{{"id": "spotlight", "on": true}}}); code != 403 {
		t.Fatalf("member changes the default: %d", code)
	}

	// The child's Home is a grown-up's to change.
	owner.do("POST", "/api/auth/switch", map[string]any{"pin": "2468"})
	owner.do("POST", "/api/auth/profile", map[string]any{"user_id": 3})
	if code, _ := owner.do("PUT", "/api/me/home", map[string]any{"rows": []map[string]any{{"id": "continue", "on": true}}}); code != 403 {
		t.Fatalf("child saves a layout: %d", code)
	}
}

// Settings → Users → Who's watching: the lock time and asking in every new
// tab, sent with the sign-in state; a chosen profile's session lasts the
// lock time on the server.
func TestProfileLock(t *testing.T) {
	store := newMemAccounts()
	code := "K7QM-2XRP"
	lock := auth.DefaultProfileLock
	now := time.Now().Truncate(time.Second)
	s := New(Options{
		Libraries: &fakeLibraries{},
		Accounts: &Accounts{Store: store, SetupCode: func() string { return code }, SetupDone: func() { code = "" },
			Now:      func() time.Time { return now },
			Lock:     func(context.Context) auth.ProfileLock { return lock },
			SaveLock: func(_ context.Context, l auth.ProfileLock) error { lock = l; return nil }},
		IsDir: func(string) bool { return true },
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	owner := newClient(t, srv)
	if code, body := owner.do("POST", "/api/auth/setup", map[string]any{"code": code, "name": "Justin", "email": "j@example.com",
		"password": "a long enough password", "pin": "4821"}); code != 201 {
		t.Fatalf("setup: %d %s", code, body)
	}
	if _, body := owner.do("GET", "/api/auth/state", nil); !strings.Contains(body, `"idle_minutes": 120`) || !strings.Contains(body, `"every_tab": false`) {
		t.Fatalf("default lock in the state: %s", body)
	}
	if code, body := owner.do("PUT", "/api/settings/profile-lock", map[string]any{"idle_minutes": 10, "every_tab": true}); code != 200 || lock.IdleMinutes != 10 || !lock.EveryTab {
		t.Fatalf("save: %d %s %+v", code, body, lock)
	}
	for _, bad := range []map[string]any{{"idle_minutes": 7}, {"idle_minutes": -1}, {}} {
		if code, _ := owner.do("PUT", "/api/settings/profile-lock", bad); code != 400 {
			t.Errorf("%v: %d", bad, code)
		}
	}
	// A profile chosen now lasts 10 minutes on the server.
	if code, body := owner.do("POST", "/api/auth/switch", nil); code != 200 && code != 204 {
		t.Fatalf("switch: %d %s", code, body)
	}
	if code, body := owner.do("POST", "/api/auth/profile", map[string]any{"user_id": 1, "pin": "4821"}); code != 200 {
		t.Fatalf("choose: %d %s", code, body)
	}
	for _, p := range store.profiles {
		if p.ExpiresAt.Sub(now) != 10*time.Minute {
			t.Errorf("profile session lasts %v", p.ExpiresAt.Sub(now))
		}
	}
	// Members can't change it.
	if memberAllowed(httptest.NewRequest("PUT", "/api/settings/profile-lock", nil)) {
		t.Error("a member may change the lock")
	}
	if (auth.ProfileLock{}).Idle() != auth.DeviceSessionLength {
		t.Error("never still has an end")
	}
}

// Adult libraries are hidden from everyone but admins until given access,
// and never shown to a child.
func TestAdultLibrariesAreOptIn(t *testing.T) {
	store := newMemAccounts()
	code := "K7QM-2XRP"
	s := New(Options{
		Libraries: &fakeLibraries{libs: []catalog.Library{
			{ID: 1, Name: "Movies", MediaType: "movie", Kind: "movie"},
			{ID: 2, Name: "Late Night", MediaType: "movie", Kind: catalog.KindAdultMovie},
			{ID: 3, Name: "Clips", MediaType: "movie", Kind: catalog.KindAdultClip},
		}},
		Accounts: &Accounts{Store: store, SetupCode: func() string { return code }, SetupDone: func() { code = "" }},
		IsDir:    func(string) bool { return true },
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	owner := newClient(t, srv)
	owner.do("POST", "/api/auth/setup", map[string]any{"code": code, "name": "Justin", "email": "j@example.com",
		"password": "a long enough password", "pin": "4821"})
	if _, body := owner.do("GET", "/api/libraries", nil); !strings.Contains(body, "Late Night") || !strings.Contains(body, `"kind": "adult_clip"`) {
		t.Fatalf("the owner sees every library: %s", body)
	}
	if code, body := owner.do("POST", "/api/users", map[string]any{"kind": "member", "name": "Ann", "email": "ann@example.com",
		"password": "a long enough password", "pin": "1357"}); code != 201 {
		t.Fatalf("add member: %d %s", code, body)
	}
	owner.do("POST", "/api/users", map[string]any{"kind": "child", "name": "Mia"})
	look := func(id int, pin string) string {
		t.Helper()
		owner.do("POST", "/api/auth/switch", map[string]any{"pin": "4821"})
		owner.do("POST", "/api/auth/profile", map[string]any{"user_id": id, "pin": pin})
		_, body := owner.do("GET", "/api/libraries", nil)
		owner.do("POST", "/api/auth/switch", map[string]any{"pin": "4821"})
		owner.do("POST", "/api/auth/profile", map[string]any{"user_id": 1, "pin": "4821"})
		return body
	}
	if body := look(2, "1357"); !strings.Contains(body, "Movies") || strings.Contains(body, "Late Night") || strings.Contains(body, "Clips") {
		t.Fatalf("a member sees adult libraries before being given access: %s", body)
	}
	if code, _ := owner.do("PUT", "/api/users/2/access", map[string]any{"libraries": map[string]string{"2": "view"}}); code != 200 {
		t.Fatalf("give access: %d", code)
	}
	if body := look(2, "1357"); !strings.Contains(body, "Late Night") || strings.Contains(body, "Clips") {
		t.Fatalf("given one adult library: %s", body)
	}
	owner.do("PUT", "/api/users/3/access", map[string]any{"libraries": map[string]string{"2": "view", "3": "view"}})
	if body := look(3, ""); !strings.Contains(body, "Movies") || strings.Contains(body, "Late Night") || strings.Contains(body, "Clips") {
		t.Fatalf("a child sees an adult library: %s", body)
	}
}
