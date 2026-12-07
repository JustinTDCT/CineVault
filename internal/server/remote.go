package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/JustinTDCT/CineVault/internal/auth"
	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/remote"
)

// Remote access (Remote access spec): HTTPS, which addresses are home, and
// what's refused from outside: anything not over HTTPS, too many failed
// sign-ins from one address, and (when chosen) admin changes.

// RemoteControl reads and changes Settings → Remote access; nil turns it
// off (everything counts as home).
type RemoteControl struct {
	Get func() remote.Settings
	// Set saves the settings and applies them (certificate, listeners).
	Set       func(ctx context.Context, s remote.Settings) error
	Certs     *remote.Certs
	Listeners *remote.Listeners
	Router    *remote.Router
	// Handoff checks an own domain's CNAME to the free name (tests
	// replace it; nil: remote.HandoffOK).
	Handoff func(ctx context.Context, from, to string) error
}

// DeviceStore keeps where signed-in devices were last seen, for the
// device lists; nil turns them off.
type DeviceStore interface {
	NoteDevice(ctx context.Context, sum []byte, ip string, home bool, agent string) error
	// Devices lists signed-in devices: one person's, or everyone's (0).
	Devices(ctx context.Context, userID int64) ([]Device, error)
	// SignOutDevice ends a device's sign-in (only that person's, unless
	// userID is 0); false when there was none.
	SignOutDevice(ctx context.Context, id, userID int64) (bool, error)
	DeviceID(ctx context.Context, sum []byte) (int64, error)
}

// Device is one signed-in device (catalog.Device).
type Device = catalog.Device

type visitorKey struct{}

// remoteNow is the settings in force (everything home when off).
func (s *Server) remoteNow() remote.Settings {
	if s.opt.Remote == nil || s.opt.Remote.Get == nil {
		return remote.Settings{}.Defaulted()
	}
	return s.opt.Remote.Get().Defaulted()
}

// visitor is the request's visitor (worked out by the guard).
func visitor(r *http.Request) remote.Visitor {
	if v, ok := r.Context().Value(visitorKey{}).(remote.Visitor); ok {
		return v
	}
	return remote.Visitor{Home: true, HTTPS: r.TLS != nil}
}

// signInPaths are the calls that try a password, PIN or setup code.
func signInPath(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {
	case "/api/auth/login", "/api/auth/setup", "/api/auth/profile", "/api/auth/switch":
		return true
	}
	return false
}

// statusWriter remembers the status a handler answered.
type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// remoteGate applies the outside rules before the rest of the guard: it
// reports whether the request may go on, and wraps the writer to count
// failed sign-ins from outside.
func (s *Server) remoteGate(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, *http.Request, func(), bool) {
	set := s.remoteNow()
	v := set.VisitorOf(r)
	if s.opt.Remote == nil {
		v.Home = true
	}
	r = r.WithContext(context.WithValue(r.Context(), visitorKey{}, v))
	noop := func() {}
	if v.Home {
		return w, r, noop, true
	}
	// From outside: HTTPS only.
	if !v.HTTPS {
		if !strings.HasPrefix(r.URL.Path, "/api/") && (r.Method == http.MethodGet || r.Method == http.MethodHead) && set.URL() != "" {
			http.Redirect(w, r, strings.TrimSuffix(set.URL(), "/")+r.URL.RequestURI(), http.StatusMovedPermanently)
			return w, r, noop, false
		}
		writeJSON(w, http.StatusForbidden, map[string]string{"code": "https_required",
			"error": "From outside your home network, CineVault only answers over HTTPS. " + httpsHint(set)})
		return w, r, noop, false
	}
	if !signInPath(r) {
		return w, r, noop, true
	}
	key := "ip:" + v.Addr.String()
	if locked, until := s.outside.Locked(key); locked {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("Too many failed sign-ins from your address. Try again after %s.", until.Local().Format("15:04")))
		return w, r, noop, false
	}
	sw := &statusWriter{ResponseWriter: w}
	after := func() {
		switch sw.code {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
			if s.outside.Fail(key) {
				s.opt.Log.Warn("remote: sign-ins from one address locked after repeated failures", "addr", v.Addr.String())
			}
		case http.StatusOK, http.StatusNoContent:
			s.outside.Clear(key)
		}
	}
	return sw, r, after, true
}

func httpsHint(set remote.Settings) string {
	if u := set.URL(); u != "" {
		return "Use " + u
	}
	return "An admin can turn HTTPS on in Settings → Remote access, at home."
}

// adminFromOutside reports whether an admin-only call comes from outside
// while Settings are kept to the home network.
func (s *Server) adminFromOutside(r *http.Request) bool {
	return !visitor(r).Home && s.remoteNow().AdminHomeOnly
}

// noteDevice records where a device was seen (throttled by the caller).
func (s *Server) noteDevice(r *http.Request, sum []byte) {
	if s.opt.Devices == nil || sum == nil {
		return
	}
	v := visitor(r)
	ip := ""
	if v.Addr.IsValid() {
		ip = v.Addr.String()
	}
	agent := r.UserAgent()
	if len(agent) > 300 {
		agent = agent[:300]
	}
	if err := s.opt.Devices.NoteDevice(r.Context(), sum, ip, v.Home, agent); err != nil {
		s.opt.Log.Warn("note device", "error", err)
	}
}

func (s *Server) remoteRoutes(mux *http.ServeMux) {
	if s.outside == nil {
		s.outside = &auth.Limiter{Max: 20, Lock: 30 * time.Minute}
	}
	mux.HandleFunc("GET /api/settings/remote", s.getRemote)
	mux.HandleFunc("PUT /api/settings/remote", s.putRemote)
	mux.HandleFunc("POST /api/settings/remote/certificate", s.uploadCertificate)
	mux.HandleFunc("POST /api/settings/remote/renew", s.renewCertificate)
	mux.HandleFunc("POST /api/settings/remote/retry", s.retryRemote)
	mux.HandleFunc("GET /api/me/devices", s.myDevices)
	mux.HandleFunc("DELETE /api/me/devices/{id}", s.signOutMyDevice)
	mux.HandleFunc("GET /api/devices", s.allDevices)
	mux.HandleFunc("DELETE /api/devices/{id}", s.signOutAnyDevice)
}

// RemoteView is GET /api/settings/remote.
type RemoteView struct {
	Settings remote.Settings     `json:"settings"`
	URL      string              `json:"url,omitempty"`
	Cert     remote.CertInfo     `json:"certificate"`
	Listen   remote.ListenStatus `json:"listening"`
	// AlwaysHome are the ranges that always count as home; LocalAddresses
	// this machine's own.
	AlwaysHome     []string `json:"always_home"`
	LocalAddresses []string `json:"local_addresses"`
	// You: the address this request came from, and whether that's home.
	YourAddress string `json:"your_address"`
	YouAreHome  bool   `json:"you_are_home"`
	// The free DNS service (its key is never sent, only whether it's set),
	// opening ports on the router, and whether the home's outside address
	// is shared ("cgnat") or behind a second router ("double").
	DNS     remote.DNSInfo    `json:"dns"`
	Router  remote.RouterInfo `json:"router"`
	Shared  string            `json:"shared,omitempty"`
	Handoff *HandoffView      `json:"handoff,omitempty"`
}

// HandoffView is the CNAME record an own domain needs for the DNS check.
type HandoffView struct {
	From    string `json:"from"`
	To      string `json:"to"`
	OK      bool   `json:"ok"`
	Problem string `json:"problem,omitempty"`
}

func (s *Server) remoteView(r *http.Request) RemoteView {
	set := s.remoteNow()
	v := visitor(r)
	out := RemoteView{Settings: set, URL: set.URL(), AlwaysHome: remote.PrivateRanges(), LocalAddresses: remote.LocalAddresses(), YouAreHome: v.Home}
	if v.Addr.IsValid() {
		out.YourAddress = v.Addr.String()
	}
	if s.opt.Remote.Certs != nil {
		out.Cert = s.opt.Remote.Certs.Info()
	}
	if s.opt.Remote.Listeners != nil {
		out.Listen = s.opt.Remote.Listeners.Status()
	}
	if s.opt.Remote.Certs != nil {
		out.DNS = s.opt.Remote.Certs.DNSStatus()
	}
	if s.opt.Remote.Router != nil {
		out.Router = s.opt.Remote.Router.Status()
	}
	out.Shared = remote.Shared(out.Router.ExternalIP, out.DNS.IP)
	if from, to := set.Handoff(); from != "" && set.UsesDNSCheck() {
		check := s.opt.Remote.Handoff
		if check == nil {
			check = remote.HandoffOK
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := check(ctx, from, to)
		cancel()
		out.Handoff = &HandoffView{From: from, To: to, OK: err == nil}
		if err != nil {
			out.Handoff.Problem = err.Error()
		}
	}
	return out
}

func (s *Server) remoteOff(w http.ResponseWriter) bool {
	if s.opt.Remote == nil {
		writeError(w, http.StatusServiceUnavailable, "Remote access isn't available on this server.")
		return true
	}
	return false
}

func (s *Server) getRemote(w http.ResponseWriter, r *http.Request) {
	if s.remoteOff(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.remoteView(r))
}

func (s *Server) putRemote(w http.ResponseWriter, r *http.Request) {
	if s.remoteOff(w) {
		return
	}
	var body struct {
		remote.Settings
		// DNSToken is the DNS service's key: kept apart, never sent back;
		// "" removes it, left out keeps it.
		DNSToken *string `json:"dns_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Send the remote access settings as JSON.")
		return
	}
	set := body.Settings
	if err := set.Check(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if c := s.opt.Remote.Certs; c != nil {
		if body.DNSToken != nil {
			if err := c.SetDNSToken(*body.DNSToken); err != nil {
				s.internalError(w, "keep the DNS key", err)
				return
			}
		}
		if set.DNS.Provider != "" && !c.HasDNSToken() {
			writeError(w, http.StatusBadRequest, "Paste the key (token) from "+map[string]string{remote.DNSDeSEC: "deSEC", remote.DNSDuckDNS: "Duck DNS"}[set.DNS.Provider]+".")
			return
		}
	}
	// Turning on "only from home" from outside would lock the person out.
	if set.AdminHomeOnly && !visitor(r).Home {
		writeError(w, http.StatusBadRequest, "You're outside your home network: turning this on now would lock you out of Settings. Do it from home.")
		return
	}
	if err := s.opt.Remote.Set(r.Context(), set); err != nil {
		s.internalError(w, "save remote access", err)
		return
	}
	writeJSON(w, http.StatusOK, s.remoteView(r))
}

// uploadCertificate is POST /api/settings/remote/certificate {"certificate",
// "key"} (PEM).
func (s *Server) uploadCertificate(w http.ResponseWriter, r *http.Request) {
	if s.remoteOff(w) || s.opt.Remote.Certs == nil {
		return
	}
	var body struct {
		Certificate string `json:"certificate"`
		Key         string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil || body.Certificate == "" || body.Key == "" {
		writeError(w, http.StatusBadRequest, "Paste the certificate (with its chain) and its private key, both in PEM.")
		return
	}
	if _, err := s.opt.Remote.Certs.Upload([]byte(body.Certificate), []byte(body.Key)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.remoteView(r))
}

// renewCertificate is POST /api/settings/remote/renew: ask Let's Encrypt
// now (in the background; the page shows when it's done).
func (s *Server) renewCertificate(w http.ResponseWriter, r *http.Request) {
	if s.remoteOff(w) || s.opt.Remote.Certs == nil {
		return
	}
	if s.remoteNow().Mode != remote.ModeLetsEncrypt {
		writeError(w, http.StatusBadRequest, "Let's Encrypt isn't the chosen way of doing HTTPS.")
		return
	}
	go func() { _ = s.opt.Remote.Certs.Renew(context.Background(), true) }()
	time.Sleep(50 * time.Millisecond) // so the page sees "working"
	writeJSON(w, http.StatusAccepted, s.remoteView(r))
}

// retryRemote is POST /api/settings/remote/retry: open the router's ports
// and point the name here again now.
func (s *Server) retryRemote(w http.ResponseWriter, r *http.Request) {
	if s.remoteOff(w) {
		return
	}
	set := s.remoteNow()
	if s.opt.Remote.Router != nil {
		s.opt.Remote.Router.Refresh(set)
	}
	if c := s.opt.Remote.Certs; c != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		_ = c.PointNow(ctx)
		cancel()
	}
	time.Sleep(50 * time.Millisecond)
	writeJSON(w, http.StatusOK, s.remoteView(r))
}

func (s *Server) devicesOff(w http.ResponseWriter) bool {
	if s.opt.Devices == nil {
		writeError(w, http.StatusServiceUnavailable, "Device lists aren't available on this server.")
		return true
	}
	return false
}

// devices lists devices, marking the one asking.
func (s *Server) devices(w http.ResponseWriter, r *http.Request, userID int64) {
	if s.devicesOff(w) {
		return
	}
	ds, err := s.opt.Devices.Devices(r.Context(), userID)
	if err != nil {
		s.internalError(w, "list devices", err)
		return
	}
	if wh := requestWho(r); wh != nil && wh.deviceSum != nil {
		if id, err := s.opt.Devices.DeviceID(r.Context(), wh.deviceSum); err == nil {
			for i := range ds {
				ds[i].This = ds[i].ID == id
			}
		}
	}
	if ds == nil {
		ds = []Device{}
	}
	writeJSON(w, http.StatusOK, ds)
}

func (s *Server) myDevices(w http.ResponseWriter, r *http.Request) {
	id, _, _ := me(r)
	if id == 0 {
		writeJSON(w, http.StatusOK, []Device{})
		return
	}
	s.devices(w, r, id)
}

func (s *Server) allDevices(w http.ResponseWriter, r *http.Request) { s.devices(w, r, 0) }

func (s *Server) signOutDevice(w http.ResponseWriter, r *http.Request, userID int64) {
	if s.devicesOff(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	done, err := s.opt.Devices.SignOutDevice(r.Context(), id, userID)
	if err != nil {
		s.internalError(w, "sign the device out", err)
		return
	}
	if !done {
		writeError(w, http.StatusNotFound, "No such device")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) signOutMyDevice(w http.ResponseWriter, r *http.Request) {
	id, _, _ := me(r)
	if id == 0 {
		writeError(w, http.StatusNotFound, "No such device")
		return
	}
	s.signOutDevice(w, r, id)
}

func (s *Server) signOutAnyDevice(w http.ResponseWriter, r *http.Request) { s.signOutDevice(w, r, 0) }
