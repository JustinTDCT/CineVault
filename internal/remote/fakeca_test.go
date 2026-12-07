package remote

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/pkg/acme"
)

// fakeCA is a bare ACME server for dns-01: it doesn't check signatures,
// it reads the TXT value through answer, and issues from its own CA.
type fakeCA struct {
	srv    *httptest.Server
	mu     sync.Mutex
	thumb  string
	valid  bool
	answer func(domain string) string
	csr    *x509.CertificateRequest
	caKey  *ecdsa.PrivateKey
	caCert *x509.Certificate
}

func newCA(t *testing.T) *fakeCA {
	f := &fakeCA{}
	f.caKey, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Fake CA"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &f.caKey.PublicKey, f.caKey)
	f.caCert, _ = x509.ParseCertificate(der)
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCA) dir() string { return f.srv.URL + "/dir" }

func (f *fakeCA) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := func(p string) string { return f.srv.URL + p }
	w.Header().Set("Replay-Nonce", "n")
	js := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	var jws struct{ Protected, Payload string }
	var prot struct {
		JWK map[string]string `json:"jwk"`
	}
	payload := map[string]any{}
	if r.Method == http.MethodPost {
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &jws)
		p, _ := base64.RawURLEncoding.DecodeString(jws.Protected)
		json.Unmarshal(p, &prot)
		pl, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
		json.Unmarshal(pl, &payload)
	}
	switch r.URL.Path {
	case "/dir":
		js(200, map[string]string{"newNonce": u("/nonce"), "newAccount": u("/acct"), "newOrder": u("/order")})
	case "/nonce":
		w.WriteHeader(200)
	case "/acct":
		x, _ := base64.RawURLEncoding.DecodeString(prot.JWK["x"])
		y, _ := base64.RawURLEncoding.DecodeString(prot.JWK["y"])
		f.thumb = acme.Thumbprint(&ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)})
		w.Header().Set("Location", u("/acct/1"))
		js(201, map[string]string{"status": "valid"})
	case "/order":
		w.Header().Set("Location", u("/order/1"))
		js(201, map[string]any{"status": "pending", "authorizations": []string{u("/authz/1")}, "finalize": u("/finalize")})
	case "/authz/1":
		st := "pending"
		if f.valid {
			st = "valid"
		}
		js(200, map[string]any{"status": st, "identifier": map[string]string{"value": "home.example.com"},
			"challenges": []map[string]string{{"type": "dns-01", "url": u("/chal"), "token": "tk"}}})
	case "/chal":
		if f.answer != nil {
			f.valid = f.answer("home.example.com") == acme.DNSValue("tk."+f.thumb)
		}
		js(200, map[string]string{"status": "processing"})
	case "/finalize":
		der, _ := base64.RawURLEncoding.DecodeString(payload["csr"].(string))
		f.csr, _ = x509.ParseCertificateRequest(der)
		js(200, map[string]any{"status": "valid", "certificate": u("/cert")})
	case "/order/1":
		js(200, map[string]any{"status": "valid", "certificate": u("/cert")})
	case "/cert":
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: f.csr.DNSNames[0]}, DNSNames: f.csr.DNSNames,
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		der, _ := x509.CreateCertificate(rand.Reader, tmpl, f.caCert, f.csr.PublicKey, f.caKey)
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: der})
		pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: f.caCert.Raw})
	default:
		http.NotFound(w, r)
	}
}
