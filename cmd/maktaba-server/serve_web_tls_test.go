package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// webDir writes a CA, a web certificate it signed for 127.0.0.1 and localhost, and (when
// pol is not nil) the web port's policy, as the API keeps them; it returns the CA.
func webDir(t *testing.T, dir string, pol *webPolicy) *x509.Certificate {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "home CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "web"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	kder, _ := x509.MarshalECPrivateKey(key)
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(webKeyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}))
	write(webCertFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	if pol != nil {
		b, _ := json.Marshal(pol)
		write(webPolicyFile, b)
	}
	return ca
}

// One port: TLS with the web certificate, chained to the home's CA and valid for the
// address, and plain HTTP from loopback (story 35.17 AC1, D1).
func TestWebPortSpeaksTLSAndHTTP(t *testing.T) {
	dir := t.TempDir()
	ca := webDir(t, dir, &webPolicy{})
	wt := newWebTLS([]string{dir}, "")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, map[bool]string{true: "tls", false: "plain"}[r.TLS != nil])
	})
	srv := &http.Server{Handler: plainGate(h), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(newSniffListener(ln, wt.config())) }()
	t.Cleanup(func() { _ = srv.Close() })
	addr := ln.Addr().String()

	roots := x509.NewCertPool()
	roots.AddCert(ca)
	pinned := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
	get := func(c *http.Client, u string) string {
		t.Helper()
		resp, err := c.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if got := get(pinned, "https://"+addr+"/api/x"); got != "tls" {
		t.Fatalf("https answered %q", got)
	}
	// loopback keeps plain HTTP (the desktop app, the relay agent)
	if got := get(&http.Client{Timeout: 3 * time.Second}, "http://"+addr+"/api/x"); got != "plain" {
		t.Fatalf("plain HTTP from loopback answered %q", got)
	}
	// a client that does not know the home's CA is refused by its own check
	if _, err := (&http.Client{Timeout: 3 * time.Second}).Get("https://" + addr + "/"); err == nil {
		t.Fatal("the web certificate verified against the system's roots")
	}
}

// Plain HTTP from the LAN (story 35.17 AC4): the public files, 426 https_required for
// everything an app asks (signed streams too: no client is handed one on plain HTTP), and a
// redirect to the same address over HTTPS for a page; TLS and a proxy that ended TLS pass.
func TestPlainHTTPFromTheLAN(t *testing.T) {
	gate := plainGate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "served")
	}))
	do := func(method, target string, edit func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://192.168.1.20:8088"+target, nil)
		r.RemoteAddr = "192.168.1.30:51000"
		if edit != nil {
			edit(r)
		}
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, r)
		return w
	}
	get := func(target string, edit func(*http.Request)) *httptest.ResponseRecorder {
		return do(http.MethodGet, target, edit)
	}

	// a page: straight to HTTPS, same host, port, path and query; not kept by the browser
	page := get("/library?x=1", nil)
	if page.Code != http.StatusTemporaryRedirect || page.Header().Get("Location") != "https://192.168.1.20:8088/library?x=1" ||
		strings.Contains(page.Body.String(), "served") {
		t.Fatalf("a page: %d %q %s", page.Code, page.Header().Get("Location"), page.Body.String())
	}
	if loc := get("/tv/", nil).Header().Get("Location"); loc != "https://192.168.1.20:8088/tv/" {
		t.Fatalf("/tv/ went to %q", loc)
	}

	// the public files
	for _, p := range []string{"/api/cluster/ca.crt", "/api/cluster/ca.json", "/api/discovery/home", "/status.json", "/xmltv.xml", "/lineup.m3u"} {
		if got := get(p, nil).Body.String(); got != "served" {
			t.Fatalf("%s answered %q", p, got)
		}
	}

	// everything an app asks: 426 https_required, said as "update the app"
	const sid = "/stream/2b7c1f9e-0a4d-4c55-9d9e-2f1a3b4c5d6e"
	for _, p := range []string{"/api/videos", "/api/auth/login", "/api/discovery/home/x", "/ws", sid + "/manifest.m3u8",
		sid + "/manifest.m3u8?sig=a.b.c", "/stream/direct/2b7c1f9e-0a4d-4c55-9d9e-2f1a3b4c5d6e?sig=a.b.c"} {
		w := get(p, nil)
		var pr map[string]any
		if w.Code != http.StatusUpgradeRequired || json.Unmarshal(w.Body.Bytes(), &pr) != nil ||
			pr["code"] != "https_required" || pr["https"] != "https://192.168.1.20:8088/" || pr["title"] != "Update this app" {
			t.Fatalf("%s: %d %s", p, w.Code, w.Body.String())
		}
	}
	if got := do(http.MethodPost, "/api/auth/login", nil).Code; got != http.StatusUpgradeRequired {
		t.Fatalf("a POST sign-in: %d", got)
	}

	// TLS, and a proxy that ended TLS, pass
	if got := get("/api/videos", func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") }).Body.String(); got != "served" {
		t.Fatalf("behind a TLS proxy: %q", got)
	}
	if got := get("/api/videos", func(r *http.Request) { r.TLS = &tls.ConnectionState{} }).Body.String(); got != "served" {
		t.Fatalf("over TLS: %q", got)
	}
}

// A redirect never leaves the request's own host: a path that starts with // is not taken
// as another host.
func TestPlainRedirectStaysOnTheHost(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "http://192.168.1.20:8088/", nil)
	r.URL.Path = "//evil.example/x"
	if got := httpsURL(r, r.URL.RequestURI()); got != "https://192.168.1.20:8088/" {
		t.Fatalf("redirect to %q", got)
	}
}

// An API from before story 35.17 writes no policy: 8443 follows the certificate as it did.
func TestWebTLSWithoutAPolicy(t *testing.T) {
	dir := t.TempDir()
	webDir(t, dir, nil)
	cert, pol := newWebTLS([]string{dir}, "").current()
	if cert == nil || !pol.HTTPS8443 {
		t.Fatalf("cert %v, policy %+v", cert != nil, pol)
	}
	cert, pol = newWebTLS([]string{t.TempDir()}, "").current()
	if cert != nil || pol.HTTPS8443 {
		t.Fatalf("no files: cert %v, policy %+v", cert != nil, pol)
	}
}

// Epic 50 story 50.37 §4: the web port presents the public name's chain to a handshake for a
// name under it, and the home's own certificate to any other (an address, no name, another
// name); with the public chain gone, every handshake gets the home's own.
func TestWebPortPicksThePublicNameBySNI(t *testing.T) {
	dir, pub := t.TempDir(), t.TempDir()
	webDir(t, dir, &webPolicy{})
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: "*.0123abcd.direct.example"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour),
		DNSNames: []string{"*.0123abcd.direct.example"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kder, _ := x509.MarshalPKCS8PrivateKey(key)
	_ = os.WriteFile(filepath.Join(pub, publicKeyFile), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kder}), 0o600)
	_ = os.WriteFile(filepath.Join(pub, publicWebFile), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)

	wt := newWebTLS([]string{dir}, pub)
	cfg := wt.config()
	leafFor := func(name string) string {
		t.Helper()
		c, err := cfg.GetCertificate(&tls.ClientHelloInfo{ServerName: name})
		if err != nil {
			t.Fatal(err)
		}
		leaf, _ := x509.ParseCertificate(c.Certificate[0])
		return leaf.Subject.CommonName
	}
	if got := leafFor("192-168-1-20.0123abcd.direct.example"); got != "*.0123abcd.direct.example" {
		t.Fatalf("the public name got %q", got)
	}
	for _, name := range []string{"", "localhost", "192-168-1-20.ffff0000.direct.example", "a.b.0123abcd.direct.example"} {
		if got := leafFor(name); got != "web" {
			t.Fatalf("%q got %q, want the home's own", name, got)
		}
	}
	_ = os.Remove(filepath.Join(pub, publicWebFile))
	wt.load()
	if got := leafFor("192-168-1-20.0123abcd.direct.example"); got != "web" {
		t.Fatalf("with the public name off: %q", got)
	}
}
