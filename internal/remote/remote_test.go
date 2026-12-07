package remote

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/pkg/acme"
)

func TestCheck(t *testing.T) {
	s := Settings{Mode: ModeLetsEncrypt, Address: "https://media.example.com:8443/", HomeNetworks: []string{" 100.64.0.0/10 "}}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if s.Address != "media.example.com" || s.Port != 8443 || s.HTTPSPort != DefaultHTTPSPort || s.HomeNetworks[0] != "100.64.0.0/10" {
		t.Errorf("tidied %+v", s)
	}
	if s.URL() != "https://media.example.com:8443/" {
		t.Errorf("url %s", s.URL())
	}
	s.Port = 443
	if s.URL() != "https://media.example.com/" {
		t.Errorf("url on 443 %s", s.URL())
	}
	for _, bad := range []Settings{
		{Mode: ModeLetsEncrypt},
		{Mode: ModeLetsEncrypt, Address: "203.0.113.7"}, // Let's Encrypt doesn't do IPs
		{Mode: ModeLetsEncrypt, Address: "media"},
		{Mode: "magic"},
		{Mode: ModeSelfSigned, HomeNetworks: []string{"not an address"}},
		{Mode: ModeSelfSigned, HTTPSPort: 8480, ACMEPort: 8480},
	} {
		if err := bad.Check(); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	ip := Settings{Mode: ModeSelfSigned, Address: "203.0.113.7"}
	if err := ip.Check(); err != nil || !ip.AddressIsIP() {
		t.Errorf("self-signed for an IP: %v", err)
	}
}

func TestHomeAndVisitors(t *testing.T) {
	s := Settings{HomeNetworks: []string{"100.64.0.0/10", "203.0.113.9"}, TrustedProxies: []string{"10.0.0.5"}}
	for addr, home := range map[string]bool{
		"192.168.1.20": true, "10.150.125.60": true, "172.20.1.1": true, "127.0.0.1": true, "::1": true, "fd00::1": true,
		"100.101.1.1": true, "203.0.113.9": true, "8.8.8.8": false, "203.0.113.10": false, "2001:db8::1": false, "::ffff:192.168.1.5": true,
	} {
		if got := s.IsHome(netip.MustParseAddr(addr)); got != home {
			t.Errorf("%s home=%v", addr, got)
		}
	}
	req := func(remote string, hdr map[string]string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		return r
	}
	// Straight in from outside, over HTTP.
	v := s.VisitorOf(req("8.8.8.8:5555", map[string]string{"X-Forwarded-For": "192.168.1.2"}))
	if v.Addr.String() != "8.8.8.8" || v.Home || v.HTTPS {
		t.Errorf("direct: %+v (a header from outside isn't believed)", v)
	}
	// Through the trusted proxy: the real visitor, and HTTPS as it says.
	v = s.VisitorOf(req("10.0.0.5:4444", map[string]string{"X-Forwarded-For": "1.2.3.4, 8.8.4.4", "X-Forwarded-Proto": "https"}))
	if v.Addr.String() != "8.8.4.4" || v.Home || !v.HTTPS {
		t.Errorf("proxied: %+v", v)
	}
	// A proxy not on the list is the visitor itself (home, here).
	v = s.VisitorOf(req("10.0.0.6:4444", map[string]string{"X-Forwarded-For": "8.8.4.4"}))
	if v.Addr.String() != "10.0.0.6" || !v.Home {
		t.Errorf("untrusted proxy: %+v", v)
	}
}

func TestSelfSignedAndUpload(t *testing.T) {
	c := &Certs{Dir: t.TempDir()}
	if err := c.Apply(Settings{Mode: ModeSelfSigned, Address: "203.0.113.7"}.Defaulted()); err != nil {
		t.Fatal(err)
	}
	info := c.Info()
	if info.Source != ModeSelfSigned || !strings.Contains(strings.Join(info.Names, ","), "203.0.113.7") || info.NotAfter.Before(time.Now().Add(700*24*time.Hour)) {
		t.Errorf("self-signed %+v", info)
	}
	first, _ := c.GetCertificate(nil)
	// Applied again: the same certificate, not a new one.
	c.Apply(Settings{Mode: ModeSelfSigned, Address: "203.0.113.7"}.Defaulted())
	again, _ := c.GetCertificate(nil)
	if string(first.Certificate[0]) != string(again.Certificate[0]) {
		t.Error("made a new certificate for the same address")
	}

	// Upload: a mismatched pair is refused, a good one kept.
	certPEM, keyPEM := testCert(t, "media.example.com", time.Now().Add(90*24*time.Hour))
	_, otherKey := testCert(t, "x", time.Now().Add(time.Hour))
	if _, err := c.Upload(certPEM, otherKey); err == nil {
		t.Error("a mismatched pair accepted")
	}
	oldCert, oldKey := testCert(t, "old.example.com", time.Now().Add(-time.Hour))
	if _, err := c.Upload(oldCert, oldKey); err == nil || !strings.Contains(err.Error(), "ended") {
		t.Errorf("an ended certificate: %v", err)
	}
	if _, err := c.Upload(certPEM, keyPEM); err != nil {
		t.Fatal(err)
	}
	if err := c.Apply(Settings{Mode: ModeUpload}.Defaulted()); err != nil {
		t.Fatal(err)
	}
	if info := c.Info(); info.Source != ModeUpload || info.Names[0] != "media.example.com" {
		t.Errorf("uploaded %+v", info)
	}
	// Let's Encrypt with no certificate yet: none in use until Renew.
	c.Apply(Settings{Mode: ModeLetsEncrypt, Address: "media.example.com"}.Defaulted())
	if _, err := c.GetCertificate(nil); err == nil {
		t.Error("a certificate before Let's Encrypt gave one")
	}
	// Challenges are answered while they last.
	done := c.solve("tok", "tok.thumb")
	h := c.ChallengeHandler(http.NotFoundHandler())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", acme.ChallengePath+"tok", nil))
	if w.Body.String() != "tok.thumb" {
		t.Errorf("challenge answer %q", w.Body.String())
	}
	done()
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", acme.ChallengePath+"tok", nil))
	if w.Code != 404 {
		t.Errorf("challenge after it ended: %d", w.Code)
	}
}

func testCert(t *testing.T, name string, until time.Time) ([]byte, []byte) {
	t.Helper()
	key, _ := acme.NewKey()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: until.Add(-48 * time.Hour), NotAfter: until}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kpem, _ := keyToPEM(key)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), kpem
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestListeners(t *testing.T) {
	certs := &Certs{Dir: t.TempDir()}
	l := &Listeners{Certs: certs, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello tls=%v", r.TLS != nil)
	})}
	defer l.Close()
	s := Settings{Mode: ModeSelfSigned, HTTPSPort: freePort(t), ACMEPort: freePort(t)}.Defaulted()
	if err := certs.Apply(s); err != nil {
		t.Fatal(err)
	}
	l.Apply(s)
	st := l.Status()
	if st.HTTPS == "" || st.HTTPSErr != "" || st.ACME != "" {
		t.Fatalf("status %+v", st)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 5 * time.Second}
	res, err := client.Get(fmt.Sprintf("https://127.0.0.1:%d/", s.HTTPSPort))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(b) != "hello tls=true" {
		t.Errorf("answer %q", b)
	}
	// Let's Encrypt: the check port answers challenges and sends the rest to HTTPS.
	s.Mode, s.Address = ModeLetsEncrypt, "media.example.com"
	l.Apply(s)
	if st := l.Status(); st.ACME == "" || st.HTTPS == "" {
		t.Fatalf("status %+v", st)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 5 * time.Second}
	res, err = noFollow.Get(fmt.Sprintf("http://127.0.0.1:%d/guide", s.ACMEPort))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if loc := res.Header.Get("Location"); res.StatusCode != 301 || loc != fmt.Sprintf("https://media.example.com:%d/guide", s.HTTPSPort) {
		t.Errorf("redirect %d %s", res.StatusCode, loc)
	}
	// A port in use is reported, not fatal.
	busy, _ := net.Listen("tcp", ":0")
	defer busy.Close()
	s2 := s
	s2.Mode, s2.HTTPSPort = ModeSelfSigned, busy.Addr().(*net.TCPAddr).Port
	l.Apply(s2)
	if st := l.Status(); st.HTTPSErr == "" || st.ACME != "" {
		t.Errorf("busy port: %+v", st)
	}
	// Off: everything stops.
	l.Apply(Settings{Mode: ModeOff}.Defaulted())
	if st := l.Status(); st.HTTPS != "" || st.ACME != "" {
		t.Errorf("off: %+v", st)
	}
	if _, err := client.Get(fmt.Sprintf("https://127.0.0.1:%d/", s.HTTPSPort)); err == nil {
		t.Error("still answering after off")
	}
}
