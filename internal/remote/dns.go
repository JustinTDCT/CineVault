package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Free DNS services CineVault talks to itself (the Remote access spec,
// phase 2). Either one gives a free name kept pointed at the home's IP,
// and lets Let's Encrypt check the name by DNS, so port 80 stays closed.
// An own domain hands its check to the free name with a CNAME record.
// Nothing goes through a CineVault server.
const (
	DNSDeSEC   = "desec"   // deSEC (desec.io), a non-profit; names like you.dedyn.io
	DNSDuckDNS = "duckdns" // Duck DNS (duckdns.org); names like you.duckdns.org
)

// The ways Let's Encrypt can check a name.
const (
	CheckHTTP = "http" // outside port 80 forwarded to the ACME port
	CheckDNS  = "dns"  // a TXT record at the free DNS service
)

// DNSSettings are the free DNS service.
type DNSSettings struct {
	Provider string `json:"provider,omitempty"`
	// Name is the free name: you.dedyn.io (a domain in the deSEC account) or
	// you.duckdns.org.
	Name string `json:"name,omitempty"`
	// KeepPointed keeps Name pointed at this home's public IP address
	// (dynamic DNS).
	KeepPointed bool `json:"keep_pointed,omitempty"`
}

var duckLabel = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// check tidies the settings and says what's wrong.
func (d *DNSSettings) check() error {
	d.Name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d.Name)), ".")
	d.Name = strings.TrimPrefix(strings.TrimPrefix(d.Name, "https://"), "http://")
	switch d.Provider {
	case "":
		d.Name, d.KeepPointed = "", false
	case DNSDuckDNS:
		label := strings.TrimSuffix(d.Name, ".duckdns.org")
		if !duckLabel.MatchString(label) {
			return errors.New("Enter your Duck DNS name, like yourname or yourname.duckdns.org.")
		}
		d.Name = label + ".duckdns.org"
	case DNSDeSEC:
		if !strings.Contains(d.Name, ".") || strings.ContainsAny(d.Name, " /:@") {
			return errors.New("Enter your deSEC name, like yourname.dedyn.io.")
		}
	default:
		return errors.New("Unknown DNS service.")
	}
	return nil
}

// ChallengeName is where Let's Encrypt looks for the DNS check's TXT
// record for name.
func ChallengeName(name string) string { return "_acme-challenge." + name }

// Handoff is the CNAME record an own domain needs so its DNS check is
// answered at the free name: From → To. Empty when the address is the free
// name itself (or under it).
func (s Settings) Handoff() (from, to string) {
	if s.DNS.Provider == "" || s.Address == "" || s.Address == s.DNS.Name || strings.HasSuffix(s.Address, "."+s.DNS.Name) {
		return "", ""
	}
	return ChallengeName(s.Address), ChallengeName(s.DNS.Name)
}

// UsesDNSCheck reports whether Let's Encrypt checks by DNS.
func (s Settings) UsesDNSCheck() bool {
	return s.Mode == ModeLetsEncrypt && s.Verify == CheckDNS
}

// DNSService is one free DNS service with its key.
type DNSService interface {
	// SetTXT publishes value at _acme-challenge.<name>; ClearTXT removes it.
	SetTXT(ctx context.Context, value string) error
	ClearTXT(ctx context.Context) error
	// Point points the name at this home's public IP address and returns it.
	Point(ctx context.Context) (string, error)
	// Servers are the name servers that answer for the name (to see a TXT
	// record has arrived before telling Let's Encrypt).
	Servers(ctx context.Context) ([]string, error)
}

// Where the services are (changed in tests).
var (
	deSECAPI     = "https://desec.io/api/v1"
	deSECUpdate  = "https://update.dedyn.io/"
	deSECCheckIP = "https://checkipv4.dedyn.io/"
	duckUpdate   = "https://www.duckdns.org/update"
)

// NewDNSService is the service the settings name, with its key.
func NewDNSService(d DNSSettings, token string, hc *http.Client) (DNSService, error) {
	if token == "" {
		return nil, errors.New("The DNS service's key isn't set.")
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	switch d.Provider {
	case DNSDeSEC:
		return &deSEC{name: d.Name, token: token, hc: hc}, nil
	case DNSDuckDNS:
		return &duckDNS{label: strings.TrimSuffix(d.Name, ".duckdns.org"), token: token, hc: hc}, nil
	}
	return nil, errors.New("No DNS service is chosen.")
}

// ---- deSEC ----

type deSEC struct {
	name, token string
	hc          *http.Client
}

func (d *deSEC) do(ctx context.Context, method, u string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Token "+d.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := d.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("deSEC can't be reached: %w", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	switch {
	case res.StatusCode == 401 || res.StatusCode == 403:
		return nil, errors.New("deSEC turned the key down. Check it's the token for the account that has " + d.name + ", and that it may change its records.")
	case res.StatusCode == 404:
		return nil, fmt.Errorf("deSEC doesn't have %s in this account.", d.name)
	case res.StatusCode == 429:
		return nil, fmt.Errorf("deSEC asks to wait (%s seconds) before trying again.", res.Header.Get("Retry-After"))
	case res.StatusCode >= 300:
		return nil, fmt.Errorf("deSEC said %s: %s", res.Status, strings.TrimSpace(string(b)))
	}
	return b, nil
}

func (d *deSEC) setTXT(ctx context.Context, records []string) error {
	// PATCH on the list creates or replaces; no records deletes. deSEC's
	// shortest TTL is an hour; the record is gone again within minutes.
	_, err := d.do(ctx, http.MethodPatch, deSECAPI+"/domains/"+url.PathEscape(d.name)+"/rrsets/",
		[]map[string]any{{"subname": "_acme-challenge", "type": "TXT", "ttl": 3600, "records": records}})
	return err
}

func (d *deSEC) SetTXT(ctx context.Context, value string) error {
	return d.setTXT(ctx, []string{`"` + value + `"`})
}
func (d *deSEC) ClearTXT(ctx context.Context) error { return d.setTXT(ctx, []string{}) }

func (d *deSEC) Point(ctx context.Context) (string, error) {
	// deSEC's own address check, then its update service (which uses the
	// address the request comes from).
	b, err := d.do(ctx, http.MethodGet, deSECCheckIP, nil)
	if err != nil {
		return "", err
	}
	ip := strings.TrimSpace(string(b))
	if net.ParseIP(ip) == nil {
		return "", fmt.Errorf("deSEC's address check answered %q", ip)
	}
	b, err = d.do(ctx, http.MethodGet, deSECUpdate+"?hostname="+url.QueryEscape(d.name)+"&myipv4="+url.QueryEscape(ip)+"&myipv6=preserve", nil)
	if err != nil {
		return "", err
	}
	if r := strings.TrimSpace(string(b)); r != "good" && r != "nochg" {
		return "", fmt.Errorf("deSEC's update said %q", r)
	}
	return ip, nil
}

func (d *deSEC) Servers(ctx context.Context) ([]string, error) { return lookupNS(ctx, d.name) }

// ---- Duck DNS ----

type duckDNS struct {
	label, token string
	hc           *http.Client
}

func (d *duckDNS) call(ctx context.Context, q url.Values) ([]string, error) {
	q.Set("domains", d.label)
	q.Set("token", d.token)
	q.Set("verbose", "true")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, duckUpdate+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := d.hc.Do(req)
	if err != nil {
		// The URL holds the key: never pass it on in an error.
		return nil, errors.New("Duck DNS can't be reached.")
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if res.StatusCode != 200 || lines[0] != "OK" {
		return nil, fmt.Errorf("Duck DNS turned it down. Check the name %s.duckdns.org is in your account and the token is right.", d.label)
	}
	return lines, nil
}

// Duck DNS keeps one TXT record per account, shared by all its names, which
// is enough for one server.
func (d *duckDNS) SetTXT(ctx context.Context, value string) error {
	_, err := d.call(ctx, url.Values{"txt": {value}})
	return err
}
func (d *duckDNS) ClearTXT(ctx context.Context) error {
	_, err := d.call(ctx, url.Values{"txt": {""}, "clear": {"true"}})
	return err
}

func (d *duckDNS) Point(ctx context.Context) (string, error) {
	// No ip: Duck DNS uses the address the request comes from and says it.
	lines, err := d.call(ctx, url.Values{"ip": {""}})
	if err != nil {
		return "", err
	}
	if len(lines) < 2 || net.ParseIP(strings.TrimSpace(lines[1])) == nil {
		return "", errors.New("Duck DNS didn't say which address it used.")
	}
	return strings.TrimSpace(lines[1]), nil
}

func (d *duckDNS) Servers(ctx context.Context) ([]string, error) { return lookupNS(ctx, "duckdns.org") }

// lookupNS is the name servers for zone, as host:53.
func lookupNS(ctx context.Context, zone string) ([]string, error) {
	ns, err := net.DefaultResolver.LookupNS(ctx, zone)
	if err != nil {
		return nil, fmt.Errorf("can't find the name servers for %s: %w", zone, err)
	}
	out := make([]string, 0, len(ns))
	for _, n := range ns {
		out = append(out, net.JoinHostPort(strings.TrimSuffix(n.Host, "."), "53"))
	}
	return out, nil
}

// txtAt asks one name server directly for name's TXT records, so nothing
// cached on the way answers.
func txtAt(ctx context.Context, server, name string) ([]string, error) {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, server)
	}}
	return r.LookupTXT(ctx, name)
}

// HandoffOK reports whether the CNAME from → to is in place, in words when
// it isn't.
func HandoffOK(ctx context.Context, from, to string) error {
	// The Go resolver asks for the CNAME itself; the system one would also
	// want an address at the end of it, which a check name doesn't have.
	got, err := (&net.Resolver{PreferGo: true}).LookupCNAME(ctx, from)
	if err == nil && strings.EqualFold(strings.TrimSuffix(got, "."), to) {
		return nil
	}
	return fmt.Errorf("At your domain's DNS host, add a CNAME record: name %s, pointing to %s.", from, to)
}
