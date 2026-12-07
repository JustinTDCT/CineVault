package acme

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCA is a small ACME server: it checks every request's ES256
// signature, nonce and URL, fetches http-01 answers from the site, and
// issues certificates from its own CA.
type fakeCA struct {
	t       *testing.T
	srv     *httptest.Server
	site    string // where http-01 answers are fetched from
	mu      sync.Mutex
	nonces  map[string]bool
	n       int
	keys    map[string]*ecdsa.PublicKey // account URL -> key
	token   string
	valid   bool
	txt     func(domain string) string // what dns-01 checks see
	csr     *x509.CertificateRequest
	badOnce bool // answer badNonce once
	caKey   *ecdsa.PrivateKey
	caCert  *x509.Certificate
}

func newFakeCA(t *testing.T) *fakeCA {
	f := &fakeCA{t: t, nonces: map[string]bool{}, keys: map[string]*ecdsa.PublicKey{}, token: "tok-abc_123"}
	f.caKey, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Fake CA"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &f.caKey.PublicKey, f.caKey)
	f.caCert, _ = x509.ParseCertificate(der)
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCA) url(p string) string { return f.srv.URL + p }

func (f *fakeCA) nonce(w http.ResponseWriter) {
	f.mu.Lock()
	f.n++
	n := fmt.Sprintf("nonce-%d", f.n)
	f.nonces[n] = true
	f.mu.Unlock()
	w.Header().Set("Replay-Nonce", n)
}

func (f *fakeCA) problem(w http.ResponseWriter, code int, typ, detail string) {
	f.nonce(w)
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"type": "urn:ietf:params:acme:error:" + typ, "detail": detail})
}

func (f *fakeCA) json(w http.ResponseWriter, code int, v any) {
	f.nonce(w)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// verify checks a JWS and returns its payload and the account URL.
func (f *fakeCA) verify(w http.ResponseWriter, r *http.Request) (map[string]any, string, bool) {
	var jws struct{ Protected, Payload, Signature string }
	if err := json.NewDecoder(r.Body).Decode(&jws); err != nil {
		f.problem(w, 400, "malformed", "not JSON")
		return nil, "", false
	}
	ph, _ := base64.RawURLEncoding.DecodeString(jws.Protected)
	var h struct {
		Alg, Nonce, URL, Kid string
		JWK                  map[string]string `json:"jwk"`
	}
	json.Unmarshal(ph, &h)
	if h.Alg != "ES256" {
		f.problem(w, 400, "badSignatureAlgorithm", h.Alg)
		return nil, "", false
	}
	f.mu.Lock()
	ok := f.nonces[h.Nonce]
	delete(f.nonces, h.Nonce)
	bad := f.badOnce
	f.badOnce = false
	f.mu.Unlock()
	if !ok || bad {
		f.problem(w, 400, "badNonce", "used or unknown")
		return nil, "", false
	}
	if h.URL != f.url(r.URL.Path) {
		f.problem(w, 401, "unauthorized", "url "+h.URL)
		return nil, "", false
	}
	var key *ecdsa.PublicKey
	if h.Kid != "" {
		key = f.keys[h.Kid]
	} else if h.JWK != nil {
		x, _ := base64.RawURLEncoding.DecodeString(h.JWK["x"])
		y, _ := base64.RawURLEncoding.DecodeString(h.JWK["y"])
		key = &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
	}
	if key == nil {
		f.problem(w, 401, "accountDoesNotExist", "")
		return nil, "", false
	}
	sig, _ := base64.RawURLEncoding.DecodeString(jws.Signature)
	sum := sha256.Sum256([]byte(jws.Protected + "." + jws.Payload))
	if len(sig) != 64 || !ecdsa.Verify(key, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		f.problem(w, 403, "unauthorized", "bad signature")
		return nil, "", false
	}
	if h.Kid == "" {
		kid := f.url("/acct/1")
		f.keys[kid] = key
		h.Kid = kid
	}
	var payload map[string]any
	if jws.Payload != "" {
		b, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
		json.Unmarshal(b, &payload)
	}
	return payload, h.Kid, true
}

func (f *fakeCA) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/dir":
		json.NewEncoder(w).Encode(map[string]string{"newNonce": f.url("/nonce"), "newAccount": f.url("/acct"), "newOrder": f.url("/order")})
	case r.URL.Path == "/nonce":
		f.nonce(w)
	case r.URL.Path == "/acct":
		p, kid, ok := f.verify(w, r)
		if !ok {
			return
		}
		if p["termsOfServiceAgreed"] != true {
			f.problem(w, 400, "malformed", "terms")
			return
		}
		w.Header().Set("Location", kid)
		f.json(w, 201, map[string]string{"status": "valid"})
	case r.URL.Path == "/order":
		if _, _, ok := f.verify(w, r); !ok {
			return
		}
		w.Header().Set("Location", f.url("/order/1"))
		f.json(w, 201, map[string]any{"status": "pending", "authorizations": []string{f.url("/authz/1")}, "finalize": f.url("/finalize/1")})
	case r.URL.Path == "/authz/1":
		if _, _, ok := f.verify(w, r); !ok {
			return
		}
		status := "pending"
		if f.valid {
			status = "valid"
		}
		f.json(w, 200, map[string]any{"status": status, "identifier": map[string]string{"value": "media.example.com"},
			"challenges": []map[string]string{{"type": "dns-01", "url": f.url("/chal/dns"), "token": "x"}, {"type": "http-01", "url": f.url("/chal/1"), "token": f.token}}})
	case r.URL.Path == "/chal/dns":
		_, kid, ok := f.verify(w, r)
		if !ok {
			return
		}
		if f.txt != nil {
			f.valid = f.txt("media.example.com") == DNSValue("x."+Thumbprint(f.keys[kid]))
		}
		f.json(w, 200, map[string]string{"status": "processing"})
	case r.URL.Path == "/chal/1":
		_, kid, ok := f.verify(w, r)
		if !ok {
			return
		}
		// Fetch the answer as Let's Encrypt would.
		res, err := http.Get(f.site + ChallengePath + f.token)
		if err == nil {
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			f.valid = string(b) == f.token+"."+Thumbprint(f.keys[kid])
		}
		f.json(w, 200, map[string]string{"status": "processing"})
	case r.URL.Path == "/finalize/1":
		p, _, ok := f.verify(w, r)
		if !ok {
			return
		}
		der, _ := base64.RawURLEncoding.DecodeString(p["csr"].(string))
		csr, err := x509.ParseCertificateRequest(der)
		if err != nil || csr.CheckSignature() != nil {
			f.problem(w, 400, "badCSR", "")
			return
		}
		f.csr = csr
		f.json(w, 200, map[string]any{"status": "processing", "finalize": f.url("/finalize/1")})
	case r.URL.Path == "/order/1":
		if _, _, ok := f.verify(w, r); !ok {
			return
		}
		f.json(w, 200, map[string]any{"status": "valid", "certificate": f.url("/cert/1")})
	case r.URL.Path == "/cert/1":
		if _, _, ok := f.verify(w, r); !ok {
			return
		}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: f.csr.Subject, DNSNames: f.csr.DNSNames,
			NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(90 * 24 * time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		der, _ := x509.CreateCertificate(rand.Reader, tmpl, f.caCert, f.csr.PublicKey, f.caKey)
		f.nonce(w)
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: der})
		pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: f.caCert.Raw})
	default:
		http.NotFound(w, r)
	}
}

func TestObtain(t *testing.T) {
	ca := newFakeCA(t)
	// The site answering challenges.
	var mu sync.Mutex
	answers := map[string]string{}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if a, ok := answers[strings.TrimPrefix(r.URL.Path, ChallengePath)]; ok {
			io.WriteString(w, a)
			return
		}
		http.NotFound(w, r)
	}))
	defer site.Close()
	ca.site = site.URL
	ca.badOnce = true // the first request meets a stale nonce and retries

	acct, _ := NewKey()
	c := &Client{DirectoryURL: ca.url("/dir"), Key: acct, Contact: "j@example.com", Poll: time.Millisecond}
	certKey, _ := NewKey()
	served := 0
	chain, err := c.Obtain(context.Background(), []string{"media.example.com"}, certKey, func(token, keyAuth string) func() {
		mu.Lock()
		answers[token] = keyAuth
		served++
		mu.Unlock()
		return func() {
			mu.Lock()
			delete(answers, token)
			mu.Unlock()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if served != 1 || len(answers) != 0 {
		t.Errorf("challenge served %d times, %d left", served, len(answers))
	}
	// The chain makes a working key pair for the name.
	keyDER, _ := x509.MarshalECPrivateKey(certKey)
	pair, err := tls.X509KeyPair(chain, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(pair.Certificate[0])
	if leaf.DNSNames[0] != "media.example.com" || len(pair.Certificate) != 2 {
		t.Errorf("certificate %v, chain of %d", leaf.DNSNames, len(pair.Certificate))
	}

	// A wrong answer: the check fails and says so.
	ca2 := newFakeCA(t)
	ca2.site = site.URL
	c2 := &Client{DirectoryURL: ca2.url("/dir"), Key: acct, Poll: time.Millisecond}
	ca2.token = "other"
	_, err = c2.Obtain(context.Background(), []string{"media.example.com"}, certKey, func(token, keyAuth string) func() { return func() {} })
	if err == nil || !strings.Contains(err.Error(), "took too long") && !strings.Contains(err.Error(), "couldn't be checked") {
		t.Errorf("a failed check: %v", err)
	}
}

func TestObtainDNS(t *testing.T) {
	ca := newFakeCA(t)
	var mu sync.Mutex
	records := map[string]string{}
	ca.txt = func(d string) string { mu.Lock(); defer mu.Unlock(); return records[d] }
	acct, _ := NewKey()
	c := &Client{DirectoryURL: ca.url("/dir"), Key: acct, Poll: time.Millisecond}
	certKey, _ := NewKey()
	removed := false
	chain, err := c.ObtainDNS(context.Background(), []string{"media.example.com"}, certKey, func(_ context.Context, domain, value string) (func(), error) {
		mu.Lock()
		records[domain] = value
		mu.Unlock()
		return func() { removed = true }, nil
	})
	if err != nil || len(chain) == 0 || !removed {
		t.Fatalf("dns-01: %v, removed %v", err, removed)
	}
	if len(DNSValue("a.b")) != 43 {
		t.Error("the TXT value is base64url of SHA-256")
	}
	// A failure to publish is reported, not waited on.
	c2 := &Client{DirectoryURL: newFakeCA(t).url("/dir"), Key: acct, Poll: time.Millisecond}
	_, err = c2.ObtainDNS(context.Background(), []string{"media.example.com"}, certKey, func(context.Context, string, string) (func(), error) {
		return nil, errors.New("the DNS service said no")
	})
	if err == nil || !strings.Contains(err.Error(), "said no") {
		t.Errorf("publish failure: %v", err)
	}
}

func TestThumbprint(t *testing.T) {
	// RFC 7638's example is RSA; check ours is stable and padded instead.
	k, _ := NewKey()
	a, b := Thumbprint(&k.PublicKey), Thumbprint(&k.PublicKey)
	if a != b || len(a) != 43 {
		t.Errorf("thumbprint %q", a)
	}
	if j := JWK(&k.PublicKey); len(j["x"]) != 43 || len(j["y"]) != 43 {
		t.Errorf("jwk %v", j)
	}
}
