package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Router opens the ports remote access needs on the home router, with UPnP
// (most routers) or NAT-PMP (Apple and some others), and keeps them open.
// It's on unless Settings.ManualPorts. It also reads the router's outside
// address, which tells when the home shares an address with others (CGNAT)
// or sits behind a second router.
type Router struct {
	Log *slog.Logger
	// Discover finds the UPnP gateway's description URL, and Gateway the
	// router's address for NAT-PMP (tests replace them).
	Discover func(ctx context.Context) (string, error)
	Gateway  func() (netip.Addr, error)
	// NATPMPPort is NAT-PMP's port (5351; tests change it).
	NATPMPPort int

	mu     sync.Mutex
	status RouterInfo
	stop   context.CancelFunc
	done   chan struct{}
}

// PortMap is one port opened on the router: outside → this server.
type PortMap struct {
	Outside int `json:"outside"`
	Inside  int `json:"inside"`
}

// RouterInfo is how opening ports is going, for the page.
type RouterInfo struct {
	On         bool      `json:"on"`
	Method     string    `json:"method,omitempty"` // "UPnP" or "NAT-PMP"
	ExternalIP string    `json:"external_ip,omitempty"`
	Ports      []PortMap `json:"ports,omitempty"`
	Error      string    `json:"error,omitempty"`
	CheckedAt  time.Time `json:"checked_at,omitzero"`
	Working    bool      `json:"working,omitempty"`
}

// Status is the latest RouterInfo.
func (r *Router) Status() RouterInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

func (r *Router) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

// Wanted is the ports the settings need opened.
func Wanted(s Settings) []PortMap {
	if !s.ServesTLS() || s.ManualPorts {
		return nil
	}
	ports := []PortMap{{Outside: s.OuterPort(), Inside: s.HTTPSPort}}
	if s.Mode == ModeLetsEncrypt && !s.UsesDNSCheck() {
		ports = append(ports, PortMap{Outside: 80, Inside: s.ACMEPort})
	}
	return ports
}

// Apply starts, changes or stops keeping the ports open.
func (r *Router) Apply(s Settings) {
	want := Wanted(s)
	r.mu.Lock()
	if r.stop != nil {
		r.stop()
		done := r.done
		r.mu.Unlock()
		<-done
		r.mu.Lock()
	}
	r.stop, r.done = nil, nil
	if len(want) == 0 {
		r.status = RouterInfo{}
		r.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.stop, r.done = cancel, make(chan struct{})
	r.status = RouterInfo{On: true, Working: true}
	done := r.done
	r.mu.Unlock()
	go r.keep(ctx, want, done)
}

// Close stops and takes the ports back.
func (r *Router) Close() { r.Apply(Settings{}) }

// Refresh tries again now (Settings' "Try again").
func (r *Router) Refresh(s Settings) { r.Apply(s) }

func (r *Router) keep(ctx context.Context, want []PortMap, done chan struct{}) {
	defer close(done)
	var opened opener
	for {
		o, ext, err := r.open(ctx, want)
		r.mu.Lock()
		r.status.Working, r.status.CheckedAt = false, time.Now()
		if err != nil {
			r.status.Method, r.status.Ports, r.status.Error = "", nil, err.Error()
		} else {
			r.status.Method, r.status.Ports, r.status.ExternalIP, r.status.Error = o.name(), want, ext, ""
			opened = o
		}
		r.mu.Unlock()
		if err != nil {
			r.log().Info("router: couldn't open ports", "error", err)
		}
		wait := 20 * time.Minute
		if err != nil {
			wait = 10 * time.Minute
		}
		select {
		case <-ctx.Done():
			if opened != nil {
				cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				for _, p := range want {
					_ = opened.unmap(cctx, p)
				}
				cancel()
			}
			return
		case <-time.After(wait):
		}
	}
}

// opener is UPnP or NAT-PMP.
type opener interface {
	name() string
	external(ctx context.Context) (string, error)
	mapPort(ctx context.Context, p PortMap) error
	unmap(ctx context.Context, p PortMap) error
}

func (r *Router) open(ctx context.Context, want []PortMap) (opener, string, error) {
	var tried []string
	for _, find := range []func(context.Context) (opener, error){r.upnp, r.natpmp} {
		fctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		o, err := find(fctx)
		cancel()
		if err != nil {
			tried = append(tried, err.Error())
			continue
		}
		ext, _ := o.external(ctx)
		for _, p := range want {
			if err = o.mapPort(ctx, p); err != nil {
				break
			}
		}
		if err != nil {
			tried = append(tried, fmt.Sprintf("%s: %v", o.name(), err))
			continue
		}
		return o, ext, nil
	}
	return nil, "", fmt.Errorf("The router didn't open the ports (%s). Turn on UPnP or NAT-PMP on it, or forward them by hand.", strings.Join(tried, "; "))
}

// ---- UPnP ----

type upnpGW struct {
	control, service string
	local            string // this server's address as the router sees it
	hc               *http.Client
}

func (u *upnpGW) name() string { return "UPnP" }

const ssdpSearch = "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: %s\r\n\r\n"

// discoverSSDP asks the home network for an internet gateway.
func discoverSSDP(ctx context.Context) (string, error) {
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return "", err
	}
	defer conn.Close()
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	for _, st := range []string{"urn:schemas-upnp-org:device:InternetGatewayDevice:1", "urn:schemas-upnp-org:device:InternetGatewayDevice:2", "urn:schemas-upnp-org:service:WANIPConnection:1"} {
		_, _ = conn.WriteTo([]byte(fmt.Sprintf(ssdpSearch, st)), dst)
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(3 * time.Second)
	}
	_ = conn.SetReadDeadline(deadline)
	buf := make([]byte, 2048)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return "", errors.New("UPnP: no router answered")
		}
		res, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(buf[:n])), nil)
		if err != nil {
			continue
		}
		if loc := res.Header.Get("Location"); loc != "" {
			return loc, nil
		}
	}
}

func (r *Router) upnp(ctx context.Context) (opener, error) {
	discover := r.Discover
	if discover == nil {
		discover = discoverSSDP
	}
	loc, err := discover(ctx)
	if err != nil {
		return nil, err
	}
	hc := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, loc, nil)
	res, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("UPnP: %w", err)
	}
	defer res.Body.Close()
	var desc struct {
		URLBase  string        `xml:"URLBase"`
		Services []upnpService `xml:"device>deviceList>device>deviceList>device>serviceList>service"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&desc); err != nil {
		return nil, fmt.Errorf("UPnP: unreadable description: %w", err)
	}
	base, _ := url.Parse(loc)
	if desc.URLBase != "" {
		if b, err := url.Parse(desc.URLBase); err == nil {
			base = b
		}
	}
	for _, s := range desc.Services {
		if strings.Contains(s.Type, "WANIPConnection") || strings.Contains(s.Type, "WANPPPConnection") {
			ctrl, err := base.Parse(s.Control)
			if err != nil {
				continue
			}
			local, err := localAddrTo(ctrl.Host)
			if err != nil {
				return nil, err
			}
			return &upnpGW{control: ctrl.String(), service: s.Type, local: local, hc: hc}, nil
		}
	}
	return nil, errors.New("UPnP: the router offers no port opening")
}

type upnpService struct {
	Type    string `xml:"serviceType"`
	Control string `xml:"controlURL"`
}

// localAddrTo is this machine's address on the way to host.
func localAddrTo(host string) (string, error) {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	c, err := net.Dial("udp", net.JoinHostPort(h, "1"))
	if err != nil {
		return "", err
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

func (u *upnpGW) soap(ctx context.Context, action string, args [][2]string) (map[string]string, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>`)
	fmt.Fprintf(&b, `<u:%s xmlns:u="%s">`, action, u.service)
	for _, a := range args {
		fmt.Fprintf(&b, "<%s>", a[0])
		_ = xml.EscapeText(&b, []byte(a[1]))
		fmt.Fprintf(&b, "</%s>", a[0])
	}
	fmt.Fprintf(&b, `</u:%s></s:Body></s:Envelope>`, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.control, strings.NewReader(b.String()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+u.service+"#"+action+`"`)
	res, err := u.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	out := map[string]string{}
	dec := xml.NewDecoder(io.LimitReader(res.Body, 1<<16))
	var name string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name = t.Name.Local
		case xml.CharData:
			if name != "" {
				out[name] += string(t)
			}
		case xml.EndElement:
			name = ""
		}
	}
	if res.StatusCode != 200 {
		if d := out["errorDescription"]; d != "" {
			return nil, fmt.Errorf("%s (%s)", d, out["errorCode"])
		}
		return nil, fmt.Errorf("the router said %s", res.Status)
	}
	return out, nil
}

func (u *upnpGW) external(ctx context.Context) (string, error) {
	out, err := u.soap(ctx, "GetExternalIPAddress", nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out["NewExternalIPAddress"]), nil
}

func (u *upnpGW) mapPort(ctx context.Context, p PortMap) error {
	args := func(lease string) [][2]string {
		return [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", fmt.Sprint(p.Outside)}, {"NewProtocol", "TCP"},
			{"NewInternalPort", fmt.Sprint(p.Inside)}, {"NewInternalClient", u.local}, {"NewEnabled", "1"},
			{"NewPortMappingDescription", "CineVault"}, {"NewLeaseDuration", lease}}
	}
	_, err := u.soap(ctx, "AddPortMapping", args("3600"))
	if err != nil && strings.Contains(err.Error(), "725") {
		// OnlyPermanentLeasesSupported: renewed anyway, removed on stop.
		_, err = u.soap(ctx, "AddPortMapping", args("0"))
	}
	if err != nil && strings.Contains(err.Error(), "718") {
		return fmt.Errorf("outside port %d is already used by another device", p.Outside)
	}
	return err
}

func (u *upnpGW) unmap(ctx context.Context, p PortMap) error {
	_, err := u.soap(ctx, "DeletePortMapping", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", fmt.Sprint(p.Outside)}, {"NewProtocol", "TCP"}})
	return err
}

// ---- NAT-PMP (RFC 6886) ----

type natpmpGW struct{ addr string }

func (n *natpmpGW) name() string { return "NAT-PMP" }

func (r *Router) natpmp(ctx context.Context) (opener, error) {
	gw := r.Gateway
	if gw == nil {
		gw = defaultGateway
	}
	ip, err := gw()
	if err != nil {
		return nil, fmt.Errorf("NAT-PMP: %w", err)
	}
	port := r.NATPMPPort
	if port == 0 {
		port = 5351
	}
	n := &natpmpGW{addr: netip.AddrPortFrom(ip, uint16(port)).String()}
	if _, err := n.external(ctx); err != nil {
		return nil, err
	}
	return n, nil
}

func (n *natpmpGW) ask(ctx context.Context, req []byte, size int) ([]byte, error) {
	c, err := net.Dial("udp4", n.addr)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	buf := make([]byte, 64)
	wait := 250 * time.Millisecond
	for try := 0; try < 4; try++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if _, err := c.Write(req); err != nil {
			return nil, err
		}
		_ = c.SetReadDeadline(time.Now().Add(wait))
		k, err := c.Read(buf)
		if err == nil && k >= size && buf[1] == req[1]+128 {
			if code := binary.BigEndian.Uint16(buf[2:4]); code != 0 {
				return nil, fmt.Errorf("NAT-PMP: the router refused (%d)", code)
			}
			return buf[:k], nil
		}
		wait *= 2
	}
	return nil, errors.New("NAT-PMP: no answer from the router")
}

func (n *natpmpGW) external(ctx context.Context) (string, error) {
	b, err := n.ask(ctx, []byte{0, 0}, 12)
	if err != nil {
		return "", err
	}
	return net.IP(b[8:12]).String(), nil
}

func (n *natpmpGW) mapping(ctx context.Context, p PortMap, life uint32) error {
	req := make([]byte, 12)
	req[1] = 2 // TCP
	binary.BigEndian.PutUint16(req[4:], uint16(p.Inside))
	binary.BigEndian.PutUint16(req[6:], uint16(p.Outside))
	binary.BigEndian.PutUint32(req[8:], life)
	b, err := n.ask(ctx, req, 16)
	if err != nil {
		return err
	}
	if got := binary.BigEndian.Uint16(b[10:12]); life > 0 && int(got) != p.Outside {
		_ = n.mapping(ctx, PortMap{Outside: int(got), Inside: p.Inside}, 0)
		return fmt.Errorf("outside port %d is taken; the router offered %d", p.Outside, got)
	}
	return nil
}

func (n *natpmpGW) mapPort(ctx context.Context, p PortMap) error { return n.mapping(ctx, p, 3600) }
func (n *natpmpGW) unmap(ctx context.Context, p PortMap) error   { return n.mapping(ctx, p, 0) }

// defaultGateway reads the default route (Linux); elsewhere it guesses
// .1 on this machine's network.
func defaultGateway() (netip.Addr, error) {
	if b, err := os.ReadFile("/proc/net/route"); err == nil {
		for _, line := range strings.Split(string(b), "\n")[1:] {
			f := strings.Fields(line)
			if len(f) > 2 && f[1] == "00000000" {
				raw, err := hex.DecodeString(f[2])
				if err == nil && len(raw) == 4 {
					return netip.AddrFrom4([4]byte{raw[3], raw[2], raw[1], raw[0]}), nil
				}
			}
		}
	}
	local, err := localAddrTo("192.0.2.1")
	if err != nil {
		return netip.Addr{}, errors.New("no default route")
	}
	a, err := netip.ParseAddr(local)
	if err != nil || !a.Is4() {
		return netip.Addr{}, errors.New("no default route")
	}
	b4 := a.As4()
	b4[3] = 1
	return netip.AddrFrom4(b4), nil
}

// Shared says whether the home's outside address is shared, from the
// router's outside address and the one the DNS service saw:
// "cgnat" (the internet provider shares one address between homes, so
// nothing can reach in on IPv4), "double" (another router in front of this
// one), or "".
func Shared(routerIP, publicIP string) string {
	r, err := netip.ParseAddr(routerIP)
	if err != nil {
		return ""
	}
	if netip.MustParsePrefix("100.64.0.0/10").Contains(r) {
		return "cgnat"
	}
	if r.IsPrivate() {
		return "double"
	}
	if p, err := netip.ParseAddr(publicIP); err == nil && p != r {
		return "cgnat"
	}
	return ""
}
