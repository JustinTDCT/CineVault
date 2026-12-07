package remote

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Listeners runs the HTTPS listener (and, for Let's Encrypt, the port its
// check comes in on) as the settings say, starting, moving and stopping
// them when the settings change. The home network's HTTP listener isn't
// here: it always runs.
type Listeners struct {
	Handler http.Handler
	Certs   *Certs
	Log     *slog.Logger

	mu       sync.Mutex
	tlsSrv   *http.Server
	tlsPort  int
	acmeSrv  *http.Server
	acmePort int
	status   ListenStatus
}

// ListenStatus is what's listening, for the page.
type ListenStatus struct {
	HTTPS     string `json:"https,omitempty"` // ":8443" while listening
	ACME      string `json:"acme,omitempty"`  // ":8480" while listening
	HTTPSErr  string `json:"https_error,omitempty"`
	ACMEError string `json:"acme_error,omitempty"`
}

// Status is what's listening.
func (l *Listeners) Status() ListenStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

func (l *Listeners) log() *slog.Logger {
	if l.Log != nil {
		return l.Log
	}
	return slog.Default()
}

// Apply makes the listeners match the settings.
func (l *Listeners) Apply(s Settings) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s.ServesTLS() {
		if l.tlsSrv == nil || l.tlsPort != s.HTTPSPort {
			l.stop(&l.tlsSrv)
			l.status.HTTPS, l.status.HTTPSErr = "", ""
			srv := &http.Server{
				Handler:           l.Certs.ChallengeHandler(l.Handler),
				ReadHeaderTimeout: 10 * time.Second,
				TLSConfig:         &tls.Config{GetCertificate: l.Certs.GetCertificate, MinVersion: tls.VersionTLS12},
				ErrorLog:          slog.NewLogLogger(quietTLS{l.log().Handler()}, slog.LevelDebug),
			}
			if addr, err := l.listen(srv, s.HTTPSPort, true); err != nil {
				l.status.HTTPSErr = err.Error()
			} else {
				l.tlsSrv, l.tlsPort, l.status.HTTPS = srv, s.HTTPSPort, addr
			}
		}
	} else {
		l.stop(&l.tlsSrv)
		l.status.HTTPS, l.status.HTTPSErr = "", ""
	}

	// The port-80 check's listener: not needed when checking by DNS.
	if s.Mode == ModeLetsEncrypt && !s.UsesDNSCheck() {
		if l.acmeSrv == nil || l.acmePort != s.ACMEPort {
			l.stop(&l.acmeSrv)
			l.status.ACME, l.status.ACMEError = "", ""
			// Let's Encrypt's checks; anything else goes to HTTPS.
			redirect := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				host := r.Host
				if h, _, err := net.SplitHostPort(host); err == nil {
					host = h
				}
				target := s.URL()
				if target == "" {
					target = fmt.Sprintf("https://%s:%d/", host, s.OuterPort())
				}
				http.Redirect(w, r, strings.TrimSuffix(target, "/")+r.URL.RequestURI(), http.StatusMovedPermanently)
			})
			srv := &http.Server{Handler: l.Certs.ChallengeHandler(redirect), ReadHeaderTimeout: 10 * time.Second}
			if addr, err := l.listen(srv, s.ACMEPort, false); err != nil {
				l.status.ACMEError = err.Error()
			} else {
				l.acmeSrv, l.acmePort, l.status.ACME = srv, s.ACMEPort, addr
			}
		}
	} else {
		l.stop(&l.acmeSrv)
		l.status.ACME, l.status.ACMEError = "", ""
	}
}

func (l *Listeners) listen(srv *http.Server, port int, tlsOn bool) (string, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		var oe *net.OpError
		if errors.As(err, &oe) && strings.Contains(err.Error(), "address already in use") {
			return "", fmt.Errorf("Port %d is already in use by something else on this machine.", port)
		}
		return "", fmt.Errorf("Can't listen on port %d: %v", port, err)
	}
	addr := ln.Addr().String()
	go func() {
		var err error
		if tlsOn {
			err = srv.ServeTLS(ln, "", "")
		} else {
			err = srv.Serve(ln)
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			l.log().Warn("listener stopped", "addr", addr, "error", err)
		}
	}()
	l.log().Info("listening", "addr", addr, "https", tlsOn)
	return addr, nil
}

func (l *Listeners) stop(p **http.Server) {
	if *p == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = (*p).Shutdown(ctx)
	*p = nil
}

// Close stops every listener.
func (l *Listeners) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stop(&l.tlsSrv)
	l.stop(&l.acmeSrv)
}

// quietTLS drops the handshake errors every internet-facing server logs
// all day (scanners, plain HTTP to the HTTPS port).
type quietTLS struct{ slog.Handler }

func (q quietTLS) Handle(ctx context.Context, r slog.Record) error {
	if strings.Contains(r.Message, "TLS handshake error") {
		return nil
	}
	return q.Handler.Handle(ctx, r)
}
