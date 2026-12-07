package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/remote"
)

// outsider calls the server as if from 8.8.8.8 through a trusted proxy on
// 127.0.0.1, over HTTPS or not.
type outsider struct {
	t     *testing.T
	srv   *httptest.Server
	c     *http.Client
	from  string
	https bool
	// Cookies are kept by hand: they're Secure (the visitor is on HTTPS)
	// and the test server is plain HTTP.
	cookies map[string]string
}

func (o *outsider) do(method, path string, body any) (int, string, http.Header) {
	o.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, o.srv.URL+path, rd)
	req.Header.Set("Origin", o.srv.URL)
	for k, v := range o.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	req.Header.Set("X-Forwarded-For", o.from)
	if o.https {
		req.Header.Set("X-Forwarded-Proto", "https")
	} else {
		req.Header.Set("X-Forwarded-Proto", "http")
	}
	res, err := o.c.Do(req)
	if err != nil {
		o.t.Fatal(err)
	}
	defer res.Body.Close()
	for _, c := range res.Cookies() {
		if o.cookies == nil {
			o.cookies = map[string]string{}
		}
		if !c.Secure && o.https {
			o.t.Errorf("cookie %s isn't Secure over HTTPS", c.Name)
		}
		o.cookies[c.Name] = c.Value
	}
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func TestRemoteRules(t *testing.T) {
	store := newMemAccounts()
	code := "K7QM-2XRP"
	set := remote.Settings{Mode: remote.ModeProxy, Address: "media.example.com", Port: 443, TrustedProxies: []string{"127.0.0.1"}}.Defaulted()
	var saved remote.Settings
	s := New(Options{
		Libraries: &fakeLibraries{libs: []catalog.Library{{ID: 1, Name: "Movies", MediaType: "movie"}}},
		Accounts:  &Accounts{Store: store, SetupCode: func() string { return code }, SetupDone: func() { code = "" }},
		IsDir:     func(string) bool { return true },
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Remote: &RemoteControl{
			Get: func() remote.Settings { return set },
			Set: func(_ context.Context, rs remote.Settings) error { saved, set = rs, rs; return nil },
		},
	})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	home := newClient(t, srv)
	home.do("POST", "/api/auth/setup", map[string]any{"code": "K7QM-2XRP", "name": "Justin", "email": "j@example.com",
		"password": "a long enough password", "pin": "4821"})

	out := &outsider{t: t, srv: srv, c: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, from: "8.8.8.8"}

	// Plain HTTP from outside: the page is sent to HTTPS, the API refused.
	if code, _, h := out.do("GET", "/guide", nil); code != 301 || h.Get("Location") != "https://media.example.com/guide" {
		t.Errorf("page over http: %d %s", code, h.Get("Location"))
	}
	if code, body, _ := out.do("POST", "/api/auth/login", map[string]any{"email": "j@example.com", "password": "a long enough password"}); code != 403 || !strings.Contains(body, "https_required") {
		t.Errorf("sign-in over http: %d %s", code, body)
	}

	// Over HTTPS: 20 failed sign-ins lock that address, not home.
	out.https = true
	for i := 0; i < 20; i++ {
		out.do("POST", "/api/auth/login", map[string]any{"email": "x" + string(rune('a'+i)) + "@example.com", "password": "wrong password here"})
	}
	if code, body, _ := out.do("POST", "/api/auth/login", map[string]any{"email": "j@example.com", "password": "a long enough password"}); code != 429 || !strings.Contains(body, "your address") {
		t.Errorf("after 20 failures: %d %s", code, body)
	}
	other := &outsider{t: t, srv: srv, c: &http.Client{}, from: "8.8.4.4", https: true}
	if code, body, _ := other.do("POST", "/api/auth/login", map[string]any{"email": "j@example.com", "password": "a long enough password"}); code != 200 {
		t.Fatalf("another address signs in: %d %s", code, body)
	}
	if code, body, _ := other.do("POST", "/api/auth/profile", map[string]any{"user_id": 1, "pin": "4821"}); code != 200 && code != 204 {
		t.Fatalf("profile: %d %s", code, body)
	}

	// Settings only from home: an admin call from outside is refused;
	// turning it on from outside is refused too.
	if code, _, _ := other.do("GET", "/api/settings/remote", nil); code != 200 {
		t.Errorf("remote settings from outside (switch off): %d", code)
	}
	if code, body, _ := other.do("PUT", "/api/settings/remote", map[string]any{"mode": "proxy", "trusted_proxies": []string{"127.0.0.1"}, "admin_home_only": true}); code != 400 || !strings.Contains(body, "lock you out") {
		t.Errorf("turning it on from outside: %d %s", code, body)
	}
	if code, body := home.do("PUT", "/api/settings/remote", map[string]any{"mode": "proxy", "address": "media.example.com", "port": 443, "trusted_proxies": []string{"127.0.0.1"}, "admin_home_only": true}); code != 200 || !saved.AdminHomeOnly {
		t.Fatalf("turning it on at home: %d %s", code, body)
	}
	if code, body, _ := other.do("GET", "/api/settings/remote", nil); code != 403 || !strings.Contains(body, "home network") {
		t.Errorf("settings from outside: %d %s", code, body)
	}
	if code, _, _ := other.do("GET", "/api/libraries", nil); code != 200 {
		t.Errorf("watching from outside: %d", code)
	}
	if code, body := home.do("GET", "/api/settings/remote", nil); code != 200 || !strings.Contains(body, `"you_are_home": true`) {
		t.Errorf("settings at home: %d %s", code, body)
	}
	// Bad settings are refused with a reason.
	if code, body := home.do("PUT", "/api/settings/remote", map[string]any{"mode": "letsencrypt", "address": "203.0.113.7"}); code != 400 || !strings.Contains(body, "domain names") {
		t.Errorf("Let's Encrypt for an IP: %d %s", code, body)
	}
}

func TestRemoteDNSKey(t *testing.T) {
	store := newMemAccounts()
	code := "K7QM-2XRP"
	set := remote.Settings{}.Defaulted()
	certs := &remote.Certs{Dir: t.TempDir(), NewDNS: func(remote.DNSSettings, string) (remote.DNSService, error) { return nil, errors.New("offline") }}
	s := New(Options{
		Libraries: &fakeLibraries{},
		Accounts:  &Accounts{Store: store, SetupCode: func() string { return code }, SetupDone: func() { code = "" }},
		IsDir:     func(string) bool { return true },
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Remote: &RemoteControl{
			Get:     func() remote.Settings { return set },
			Set:     func(_ context.Context, rs remote.Settings) error { set = rs; return nil },
			Certs:   certs,
			Handoff: func(context.Context, string, string) error { return errors.New("add the CNAME") },
		},
	})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	home := newClient(t, srv)
	home.do("POST", "/api/auth/setup", map[string]any{"code": "K7QM-2XRP", "name": "Justin", "email": "j@example.com",
		"password": "a long enough password", "pin": "4821"})
	want := map[string]any{"mode": "letsencrypt", "address": "home.example.com", "dns": map[string]any{"provider": "desec", "name": "me.dedyn.io", "keep_pointed": true}}
	if code, body := home.do("PUT", "/api/settings/remote", want); code != 400 || !strings.Contains(body, "deSEC") {
		t.Errorf("no key: %d %s", code, body)
	}
	want["dns_token"] = "secret-token-1234"
	code2, body := home.do("PUT", "/api/settings/remote", want)
	if code2 != 200 || strings.Contains(body, "secret-token") || !strings.Contains(body, `"token_set": true`) || set.Verify != remote.CheckDNS {
		t.Fatalf("with key: %d %s", code2, body)
	}
	var v RemoteView
	json.Unmarshal([]byte(body), &v)
	if v.Handoff == nil || v.Handoff.From != "_acme-challenge.home.example.com" || v.Handoff.To != "_acme-challenge.me.dedyn.io" || v.Handoff.OK {
		t.Errorf("handoff %+v", v.Handoff)
	}
	// Saving again without the key keeps it.
	delete(want, "dns_token")
	if code, _ := home.do("PUT", "/api/settings/remote", want); code != 200 || !certs.HasDNSToken() {
		t.Errorf("kept: %d", code)
	}
	if code, body := home.do("POST", "/api/settings/remote/retry", nil); code != 200 {
		t.Errorf("retry: %d %s", code, body)
	}
}
