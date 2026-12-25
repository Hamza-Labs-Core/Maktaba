package directnames

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/direct"
	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/ratelimit"
	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/stores"
)

type memStore struct {
	mu    sync.Mutex
	homes map[string]*stores.KeyHome
	seen  map[string]int
	today int
}

func newMem() *memStore {
	return &memStore{homes: map[string]*stores.KeyHome{}, seen: map[string]int{}}
}

func (m *memStore) KeyHome(_ context.Context, id string) (stores.KeyHome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if h, ok := m.homes[id]; ok {
		return *h, nil
	}
	return stores.KeyHome{}, sql.ErrNoRows
}

func (m *memStore) NameKeyHome(_ context.Context, id string, spki []byte, pick func([]direct.DomainUse) (string, string, bool), now time.Time) (stores.KeyHome, bool, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if h, ok := m.homes[id]; ok {
		return *h, false, false, nil
	}
	domain, ca, over := pick(nil)
	h := &stores.KeyHome{HomeID: id, Domain: domain, CA: ca, PublicKey: spki, CreatedAt: now}
	m.homes[id] = h
	m.today++
	return *h, true, over, nil
}

func (m *memStore) NewKeyHomesSince(context.Context, time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.today, nil
}

func (m *memStore) PutKeyHomeCSR(_ context.Context, id string, csr []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.homes[id].CSR = csr
	m.homes[id].CSRAt = sql.NullTime{Time: time.Now(), Valid: true}
	return nil
}

func (m *memStore) SeenKeyHome(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seen[id]++
	return nil
}

type rig struct {
	t   *testing.T
	st  *memStore
	d   *Deps
	srv *httptest.Server
	on  bool
	net string
}

func newRig(t *testing.T) *rig {
	rg := &rig{t: t, st: newMem(), on: true, net: "net:192.0.2.0/24"}
	rg.d = NewDeps(rg.st, func() bool { return rg.on }, func() []string { return []string{"direct-a.example"} }, 45, 500, nil)
	rg.d.Key = func(*http.Request) string { return rg.net }
	r := chi.NewRouter()
	Mount(r, rg.d)
	rg.srv = httptest.NewServer(r)
	t.Cleanup(rg.srv.Close)
	return rg
}

func (rg *rig) do(method, path string, body any) (int, map[string]any, http.Header) {
	rg.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, rg.srv.URL+path, rd)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		rg.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, resp.Header
}

func key(t *testing.T) *ecdsa.PrivateKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func csr(t *testing.T, k *ecdsa.PrivateKey, cn string, names ...string) map[string][]byte {
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: cn}, DNSNames: names}, k)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{"csr": der}
}

// chainFor is a self-signed certificate for name, issued at notBefore for life.
func chainFor(t *testing.T, k *ecdsa.PrivateKey, name string, notBefore time.Time, life time.Duration) string {
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotBefore: notBefore, NotAfter: notBefore.Add(life)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// T02: a home is named once by its key; the same answer every time; a bad CSR names nothing.
func TestNames(t *testing.T) {
	rg := newRig(t)
	k := key(t)
	code, a, _ := rg.do("POST", "/v1/direct/names", csr(t, k, "maktaba-name-request"))
	spki, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	id := direct.KeyHomeID(spki)
	if code != 200 || a["home_id"] != id || a["domain"] != "direct-a.example" || a["name"] != "*."+id+".direct-a.example" {
		t.Fatalf("%d %v", code, a)
	}
	code, b, _ := rg.do("POST", "/v1/direct/names", csr(t, k, "maktaba-name-request"))
	if code != 200 || b["home_id"] != id || rg.st.today != 1 || rg.st.seen[id] != 1 {
		t.Fatalf("again: %d %v (named %d)", code, b, rg.st.today)
	}
	bad := csr(t, k, "x")
	bad["csr"][len(bad["csr"])-1] ^= 1
	if code, e, _ := rg.do("POST", "/v1/direct/names", bad); code != 400 || e["error"] != "direct_bad_csr" {
		t.Fatalf("a bad signature: %d %v", code, e)
	}
	if code, e, _ := rg.do("POST", "/v1/direct/names", map[string]string{"csr": "not base64!"}); code != 400 || e["error"] != "direct_bad_csr" {
		t.Fatalf("no CSR: %d %v", code, e)
	}
	rg.on = false
	for _, c := range []struct{ m, p string }{{"POST", "/v1/direct/names"}, {"POST", "/v1/direct/certificates"}, {"GET", "/v1/direct/certificates/" + id}} {
		if code, e, _ := rg.do(c.m, c.p, csr(t, k, "x")); code != 404 || e["error"] != "direct_off" {
			t.Fatalf("off: %s %s %d %v", c.m, c.p, code, e)
		}
	}
}

// T04: 5 new homes a day per network; a known home still gets its answer past it; the cloud's
// daily cap; 120 requests an hour.
func TestLimits(t *testing.T) {
	rg := newRig(t)
	known := key(t)
	if code, _, _ := rg.do("POST", "/v1/direct/names", csr(t, known, "x")); code != 200 {
		t.Fatal(code)
	}
	for i := 1; i < NewPerDay; i++ {
		if code, _, _ := rg.do("POST", "/v1/direct/names", csr(t, key(t), "x")); code != 200 {
			t.Fatalf("home %d: %d", i+1, code)
		}
	}
	code, e, h := rg.do("POST", "/v1/direct/names", csr(t, key(t), "x"))
	if code != 429 || e["error"] != "direct_busy" || h.Get("Retry-After") == "" {
		t.Fatalf("a sixth: %d %v %q", code, e, h.Get("Retry-After"))
	}
	if code, _, _ := rg.do("POST", "/v1/direct/names", csr(t, known, "x")); code != 200 {
		t.Fatalf("a known home past the limit: %d", code)
	}
	// another network, but the cloud's cap is reached
	rg.net = "net:198.51.100.0/24"
	rg.d.DailyNew = rg.st.today
	code, e, h = rg.do("POST", "/v1/direct/names", csr(t, key(t), "x"))
	if code != 429 || e["error"] != "direct_busy" || h.Get("Retry-After") == "" {
		t.Fatalf("the daily cap: %d %v", code, e)
	}
	// the requests of a network
	rg.net = "net:203.0.113.0/24"
	rg.d.Requests = ratelimit.NewLimiter(3, 0.0001)
	for i := 0; i < 3; i++ {
		rg.do("GET", "/v1/direct/certificates/0123456789abcdef0123456789abcdef", nil)
	}
	if code, e, _ := rg.do("GET", "/v1/direct/certificates/0123456789abcdef0123456789abcdef", nil); code != 429 || e["error"] != "direct_busy" {
		t.Fatalf("the requests' limit: %d %v", code, e)
	}
}

// T03: a CSR only for its own name, only when one is due, one each 6 hours; the chain is read
// by anyone.
func TestCertificates(t *testing.T) {
	rg := newRig(t)
	k := key(t)
	_, n, _ := rg.do("POST", "/v1/direct/names", csr(t, k, "x"))
	id, name := n["home_id"].(string), n["name"].(string)

	if code, e, _ := rg.do("POST", "/v1/direct/certificates", csr(t, key(t), "", name)); code != 400 || e["error"] != "direct_bad_csr" {
		t.Fatalf("another key, an unknown home: %d %v", code, e)
	}
	if code, e, _ := rg.do("POST", "/v1/direct/certificates", csr(t, k, "", "*."+direct.HomeID("x")+".direct-a.example")); code != 400 || e["error"] != "direct_bad_csr" {
		t.Fatalf("another home's name: %d %v", code, e)
	}
	if code, s, _ := rg.do("GET", "/v1/direct/certificates/"+id, nil); code != 200 || s["state"] != "none" {
		t.Fatalf("none yet: %d %v", code, s)
	}
	if code, s, _ := rg.do("POST", "/v1/direct/certificates", csr(t, k, name, name)); code != 202 || s["state"] != "pending" {
		t.Fatalf("queued: %d %v", code, s)
	}
	if code, e, _ := rg.do("POST", "/v1/direct/certificates", csr(t, k, name, name)); code != 409 || e["error"] != "direct_not_due" {
		t.Fatalf("one waiting: %d %v", code, e)
	}
	if code, s, _ := rg.do("GET", "/v1/direct/certificates/"+id, nil); code != 200 || s["state"] != "pending" {
		t.Fatalf("pending: %d %v", code, s)
	}
	// issued 10 days ago for 90: not due; and 6 hours have not passed
	h := rg.st.homes[id]
	h.CSR, h.CertPEM = nil, chainFor(t, k, "*."+id+".direct-a.example", time.Now().Add(-10*24*time.Hour), 90*24*time.Hour)
	h.NotAfter = sql.NullTime{Time: time.Now().Add(80 * 24 * time.Hour), Valid: true}
	if code, e, _ := rg.do("POST", "/v1/direct/certificates", csr(t, k, name, name)); code != 409 || e["error"] != "direct_not_due" {
		t.Fatalf("within 6 hours: %d %v", code, e)
	}
	h.CSRAt.Time = time.Now().Add(-7 * time.Hour)
	if code, e, _ := rg.do("POST", "/v1/direct/certificates", csr(t, k, name, name)); code != 409 || e["error"] != "direct_not_due" {
		t.Fatalf("80 days left: %d %v", code, e)
	}
	code, s, _ := rg.do("GET", "/v1/direct/certificates/"+id, nil)
	if code != 200 || s["state"] != "issued" || s["chain"] != h.CertPEM || s["not_after"] == nil {
		t.Fatalf("issued: %d %v", code, s)
	}
	// two thirds of its life gone: due
	h.CertPEM = chainFor(t, k, "*."+id+".direct-a.example", time.Now().Add(-61*24*time.Hour), 90*24*time.Hour)
	if code, _, _ := rg.do("POST", "/v1/direct/certificates", csr(t, k, name, name)); code != 202 {
		t.Fatalf("a renewal: %d", code)
	}
	if code, e, _ := rg.do("GET", "/v1/direct/certificates/nothex", nil); code != 404 || e["error"] != "direct_unknown" {
		t.Fatalf("not a home id: %d %v", code, e)
	}
}
