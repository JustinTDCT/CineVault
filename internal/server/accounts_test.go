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

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// memAccounts is an in-memory AccountStore.
type memAccounts struct {
	mu       sync.Mutex
	users    []catalog.User
	secrets  map[int64][2]string // password, PIN hashes
	devices  map[string]catalog.Session
	profiles map[string]catalog.Session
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
		if u.Email == n.Email || (n.Kind == catalog.UserOwner && u.Kind == catalog.UserOwner) {
			return catalog.User{}, catalog.ErrConflict
		}
	}
	u := catalog.User{ID: int64(len(m.users) + 1), Kind: n.Kind, Name: n.Name, Email: n.Email,
		IsAdmin: n.IsAdmin || n.Kind == catalog.UserOwner, HasPIN: n.PINHash != ""}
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
		"POST /api/titles/5/report":       true,
		"PUT /api/me/pin":                 true,
		"PATCH /api/titles/5":             false,
		"POST /api/libraries/1/scan":      false,
		"PUT /api/settings/home":          false,
		"DELETE /api/libraries/1":         false,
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
