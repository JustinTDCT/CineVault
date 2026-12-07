// Package remote makes the server reachable from outside the home safely
// (the Remote access spec): HTTPS with a certificate from Let's Encrypt,
// an uploaded one, a reverse proxy in front, or a self-signed one; which
// addresses count as home; and the visitor's real address behind a proxy.
// Nothing here depends on a server CineVault runs: only on Let's Encrypt,
// when it's chosen.
package remote

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// The ways the server can do HTTPS.
const (
	ModeOff         = "off"         // HTTP on the home network only
	ModeLetsEncrypt = "letsencrypt" // a certificate from Let's Encrypt for the domain (recommended)
	ModeUpload      = "upload"      // a certificate and key you upload (PEM)
	ModeProxy       = "proxy"       // a reverse proxy in front does HTTPS
	ModeSelfSigned  = "selfsigned"  // a certificate made here; browsers warn
)

// Defaults.
const (
	DefaultHTTPSPort = 8443
	DefaultACMEPort  = 8480
)

// Settings are Settings → Remote access.
type Settings struct {
	Mode string `json:"mode"`
	// Address is the domain or IP address people outside use; Port the
	// port they use (0: the HTTPS port).
	Address string `json:"address"`
	Port    int    `json:"port,omitempty"`
	// HTTPSPort is where this server listens for HTTPS; ACMEPort where it
	// answers Let's Encrypt's check (outside port 80 forwarded to it).
	HTTPSPort int `json:"https_port"`
	ACMEPort  int `json:"acme_port"`
	// Email for Let's Encrypt's expiry notices (optional); Staging uses
	// Let's Encrypt's test service (certificates browsers don't trust).
	Email   string `json:"email,omitempty"`
	Staging bool   `json:"staging,omitempty"`
	// HomeNetworks are addresses or subnets that count as home besides the
	// private ranges; TrustedProxies are reverse proxies whose
	// X-Forwarded-For and X-Forwarded-Proto are believed.
	HomeNetworks   []string `json:"home_networks"`
	TrustedProxies []string `json:"trusted_proxies"`
	// AdminHomeOnly: admin changes and Settings only from the home network.
	AdminHomeOnly bool `json:"admin_home_only"`
	// Verify is how Let's Encrypt checks the name: CheckDNS through the DNS
	// service (no port 80), or CheckHTTP.
	Verify string `json:"verify,omitempty"`
	// DNS is the free DNS service (deSEC or Duck DNS). Its key is kept
	// apart, never in the settings.
	DNS DNSSettings `json:"dns"`
	// ManualPorts: don't ask the router to open ports (UPnP, NAT-PMP).
	ManualPorts bool `json:"manual_ports,omitempty"`
	// Advanced shows every choice instead of "Set it up for me".
	Advanced bool `json:"advanced,omitempty"`
}

// Defaulted fills in what's missing.
func (s Settings) Defaulted() Settings {
	if s.Mode == "" {
		s.Mode = ModeOff
	}
	if s.HTTPSPort == 0 {
		s.HTTPSPort = DefaultHTTPSPort
	}
	if s.ACMEPort == 0 {
		s.ACMEPort = DefaultACMEPort
	}
	if s.HomeNetworks == nil {
		s.HomeNetworks = []string{}
	}
	if s.TrustedProxies == nil {
		s.TrustedProxies = []string{}
	}
	return s
}

// OuterPort is the port people outside use.
func (s Settings) OuterPort() int {
	if s.Port != 0 {
		return s.Port
	}
	return s.HTTPSPort
}

// URL is the address people outside use, "" when there's none.
func (s Settings) URL() string {
	if s.Address == "" || s.Mode == ModeOff {
		return ""
	}
	host := s.Address
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
		host = "[" + host + "]"
	}
	p := s.OuterPort()
	if p == 443 {
		return "https://" + host + "/"
	}
	return fmt.Sprintf("https://%s:%d/", host, p)
}

// ServesTLS reports whether this server itself listens for HTTPS.
func (s Settings) ServesTLS() bool {
	return s.Mode == ModeLetsEncrypt || s.Mode == ModeUpload || s.Mode == ModeSelfSigned
}

// AddressIsIP reports whether the address is an IP address (Let's Encrypt
// only certifies domain names).
func (s Settings) AddressIsIP() bool {
	_, err := netip.ParseAddr(s.Address)
	return err == nil
}

// Check reports what's wrong, in words.
func (s *Settings) Check() error {
	*s = s.Defaulted()
	s.Address = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s.Address, "https://"), "http://"), "/"))
	if h, p, err := net.SplitHostPort(s.Address); err == nil {
		// "media.example.com:8443": the port goes in Port.
		var port int
		if _, err := fmt.Sscan(p, &port); err == nil && s.Port == 0 {
			s.Port = port
		}
		s.Address = h
	}
	if err := s.DNS.check(); err != nil {
		return err
	}
	if s.Mode == ModeLetsEncrypt && s.Verify == "" {
		s.Verify = CheckHTTP
		if s.DNS.Provider != "" {
			s.Verify = CheckDNS
		}
	}
	if s.Mode != ModeLetsEncrypt {
		s.Verify = ""
	}
	if s.Verify == CheckDNS && s.DNS.Provider == "" {
		return errors.New("Checking by DNS needs a DNS service (deSEC or Duck DNS).")
	}
	switch s.Mode {
	case ModeOff, ModeUpload, ModeProxy, ModeSelfSigned:
	case ModeLetsEncrypt:
		if s.Address == "" {
			return errors.New("Let's Encrypt needs the domain name people use to reach this server.")
		}
		if s.AddressIsIP() {
			return errors.New("Let's Encrypt only gives certificates for domain names, not IP addresses. Use a self-signed certificate (or upload one) for an IP address.")
		}
		if !strings.Contains(s.Address, ".") {
			return errors.New("That doesn't look like a domain name (like media.example.com).")
		}
	default:
		return errors.New("Unknown way of doing HTTPS.")
	}
	for _, p := range []int{s.HTTPSPort, s.ACMEPort, s.Port} {
		if p < 0 || p > 65535 {
			return errors.New("Ports go from 1 to 65535.")
		}
	}
	if s.Verify != CheckDNS && s.HTTPSPort == s.ACMEPort {
		return errors.New("The HTTPS port and the Let's Encrypt check port must differ.")
	}
	if s.Email != "" && !strings.Contains(s.Email, "@") {
		return errors.New("That email address doesn't look right.")
	}
	for _, list := range [][]string{s.HomeNetworks, s.TrustedProxies} {
		for i, n := range list {
			n = strings.TrimSpace(n)
			list[i] = n
			if _, err := ParsePrefix(n); err != nil {
				return fmt.Errorf("%q isn't an address or subnet (like 192.168.1.20 or 100.64.0.0/10).", n)
			}
		}
	}
	return nil
}

// ParsePrefix reads an address ("192.168.1.20") or subnet ("10.0.0.0/8").
func ParsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// privateRanges always count as home: loopback, the private IPv4 ranges,
// link-local, and IPv6 unique-local and link-local.
var privateRanges = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

// PrivateRanges lists the ranges that always count as home, for the page.
func PrivateRanges() []string {
	out := make([]string, len(privateRanges))
	for i, p := range privateRanges {
		out[i] = p.String()
	}
	return out
}

func inAny(a netip.Addr, list []string) bool {
	for _, s := range list {
		if p, err := ParsePrefix(s); err == nil && p.Contains(a) {
			return true
		}
	}
	return false
}

// IsHome reports whether an address is on the home network.
func (s Settings) IsHome(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() {
		return false
	}
	for _, p := range privateRanges {
		if p.Contains(a) {
			return true
		}
	}
	return inAny(a, s.HomeNetworks)
}

// Visitor is who a request came from: their address, whether that's home,
// and whether the request came over HTTPS (here, or at a trusted proxy).
type Visitor struct {
	Addr  netip.Addr
	Home  bool
	HTTPS bool
}

// VisitorOf works out a request's visitor. Behind a trusted proxy, the
// address is the last one in X-Forwarded-For that isn't a trusted proxy,
// and HTTPS is what X-Forwarded-Proto says; otherwise the connection's.
func (s Settings) VisitorOf(r *http.Request) Visitor {
	v := Visitor{HTTPS: r.TLS != nil}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	v.Addr, _ = netip.ParseAddr(host)
	v.Addr = v.Addr.Unmap()
	if v.Addr.IsValid() && inAny(v.Addr, s.TrustedProxies) {
		if fwd := r.Header.Values("X-Forwarded-For"); len(fwd) > 0 {
			hops := strings.Split(strings.Join(fwd, ","), ",")
			for i := len(hops) - 1; i >= 0; i-- {
				a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
				if err != nil {
					break
				}
				v.Addr = a.Unmap()
				if !inAny(v.Addr, s.TrustedProxies) {
					break
				}
			}
		}
		if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
			v.HTTPS = strings.EqualFold(strings.TrimSpace(strings.Split(p, ",")[0]), "https")
		}
	}
	v.Home = s.IsHome(v.Addr)
	return v
}
