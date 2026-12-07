package remote

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JustinTDCT/CineVault/pkg/acme"
)

// CertInfo is the certificate in use, for the page.
type CertInfo struct {
	Source   string    `json:"source"` // letsencrypt, upload, selfsigned, or "" for none
	Names    []string  `json:"names,omitempty"`
	Issuer   string    `json:"issuer,omitempty"`
	NotAfter time.Time `json:"not_after,omitzero"`
	// Error is the last thing that went wrong getting or loading one;
	// Working is set while Let's Encrypt is being asked.
	Error   string    `json:"error,omitempty"`
	TriedAt time.Time `json:"tried_at,omitzero"`
	Working bool      `json:"working,omitempty"`
}

// Certs keeps the certificate HTTPS uses, in Dir (mode 700): made here,
// uploaded, or from Let's Encrypt (renewed 30 days before it ends).
type Certs struct {
	Dir string
	Log *slog.Logger
	// ACMEDirectory overrides Let's Encrypt's address (tests).
	ACMEDirectory string
	// Handoff checks a CNAME is in place (tests replace it).
	Handoff func(ctx context.Context, from, to string) error
	// Now is the clock (tests).
	Now func() time.Time
	// NewDNS makes the DNS service from its settings and key, and TXTSeen
	// waits for a check record to be visible (tests replace both).
	NewDNS  func(d DNSSettings, token string) (DNSService, error)
	TXTSeen func(ctx context.Context, svc DNSService, name, value string) error

	mu         sync.Mutex
	cert       *tls.Certificate
	info       CertInfo
	settings   Settings
	challenges map[string]string
	obtaining  bool
	dns        DNSInfo
}

func (c *Certs) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Certs) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}

func (c *Certs) path(name string) string { return filepath.Join(c.Dir, name) }

// Info is the certificate in use.
func (c *Certs) Info() CertInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// GetCertificate is tls.Config's: the certificate in use.
func (c *Certs) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cert == nil {
		return nil, errors.New("no certificate yet")
	}
	return c.cert, nil
}

func (c *Certs) use(cert *tls.Certificate, source string) {
	leaf, _ := x509.ParseCertificate(cert.Certificate[0])
	cert.Leaf = leaf
	info := CertInfo{Source: source}
	if leaf != nil {
		info.Names = leaf.DNSNames
		for _, ip := range leaf.IPAddresses {
			info.Names = append(info.Names, ip.String())
		}
		info.Issuer = leaf.Issuer.CommonName
		if len(leaf.Issuer.Organization) > 0 {
			info.Issuer = strings.TrimSpace(leaf.Issuer.Organization[0] + " " + leaf.Issuer.CommonName)
		}
		info.NotAfter = leaf.NotAfter
	}
	c.mu.Lock()
	c.cert, c.info = cert, info
	c.mu.Unlock()
}

func (c *Certs) fail(source string, err error) {
	c.mu.Lock()
	c.info.Error = err.Error()
	c.info.TriedAt = c.now()
	if c.cert == nil {
		c.info.Source = source
	}
	c.mu.Unlock()
}

// Apply loads (or makes) the certificate the settings call for. Let's
// Encrypt's is loaded if there is one; Renew gets it.
func (c *Certs) Apply(s Settings) error {
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return err
	}
	c.mu.Lock()
	c.settings = s
	c.mu.Unlock()
	switch s.Mode {
	case ModeSelfSigned:
		return c.selfSigned(s)
	case ModeUpload:
		cert, err := tls.LoadX509KeyPair(c.path("uploaded.crt"), c.path("uploaded.key"))
		if err != nil {
			err = errors.New("No certificate uploaded yet.")
			c.fail(ModeUpload, err)
			return err
		}
		c.use(&cert, ModeUpload)
	case ModeLetsEncrypt:
		cert, err := tls.LoadX509KeyPair(c.path("letsencrypt.crt"), c.path("letsencrypt.key"))
		if err == nil && c.fits(&cert, s) {
			c.use(&cert, ModeLetsEncrypt)
		} else {
			c.mu.Lock()
			c.cert, c.info = nil, CertInfo{Source: ModeLetsEncrypt}
			c.mu.Unlock()
		}
	default:
		c.mu.Lock()
		c.cert, c.info = nil, CertInfo{}
		c.mu.Unlock()
	}
	return nil
}

// fits: a Let's Encrypt certificate for the domain (from the right
// service) that has more than 30 days left.
func (c *Certs) fits(cert *tls.Certificate, s Settings) bool {
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil || !slices.Contains(leaf.DNSNames, s.Address) {
		return false
	}
	var meta struct{ Staging bool }
	if b, err := os.ReadFile(c.path("letsencrypt.json")); err == nil {
		_ = json.Unmarshal(b, &meta)
	}
	return meta.Staging == s.Staging && leaf.NotAfter.Sub(c.now()) > 30*24*time.Hour
}

// selfSigned loads the certificate made here, or makes one (for two years)
// when there's none or the address changed.
func (c *Certs) selfSigned(s Settings) error {
	names := selfSignedNames(s.Address)
	if cert, err := tls.LoadX509KeyPair(c.path("selfsigned.crt"), c.path("selfsigned.key")); err == nil {
		leaf, _ := x509.ParseCertificate(cert.Certificate[0])
		have := append(append([]string{}, leaf.DNSNames...), ipStrings(leaf.IPAddresses)...)
		slices.Sort(have)
		want := append([]string{}, names...)
		slices.Sort(want)
		if slices.Equal(have, want) && leaf.NotAfter.Sub(c.now()) > 30*24*time.Hour {
			c.use(&cert, ModeSelfSigned)
			return nil
		}
	}
	key, err := acme.NewKey()
	if err != nil {
		return err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(c.now().UnixNano()),
		Subject:      pkix.Name{CommonName: names[0], Organization: []string{"CineVault (self-signed)"}},
		NotBefore:    c.now().Add(-time.Hour),
		NotAfter:     c.now().Add(2 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM, err := keyToPEM(key)
	if err != nil {
		return err
	}
	if err := writeSecret(c.path("selfsigned.crt"), certPEM); err != nil {
		return err
	}
	if err := writeSecret(c.path("selfsigned.key"), keyPEM); err != nil {
		return err
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return err
	}
	c.use(&cert, ModeSelfSigned)
	c.log().Info("https: made a self-signed certificate", "names", names)
	return nil
}

// selfSignedNames: the address, the machine's name, and localhost.
func selfSignedNames(address string) []string {
	var names []string
	add := func(n string) {
		if n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	add(address)
	if h, err := os.Hostname(); err == nil {
		add(h)
	}
	add("localhost")
	add("127.0.0.1")
	return names
}

func ipStrings(ips []net.IP) []string {
	out := make([]string, len(ips))
	for i, ip := range ips {
		out[i] = ip.String()
	}
	return out
}

func keyToPEM(k *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
}

// writeSecret writes a file only the server can read.
func writeSecret(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Upload checks an uploaded certificate (PEM, with its chain) and key, and
// keeps them. It's refused if they don't match, it has ended, or it isn't
// for serving websites.
func (c *Certs) Upload(certPEM, keyPEM []byte) (CertInfo, error) {
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return CertInfo{}, fmt.Errorf("The certificate and key don't make a pair: %s", strings.TrimPrefix(err.Error(), "tls: "))
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return CertInfo{}, errors.New("The certificate can't be read.")
	}
	if c.now().After(leaf.NotAfter) {
		return CertInfo{}, fmt.Errorf("That certificate ended on %s.", leaf.NotAfter.Format("2 January 2006"))
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return CertInfo{}, err
	}
	if err := writeSecret(c.path("uploaded.crt"), certPEM); err != nil {
		return CertInfo{}, err
	}
	if err := writeSecret(c.path("uploaded.key"), keyPEM); err != nil {
		return CertInfo{}, err
	}
	c.mu.Lock()
	mode := c.settings.Mode
	c.mu.Unlock()
	if mode == ModeUpload {
		c.use(&cert, ModeUpload)
	}
	info := CertInfo{Source: ModeUpload, Names: leaf.DNSNames, Issuer: leaf.Issuer.CommonName, NotAfter: leaf.NotAfter}
	return info, nil
}

// ChallengeHandler answers Let's Encrypt's checks at
// /.well-known/acme-challenge/ and passes everything else to next.
func (c *Certs) ChallengeHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tok, ok := strings.CutPrefix(r.URL.Path, acme.ChallengePath); ok {
			c.mu.Lock()
			a, found := c.challenges[tok]
			c.mu.Unlock()
			if found {
				w.Header().Set("Content-Type", "text/plain")
				_, _ = w.Write([]byte(a))
				return
			}
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (c *Certs) solve(token, keyAuth string) func() {
	c.mu.Lock()
	if c.challenges == nil {
		c.challenges = map[string]string{}
	}
	c.challenges[token] = keyAuth
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.challenges, token)
		c.mu.Unlock()
	}
}

// Renew asks Let's Encrypt for a certificate when the settings use it and
// there's none fitting (none, another domain, or 30 days or less left).
// force asks even so.
func (c *Certs) Renew(ctx context.Context, force bool) error {
	c.mu.Lock()
	s := c.settings
	have := c.cert != nil && c.info.Source == ModeLetsEncrypt
	if s.Mode != ModeLetsEncrypt || c.obtaining {
		c.mu.Unlock()
		return nil
	}
	if have && !force && c.fits(c.cert, s) {
		c.mu.Unlock()
		return nil
	}
	c.obtaining = true
	c.info.Working = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.obtaining = false
		c.info.Working = false
		c.mu.Unlock()
	}()

	err := c.obtain(ctx, s)
	if err != nil {
		c.fail(ModeLetsEncrypt, err)
		c.log().Warn("https: Let's Encrypt", "domain", s.Address, "error", err)
	}
	return err
}

func (c *Certs) obtain(ctx context.Context, s Settings) error {
	account, err := c.accountKey()
	if err != nil {
		return err
	}
	dir := c.ACMEDirectory
	if dir == "" {
		dir = acme.LetsEncrypt
		if s.Staging {
			dir = acme.LetsEncryptStaging
		}
	}
	certKey, err := acme.NewKey()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	client := &acme.Client{DirectoryURL: dir, Key: account, Contact: s.Email}
	var chain []byte
	if s.UsesDNSCheck() {
		svc, err := c.dnsService(s.DNS)
		if err != nil {
			return err
		}
		if from, to := s.Handoff(); from != "" {
			if err := c.handoffOK(ctx, from, to); err != nil {
				return err
			}
		}
		chain, err = client.ObtainDNS(ctx, []string{s.Address}, certKey, c.solveDNS(svc, s))
		if err != nil {
			return err
		}
	} else {
		chain, err = client.Obtain(ctx, []string{s.Address}, certKey, c.solve)
	}
	if err != nil {
		var p *acme.Problem
		if errors.As(err, &p) && strings.Contains(p.Type, "connection") {
			return fmt.Errorf("Let's Encrypt couldn't reach %s on port 80. Forward outside port 80 on your router to this server's port %d. (%s)", s.Address, s.ACMEPort, p.Detail)
		}
		return err
	}
	keyPEM, err := keyToPEM(certKey)
	if err != nil {
		return err
	}
	cert, err := tls.X509KeyPair(chain, keyPEM)
	if err != nil {
		return fmt.Errorf("the certificate Let's Encrypt sent doesn't fit its key: %w", err)
	}
	if err := writeSecret(c.path("letsencrypt.crt"), chain); err != nil {
		return err
	}
	if err := writeSecret(c.path("letsencrypt.key"), keyPEM); err != nil {
		return err
	}
	meta, _ := json.Marshal(map[string]bool{"Staging": s.Staging})
	if err := writeSecret(c.path("letsencrypt.json"), meta); err != nil {
		return err
	}
	c.use(&cert, ModeLetsEncrypt)
	c.log().Info("https: got a certificate from Let's Encrypt", "domain", s.Address, "until", cert.Leaf.NotAfter.Format(time.DateOnly))
	return nil
}

// accountKey is the Let's Encrypt account's key, made once and kept.
func (c *Certs) accountKey() (*ecdsa.PrivateKey, error) {
	if b, err := os.ReadFile(c.path("acme-account.key")); err == nil {
		if blk, _ := pem.Decode(b); blk != nil {
			if k, err := x509.ParseECPrivateKey(blk.Bytes); err == nil {
				return k, nil
			}
		}
	}
	k, err := acme.NewKey()
	if err != nil {
		return nil, err
	}
	b, err := keyToPEM(k)
	if err != nil {
		return nil, err
	}
	return k, writeSecret(c.path("acme-account.key"), b)
}

// Run renews the Let's Encrypt certificate when due: soon after start, then
// twice a day; a failure is tried again in an hour.
func (c *Certs) Run(ctx context.Context) {
	wait := 30 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err := c.Renew(ctx, false); err != nil {
			wait = time.Hour
		} else {
			wait = 12 * time.Hour
		}
	}
}

// LocalAddresses lists this machine's own addresses, for the page.
func LocalAddresses() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
				out = append(out, ip.Unmap().String())
			}
		}
	}
	return out
}

func (c *Certs) handoffOK(ctx context.Context, from, to string) error {
	if c.Handoff != nil {
		return c.Handoff(ctx, from, to)
	}
	return HandoffOK(ctx, from, to)
}
