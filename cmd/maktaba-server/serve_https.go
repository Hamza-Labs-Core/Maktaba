package main

// HTTPS on the web port (Epic 35 story 35.17) and on 8443 (story 35.16 AC15, design
// §18.9). The API keeps this machine's web certificate from the home's cluster CA where
// this supervisor reads it (cluster-web.crt/.key: the home's in the keys directory, a
// node's beside its node.json), with the web port's policy beside it (cluster-web.json:
// cluster.lan_http and whether 8443 is on). The web port speaks TLS with that certificate
// whenever it is there (serve_web_tls.go); 8443 serves the same pages while the policy
// says so (an API from before story 35.17 writes no policy: 8443 then follows the
// certificate, as it did).

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/ports"
)

// httpsAddr is the HTTPS port (ports.WebHTTPS).
var httpsAddr = ports.WebHTTPS.Addr()

// The web certificate's files and the web port's policy, as the API writes them
// (api/internal/cluster/link/files.go), and the cluster CA's certificate beside them (the
// home's cluster-ca.crt in its keys directory, a node's copy beside its node.json).
const (
	webCertFile   = "cluster-web.crt"
	webKeyFile    = "cluster-web.key"
	webPolicyFile = "cluster-web.json"
	caCertFile    = "cluster-ca.crt"
)

// The values of cluster.lan_http (story 35.17 D3).
const (
	lanHTTPApps = "apps"
	lanHTTPOff  = "off"
)

// webCertDirs are where the API leaves the web certificate (the home's keys directory,
// a node's node.json folder).
func webCertDirs() []string {
	return []string{config.KeysDir(), filepath.Dir(config.LocalNodeConfigPath())}
}

// webPolicy is cluster-web.json.
type webPolicy struct {
	LANHTTP   string `json:"lan_http"`
	HTTPS8443 bool   `json:"https_8443"`
}

// webTLS is the web port's TLS side as the files say now: the certificate, the policy and
// the CA (for the first-contact page's code). load reads them again.
type webTLS struct {
	dirs []string

	mu    sync.Mutex
	cert  *tls.Certificate
	pol   webPolicy
	caDER []byte
}

func newWebTLS(dirs []string) *webTLS {
	w := &webTLS{dirs: dirs}
	w.load()
	return w
}

// load reads the files: the first directory holding the certificate's pair gives the
// certificate, its policy and its CA.
func (w *webTLS) load() {
	var cert *tls.Certificate
	pol := webPolicy{LANHTTP: lanHTTPApps}
	var caDER []byte
	for _, d := range w.dirs {
		pair, err := tls.LoadX509KeyPair(filepath.Join(d, webCertFile), filepath.Join(d, webKeyFile))
		if err != nil {
			continue
		}
		cert = &pair
		if b, err := os.ReadFile(filepath.Join(d, webPolicyFile)); err == nil {
			var p webPolicy
			if json.Unmarshal(b, &p) == nil {
				pol.HTTPS8443 = p.HTTPS8443
				if p.LANHTTP == lanHTTPOff {
					pol.LANHTTP = lanHTTPOff
				}
			}
		} else {
			pol.HTTPS8443 = true // an API from before story 35.17: the certificate is the rule
		}
		if b, err := os.ReadFile(filepath.Join(d, caCertFile)); err == nil {
			if blk, _ := pem.Decode(b); blk != nil {
				if c, err := x509.ParseCertificate(blk.Bytes); err == nil && c.IsCA {
					caDER = c.Raw
				}
			}
		}
		break
	}
	w.mu.Lock()
	w.cert, w.pol, w.caDER = cert, pol, caDER
	w.mu.Unlock()
}

// current is the certificate (nil: none yet), the policy and the CA's DER (nil: unknown).
func (w *webTLS) current() (*tls.Certificate, webPolicy, []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cert, w.pol, w.caDER
}

// config is the web port's TLS: the certificate in hand at each handshake.
func (w *webTLS) config() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		if c, _, _ := w.current(); c != nil {
			return c, nil
		}
		return nil, errors.New("no web certificate yet")
	}}
}

// serveHTTPS keeps wt current (every `every`) and runs the web pages on 8443 while the
// policy says so and there is a certificate, until ctx ends.
func serveHTTPS(ctx context.Context, h http.Handler, wt *webTLS, addr string, every time.Duration) {
	var srv *http.Server
	stop := func() {
		if srv != nil {
			sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = srv.Shutdown(sctx)
			cancel()
			srv = nil
			fmt.Fprintln(os.Stderr, "[serve] HTTPS on 8443 stopped (tls_web_https off)")
		}
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		wt.load()
		cert, pol, _ := wt.current()
		switch {
		case cert == nil || !pol.HTTPS8443:
			stop()
		case srv == nil:
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				fmt.Fprintf(os.Stderr, "[serve] HTTPS cannot listen on %s: %v\n", addr, err)
				break
			}
			srv = &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
			go func(s *http.Server, l net.Listener) {
				if err := s.Serve(tls.NewListener(l, wt.config())); err != nil && !errors.Is(err, http.ErrServerClosed) {
					fmt.Fprintf(os.Stderr, "[serve] HTTPS server error: %v\n", err)
				}
			}(srv, ln)
			fmt.Fprintf(os.Stderr, "[serve] web UI over HTTPS on %s (cluster CA certificate)\n", addr)
		}
		select {
		case <-ctx.Done():
			stop()
			return
		case <-t.C:
		}
	}
}
