package main

// The web port speaks TLS (Epic 35 story 35.17 D1): each connection's first byte decides
// between TLS with this machine's web certificate (serve_https.go) and plain HTTP, as the
// API port has done since story 35.16 (api/internal/cluster/link/listener.go). Plain HTTP
// is then served only where it is needed (D3, plainGate): from loopback, behind a proxy
// that ended TLS, and for the public files a tool without TLS reads. Anything an app asks
// is refused (426), and a browser's page is redirected to the same address over HTTPS (D4).

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// sniffTimeout bounds the wait for a connection's first byte.
const sniffTimeout = 10 * time.Second

// sniffListener splits one port between TLS and plain HTTP by the first byte of each
// connection (a TLS handshake record opens with 0x16). A connection is classified off the
// accept loop, so a slow client holds up nobody.
type sniffListener struct {
	net.Listener
	cfg   *tls.Config
	conns chan net.Conn
	errs  chan error
	once  sync.Once
	done  chan struct{}
}

func newSniffListener(ln net.Listener, cfg *tls.Config) *sniffListener {
	s := &sniffListener{Listener: ln, cfg: cfg, conns: make(chan net.Conn), errs: make(chan error, 1),
		done: make(chan struct{})}
	go s.loop()
	return s
}

func (s *sniffListener) loop() {
	var delay time.Duration
	for {
		c, err := s.Listener.Accept()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				delay = min(max(delay*2, 5*time.Millisecond), time.Second)
				time.Sleep(delay)
				continue
			}
			select {
			case s.errs <- err:
			case <-s.done:
			}
			return
		}
		delay = 0
		go s.classify(c)
	}
}

func (s *sniffListener) classify(c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(sniffTimeout))
	var first [1]byte
	n, err := c.Read(first[:])
	_ = c.SetReadDeadline(time.Time{})
	if err != nil || n == 0 {
		_ = c.Close()
		return
	}
	var out net.Conn = &peekedConn{Conn: c, first: first[0], has: true}
	if first[0] == 0x16 {
		out = tls.Server(out, s.cfg)
	}
	select {
	case s.conns <- out:
	case <-s.done:
		_ = c.Close()
	}
}

func (s *sniffListener) Accept() (net.Conn, error) {
	select {
	case c := <-s.conns:
		return c, nil
	case err := <-s.errs:
		return nil, err
	case <-s.done:
		return nil, net.ErrClosed
	}
}

func (s *sniffListener) Close() error {
	s.once.Do(func() { close(s.done) })
	return s.Listener.Close()
}

// peekedConn is a connection whose first byte was read already.
type peekedConn struct {
	net.Conn
	first byte
	has   bool
	mu    sync.Mutex
}

func (p *peekedConn) Read(b []byte) (int, error) {
	p.mu.Lock()
	if p.has && len(b) > 0 {
		b[0] = p.first
		p.has = false
		p.mu.Unlock()
		return 1, nil
	}
	p.mu.Unlock()
	return p.Conn.Read(b)
}

// plainAlways are the paths plain HTTP from the LAN always gets: the CA and its code (a
// person installs the CA in a browser after checking the code), the home's public
// description (the TV launchers scan the LAN over plain HTTP for it, then move to the
// home's HTTPS name it lists; an app from before HTTPS reads it before signing in, so the
// refusal it then meets says "update the app"), and the status, guide and lineup that tools
// without TLS read (Plex, monitors). None carries a sign-in or a person's data.
var plainAlways = map[string]bool{
	"/api/cluster/ca.crt": true, "/api/cluster/ca.json": true, "/api/discovery/home": true,
	"/status.json": true, "/xmltv.xml": true, "/lineup.m3u": true,
}

// plainApp reports whether path is one only an app or a signed-in page asks for: the API,
// the streams and the WebSocket.
func plainApp(path string) bool {
	return strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/stream/") || path == "/ws" ||
		strings.HasPrefix(path, "/ws/")
}

// httpsRequired is the refusal an app's request gets over plain HTTP from the LAN. The
// apps from before HTTPS show "Update this app" for any 426 at sign-in and on restore.
func httpsRequired(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Upgrade", "TLS/1.2, HTTP/1.1")
	w.Header().Set("Connection", "Upgrade")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUpgradeRequired)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": http.StatusUpgradeRequired, "code": "https_required",
		"title":  "Update this app",
		"detail": "This home answers its apps over HTTPS only. Update the app to connect to it.",
		"https":  httpsURL(r, "/")})
}

// plainGate serves a request that came over plain HTTP only where story 35.17 D3 allows;
// TLS, loopback and a proxy that ended TLS pass through.
func plainGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil || loopbackRemote(r.RemoteAddr) || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			next.ServeHTTP(w, r)
			return
		}
		switch {
		case plainAlways[r.URL.Path]:
			next.ServeHTTP(w, r)
		case plainApp(r.URL.Path):
			httpsRequired(w, r)
		default:
			// a browser's page (D4): the same address over HTTPS. 307, not a permanent
			// redirect a browser would keep.
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, httpsURL(r, r.URL.RequestURI()), http.StatusTemporaryRedirect)
		}
	})
}

// loopbackRemote reports whether a request came from this machine.
func loopbackRemote(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// httpsURL is the request's address over HTTPS, on the same host and port, at path.
func httpsURL(r *http.Request, path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		path = "/"
	}
	return "https://" + r.Host + path
}
