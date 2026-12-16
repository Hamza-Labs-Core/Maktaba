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

// The same value as the API's ca.TestHomeCode and the apps' tests.
func TestHomeCode(t *testing.T) {
	if got, want := homeCode([]byte("maktaba")), "22HB-YLOG-GPXP-PURU"; got != want {
		t.Fatalf("homeCode = %s, want %s", got, want)
	}
}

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
	write(caCertFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}))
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
	ca := webDir(t, dir, &webPolicy{LANHTTP: lanHTTPOff})
	wt := newWebTLS([]string{dir})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, map[bool]string{true: "tls", false: "plain"}[r.TLS != nil])
	})
	srv := &http.Server{Handler: plainGate(h, wt), ReadHeaderTimeout: 5 * time.Second}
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
	// loopback keeps plain HTTP whatever cluster.lan_http says (the desktop app, the relay agent)
	if got := get(&http.Client{Timeout: 3 * time.Second}, "http://"+addr+"/api/x"); got != "plain" {
		t.Fatalf("plain HTTP from loopback answered %q", got)
	}
	// a client that does not know the home's CA is refused by its own check
	if _, err := (&http.Client{Timeout: 3 * time.Second}).Get("https://" + addr + "/"); err == nil {
		t.Fatal("the web certificate verified against the system's roots")
	}
}

// Plain HTTP from the LAN (story 35.17 AC4): the first-contact page with the home's code,
// the CA and the public files, /api while cluster.lan_http is apps and 426 when it is off;
// TLS and a proxy that ended TLS pass.
func TestPlainHTTPFromTheLAN(t *testing.T) {
	dir := t.TempDir()
	ca := webDir(t, dir, &webPolicy{LANHTTP: lanHTTPApps})
	wt := newWebTLS([]string{dir})
	gate := plainGate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "served")
	}), wt)
	do := func(path string, edit func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "http://192.168.1.20:8088"+path, nil)
		r.RemoteAddr = "192.168.1.30:51000"
		if edit != nil {
			edit(r)
		}
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, r)
		return w
	}
	page := do("/library?x=1", nil)
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, homeCode(ca.Raw)) ||
		!strings.Contains(body, `href="https://192.168.1.20:8088/library?x=1"`) || strings.Contains(body, "served") {
		t.Fatalf("first-contact page: %d %s", page.Code, body)
	}
	if !strings.Contains(body, `href="/api/cluster/ca.crt"`) || !strings.Contains(page.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatal("the page does not offer the CA, or has no CSP")
	}
	if ar := do("/", func(r *http.Request) { r.Header.Set("Accept-Language", "ar-EG,ar;q=0.9") }).Body.String(); !strings.Contains(ar, `lang="ar" dir="rtl"`) {
		t.Fatalf("an Arabic browser got %s", ar)
	}
	for _, p := range []string{"/api/cluster/ca.crt", "/api/cluster/ca.json", "/status.json", "/xmltv.xml", "/api/videos", "/stream/x/index.m3u8"} {
		if got := do(p, nil).Body.String(); got != "served" {
			t.Fatalf("%s in apps answered %q", p, got)
		}
	}

	// off: the apps' paths answer 426 https_required; the public files still answer
	b, _ := json.Marshal(webPolicy{LANHTTP: lanHTTPOff})
	if err := os.WriteFile(filepath.Join(dir, webPolicyFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	wt.load()
	for _, p := range []string{"/api/videos", "/stream/x/index.m3u8", "/ws"} {
		w := do(p, nil)
		var pr map[string]string
		if w.Code != http.StatusUpgradeRequired || json.Unmarshal(w.Body.Bytes(), &pr) != nil ||
			pr["code"] != "https_required" || pr["https"] != "https://192.168.1.20:8088/" {
			t.Fatalf("%s in off: %d %s", p, w.Code, w.Body.String())
		}
	}
	if got := do("/api/cluster/ca.crt", nil).Body.String(); got != "served" {
		t.Fatalf("ca.crt in off answered %q", got)
	}
	if got := do("/api/videos", func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") }).Body.String(); got != "served" {
		t.Fatalf("behind a TLS proxy: %q", got)
	}
	if got := do("/api/videos", func(r *http.Request) { r.TLS = &tls.ConnectionState{} }).Body.String(); got != "served" {
		t.Fatalf("over TLS: %q", got)
	}
}

// An API from before story 35.17 writes no policy: apps, and 8443 follows the
// certificate as it did.
func TestWebTLSWithoutAPolicy(t *testing.T) {
	dir := t.TempDir()
	webDir(t, dir, nil)
	cert, pol, ca := newWebTLS([]string{dir}).current()
	if cert == nil || ca == nil || pol.LANHTTP != lanHTTPApps || !pol.HTTPS8443 {
		t.Fatalf("cert %v, ca %v, policy %+v", cert != nil, ca != nil, pol)
	}
	cert, pol, _ = newWebTLS([]string{t.TempDir()}).current()
	if cert != nil || pol.HTTPS8443 || pol.LANHTTP != lanHTTPApps {
		t.Fatalf("no files: cert %v, policy %+v", cert != nil, pol)
	}
}
