package remote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// The DNS service's key lives beside the certificates (mode 600), never in
// the settings and never sent back to the browser.
const dnsTokenFile = "dns.token"

// SetDNSToken keeps the DNS service's key; "" removes it.
func (c *Certs) SetDNSToken(token string) error {
	token = strings.TrimSpace(token)
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return err
	}
	if token == "" {
		err := os.Remove(c.path(dnsTokenFile))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return writeSecret(c.path(dnsTokenFile), []byte(token))
}

// HasDNSToken reports whether a key is kept.
func (c *Certs) HasDNSToken() bool { return c.dnsToken() != "" }

func (c *Certs) dnsToken() string {
	b, _ := os.ReadFile(c.path(dnsTokenFile))
	return strings.TrimSpace(string(b))
}

func (c *Certs) dnsService(d DNSSettings) (DNSService, error) {
	if c.NewDNS != nil {
		return c.NewDNS(d, c.dnsToken())
	}
	return NewDNSService(d, c.dnsToken(), nil)
}

// DNSInfo is how keeping the name pointed here is going.
type DNSInfo struct {
	TokenSet  bool      `json:"token_set"`
	IP        string    `json:"ip,omitempty"` // this home's public IP, as the DNS service saw it
	PointedAt time.Time `json:"pointed_at,omitzero"`
	Error     string    `json:"error,omitempty"`
}

// DNSStatus is the name's state for the page.
func (c *Certs) DNSStatus() DNSInfo {
	c.mu.Lock()
	d := c.dns
	c.mu.Unlock()
	d.TokenSet = c.HasDNSToken()
	return d
}

// PublicIP is this home's public IP as last seen by the DNS service.
func (c *Certs) PublicIP() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dns.IP
}

// PointNow points the name here now (after settings change).
func (c *Certs) PointNow(ctx context.Context) error {
	c.mu.Lock()
	s := c.settings
	c.mu.Unlock()
	if s.DNS.Provider == "" || !s.DNS.KeepPointed {
		return nil
	}
	svc, err := c.dnsService(s.DNS)
	if err == nil {
		var ip string
		ip, err = svc.Point(ctx)
		if err == nil {
			c.mu.Lock()
			if c.dns.IP != ip {
				c.log().Info("dns: name points here", "name", s.DNS.Name, "ip", ip)
			}
			c.dns.IP, c.dns.PointedAt, c.dns.Error = ip, c.now(), ""
			c.mu.Unlock()
			return nil
		}
	}
	c.mu.Lock()
	c.dns.Error = err.Error()
	c.mu.Unlock()
	c.log().Warn("dns: keeping the name pointed here", "name", s.DNS.Name, "error", err)
	return err
}

// KeepPointed checks the home's address every 10 minutes and moves the
// name when it changes.
func (c *Certs) KeepPointed(ctx context.Context) {
	for {
		_ = c.PointNow(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Minute):
		}
	}
}

// solveDNS publishes the check at the DNS service and waits until the
// service's own name servers answer with it.
func (c *Certs) solveDNS(svc DNSService, s Settings) func(ctx context.Context, domain, value string) (func(), error) {
	return func(ctx context.Context, domain, value string) (func(), error) {
		if err := svc.SetTXT(ctx, value); err != nil {
			return nil, err
		}
		done := func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := svc.ClearTXT(ctx); err != nil {
				c.log().Warn("dns: removing the check record", "error", err)
			}
		}
		seen := c.TXTSeen
		if seen == nil {
			seen = waitTXT
		}
		if err := seen(ctx, svc, ChallengeName(s.DNS.Name), value); err != nil {
			done()
			return nil, err
		}
		return done, nil
	}
}

// waitTXT waits (up to 4 minutes) until every name server for the service
// answers name with value, then a little longer for copies further away.
func waitTXT(ctx context.Context, svc DNSService, name, value string) error {
	servers, err := svc.Servers(ctx)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(4 * time.Minute)
	for {
		all := true
		for _, srv := range servers {
			qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			got, err := txtAt(qctx, srv, name)
			cancel()
			if err != nil || !slices.Contains(got, value) {
				all = false
				break
			}
		}
		if all {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the check record at %s didn't show up within 4 minutes", name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(20 * time.Second):
	}
	return nil
}
