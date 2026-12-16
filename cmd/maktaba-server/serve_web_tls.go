package main

// The web port speaks TLS (Epic 35 story 35.17 D1): each connection's first byte decides
// between TLS with this machine's web certificate (serve_https.go) and plain HTTP, as the
// API port has done since story 35.16 (api/internal/cluster/link/listener.go). Plain HTTP
// is then served only where it is needed (D3, plainGate): from loopback, behind a proxy
// that ended TLS, for the public files a tool without TLS reads, and while
// cluster.lan_http is "apps", for the apps released before HTTPS; a browser's page gets
// the first-contact page (D4).

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/shared/go/pagetheme"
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

// homeCode is the home's code of a CA certificate's DER (story 35.17 D5): the first 16
// characters of the base32 of its SHA-256, in four groups of four. The API's ca.Code
// computes the same value (TestHomeCode there and here hold it).
func homeCode(der []byte) string {
	sum := sha256.Sum256(der)
	s := base32.StdEncoding.EncodeToString(sum[:])[:16]
	return s[0:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:16]
}

// plainAlways are the paths plain HTTP from the LAN always gets: the CA and its code (the
// first-contact page links them; a person checks the code), the status and the guide and
// lineup that tools without TLS read (Plex, monitors). None carries a sign-in.
var plainAlways = map[string]bool{
	"/api/cluster/ca.crt": true, "/api/cluster/ca.json": true, "/status.json": true,
	"/xmltv.xml": true, "/lineup.m3u": true,
}

// plainApp reports whether path is one the apps released before HTTPS use: the API, the
// streams and the WebSocket.
func plainApp(path string) bool {
	return strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/stream/") || path == "/ws" ||
		strings.HasPrefix(path, "/ws/")
}

// plainGate serves a request that came over plain HTTP only where story 35.17 D3 allows;
// TLS, loopback and a proxy that ended TLS pass through.
func plainGate(next http.Handler, wt *webTLS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil || loopbackRemote(r.RemoteAddr) || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			next.ServeHTTP(w, r)
			return
		}
		_, pol, caDER := wt.current()
		switch {
		case plainAlways[r.URL.Path]:
			next.ServeHTTP(w, r)
		case plainApp(r.URL.Path):
			if pol.LANHTTP != lanHTTPOff {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/problem+json")
			w.Header().Set("Upgrade", "TLS/1.2, HTTP/1.1")
			w.Header().Set("Connection", "Upgrade")
			w.WriteHeader(http.StatusUpgradeRequired)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "https_required", "title": "https_required",
				"detail": "This home answers its apps over HTTPS only: update the app.", "https": httpsURL(r, "/")})
		default:
			firstContact(w, r, caDER)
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
	return "https://" + r.Host + path
}

// firstContact is the browser's first-contact page (story 35.17 D4): the home's code, the
// CA's SHA-256 and its download, and Continue over HTTPS. No sign-in, no data, no script.
func firstContact(w http.ResponseWriter, r *http.Request, caDER []byte) {
	ar := strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Accept-Language"))), "ar")
	tx := firstContactEN
	lang, dir := "en", "ltr"
	if ar {
		tx, lang, dir = firstContactAR, "ar", "rtl"
	}
	target := r.URL.RequestURI()
	if !strings.HasPrefix(target, "/") {
		target = "/"
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="` + lang + `" dir="` + dir + `"><head>`)
	b.WriteString(pagetheme.Head(tx.title, ""))
	b.WriteString(`</head><body><main>`)
	b.WriteString("<h1>" + html.EscapeString(tx.heading) + "</h1>")
	b.WriteString("<p>" + html.EscapeString(tx.message) + "</p>")
	if caDER != nil {
		sum := sha256.Sum256(caDER)
		b.WriteString("<p>" + html.EscapeString(tx.code) + ` <strong dir="ltr" data-testid="home-code">` +
			homeCode(caDER) + "</strong></p>")
		b.WriteString(`<p class="mk-detail">` + html.EscapeString(tx.sha) + ` <code dir="ltr">` +
			hex.EncodeToString(sum[:]) + "</code></p>")
	}
	b.WriteString(`<p class="mk-detail">` + html.EscapeString(tx.install) + "</p>")
	b.WriteString("<nav>")
	b.WriteString(`<a href="` + html.EscapeString(httpsURL(r, target)) + `">` + html.EscapeString(tx.continueTo) + "</a>")
	if caDER != nil {
		b.WriteString(`<a href="/api/cluster/ca.crt" download="maktaba-home-ca.crt">` + html.EscapeString(tx.download) + "</a>")
	}
	b.WriteString("</nav></main></body></html>\n")
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", pagetheme.CSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Vary", "Accept-Language")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

type firstContactText struct {
	title, heading, message, code, sha, install, continueTo, download string
}

var firstContactEN = firstContactText{
	title:   "Maktaba · Connect securely",
	heading: "This home connects over HTTPS",
	message: "Maktaba encrypts everything between your devices and your home, on your own network too. " +
		"Your browser does not know this home's certificate yet, so it may warn you once.",
	code: "This home's code:",
	sha:  "Its certificate's SHA-256:",
	install: "To open it without a warning, download the home's certificate and add it to this device's " +
		"trusted certificates, after checking that the code matches the one in the home's Settings → Account. " +
		"The Maktaba apps check the code for you when you add the home.",
	continueTo: "Continue securely",
	download:   "Download the home's certificate",
}

var firstContactAR = firstContactText{
	title:   "مكتبة · اتصال آمن",
	heading: "يتصل هذا الجهاز الرئيسي عبر HTTPS",
	message: "تشفّر مكتبة كل ما بين أجهزتك وجهازك الرئيسي، على شبكتك المنزلية أيضًا. " +
		"لا يعرف متصفحك شهادة هذا الجهاز الرئيسي بعد، لذا قد يحذّرك مرة واحدة.",
	code: "رمز هذا الجهاز الرئيسي:",
	sha:  "بصمة SHA-256 لشهادته:",
	install: "لفتحه دون تحذير، نزّل شهادة الجهاز الرئيسي وأضفها إلى الشهادات الموثوقة على هذا الجهاز، " +
		"بعد التحقق من أن الرمز يطابق الرمز في إعداداته ← الحساب. " +
		"وتتحقق تطبيقات مكتبة من الرمز نيابةً عنك عند إضافته.",
	continueTo: "المتابعة بأمان",
	download:   "تنزيل شهادة الجهاز الرئيسي",
}
