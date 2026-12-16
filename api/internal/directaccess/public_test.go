package directaccess

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// T01 (story 50.37): the same fixed key's ID as the cloud's direct.KeyHomeID test, built the
// same way (a fixed scalar, no private key kept in the repository).
func TestKeyHomeIDMatchesTheCloud(t *testing.T) {
	d := sha256.Sum256([]byte("maktaba direct-key-v1 test"))
	k, err := ecdh.P256().NewPrivateKey(d[:])
	if err != nil {
		t.Fatal(err)
	}
	x, y := elliptic.Unmarshal(elliptic.P256(), k.PublicKey().Bytes()) //nolint:staticcheck // the point's coordinates, for x509
	spki, err := x509.MarshalPKIXPublicKey(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y})
	if err != nil {
		t.Fatal(err)
	}
	if got := KeyHomeID(spki); got != "706f72dd6f5b9c89e59d881815bef9f8" {
		t.Fatalf("KeyHomeID drifted from the cloud's: %s", got)
	}
}

// fakeCloud is the cloud's three routes for one domain, issuing from its own CA.
type fakeCloud struct {
	t      *testing.T
	mu     sync.Mutex
	calls  []string
	names  map[string]bool
	csr    map[string]*x509.CertificateRequest
	chain  map[string]string
	busy   bool // answer 429
	off    bool // answer direct_off
	hold   bool // keep a CSR pending
	life   time.Duration
	caKey  *ecdsa.PrivateKey
	caCert *x509.Certificate
}

func newFakeCloud(t *testing.T) (*fakeCloud, *httptest.Server) {
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fake CA"}, IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(365 * 24 * time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &caKey.PublicKey, caKey)
	ca, _ := x509.ParseCertificate(der)
	c := &fakeCloud{t: t, names: map[string]bool{}, csr: map[string]*x509.CertificateRequest{},
		chain: map[string]string{}, life: 90 * 24 * time.Hour, caKey: caKey, caCert: ca}
	srv := httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(srv.Close)
	return c, srv
}

func (c *fakeCloud) fail(w http.ResponseWriter, status int, code string) {
	if status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "120")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "message": code})
}

func (c *fakeCloud) serve(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, r.Method+" "+r.URL.Path)
	switch {
	case c.off:
		c.fail(w, http.StatusNotFound, "direct_off")
		return
	case c.busy:
		c.fail(w, http.StatusTooManyRequests, "direct_busy")
		return
	}
	readCSR := func() *x509.CertificateRequest {
		var body struct {
			CSR []byte `json:"csr"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		csr, err := x509.ParseCertificateRequest(body.CSR)
		if err != nil || csr.CheckSignature() != nil {
			return nil
		}
		return csr
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/direct/names":
		csr := readCSR()
		if csr == nil || csr.Subject.CommonName != NameRequestSubject {
			c.fail(w, http.StatusBadRequest, "direct_bad_csr")
			return
		}
		spki, _ := x509.MarshalPKIXPublicKey(csr.PublicKey)
		id := KeyHomeID(spki)
		c.names[id] = true
		_ = json.NewEncoder(w).Encode(map[string]string{"home_id": id, "domain": "direct.example", "name": "*." + id + ".direct.example"})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/direct/certificates":
		csr := readCSR()
		if csr == nil {
			c.fail(w, http.StatusBadRequest, "direct_bad_csr")
			return
		}
		spki, _ := x509.MarshalPKIXPublicKey(csr.PublicKey)
		id := KeyHomeID(spki)
		if !c.names[id] || len(csr.DNSNames) != 1 || csr.DNSNames[0] != "*."+id+".direct.example" {
			c.fail(w, http.StatusBadRequest, "direct_bad_csr")
			return
		}
		c.csr[id] = csr
		if !c.hold {
			c.issue(id)
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"state": "pending"})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/direct/certificates/"):
		id := strings.TrimPrefix(r.URL.Path, "/v1/direct/certificates/")
		if !c.names[id] {
			c.fail(w, http.StatusNotFound, "direct_unknown")
			return
		}
		state := "none"
		if c.csr[id] != nil {
			state = "pending"
		} else if c.chain[id] != "" {
			state = "issued"
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"state": state, "chain": c.chain[id]})
	default:
		http.NotFound(w, r)
	}
}

// issue signs the waiting CSR (mu held).
func (c *fakeCloud) issue(id string) {
	csr := c.csr[id]
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: csr.DNSNames[0]},
		DNSNames: csr.DNSNames, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(c.life),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, c.caCert, csr.PublicKey, c.caKey)
	if err != nil {
		c.t.Fatal(err)
	}
	c.chain[id] = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	delete(c.csr, id)
}

func (c *fakeCloud) took() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.calls
	c.calls = nil
	return out
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newPublic(t *testing.T, cloud string, on *bool, now *clock) *Public {
	return &Public{
		Files:   &Files{Dir: t.TempDir()},
		Cloud:   cloud,
		Enabled: func(context.Context) bool { return *on },
		WebPort: 8088,
		LAN:     func(port int) []string { return []string{"192.168.1.20:8088"} },
		Now:     now.now,
	}
}

// T07: the loop asks its name, sends a CSR for it, reads the chain and keeps it; the web port's
// copy follows the setting; off, nothing goes to the cloud.
func TestPublicNameLoop(t *testing.T) {
	cloud, srv := newFakeCloud(t)
	on := false
	now := &clock{time.Now()}
	p := newPublic(t, srv.URL, &on, now)
	ctx := context.Background()

	p.Once(ctx)
	if calls := cloud.took(); len(calls) != 0 {
		t.Fatalf("off, yet the cloud was asked: %v", calls)
	}
	if st := p.Status(); st.Enabled || st.State != PublicOff {
		t.Fatalf("off: %+v", st)
	}

	on = true
	p.Once(ctx)
	calls := cloud.took()
	if strings.Join(calls, ",") != "POST /v1/direct/names,POST /v1/direct/certificates,GET /v1/direct/certificates/"+mustID(t, p) {
		t.Fatalf("calls %v", calls)
	}
	st := p.Status()
	id := mustID(t, p)
	if st.State != PublicOK || st.Name != "*."+id+".direct.example" || st.NotAfter.IsZero() {
		t.Fatalf("status %+v", st)
	}
	if want := "https://192-168-1-20." + id + ".direct.example:8088"; len(st.LANURLs) != 1 || st.LANURLs[0] != want {
		t.Fatalf("lan urls %v, want %s", st.LANURLs, want)
	}
	if !p.Active() {
		t.Fatal("not active with a good chain")
	}
	if _, err := os.Stat(filepath.Join(p.Files.Dir, PublicWebFile)); err != nil {
		t.Fatalf("the web port's copy: %v", err)
	}

	// nothing is due: no call until the 6-hour read
	p.Once(ctx)
	if calls := cloud.took(); len(calls) != 0 {
		t.Fatalf("calls when nothing is due: %v", calls)
	}
	now.t = now.t.Add(7 * time.Hour)
	p.Once(ctx)
	if calls := cloud.took(); len(calls) != 1 || !strings.HasPrefix(calls[0], "GET ") {
		t.Fatalf("the 6-hour read: %v", calls)
	}

	// off again: the copy goes, the chain and the key stay, discovery lists nothing
	on = false
	p.Once(ctx)
	if _, err := os.Stat(filepath.Join(p.Files.Dir, PublicWebFile)); !os.IsNotExist(err) {
		t.Fatalf("the web port's copy stayed: %v", err)
	}
	if p.LANURLs() != nil || p.Active() || p.Files.PublicCert() == nil {
		t.Fatal("off: names listed, or the chain lost")
	}
	if calls := cloud.took(); len(calls) != 0 {
		t.Fatalf("off: %v", calls)
	}
}

func mustID(t *testing.T, p *Public) string {
	t.Helper()
	id, err := p.Files.KeyID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// T07: pending is read each minute until issued; 429 waits for Retry-After; direct_off waits
// 6 hours; a forgotten home asks its name again; a chain for another key is refused.
func TestPublicNameWaits(t *testing.T) {
	cloud, srv := newFakeCloud(t)
	on := true
	now := &clock{time.Now()}
	p := newPublic(t, srv.URL, &on, now)
	ctx := context.Background()

	cloud.hold = true
	p.Once(ctx)
	cloud.took()
	if st := p.Status(); st.State != PublicPending || p.Active() {
		t.Fatalf("pending: %+v", st)
	}
	p.Once(ctx)
	if calls := cloud.took(); len(calls) != 0 {
		t.Fatalf("read again within the minute: %v", calls)
	}
	now.t = now.t.Add(time.Minute)
	cloud.mu.Lock()
	cloud.issue(mustID(t, p))
	cloud.mu.Unlock()
	p.Once(ctx)
	if calls := cloud.took(); len(calls) != 1 || !strings.HasPrefix(calls[0], "GET ") {
		t.Fatalf("the pending read sent a CSR again: %v", calls)
	}
	if st := p.Status(); st.State != PublicOK {
		t.Fatalf("issued: %+v", st)
	}

	// busy: Retry-After (120 s)
	cloud.busy = true
	now.t = now.t.Add(7 * time.Hour)
	p.Once(ctx)
	cloud.took()
	if st := p.Status(); st.State != PublicBusy || st.Error != "direct_busy" {
		t.Fatalf("busy: %+v", st)
	}
	now.t = now.t.Add(time.Minute)
	p.Once(ctx)
	if calls := cloud.took(); len(calls) != 0 {
		t.Fatalf("asked again before Retry-After: %v", calls)
	}
	now.t = now.t.Add(2 * time.Minute)
	cloud.busy = false
	p.Once(ctx)
	if calls := cloud.took(); len(calls) != 1 {
		t.Fatalf("after Retry-After: %v", calls)
	}

	// the cloud forgot the home: a new name
	cloud.mu.Lock()
	delete(cloud.names, mustID(t, p))
	cloud.mu.Unlock()
	now.t = now.t.Add(7 * time.Hour)
	p.Once(ctx)
	cloud.took()
	if p.Files.PublicName() != (Name{}) {
		t.Fatal("a forgotten home kept its name")
	}
	now.t = now.t.Add(10 * time.Minute)
	p.Once(ctx)
	if calls := cloud.took(); len(calls) == 0 || calls[0] != "POST /v1/direct/names" {
		t.Fatalf("not asked again: %v", calls)
	}

	// public names off in the cloud: 6 hours
	q := newPublic(t, srv.URL, &on, now)
	cloud.off = true
	q.Once(ctx)
	cloud.took()
	now.t = now.t.Add(5 * time.Hour)
	q.Once(ctx)
	if calls := cloud.took(); len(calls) != 0 {
		t.Fatalf("direct_off asked again within 6 hours: %v", calls)
	}
	now.t = now.t.Add(2 * time.Hour)
	q.Once(ctx)
	if calls := cloud.took(); len(calls) != 1 {
		t.Fatalf("direct_off after 6 hours: %v", calls)
	}

	// a chain for another home's key is refused
	if err := q.Files.SetPublicChain([]byte(cloud.chain[mustID(t, p)]), Name{Domain: "direct.example", HomeID: mustID(t, p)}); err == nil {
		t.Fatal("kept a chain for another key")
	}
}

// The direct listener presents the public chain while it is active, and the endpoints bind it
// to the server (story 50.37 §5).
func TestServiceUsesThePublicName(t *testing.T) {
	_, srv := newFakeCloud(t)
	on := true
	now := &clock{time.Now()}
	p := newPublic(t, srv.URL, &on, now)
	s := &Service{Files: p.Files, Public: p, ServerID: func() string { return "srv-1" }}
	if s.bindCSR() != nil {
		t.Fatal("a binding before the public name is active")
	}
	p.Once(context.Background())
	if !p.Active() {
		t.Fatal("not active")
	}
	if c := s.cert(); c == nil || c != p.Files.PublicCert() {
		t.Fatal("the listener doesn't present the public chain")
	}
	csr, err := x509.ParseCertificateRequest(s.bindCSR())
	if err != nil || csr.CheckSignature() != nil || csr.Subject.CommonName != "bind:srv-1" {
		t.Fatalf("binding CSR: %v %+v", err, csr)
	}
	spki, _ := x509.MarshalPKIXPublicKey(csr.PublicKey)
	if KeyHomeID(spki) != mustID(t, p) {
		t.Fatal("the binding is not by the home's key")
	}
	if st := s.Status(); st.Name != p.Files.PublicName().Wildcard() {
		t.Fatalf("status name %q", st.Name)
	}
	on = false
	p.Once(context.Background())
	if s.bindCSR() != nil || s.cert() != s.Files.Cert() {
		t.Fatal("off, yet the public name serves")
	}
}
