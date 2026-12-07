// Package acme gets certificates from Let's Encrypt (or any ACME server,
// RFC 8555) with the http-01 or dns-01 challenge, using only the standard library.
//
// The flow: an account (one ECDSA P-256 key, kept by the caller), a new
// order for the names, for each name an http-01 challenge answered by the
// caller's web server at /.well-known/acme-challenge/<token>, then a CSR
// for the certificate key, and the certificate chain to download.
package acme

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"
)

// Let's Encrypt's directories.
const (
	LetsEncrypt        = "https://acme-v02.api.letsencrypt.org/directory"
	LetsEncryptStaging = "https://acme-staging-v02.api.letsencrypt.org/directory"
)

// ChallengePath is where an http-01 answer is served.
const ChallengePath = "/.well-known/acme-challenge/"

// Client talks to one ACME server with one account key.
type Client struct {
	DirectoryURL string
	Key          *ecdsa.PrivateKey // the account key (P-256)
	Contact      string            // an email, optional
	HTTP         *http.Client      // nil: a client with a 30 s timeout
	// Poll is how long to wait between status checks (default 2 s).
	Poll time.Duration

	dir   directory
	nonce string
	kid   string
}

type directory struct {
	NewNonce   string `json:"newNonce"`
	NewAccount string `json:"newAccount"`
	NewOrder   string `json:"newOrder"`
}

// Problem is an error the ACME server sent (RFC 7807).
type Problem struct {
	Type   string `json:"type"`
	Detail string `json:"detail"`
	Status int    `json:"status"`
}

func (p *Problem) Error() string {
	t := strings.TrimPrefix(p.Type, "urn:ietf:params:acme:error:")
	if p.Detail != "" {
		return fmt.Sprintf("%s: %s", t, p.Detail)
	}
	return t
}

// Solver answers an http-01 challenge: serve keyAuth at
// /.well-known/acme-challenge/<token> until the returned func is called.
type Solver func(token, keyAuth string) (done func())

// DNSSolver answers a dns-01 challenge for domain: publish value as a TXT
// record at _acme-challenge.<domain> (or wherever that name points by
// CNAME), and return once it can be seen, with a func that removes it.
type DNSSolver func(ctx context.Context, domain, value string) (done func(), err error)

// DNSValue is the TXT value a dns-01 challenge wants for keyAuth.
func DNSValue(keyAuth string) string {
	h := sha256.Sum256([]byte(keyAuth))
	return b64(h[:])
}

// challenger is one way of proving a name: its ACME type and how it's
// published.
type challenger struct {
	typ     string
	present func(ctx context.Context, domain, token, keyAuth string) (func(), error)
}

func httpChallenger(solve Solver) challenger {
	return challenger{"http-01", func(_ context.Context, _, token, keyAuth string) (func(), error) {
		return solve(token, keyAuth), nil
	}}
}

func dnsChallenger(solve DNSSolver) challenger {
	return challenger{"dns-01", func(ctx context.Context, domain, _, keyAuth string) (func(), error) {
		return solve(ctx, domain, DNSValue(keyAuth))
	}}
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// pad is a big-endian number in exactly n bytes.
func pad(x *big.Int, n int) []byte {
	b := x.Bytes()
	if len(b) >= n {
		return b
	}
	out := make([]byte, n)
	copy(out[n-len(b):], b)
	return out
}

// JWK is the account key's public JSON Web Key.
func JWK(k *ecdsa.PublicKey) map[string]string {
	return map[string]string{"crv": "P-256", "kty": "EC", "x": b64(pad(k.X, 32)), "y": b64(pad(k.Y, 32))}
}

// Thumbprint is the key's RFC 7638 thumbprint, base64url.
func Thumbprint(k *ecdsa.PublicKey) string {
	j := JWK(k)
	// Members in lexicographic order, no spaces (RFC 7638 §3).
	s := fmt.Sprintf(`{"crv":"%s","kty":"%s","x":"%s","y":"%s"}`, j["crv"], j["kty"], j["x"], j["y"])
	sum := sha256.Sum256([]byte(s))
	return b64(sum[:])
}

// NewKey makes an account or certificate key.
func NewKey() (*ecdsa.PrivateKey, error) { return ecdsa.GenerateKey(elliptic.P256(), rand.Reader) }

func (c *Client) discover(ctx context.Context) error {
	if c.dir.NewOrder != "" {
		return nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.DirectoryURL, nil)
	res, err := c.http().Do(req)
	if err != nil {
		return fmt.Errorf("reach the certificate authority: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the certificate authority's directory answered %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&c.dir)
}

func (c *Client) newNonce(ctx context.Context) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodHead, c.dir.NewNonce, nil)
	res, err := c.http().Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	c.nonce = res.Header.Get("Replay-Nonce")
	if c.nonce == "" {
		return errors.New("the certificate authority sent no nonce")
	}
	return nil
}

// post sends a JWS-signed request (payload nil: POST-as-GET) and decodes
// the answer into out (if not nil). It retries once on a bad nonce.
func (c *Client) post(ctx context.Context, url string, payload any, out any) (*http.Response, []byte, error) {
	for try := 0; ; try++ {
		if c.nonce == "" {
			if err := c.newNonce(ctx); err != nil {
				return nil, nil, err
			}
		}
		body, err := c.sign(url, payload)
		if err != nil {
			return nil, nil, err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/jose+json")
		res, err := c.http().Do(req)
		if err != nil {
			return nil, nil, err
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		res.Body.Close()
		if err != nil {
			return nil, nil, err
		}
		c.nonce = res.Header.Get("Replay-Nonce")
		if res.StatusCode >= 400 {
			p := &Problem{Status: res.StatusCode}
			_ = json.Unmarshal(data, p)
			if p.Type == "urn:ietf:params:acme:error:badNonce" && try == 0 {
				continue
			}
			if p.Type == "" {
				p.Detail = fmt.Sprintf("answered %d", res.StatusCode)
			}
			return res, data, p
		}
		if out != nil && len(data) > 0 && strings.Contains(res.Header.Get("Content-Type"), "json") {
			if err := json.Unmarshal(data, out); err != nil {
				return res, data, err
			}
		}
		return res, data, nil
	}
}

// sign makes the flattened JWS (ES256): the account key's JWK until the
// account is known, its URL (kid) after.
func (c *Client) sign(url string, payload any) ([]byte, error) {
	protected := map[string]any{"alg": "ES256", "nonce": c.nonce, "url": url}
	if c.kid != "" {
		protected["kid"] = c.kid
	} else {
		protected["jwk"] = JWK(&c.Key.PublicKey)
	}
	ph, err := json.Marshal(protected)
	if err != nil {
		return nil, err
	}
	pl := ""
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		pl = b64(b)
	}
	signing := b64(ph) + "." + pl
	sum := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, c.Key, sum[:])
	if err != nil {
		return nil, err
	}
	sig := append(pad(r, 32), pad(s, 32)...)
	c.nonce = "" // each nonce is used once
	return json.Marshal(map[string]string{"protected": b64(ph), "payload": pl, "signature": b64(sig)})
}

// Register finds or makes the account for the key.
func (c *Client) Register(ctx context.Context) error {
	if err := c.discover(ctx); err != nil {
		return err
	}
	if c.kid != "" {
		return nil
	}
	req := map[string]any{"termsOfServiceAgreed": true}
	if c.Contact != "" {
		req["contact"] = []string{"mailto:" + c.Contact}
	}
	res, _, err := c.post(ctx, c.dir.NewAccount, req, nil)
	if err != nil {
		return fmt.Errorf("register with the certificate authority: %w", err)
	}
	c.kid = res.Header.Get("Location")
	if c.kid == "" {
		return errors.New("the certificate authority gave no account address")
	}
	return nil
}

type order struct {
	Status         string   `json:"status"`
	Authorizations []string `json:"authorizations"`
	Finalize       string   `json:"finalize"`
	Certificate    string   `json:"certificate"`
	Error          *Problem `json:"error"`
}

type authz struct {
	Status     string `json:"status"`
	Identifier struct {
		Value string `json:"value"`
	} `json:"identifier"`
	Challenges []struct {
		Type   string   `json:"type"`
		URL    string   `json:"url"`
		Token  string   `json:"token"`
		Status string   `json:"status"`
		Error  *Problem `json:"error"`
	} `json:"challenges"`
}

func (c *Client) poll() time.Duration {
	if c.Poll > 0 {
		return c.Poll
	}
	return 2 * time.Second
}

func (c *Client) wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(c.poll()):
		return nil
	}
}

// Obtain gets a certificate for the names, signed for certKey, answering
// each http-01 challenge with solve. It returns the chain as PEM.
func (c *Client) Obtain(ctx context.Context, names []string, certKey crypto.Signer, solve Solver) ([]byte, error) {
	return c.obtain(ctx, names, certKey, httpChallenger(solve))
}

// ObtainDNS is Obtain with dns-01 checks: nothing needs to reach this
// machine from outside.
func (c *Client) ObtainDNS(ctx context.Context, names []string, certKey crypto.Signer, solve DNSSolver) ([]byte, error) {
	return c.obtain(ctx, names, certKey, dnsChallenger(solve))
}

func (c *Client) obtain(ctx context.Context, names []string, certKey crypto.Signer, solve challenger) ([]byte, error) {
	if len(names) == 0 {
		return nil, errors.New("no names to get a certificate for")
	}
	if err := c.Register(ctx); err != nil {
		return nil, err
	}
	ids := make([]map[string]string, len(names))
	for i, n := range names {
		ids[i] = map[string]string{"type": "dns", "value": n}
	}
	var o order
	res, _, err := c.post(ctx, c.dir.NewOrder, map[string]any{"identifiers": ids}, &o)
	if err != nil {
		return nil, fmt.Errorf("ask for a certificate: %w", err)
	}
	orderURL := res.Header.Get("Location")

	thumb := Thumbprint(&c.Key.PublicKey)
	for _, url := range o.Authorizations {
		if err := c.authorize(ctx, url, thumb, solve); err != nil {
			return nil, err
		}
	}

	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: names[0]}, DNSNames: names}, certKey)
	if err != nil {
		return nil, err
	}
	if _, _, err := c.post(ctx, o.Finalize, map[string]string{"csr": b64(csr)}, &o); err != nil {
		return nil, fmt.Errorf("finish the certificate: %w", err)
	}
	for i := 0; o.Status != "valid"; i++ {
		if o.Status == "invalid" || i > 60 {
			if o.Error != nil {
				return nil, fmt.Errorf("the certificate wasn't issued: %w", o.Error)
			}
			return nil, fmt.Errorf("the certificate wasn't issued (order %s)", o.Status)
		}
		if err := c.wait(ctx); err != nil {
			return nil, err
		}
		if _, _, err := c.post(ctx, orderURL, nil, &o); err != nil {
			return nil, err
		}
	}
	_, pem, err := c.post(ctx, o.Certificate, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("download the certificate: %w", err)
	}
	return pem, nil
}

func (c *Client) authorize(ctx context.Context, url, thumb string, solve challenger) error {
	var a authz
	if _, _, err := c.post(ctx, url, nil, &a); err != nil {
		return err
	}
	if a.Status == "valid" {
		return nil
	}
	ch := -1
	for i, x := range a.Challenges {
		if x.Type == solve.typ {
			ch = i
		}
	}
	if ch < 0 {
		return fmt.Errorf("%s: the certificate authority offered no %s check", a.Identifier.Value, solve.typ)
	}
	chal := a.Challenges[ch]
	done, err := solve.present(ctx, a.Identifier.Value, chal.Token, chal.Token+"."+thumb)
	if err != nil {
		return fmt.Errorf("%s: %w", a.Identifier.Value, err)
	}
	defer done()
	if _, _, err := c.post(ctx, chal.URL, map[string]any{}, nil); err != nil {
		return fmt.Errorf("start the check for %s: %w", a.Identifier.Value, err)
	}
	for i := 0; ; i++ {
		if err := c.wait(ctx); err != nil {
			return err
		}
		if _, _, err := c.post(ctx, url, nil, &a); err != nil {
			return err
		}
		switch a.Status {
		case "valid":
			return nil
		case "invalid":
			for _, x := range a.Challenges {
				if x.Type == solve.typ && x.Error != nil {
					return fmt.Errorf("%s couldn't be checked: %w", a.Identifier.Value, x.Error)
				}
			}
			return fmt.Errorf("%s couldn't be checked", a.Identifier.Value)
		}
		if i > 60 {
			return fmt.Errorf("%s: the check took too long", a.Identifier.Value)
		}
	}
}
