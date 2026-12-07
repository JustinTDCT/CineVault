package remote

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestDNSSettings(t *testing.T) {
	s := Settings{Mode: ModeLetsEncrypt, Address: "home.example.com", DNS: DNSSettings{Provider: DNSDuckDNS, Name: " JustinCV "}}
	if err := s.Check(); err != nil || s.DNS.Name != "justincv.duckdns.org" || s.Verify != CheckDNS {
		t.Fatalf("duck: %v %+v", err, s)
	}
	if from, to := s.Handoff(); from != "_acme-challenge.home.example.com" || to != "_acme-challenge.justincv.duckdns.org" {
		t.Errorf("handoff %s → %s", from, to)
	}
	s.Address = "justincv.duckdns.org"
	if from, _ := s.Handoff(); from != "" {
		t.Error("the free name itself needs no hand-off")
	}
	s = Settings{Mode: ModeLetsEncrypt, Address: "a.example.com", Verify: CheckDNS}
	if err := s.Check(); err == nil || !strings.Contains(err.Error(), "DNS service") {
		t.Errorf("dns without a service: %v", err)
	}
	s = Settings{Mode: ModeLetsEncrypt, Address: "a.example.com", DNS: DNSSettings{Provider: DNSDeSEC, Name: "nodot"}}
	if err := s.Check(); err == nil {
		t.Error("a deSEC name needs a dot")
	}
	// Self-signed keeps the DNS service for dynamic DNS but checks nothing.
	s = Settings{Mode: ModeSelfSigned, Verify: CheckDNS, DNS: DNSSettings{Provider: DNSDeSEC, Name: "me.dedyn.io", KeepPointed: true}}
	if err := s.Check(); err != nil || s.Verify != "" || !s.DNS.KeepPointed {
		t.Errorf("self-signed: %v %+v", err, s)
	}
}

func TestDeSEC(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Token tok" {
			w.WriteHeader(401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.RequestURI()+" "+string(b))
		switch {
		case strings.HasPrefix(r.URL.Path, "/check"):
			io.WriteString(w, "203.0.113.9\n")
		case strings.HasPrefix(r.URL.Path, "/update"):
			io.WriteString(w, "good")
		default:
			w.Write([]byte("[]"))
		}
	}))
	defer srv.Close()
	deSECAPI, deSECUpdate, deSECCheckIP = srv.URL+"/api", srv.URL+"/update", srv.URL+"/check"
	svc, _ := NewDNSService(DNSSettings{Provider: DNSDeSEC, Name: "me.dedyn.io"}, "tok", nil)
	ctx := context.Background()
	if err := svc.SetTXT(ctx, "abc"); err != nil {
		t.Fatal(err)
	}
	svc.ClearTXT(ctx)
	ip, err := svc.Point(ctx)
	if err != nil || ip != "203.0.113.9" {
		t.Fatalf("point %q %v", ip, err)
	}
	var set []map[string]any
	json.Unmarshal([]byte(strings.SplitN(calls[0], " ", 3)[2]), &set)
	if !strings.HasPrefix(calls[0], "PATCH /api/domains/me.dedyn.io/rrsets/") || set[0]["subname"] != "_acme-challenge" || set[0]["records"].([]any)[0] != `"abc"` {
		t.Errorf("set: %s", calls[0])
	}
	if !strings.Contains(calls[1], `"records":[]`) {
		t.Errorf("clear: %s", calls[1])
	}
	if !strings.Contains(calls[3], "hostname=me.dedyn.io") || !strings.Contains(calls[3], "myipv4=203.0.113.9") {
		t.Errorf("update: %s", calls[3])
	}
	bad, _ := NewDNSService(DNSSettings{Provider: DNSDeSEC, Name: "me.dedyn.io"}, "wrong", nil)
	if err := bad.SetTXT(ctx, "x"); err == nil || !strings.Contains(err.Error(), "turned the key down") {
		t.Errorf("bad key: %v", err)
	}
}

func TestDuckDNS(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		got = append(got, r.URL.RawQuery)
		if q.Get("token") != "tok" || q.Get("domains") != "me" {
			io.WriteString(w, "KO")
			return
		}
		io.WriteString(w, "OK\n198.51.100.4\n\nUPDATED")
	}))
	defer srv.Close()
	duckUpdate = srv.URL
	ctx := context.Background()
	svc, _ := NewDNSService(DNSSettings{Provider: DNSDuckDNS, Name: "me.duckdns.org"}, "tok", nil)
	if err := svc.SetTXT(ctx, "v1"); err != nil || !strings.Contains(got[0], "txt=v1") {
		t.Fatalf("set %v %v", err, got)
	}
	if ip, err := svc.Point(ctx); err != nil || ip != "198.51.100.4" {
		t.Errorf("point %q %v", ip, err)
	}
	bad, _ := NewDNSService(DNSSettings{Provider: DNSDuckDNS, Name: "me.duckdns.org"}, "nope", nil)
	err := bad.SetTXT(ctx, "v")
	if err == nil || strings.Contains(err.Error(), "nope") {
		t.Errorf("a refusal, without the key in it: %v", err)
	}
	if _, err := NewDNSService(DNSSettings{Provider: DNSDuckDNS, Name: "me.duckdns.org"}, "", nil); err == nil {
		t.Error("no key")
	}
}

// fakeDNS records what Certs asks of it.
type fakeDNS struct {
	mu      sync.Mutex
	txt     string
	cleared bool
	ip      string
	fail    error
}

func (f *fakeDNS) SetTXT(_ context.Context, v string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.txt = v
	return f.fail
}
func (f *fakeDNS) ClearTXT(context.Context) error {
	f.mu.Lock()
	f.cleared = true
	f.mu.Unlock()
	return nil
}
func (f *fakeDNS) Point(context.Context) (string, error) {
	if f.fail != nil {
		return "", f.fail
	}
	return f.ip, nil
}
func (f *fakeDNS) Servers(context.Context) ([]string, error) { return nil, nil }

func TestCertsDNSCheck(t *testing.T) {
	ca := newCA(t)
	dir := t.TempDir()
	dns := &fakeDNS{ip: "203.0.113.9"}
	var handoff [2]string
	c := &Certs{Dir: dir, ACMEDirectory: ca.dir(),
		NewDNS: func(d DNSSettings, token string) (DNSService, error) {
			if token != "tok" {
				return nil, errors.New("no key")
			}
			return dns, nil
		},
		TXTSeen: func(_ context.Context, _ DNSService, name, value string) error {
			ca.answer = func(domain string) string { return value } // what Let's Encrypt reads
			if name != "_acme-challenge.me.dedyn.io" {
				t.Errorf("waited at %s", name)
			}
			return nil
		},
		Handoff: func(_ context.Context, from, to string) error { handoff = [2]string{from, to}; return nil },
	}
	s := Settings{Mode: ModeLetsEncrypt, Address: "home.example.com", DNS: DNSSettings{Provider: DNSDeSEC, Name: "me.dedyn.io", KeepPointed: true}}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	c.Apply(s)
	if err := c.Renew(context.Background(), true); err == nil || !strings.Contains(err.Error(), "no key") {
		t.Fatalf("without a key: %v", err)
	}
	if err := c.SetDNSToken(" tok \n"); err != nil || !c.HasDNSToken() {
		t.Fatal(err)
	}
	if err := c.Renew(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if handoff != [2]string{"_acme-challenge.home.example.com", "_acme-challenge.me.dedyn.io"} || !dns.cleared {
		t.Errorf("handoff %v, cleared %v", handoff, dns.cleared)
	}
	info := c.Info()
	if info.Source != ModeLetsEncrypt || info.Names[0] != "home.example.com" {
		t.Errorf("info %+v", info)
	}
	cert, _ := c.GetCertificate(&tls.ClientHelloInfo{})
	if leaf, _ := x509.ParseCertificate(cert.Certificate[0]); leaf.DNSNames[0] != "home.example.com" {
		t.Error("serving the new certificate")
	}
	// Dynamic DNS.
	if err := c.PointNow(context.Background()); err != nil || c.PublicIP() != "203.0.113.9" || c.DNSStatus().Error != "" || !c.DNSStatus().TokenSet {
		t.Errorf("point: %v %+v", err, c.DNSStatus())
	}
	dns.fail = errors.New("deSEC asks to wait")
	c.PointNow(context.Background())
	if c.DNSStatus().Error == "" || c.PublicIP() != "203.0.113.9" {
		t.Errorf("a failure keeps the last address: %+v", c.DNSStatus())
	}
	c.SetDNSToken("")
	if c.HasDNSToken() {
		t.Error("key removed")
	}
}
