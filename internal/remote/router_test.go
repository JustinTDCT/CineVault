package remote

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

const igdDesc = `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device>
<deviceType>urn:schemas-upnp-org:device:InternetGatewayDevice:1</deviceType><deviceList><device>
<deviceType>urn:schemas-upnp-org:device:WANDevice:1</deviceType><deviceList><device>
<deviceType>urn:schemas-upnp-org:device:WANConnectionDevice:1</deviceType><serviceList><service>
<serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><controlURL>/ctl/IPConn</controlURL>
</service></serviceList></device></deviceList></device></deviceList></device></root>`

func waitRouter(t *testing.T, r *Router) RouterInfo {
	t.Helper()
	for i := 0; i < 200; i++ {
		if st := r.Status(); !st.Working {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("router never finished")
	return RouterInfo{}
}

func TestRouterUPnP(t *testing.T) {
	var mu sync.Mutex
	var actions []string
	igd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/desc.xml" {
			io.WriteString(w, igdDesc)
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		actions = append(actions, r.Header.Get("SOAPAction")+" "+string(b))
		mu.Unlock()
		if strings.Contains(r.Header.Get("SOAPAction"), "GetExternalIPAddress") {
			io.WriteString(w, `<s:Envelope><s:Body><u:R><NewExternalIPAddress>203.0.113.9</NewExternalIPAddress></u:R></s:Body></s:Envelope>`)
			return
		}
		io.WriteString(w, `<s:Envelope><s:Body/></s:Envelope>`)
	}))
	defer igd.Close()
	r := &Router{Discover: func(context.Context) (string, error) { return igd.URL + "/desc.xml", nil },
		Gateway: func() (netip.Addr, error) { return netip.Addr{}, errors.New("unused") }}
	s := Settings{Mode: ModeLetsEncrypt, Address: "home.example.com", Port: 443, DNS: DNSSettings{Provider: DNSDeSEC, Name: "me.dedyn.io"}}
	s.Check()
	r.Apply(s)
	st := waitRouter(t, r)
	if st.Method != "UPnP" || st.ExternalIP != "203.0.113.9" || st.Error != "" || len(st.Ports) != 1 || st.Ports[0] != (PortMap{443, 8443}) {
		t.Fatalf("status %+v", st)
	}
	mu.Lock()
	add := actions[1]
	mu.Unlock()
	for _, want := range []string{"#AddPortMapping", "<NewExternalPort>443</NewExternalPort>", "<NewInternalPort>8443</NewInternalPort>", "<NewInternalClient>127.0.0.1</NewInternalClient>"} {
		if !strings.Contains(add, want) {
			t.Errorf("AddPortMapping lacks %s: %s", want, add)
		}
	}
	// The port-80 check adds 80 → 8480.
	if w := Wanted(Settings{Mode: ModeLetsEncrypt, HTTPSPort: 8443, ACMEPort: 8480, Verify: CheckHTTP}); len(w) != 2 || w[1] != (PortMap{80, 8480}) {
		t.Errorf("wanted %v", w)
	}
	if w := Wanted(Settings{Mode: ModeSelfSigned, HTTPSPort: 8443, ManualPorts: true}); w != nil {
		t.Errorf("manual: %v", w)
	}
	r.Close()
	mu.Lock()
	last := actions[len(actions)-1]
	mu.Unlock()
	if !strings.Contains(last, "#DeletePortMapping") || r.Status().On {
		t.Errorf("closing: %s %+v", last, r.Status())
	}
}

func TestRouterNATPMP(t *testing.T) {
	pc, _ := net.ListenPacket("udp4", "127.0.0.1:0")
	defer pc.Close()
	var mu sync.Mutex
	var maps [][3]int
	go func() {
		buf := make([]byte, 64)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			switch {
			case n == 2 && buf[1] == 0:
				out := make([]byte, 12)
				out[1] = 128
				copy(out[8:], []byte{100, 70, 1, 2}) // a CGNAT address
				pc.WriteTo(out, from)
			case n == 12 && buf[1] == 2:
				in, ext, life := binary.BigEndian.Uint16(buf[4:]), binary.BigEndian.Uint16(buf[6:]), binary.BigEndian.Uint32(buf[8:])
				mu.Lock()
				maps = append(maps, [3]int{int(in), int(ext), int(life)})
				mu.Unlock()
				out := make([]byte, 16)
				out[1] = 130
				binary.BigEndian.PutUint16(out[8:], in)
				binary.BigEndian.PutUint16(out[10:], ext)
				binary.BigEndian.PutUint32(out[12:], life)
				pc.WriteTo(out, from)
			}
		}
	}()
	port := pc.LocalAddr().(*net.UDPAddr).Port
	r := &Router{Discover: func(context.Context) (string, error) { return "", errors.New("UPnP: no router answered") },
		Gateway: func() (netip.Addr, error) { return netip.MustParseAddr("127.0.0.1"), nil }, NATPMPPort: port}
	r.Apply(Settings{Mode: ModeSelfSigned, HTTPSPort: 8443})
	st := waitRouter(t, r)
	if st.Method != "NAT-PMP" || st.ExternalIP != "100.70.1.2" || st.Error != "" {
		t.Fatalf("status %+v", st)
	}
	r.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(maps) != 2 || maps[0] != [3]int{8443, 8443, 3600} || maps[1][2] != 0 {
		t.Errorf("mappings %v", maps)
	}
}

func TestRouterNothing(t *testing.T) {
	r := &Router{Discover: func(context.Context) (string, error) { return "", errors.New("UPnP: no router answered") },
		Gateway: func() (netip.Addr, error) { return netip.Addr{}, errors.New("no default route") }}
	r.Apply(Settings{Mode: ModeSelfSigned, HTTPSPort: 8443})
	st := waitRouter(t, r)
	if st.Method != "" || !strings.Contains(st.Error, "Turn on UPnP or NAT-PMP") || !st.On {
		t.Errorf("status %+v", st)
	}
	r.Close()
}

func TestShared(t *testing.T) {
	for _, c := range []struct{ router, public, want string }{
		{"100.70.1.2", "", "cgnat"},
		{"192.168.0.5", "", "double"},
		{"203.0.113.9", "203.0.113.9", ""},
		{"203.0.113.9", "198.51.100.1", "cgnat"},
		{"203.0.113.9", "", ""},
		{"", "203.0.113.9", ""},
	} {
		if got := Shared(c.router, c.public); got != c.want {
			t.Errorf("Shared(%q, %q) = %q, want %q", c.router, c.public, got, c.want)
		}
	}
}
