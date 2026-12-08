package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JustinTDCT/CineVault/internal/auth"
	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Accounts (accounts-and-sharing spec, phase 1). A browser signs in once
// with email and password and becomes a signed-in device (cookie
// cv_device, 30 days). It then always opens on "Who's watching?": choosing
// a profile needs its PIN and gives a profile session (cookie cv_profile,
// ended by closing the browser or 2 hours without use). Every API call but
// signing in needs both.

const (
	deviceCookie  = "cv_device"
	profileCookie = "cv_profile"
)

// AccountStore keeps accounts and sessions.
type AccountStore interface {
	CountUsers(ctx context.Context) (int, error)
	CreateUser(ctx context.Context, n catalog.NewUser) (catalog.User, error)
	User(ctx context.Context, id int64) (catalog.User, error)
	Users(ctx context.Context) ([]catalog.User, error)
	UserForSignIn(ctx context.Context, email string) (catalog.User, string, error)
	Secrets(ctx context.Context, id int64) (password, pin string, err error)
	UpdateUser(ctx context.Context, id int64, up catalog.UserUpdate) (catalog.User, error)
	SetPassword(ctx context.Context, id int64, hash string, keepDevice []byte) error
	SetPIN(ctx context.Context, id int64, hash string) error
	DeleteUser(ctx context.Context, id int64) error
	CreateDeviceSession(ctx context.Context, sum []byte, userID int64, expires time.Time) error
	DeviceSession(ctx context.Context, sum []byte) (catalog.Session, error)
	CreateProfileSession(ctx context.Context, sum, deviceSum []byte, userID int64, expires time.Time) error
	ProfileSession(ctx context.Context, sum []byte) (catalog.Session, error)
	TouchSessions(ctx context.Context, deviceSum, profileSum []byte, deviceExpires, profileExpires time.Time) error
	DeleteProfileSession(ctx context.Context, sum []byte) error
	DeleteDeviceSession(ctx context.Context, sum []byte) error
	// Phase 2: what each account may see.
	UserAccess(ctx context.Context, userID int64) (catalog.UserAccess, error)
	SetUserAccess(ctx context.Context, userID int64, a catalog.UserAccess) error
	RatingsInUse(ctx context.Context, region string, subscribed bool) ([]string, error)
	TitleGate(ctx context.Context, titleID int64, region string, subscribed bool) (int64, string, error)
	VersionTitle(ctx context.Context, versionID int64) (titleID int64, explicit bool, err error)
}

// Accounts turns accounts on. SetupCode returns the one-time code printed
// in the log while the server has no owner ("" once it has one); Setup
// reports that the owner was made, so the code can be forgotten.
type Accounts struct {
	Store     AccountStore
	SetupCode func() string
	SetupDone func()
	Now       func() time.Time
	// Lock and SaveLock are when a chosen profile goes back to "Who's
	// watching?" (nil: two hours, no asking in new tabs).
	Lock     func(ctx context.Context) auth.ProfileLock
	SaveLock func(ctx context.Context, l auth.ProfileLock) error
	// pins and signIns slow guessing: 5 wrong PINs lock that profile on
	// that device for 5 minutes; 10 failed sign-ins lock that email for 15.
	pins, signIns *auth.Limiter
}

func (a *Accounts) lock(ctx context.Context) auth.ProfileLock {
	if a.Lock == nil {
		return auth.DefaultProfileLock
	}
	return a.Lock(ctx)
}

// idleFor is how long a profile session lasts without use: the lock time,
// but never under the old two hours for a child who needs a grown-up's PIN
// to leave, whose profile a lock never takes away.
func (a *Accounts) idleFor(ctx context.Context, u *catalog.User) time.Duration {
	d := a.lock(ctx).Idle()
	if u != nil && u.Kind == catalog.UserChild && u.SwitchNeedsPIN && d < auth.ProfileIdle {
		return auth.ProfileIdle
	}
	return d
}

func (a *Accounts) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// who is the request's signed-in device and chosen profile.
type who struct {
	device     catalog.Session
	deviceSum  []byte
	deviceUser catalog.User
	profile    *catalog.User
	profileSum []byte
	viewer     *catalog.Viewer // what the profile may see (phase 2)
}

type whoKey struct{}

// requestWho returns the request's device and profile (nil when accounts
// are off).
func requestWho(r *http.Request) *who {
	w, _ := r.Context().Value(whoKey{}).(*who)
	return w
}

// apiPublic need no sign-in; apiDevice need a signed-in device but no
// profile yet.
var (
	apiPublic = map[string]bool{"/api/health": true, "/api/auth/state": true, "/api/auth/setup": true, "/api/auth/login": true, "/api/auth/logout": true}
	apiDevice = map[string]bool{"/api/auth/profiles": true, "/api/auth/profile": true, "/api/auth/switch": true}
)

// memberAllowed are the calls any profile may make besides reading: playing,
// saving progress, its own watched marks, watchlist and Continue, its
// channels (the handlers check whose they are),
// reporting a mistake, and its own account. The rest of
// the writes, and the reads below, are for admins.
func memberAllowed(r *http.Request) bool {
	p := r.URL.Path
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		switch {
		case p == "/api/folders", p == "/api/cache", p == "/api/kept", p == "/api/users", p == "/api/libraries/usage",
			strings.HasPrefix(p, "/api/duplicates"),
			p == "/api/devices",
			strings.HasPrefix(p, "/api/users/"), strings.HasPrefix(p, "/api/settings/"),
			strings.HasSuffix(p, "/match"), strings.HasSuffix(p, "/art"), strings.HasSuffix(p, "/episode-orders"),
			strings.HasSuffix(p, "/subtitles/search"):
			return false
		}
		return true
	case http.MethodPost:
		return p == "/api/playback" || (strings.HasPrefix(p, "/api/titles/") && strings.HasSuffix(p, "/report")) ||
			strings.HasPrefix(p, "/api/channels") || strings.HasPrefix(p, "/api/playlists") ||
			(strings.HasPrefix(p, "/api/versions/") && strings.HasSuffix(p, "/played"))
	case http.MethodPut:
		return strings.HasPrefix(p, "/api/me/") || strings.HasPrefix(p, "/api/channels/") || strings.HasPrefix(p, "/api/playlists/") ||
			p == "/api/pictures/edit" || (strings.HasPrefix(p, "/api/libraries/") && strings.HasSuffix(p, "/recommended/mine")) ||
			(strings.HasPrefix(p, "/api/titles/") && (strings.HasSuffix(p, "/progress") || strings.HasSuffix(p, "/watched") || strings.HasSuffix(p, "/watchlist"))) ||
			(strings.HasPrefix(p, "/api/collections/") && strings.HasSuffix(p, "/choice"))
	case http.MethodDelete:
		return strings.HasPrefix(p, "/api/playback/") || p == "/api/me/home" || strings.HasPrefix(p, "/api/channels/") || strings.HasPrefix(p, "/api/me/devices/") ||
			strings.HasPrefix(p, "/api/playlists/") || (strings.HasPrefix(p, "/api/libraries/") && strings.HasSuffix(p, "/recommended/mine")) ||
			(strings.HasPrefix(p, "/api/titles/") && strings.HasSuffix(p, "/continue"))
	}
	return false
}

// guard checks every /api call (decision 11): its device and profile,
// whether the profile may make it, and that a write comes from this site.
func (s *Server) guard(next http.Handler) http.Handler {
	a := s.opt.Accounts
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// From outside the home: HTTPS only, and failed sign-ins counted.
		w, r, after, ok := s.remoteGate(w, r)
		if !ok {
			return
		}
		defer after()
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r) // the web app itself; it asks /api/auth/state
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "Requests that change something must come from this server's own pages.")
			return
		}
		wh := &who{}
		ctx := r.Context()
		if c, err := r.Cookie(deviceCookie); err == nil && c.Value != "" {
			sum := auth.TokenSum(c.Value)
			if d, err := a.Store.DeviceSession(ctx, sum); err == nil {
				if u, err := a.Store.User(ctx, d.UserID); err == nil {
					wh.device, wh.deviceSum, wh.deviceUser = d, sum, u
				}
			}
		}
		if wh.deviceSum != nil {
			if c, err := r.Cookie(profileCookie); err == nil && c.Value != "" {
				sum := auth.TokenSum(c.Value)
				if p, err := a.Store.ProfileSession(ctx, sum); err == nil && string(p.DeviceSum) == string(wh.deviceSum) {
					if u, err := a.Store.User(ctx, p.UserID); err == nil {
						wh.profile, wh.profileSum = &u, sum
						// Kept alive by use: at most one write a minute.
						if now := a.now(); now.Sub(p.LastSeenAt) > time.Minute {
							_ = a.Store.TouchSessions(ctx, wh.deviceSum, sum, now.Add(auth.DeviceSessionLength), now.Add(a.idleFor(ctx, wh.profile)))
							s.noteDevice(r, wh.deviceSum)
						}
					}
				}
			}
		}
		if wh.profile != nil {
			v, err := s.viewerFor(ctx, *wh.profile)
			if err != nil {
				s.internalError(w, "read access", err)
				return
			}
			wh.viewer = &v
		}
		ctx = context.WithValue(ctx, whoKey{}, wh)
		if wh.profile != nil {
			ctx = catalog.WithPerson(ctx, wh.profile.ID)
		}
		r = r.WithContext(ctx)
		switch {
		case apiPublic[r.URL.Path]:
		case wh.deviceSum == nil:
			writeAuthError(w, "signin_required", "Sign in first.")
			return
		case apiDevice[r.URL.Path]:
		case wh.profile == nil:
			writeAuthError(w, "profile_required", "Choose who's watching first.")
			return
		default:
			// Hidden libraries and titles answer 404; Edit on a library
			// lets a member change its titles.
			ok, editAllowed := s.gate(w, r, *wh.viewer)
			if !ok {
				return
			}
			if !wh.profile.IsAdmin && !memberAllowed(r) && !editAllowed {
				writeError(w, http.StatusForbidden, "Only an admin can do that.")
				return
			}
			// Settings and admin changes can be kept to the home network.
			if !memberAllowed(r) && s.adminFromOutside(r) {
				writeError(w, http.StatusForbidden, "Settings and admin changes are only available from the home network on this server.")
				return
			}
			// A child's PIN and password are a grown-up's to change.
			if wh.profile.Kind == catalog.UserChild && strings.HasPrefix(r.URL.Path, "/api/me/") && r.Method != http.MethodGet {
				writeError(w, http.StatusForbidden, "Ask a grown-up to change that.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin reports whether a write came from this server's pages: its
// Origin (or Referer) host is the request's host. Browsers send Origin on
// every cross-site write; a request with neither header (curl) passes.
func sameOrigin(r *http.Request) bool {
	src := r.Header.Get("Origin")
	if src == "" {
		src = r.Header.Get("Referer")
	}
	if src == "" {
		return true
	}
	u, err := url.Parse(src)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

func writeAuthError(w http.ResponseWriter, code, msg string) {
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": msg, "code": code})
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: visitor(r).HTTPS}
	switch {
	case value == "":
		c.MaxAge = -1
	case maxAge > 0:
		c.MaxAge = int(maxAge / time.Second)
	} // otherwise a browser-session cookie: gone when the browser closes
	http.SetCookie(w, c)
}

// AuthState is GET /api/auth/state: what the web app shows first.
type AuthState struct {
	// SetupNeeded: no owner yet; the web app asks for the setup code.
	SetupNeeded bool `json:"setup_needed"`
	// SignedIn: this device is signed in; Profile is who's watching, if
	// chosen.
	SignedIn bool          `json:"signed_in"`
	Profile  *catalog.User `json:"profile,omitempty"`
	// Lock is when the web app goes back to "Who's watching?".
	Lock auth.ProfileLock `json:"lock"`
}

func (s *Server) authState(w http.ResponseWriter, r *http.Request) {
	a := s.opt.Accounts
	n, err := a.Store.CountUsers(r.Context())
	if err != nil {
		s.internalError(w, "count users", err)
		return
	}
	wh := requestWho(r)
	writeJSON(w, http.StatusOK, AuthState{SetupNeeded: n == 0, SignedIn: wh.deviceSum != nil, Profile: wh.profile, Lock: a.lock(r.Context())})
}

// getProfileLock and putProfileLock are /api/settings/profile-lock
// {"idle_minutes", "every_tab"} (admins).
func (s *Server) getProfileLock(w http.ResponseWriter, r *http.Request) {
	if s.opt.Accounts == nil {
		writeError(w, http.StatusNotFound, "Accounts are off on this server")
		return
	}
	writeJSON(w, http.StatusOK, s.opt.Accounts.lock(r.Context()))
}

func (s *Server) putProfileLock(w http.ResponseWriter, r *http.Request) {
	a := s.opt.Accounts
	if a == nil || a.SaveLock == nil {
		writeError(w, http.StatusNotFound, "Accounts are off on this server")
		return
	}
	l := a.lock(r.Context())
	var body struct {
		IdleMinutes *int  `json:"idle_minutes"`
		EveryTab    *bool `json:"every_tab"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || (body.IdleMinutes == nil && body.EveryTab == nil) {
		writeError(w, http.StatusBadRequest, `Send {"idle_minutes": 0|5|10|15|30|60|120|240, "every_tab": true|false}`)
		return
	}
	if body.IdleMinutes != nil {
		if !slices.Contains(auth.LockChoices, *body.IdleMinutes) {
			writeError(w, http.StatusBadRequest, "idle_minutes is 0 (never), 5, 10, 15, 30, 60, 120 or 240")
			return
		}
		l.IdleMinutes = *body.IdleMinutes
	}
	if body.EveryTab != nil {
		l.EveryTab = *body.EveryTab
	}
	if err := a.SaveLock(r.Context(), l); err != nil {
		s.internalError(w, "save the profile lock", err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

type accountForm struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	PIN      string `json:"pin"`
	IsAdmin  bool   `json:"is_admin"`
	Current  string `json:"current"` // the current password or PIN, to change it
	UserID   int64  `json:"user_id"`
	// Kind of account to add: "member" (default), "child" or "guest"; a
	// child's parent (default: who adds it); a guest's end date.
	Kind     string `json:"kind"`
	ParentID int64  `json:"parent_id"`
	Expires  string `json:"expires"`
}

func readForm(w http.ResponseWriter, r *http.Request) (accountForm, bool) {
	var f accountForm
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&f); err != nil {
		writeError(w, http.StatusBadRequest, "Send the form as JSON.")
		return f, false
	}
	return f, true
}

// newAccount checks and hashes a new account's details. Owners and members
// sign in and need a PIN; guests sign in and may have a PIN; children never
// sign in (no email or password) and may have a PIN.
func newAccount(f accountForm, kind string) (catalog.NewUser, string) {
	n := catalog.NewUser{Kind: kind, Name: strings.TrimSpace(f.Name), Email: strings.ToLower(strings.TrimSpace(f.Email)), IsAdmin: f.IsAdmin}
	if n.Name == "" || len([]rune(n.Name)) > 60 {
		return n, "Give a name of up to 60 characters."
	}
	signsIn := kind != catalog.UserChild
	if signsIn {
		if !strings.Contains(n.Email, "@") || strings.ContainsAny(n.Email, " \t") {
			return n, "Give an email address."
		}
		if err := auth.CheckPassword(f.Password); err != nil {
			return n, "The password: " + err.Error() + "."
		}
	} else {
		n.Email, n.IsAdmin = "", false
	}
	pinNeeded := kind == catalog.UserOwner || kind == catalog.UserMember
	if f.PIN != "" || pinNeeded {
		if err := auth.CheckPIN(f.PIN); err != nil {
			return n, "The PIN: " + err.Error() + "."
		}
	}
	var err error
	if signsIn {
		if n.PasswordHash, err = auth.Hash(f.Password); err != nil {
			return n, err.Error()
		}
	}
	if f.PIN != "" {
		if n.PINHash, err = auth.Hash(f.PIN); err != nil {
			return n, err.Error()
		}
	}
	return n, ""
}

// startDevice signs this browser in as u, and with choose, picks u as
// who's watching too.
func (s *Server) startDevice(w http.ResponseWriter, r *http.Request, u catalog.User, choose bool) error {
	a := s.opt.Accounts
	tok, sum, err := auth.NewToken()
	if err != nil {
		return err
	}
	now := a.now()
	if err := a.Store.CreateDeviceSession(r.Context(), sum, u.ID, now.Add(auth.DeviceSessionLength)); err != nil {
		return err
	}
	s.noteDevice(r, sum)
	setCookie(w, r, deviceCookie, tok, auth.DeviceSessionLength)
	if !choose {
		setCookie(w, r, profileCookie, "", 0)
		return nil
	}
	return s.startProfile(w, r, sum, u)
}

func (s *Server) startProfile(w http.ResponseWriter, r *http.Request, deviceSum []byte, u catalog.User) error {
	a := s.opt.Accounts
	tok, sum, err := auth.NewToken()
	if err != nil {
		return err
	}
	if err := a.Store.CreateProfileSession(r.Context(), sum, deviceSum, u.ID, a.now().Add(a.idleFor(r.Context(), &u))); err != nil {
		return err
	}
	setCookie(w, r, profileCookie, tok, 0)
	return nil
}

// authSetup makes the owner, with the setup code from the log.
func (s *Server) authSetup(w http.ResponseWriter, r *http.Request) {
	a := s.opt.Accounts
	f, ok := readForm(w, r)
	if !ok {
		return
	}
	if n, err := a.Store.CountUsers(r.Context()); err != nil {
		s.internalError(w, "count users", err)
		return
	} else if n > 0 {
		writeError(w, http.StatusConflict, "This server already has an owner. Sign in instead.")
		return
	}
	if locked, _ := a.signIns.Locked("setup"); locked {
		writeError(w, http.StatusTooManyRequests, "Too many wrong setup codes. Try again in 15 minutes.")
		return
	}
	code := ""
	if a.SetupCode != nil {
		code = a.SetupCode()
	}
	if !auth.SameCode(f.Code, code) {
		if a.signIns.Fail("setup") {
			s.opt.Log.Warn("setup code guessed wrong 10 times; setup locked for 15 minutes")
		}
		writeError(w, http.StatusForbidden, "That setup code isn't right. It's in the server's log: look for \"setup code\".")
		return
	}
	a.signIns.Clear("setup")
	n, msg := newAccount(f, catalog.UserOwner)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u, err := a.Store.CreateUser(r.Context(), n)
	if errors.Is(err, catalog.ErrConflict) {
		writeError(w, http.StatusConflict, "This server already has an owner. Sign in instead.")
		return
	} else if err != nil {
		s.internalError(w, "create owner", err)
		return
	}
	if a.SetupDone != nil {
		a.SetupDone()
	}
	s.opt.Log.Info("owner account made", "user_id", u.ID)
	if err := s.startDevice(w, r, u, true); err != nil {
		s.internalError(w, "sign in", err)
		return
	}
	writeJSON(w, http.StatusCreated, AuthState{SignedIn: true, Profile: &u})
}

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	a := s.opt.Accounts
	f, ok := readForm(w, r)
	if !ok {
		return
	}
	email := strings.ToLower(strings.TrimSpace(f.Email))
	if locked, until := a.signIns.Locked(email); locked {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("Too many failed sign-ins for this email. Try again after %s.", until.Local().Format("15:04")))
		return
	}
	u, hash, err := a.Store.UserForSignIn(r.Context(), email)
	if err != nil && !errors.Is(err, catalog.ErrNotFound) {
		s.internalError(w, "sign in", err)
		return
	}
	if hash == "" {
		hash = auth.DummyHash
	}
	if !auth.Verify(hash, f.Password) || err != nil || u.Disabled {
		a.signIns.Fail(email)
		writeError(w, http.StatusUnauthorized, "That email and password don't match an account here.")
		return
	}
	if u.Expired(a.now()) {
		writeError(w, http.StatusForbidden, "This guest account ended on "+u.ExpiresAt.Add(-time.Second).Local().Format("2 January 2006")+".")
		return
	}
	a.signIns.Clear(email)
	if err := s.startDevice(w, r, u, false); err != nil {
		s.internalError(w, "sign in", err)
		return
	}
	writeJSON(w, http.StatusOK, AuthState{SignedIn: true})
}

func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) {
	if wh := requestWho(r); wh != nil && wh.profile != nil && wh.profile.Kind == catalog.UserChild {
		writeError(w, http.StatusForbidden, "Ask a grown-up to sign this device out.")
		return
	}
	if wh := requestWho(r); wh != nil && wh.deviceSum != nil {
		_ = s.opt.Accounts.Store.DeleteDeviceSession(r.Context(), wh.deviceSum)
	}
	setCookie(w, r, deviceCookie, "", 0)
	setCookie(w, r, profileCookie, "", 0)
	w.WriteHeader(http.StatusNoContent)
}

// profilesFor lists who can be chosen on a device: the household when a
// household member signed it in; a guest's device shows only the guest.
func (s *Server) profilesFor(ctx context.Context, wh *who) ([]catalog.User, error) {
	if !wh.deviceUser.Household() {
		return []catalog.User{wh.deviceUser}, nil
	}
	all, err := s.opt.Accounts.Store.Users(ctx)
	if err != nil {
		return nil, err
	}
	out := []catalog.User{}
	for _, u := range all {
		if u.Household() && !u.Disabled {
			out = append(out, u)
		}
	}
	return out, nil
}

// ProfileCard is one profile on "Who's watching?".
type ProfileCard struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	HasPIN bool   `json:"has_pin"`
}

func (s *Server) authProfiles(w http.ResponseWriter, r *http.Request) {
	ps, err := s.profilesFor(r.Context(), requestWho(r))
	if err != nil {
		s.internalError(w, "list profiles", err)
		return
	}
	out := make([]ProfileCard, 0, len(ps))
	for _, u := range ps {
		out = append(out, ProfileCard{ID: u.ID, Name: u.Name, Kind: u.Kind, HasPIN: u.HasPIN})
	}
	writeJSON(w, http.StatusOK, out)
}

// authProfile chooses who's watching: the profile's PIN is needed (only a
// child's profile may have none).
func (s *Server) authProfile(w http.ResponseWriter, r *http.Request) {
	a := s.opt.Accounts
	wh := requestWho(r)
	f, ok := readForm(w, r)
	if !ok {
		return
	}
	ps, err := s.profilesFor(r.Context(), wh)
	if err != nil {
		s.internalError(w, "list profiles", err)
		return
	}
	var u *catalog.User
	for i := range ps {
		if ps[i].ID == f.UserID {
			u = &ps[i]
		}
	}
	if u == nil {
		writeError(w, http.StatusNotFound, "That profile isn't on this device's list.")
		return
	}
	key := fmt.Sprintf("%x:%d", wh.deviceSum, u.ID)
	if locked, until := a.pins.Locked(key); locked {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("Too many wrong PINs. Try again after %s.", until.Local().Format("15:04")))
		return
	}
	_, pin, err := a.Store.Secrets(r.Context(), u.ID)
	if err != nil {
		s.internalError(w, "read PIN", err)
		return
	}
	switch {
	case pin == "" && u.Kind != catalog.UserChild && u.Kind != catalog.UserGuest:
		writeError(w, http.StatusForbidden, "This profile has no PIN yet. An admin can set one in Settings → Users.")
		return
	case pin != "" && !auth.Verify(pin, f.PIN):
		if a.pins.Fail(key) {
			writeError(w, http.StatusTooManyRequests, "Too many wrong PINs. Try again in 5 minutes.")
			return
		}
		writeError(w, http.StatusUnauthorized, "That PIN isn't right.")
		return
	}
	a.pins.Clear(key)
	if wh.profileSum != nil {
		_ = a.Store.DeleteProfileSession(r.Context(), wh.profileSum)
	}
	if err := s.startProfile(w, r, wh.deviceSum, *u); err != nil {
		s.internalError(w, "choose profile", err)
		return
	}
	writeJSON(w, http.StatusOK, AuthState{SignedIn: true, Profile: u})
}

// authSwitch goes back to "Who's watching?". Leaving a child's profile
// needs a grown-up's PIN: any adult in the household (spec §4).
func (s *Server) authSwitch(w http.ResponseWriter, r *http.Request) {
	wh := requestWho(r)
	if wh.profile != nil && wh.profile.Kind == catalog.UserChild && wh.profile.SwitchNeedsPIN {
		var f accountForm
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&f)
		ok, err := s.adultPIN(r, wh, f.PIN)
		if err != nil {
			s.internalError(w, "check PIN", err)
			return
		}
		if !ok {
			writeError(w, http.StatusForbidden, "A grown-up's PIN is needed to leave this profile.")
			return
		}
	}
	if wh.profileSum != nil {
		_ = s.opt.Accounts.Store.DeleteProfileSession(r.Context(), wh.profileSum)
	}
	setCookie(w, r, profileCookie, "", 0)
	w.WriteHeader(http.StatusNoContent)
}

// adultPIN reports whether pin is the PIN of an adult in the household
// (the owner or a member), with the same lockout as choosing a profile.
func (s *Server) adultPIN(r *http.Request, wh *who, pin string) (bool, error) {
	a := s.opt.Accounts
	key := fmt.Sprintf("%x:leave", wh.deviceSum)
	if locked, _ := a.pins.Locked(key); locked || pin == "" {
		return false, nil
	}
	users, err := a.Store.Users(r.Context())
	if err != nil {
		return false, err
	}
	for _, u := range users {
		if u.Disabled || (u.Kind != catalog.UserOwner && u.Kind != catalog.UserMember) || !u.HasPIN {
			continue
		}
		_, h, err := a.Store.Secrets(r.Context(), u.ID)
		if err != nil {
			return false, err
		}
		if auth.Verify(h, pin) {
			a.pins.Clear(key)
			return true, nil
		}
	}
	a.pins.Fail(key)
	return false, nil
}

// ── Accounts: admins manage them; everyone manages their own ────────────

// canManage reports whether actor may change target: the owner anyone,
// another admin only accounts that aren't admins.
func canManage(actor, target catalog.User) bool {
	switch {
	case actor.Kind == catalog.UserOwner:
		return true
	case target.Kind == catalog.UserOwner, target.IsAdmin && target.ID != actor.ID:
		return false
	}
	return actor.IsAdmin
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	us, err := s.opt.Accounts.Store.Users(r.Context())
	if err != nil {
		s.internalError(w, "list users", err)
		return
	}
	writeJSON(w, http.StatusOK, us)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	actor := *requestWho(r).profile
	f, ok := readForm(w, r)
	if !ok {
		return
	}
	kind := f.Kind
	if kind == "" {
		kind = catalog.UserMember
	}
	if kind != catalog.UserMember && kind != catalog.UserChild && kind != catalog.UserGuest {
		writeError(w, http.StatusBadRequest, "Add a member, a child or a guest.")
		return
	}
	if f.IsAdmin && (actor.Kind != catalog.UserOwner || kind != catalog.UserMember) {
		writeError(w, http.StatusForbidden, "Only the owner can make admins, and only of adult members.")
		return
	}
	n, msg := newAccount(f, kind)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	switch kind {
	case catalog.UserChild:
		// A child belongs to an adult in the household: who adds it, by
		// default.
		parent := f.ParentID
		if parent == 0 {
			parent = actor.ID
		}
		p, err := s.opt.Accounts.Store.User(r.Context(), parent)
		if err != nil || (p.Kind != catalog.UserOwner && p.Kind != catalog.UserMember) {
			writeError(w, http.StatusBadRequest, "A child's parent is an adult in the household.")
			return
		}
		n.ParentID = &p.ID
	case catalog.UserGuest:
		if f.Expires != "" {
			t, err := time.Parse("2006-01-02", f.Expires)
			if err != nil {
				writeError(w, http.StatusBadRequest, "A guest's end date is YYYY-MM-DD.")
				return
			}
			t = t.Add(24 * time.Hour) // through the end of that day
			n.ExpiresAt = &t
		}
	}
	u, err := s.opt.Accounts.Store.CreateUser(r.Context(), n)
	if errors.Is(err, catalog.ErrConflict) {
		writeError(w, http.StatusConflict, "An account with that email already exists.")
		return
	} else if err != nil {
		s.internalError(w, "create user", err)
		return
	}
	s.opt.Log.Info("account made", "user_id", u.ID, "by", actor.ID)
	writeJSON(w, http.StatusCreated, u)
}

// target reads {id} and checks the profile may change that account.
func (s *Server) target(w http.ResponseWriter, r *http.Request) (catalog.User, catalog.User, bool) {
	actor := *requestWho(r).profile
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "No such account.")
		return actor, catalog.User{}, false
	}
	u, err := s.opt.Accounts.Store.User(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such account.")
		return actor, u, false
	} else if err != nil {
		s.internalError(w, "read user", err)
		return actor, u, false
	}
	if !canManage(actor, u) {
		writeError(w, http.StatusForbidden, "Only the owner can change the owner or another admin.")
		return actor, u, false
	}
	return actor, u, true
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	actor, u, ok := s.target(w, r)
	if !ok {
		return
	}
	var up catalog.UserUpdate
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&up); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"name", "email", "is_admin", "disabled"}, any of them.`)
		return
	}
	switch {
	case up.Name != nil && (strings.TrimSpace(*up.Name) == "" || len([]rune(strings.TrimSpace(*up.Name))) > 60):
		writeError(w, http.StatusBadRequest, "Give a name of up to 60 characters.")
		return
	case up.Email != nil && !strings.Contains(*up.Email, "@"):
		writeError(w, http.StatusBadRequest, "Give an email address.")
		return
	case up.IsAdmin != nil && (actor.Kind != catalog.UserOwner || u.Kind == catalog.UserOwner):
		writeError(w, http.StatusForbidden, "Only the owner can make or unmake admins, and the owner is always one.")
		return
	case up.Disabled != nil && (u.Kind == catalog.UserOwner || u.ID == actor.ID):
		writeError(w, http.StatusForbidden, "The owner, and your own account, can't be turned off.")
		return
	case up.SwitchNeedsPIN != nil && u.Kind != catalog.UserChild:
		writeError(w, http.StatusBadRequest, "Only a child's profile has Require PIN to switch users.")
		return
	case up.Expires != nil && u.Kind != catalog.UserGuest:
		writeError(w, http.StatusBadRequest, "Only a guest has an end date.")
		return
	case up.Expires != nil && *up.Expires != "" && !validDate(*up.Expires):
		writeError(w, http.StatusBadRequest, "A guest's end date is YYYY-MM-DD.")
		return
	case up.IsAdmin != nil && *up.IsAdmin && u.Kind != catalog.UserMember:
		writeError(w, http.StatusBadRequest, "Only adult members can be admins.")
		return
	case up.Email != nil && u.Kind == catalog.UserChild:
		writeError(w, http.StatusBadRequest, "A child has no email: it doesn't sign in.")
		return
	}
	nu, err := s.opt.Accounts.Store.UpdateUser(r.Context(), u.ID, up)
	if errors.Is(err, catalog.ErrConflict) {
		writeError(w, http.StatusConflict, "An account with that email already exists.")
		return
	} else if err != nil {
		s.internalError(w, "update user", err)
		return
	}
	writeJSON(w, http.StatusOK, nu)
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	actor, u, ok := s.target(w, r)
	if !ok {
		return
	}
	if u.Kind == catalog.UserOwner || u.ID == actor.ID {
		writeError(w, http.StatusForbidden, "The owner, and your own account, can't be removed.")
		return
	}
	if err := s.opt.Accounts.Store.DeleteUser(r.Context(), u.ID); err != nil {
		s.internalError(w, "delete user", err)
		return
	}
	s.opt.Log.Info("account removed", "user_id", u.ID, "by", actor.ID)
	w.WriteHeader(http.StatusNoContent)
}

// setUserSecret is PUT /api/users/{id}/password and /pin (admins: a reset,
// no current value needed).
func (s *Server) setUserSecret(pin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, u, ok := s.target(w, r)
		if !ok {
			return
		}
		if !pin && u.Kind == catalog.UserChild {
			writeError(w, http.StatusBadRequest, "A child has no password: it doesn't sign in.")
			return
		}
		f, ok := readForm(w, r)
		if !ok {
			return
		}
		s.saveSecret(w, r, u.ID, pin, f, nil)
	}
}

func (s *Server) saveSecret(w http.ResponseWriter, r *http.Request, id int64, pin bool, f accountForm, keepDevice []byte) {
	st := s.opt.Accounts.Store
	var err error
	if pin {
		if err = auth.CheckPIN(f.PIN); err != nil {
			writeError(w, http.StatusBadRequest, "The PIN: "+err.Error()+".")
			return
		}
		var h string
		if h, err = auth.Hash(f.PIN); err == nil {
			err = st.SetPIN(r.Context(), id, h)
		}
	} else {
		if err = auth.CheckPassword(f.Password); err != nil {
			writeError(w, http.StatusBadRequest, "The password: "+err.Error()+".")
			return
		}
		var h string
		if h, err = auth.Hash(f.Password); err == nil {
			err = st.SetPassword(r.Context(), id, h, keepDevice)
		}
	}
	if err != nil {
		s.internalError(w, "save secret", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, requestWho(r).profile)
}

// putMySecret changes the profile's own password or PIN; the current one is
// needed. Changing the password signs the account's other devices out.
func (s *Server) putMySecret(pin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		wh := requestWho(r)
		f, ok := readForm(w, r)
		if !ok {
			return
		}
		pw, cur, err := s.opt.Accounts.Store.Secrets(r.Context(), wh.profile.ID)
		if err != nil {
			s.internalError(w, "read secrets", err)
			return
		}
		if !pin {
			cur = pw
		}
		if cur != "" && !auth.Verify(cur, f.Current) {
			what := "password"
			if pin {
				what = "PIN"
			}
			writeError(w, http.StatusForbidden, "Your current "+what+" isn't right.")
			return
		}
		s.saveSecret(w, r, wh.profile.ID, pin, f, wh.deviceSum)
	}
}

func (s *Server) accountRoutes(mux *http.ServeMux) {
	a := s.opt.Accounts
	if a.pins == nil {
		a.pins = &auth.Limiter{Max: 5, Lock: 5 * time.Minute, Now: a.Now}
	}
	if a.signIns == nil {
		a.signIns = &auth.Limiter{Max: 10, Lock: 15 * time.Minute, Now: a.Now}
	}
	mux.HandleFunc("GET /api/auth/state", s.authState)
	mux.HandleFunc("POST /api/auth/setup", s.authSetup)
	mux.HandleFunc("POST /api/auth/login", s.authLogin)
	mux.HandleFunc("POST /api/auth/logout", s.authLogout)
	mux.HandleFunc("GET /api/auth/profiles", s.authProfiles)
	mux.HandleFunc("POST /api/auth/profile", s.authProfile)
	mux.HandleFunc("POST /api/auth/switch", s.authSwitch)
	mux.HandleFunc("GET /api/users", s.listUsers)
	mux.HandleFunc("POST /api/users", s.createUser)
	mux.HandleFunc("PATCH /api/users/{id}", s.updateUser)
	mux.HandleFunc("DELETE /api/users/{id}", s.deleteUser)
	mux.HandleFunc("PUT /api/users/{id}/password", s.setUserSecret(false))
	mux.HandleFunc("PUT /api/users/{id}/pin", s.setUserSecret(true))
	mux.HandleFunc("GET /api/users/{id}/access", s.getUserAccess)
	mux.HandleFunc("PUT /api/users/{id}/access", s.putUserAccess)
	mux.HandleFunc("GET /api/me/access", s.getMyAccess)
	mux.HandleFunc("GET /api/me", s.getMe)
	mux.HandleFunc("PUT /api/me/password", s.putMySecret(false))
	mux.HandleFunc("PUT /api/me/pin", s.putMySecret(true))
}
