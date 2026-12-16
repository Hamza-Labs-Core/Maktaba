package directaccess

// The public name (Epic 50 story 50.37): every home, linked to Maktaba Cloud or not, gets
// *.<home id>.<domain> and a certificate the system trusts, so TVs and AirPlay receivers that
// can't pin the home's own CA reach it on the LAN by https://<ip label>.<home id>.<domain>.
// The home is known by its key: its ID is KeyHomeID of the key's public half, and every request
// that changes anything carries a CSR signed by the key. Nothing else is sent.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// KeyHomeID is a home's ID from its key: the first 32 hex characters of
// SHA-256("direct-key-v1" ‖ SubjectPublicKeyInfo DER) (the cloud's direct.KeyHomeID).
func KeyHomeID(spki []byte) string {
	h := sha256.New()
	h.Write([]byte("direct-key-v1"))
	h.Write(spki)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// NameRequestSubject is the subject of the CSR that asks the cloud for the public name.
const NameRequestSubject = "maktaba-name-request"

// DefaultCloudAPI is Maktaba Cloud's API (MAKTABA_CLOUD_API_URL overrides it).
const DefaultCloudAPI = "https://api.maktaba.tv"

// KeyID is this home's key-based ID (story 50.37), making the key on first use.
func (f *Files) KeyID() (string, error) {
	k, err := f.Key()
	if err != nil {
		return "", err
	}
	spki, err := x509.MarshalPKIXPublicKey(k.Public())
	if err != nil {
		return "", err
	}
	return KeyHomeID(spki), nil
}

// subjectCSR is a CSR with only a subject, signed by the home's key (DER).
func (f *Files) subjectCSR(cn string) ([]byte, error) {
	k, err := f.Key()
	if err != nil {
		return nil, err
	}
	return x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: cn}}, k)
}

// BindCSR ties the public name to the home's cloud server (story 50.37 §5): CN=bind:<server_id>,
// sent in META_ENDPOINTS over the tunnel, which proves the server.
func (f *Files) BindCSR(serverID string) ([]byte, error) { return f.subjectCSR("bind:" + serverID) }

// Public name states (GET /api/public-name).
const (
	PublicOff     = "off"
	PublicAsking  = "asking"
	PublicPending = "pending"
	PublicOK      = "ok"
	PublicFailed  = "failed"
	PublicBusy    = "busy"
)

// PublicStatus is what the settings page shows of the public name.
type PublicStatus struct {
	Enabled  bool      `json:"enabled"`
	State    string    `json:"state"`
	Name     string    `json:"name,omitempty"` // *.<home id>.<domain>
	NotAfter time.Time `json:"not_after,omitzero"`
	Error    string    `json:"error,omitempty"`
	// LANURLs are the web port's LAN names while the certificate is good for another day.
	LANURLs []string `json:"lan_urls,omitempty"`
}

// Public keeps the public name: the loop RunPublic (api:public_name) and what discovery,
// the direct listener and the settings page read.
type Public struct {
	Files   *Files
	Cloud   string // Maktaba Cloud's API (DefaultCloudAPI when empty)
	Client  *http.Client
	Enabled func(ctx context.Context) bool
	// WebPort is the web port the LAN names point at (8088 by default).
	WebPort int
	// LAN lists this machine's LAN addresses at a port (ip:port); nil: its private IPv4s.
	LAN  func(port int) []string
	Log  *slog.Logger
	Now  func() time.Time
	Poll time.Duration // how often the setting is read again; default 30 s

	mu      sync.Mutex
	st      PublicStatus
	next    time.Time     // no request before this
	wait    time.Duration // the current back-off after a failure
	asked   time.Time     // the last CSR sent
	pending bool
}

// The loop's waits (story 50.37 §4).
const (
	publicPendingEvery = time.Minute
	publicIdleEvery    = 6 * time.Hour
	publicFirstBackoff = 5 * time.Minute
	publicMaxBackoff   = 6 * time.Hour
	publicCSREvery     = 6 * time.Hour
)

func (p *Public) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Public) log() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.Default()
}

func (p *Public) cloud() string {
	if p.Cloud != "" {
		return strings.TrimRight(p.Cloud, "/")
	}
	return DefaultCloudAPI
}

func (p *Public) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (p *Public) enabled(ctx context.Context) bool { return p.Enabled != nil && p.Enabled(ctx) }

// Active says whether the public name is on and its certificate good for at least another day:
// discovery lists its names, the web port and the direct listener present it, and the tunnel
// asks no name of its own.
func (p *Public) Active() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	on := p.st.Enabled
	p.mu.Unlock()
	return on && p.usable() != nil
}

// usable is the public certificate when it is good for at least another day (nil otherwise).
func (p *Public) usable() *Name {
	n := p.Files.PublicName()
	c := p.Files.PublicCert()
	if n.Domain == "" || c == nil || c.Leaf == nil || c.Leaf.VerifyHostname("x."+n.HomeID+"."+n.Domain) != nil ||
		c.Leaf.NotAfter.Sub(p.now()) < 24*time.Hour {
		return nil
	}
	return &n
}

// Status is the settings page's view.
func (p *Public) Status() PublicStatus {
	p.mu.Lock()
	st := p.st
	p.mu.Unlock()
	if st.Enabled {
		if n := p.usable(); n != nil {
			st.LANURLs = p.LANURLs()
		}
	}
	return st
}

// LANURLs are the web port's LAN names (https://<ip label>.<home id>.<domain>:<web port>) while
// the public name is active; nil otherwise.
func (p *Public) LANURLs() []string {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	on := p.st.Enabled
	p.mu.Unlock()
	n := p.usable()
	if !on || n == nil || p.WebPort <= 0 {
		return nil
	}
	var addrs []string
	if p.LAN != nil {
		addrs = p.LAN(p.WebPort)
	} else {
		addrs = privateIPv4s(p.WebPort)
	}
	return lanURLs(addrs, "."+n.HomeID+"."+n.Domain)
}

// NameID is the second label of the LAN names (the key's home ID) while they are listed; "".
func (p *Public) NameID() string {
	if len(p.LANURLs()) == 0 {
		return ""
	}
	return p.Files.PublicName().HomeID
}

func (p *Public) update(fn func(*PublicStatus)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(&p.st)
}

// RunPublic keeps the public name while the setting is on (loop public_name, story 50.37 §4).
func (p *Public) RunPublic(ctx context.Context) {
	poll := p.Poll
	if poll <= 0 {
		poll = 30 * time.Second
	}
	for {
		p.Once(ctx)
		if !sleep(ctx, poll) {
			return
		}
	}
}

// Once is one turn of the loop: off, nothing goes to the cloud; on, at most one step (the
// name, a CSR, or reading the certificate) when its time has come.
func (p *Public) Once(ctx context.Context) {
	if !p.enabled(ctx) {
		p.update(func(s *PublicStatus) { *s = PublicStatus{State: PublicOff} })
		if err := p.Files.ShowPublic(false); err != nil {
			p.log().Warn("public name: hiding the chain", "err", err)
		}
		return
	}
	p.update(func(s *PublicStatus) {
		s.Enabled = true
		if s.State == "" || s.State == PublicOff {
			s.State = PublicAsking
		}
	})
	p.mu.Lock()
	due := !p.now().Before(p.next)
	p.mu.Unlock()
	if due {
		p.step(ctx)
	}
	p.show()
}

// show keeps the web port's copy of the chain in step with Active, and the status' name.
func (p *Public) show() {
	n := p.Files.PublicName()
	c := p.Files.PublicCert()
	active := p.usable() != nil
	if err := p.Files.ShowPublic(active); err != nil {
		p.log().Warn("public name: showing the chain", "err", err)
	}
	p.update(func(s *PublicStatus) {
		if n.Domain != "" {
			s.Name = n.Wildcard()
		}
		if c != nil && c.Leaf != nil {
			s.NotAfter = c.Leaf.NotAfter
		}
		if active && s.State != PublicPending && s.State != PublicBusy {
			s.State, s.Error = PublicOK, ""
		}
	})
}

// apiError is the cloud's error answer.
type apiError struct {
	Status     int
	Code       string `json:"error"`
	Message    string `json:"message"`
	RetryAfter time.Duration
}

func (e *apiError) Error() string {
	return fmt.Sprintf("cloud: %d %s %s", e.Status, e.Code, e.Message)
}

func (p *Public) call(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.cloud()+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		e := &apiError{Status: resp.StatusCode}
		_ = json.Unmarshal(b, e)
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			e.RetryAfter = time.Duration(s) * time.Second
		}
		return e
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// step does what is due: ask the name, send a CSR, or read the certificate.
func (p *Public) step(ctx context.Context) {
	id, err := p.Files.KeyID()
	if err != nil {
		p.failed(err)
		return
	}
	n := p.Files.PublicName()
	if n.Domain == "" || n.HomeID != id {
		csr, err := p.Files.subjectCSR(NameRequestSubject)
		if err != nil {
			p.failed(err)
			return
		}
		var got struct {
			HomeID string `json:"home_id"`
			Domain string `json:"domain"`
		}
		if err := p.call(ctx, http.MethodPost, "/v1/direct/names", map[string]any{"csr": csr}, &got); err != nil {
			p.failed(err)
			return
		}
		if got.HomeID != id || got.Domain == "" {
			p.failed(fmt.Errorf("public name: the cloud named %q, not this home's %s", got.HomeID, id))
			return
		}
		n = Name{Domain: got.Domain, HomeID: got.HomeID}
		if err := p.Files.SetPublicName(n); err != nil {
			p.failed(err)
			return
		}
		p.log().Info("public name: named", "name", n.Wildcard(), "event", "public_name_named")
	}
	p.mu.Lock()
	pending, asked := p.pending, p.asked
	p.mu.Unlock()
	if !pending && RenewDue(p.Files.PublicCert(), n, p.now()) && (asked.IsZero() || p.now().Sub(asked) >= publicCSREvery) {
		csr, err := p.Files.CSR(n)
		if err != nil {
			p.failed(err)
			return
		}
		err = p.call(ctx, http.MethodPost, "/v1/direct/certificates", map[string]any{"csr": csr}, nil)
		var ae *apiError
		switch {
		case err == nil, errors.As(err, &ae) && ae.Code == "direct_not_due":
			p.mu.Lock()
			p.pending, p.asked = true, p.now()
			p.mu.Unlock()
		case errors.As(err, &ae) && ae.Code == "direct_bad_csr":
			// the cloud no longer has this name for this key: ask it again
			_ = p.Files.SetPublicName(Name{})
			p.failed(err)
			return
		default:
			p.failed(err)
			return
		}
	}
	var got struct {
		State    string    `json:"state"`
		Chain    string    `json:"chain"`
		NotAfter time.Time `json:"not_after"`
		Error    string    `json:"error"`
	}
	if err := p.call(ctx, http.MethodGet, "/v1/direct/certificates/"+id, nil, &got); err != nil {
		var ae *apiError
		if errors.As(err, &ae) && ae.Code == "direct_unknown" {
			_ = p.Files.SetPublicName(Name{}) // forgotten (120 days without a request): a new name
		}
		p.failed(err)
		return
	}
	if got.Chain != "" {
		cur := p.Files.PublicCert()
		if cur == nil || !bytes.Equal(firstDER(got.Chain), cur.Certificate[0]) {
			if err := p.Files.SetPublicChain([]byte(got.Chain), n); err != nil {
				p.log().Warn("public name: a chain refused", "err", err, "event", "public_name_chain_refused")
			} else {
				p.log().Info("public name: a new certificate", "name", n.Wildcard(), "event", "public_name_cert_installed")
			}
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.wait = 0
	switch got.State {
	case "pending":
		p.pending = true
		p.st.State, p.st.Error = PublicPending, ""
		p.next = p.now().Add(publicPendingEvery)
	case "failed":
		p.pending = false
		p.st.State, p.st.Error = PublicFailed, got.Error
		// the cloud dropped the CSR: a new one may go 6 hours after the last
		p.next = p.now().Add(publicFirstBackoff)
		if again := p.asked.Add(publicCSREvery); again.After(p.next) {
			p.next = again
		}
	default:
		p.pending = false
		p.st.State, p.st.Error = PublicAsking, ""
		p.next = p.now().Add(publicIdleEvery)
		if RenewDue(p.Files.PublicCert(), n, p.now()) {
			// due, but the last CSR was under 6 hours ago: come back when it may go
			p.next = p.asked.Add(publicCSREvery)
		}
	}
}

// failed waits: Retry-After on 429, 6 hours while the cloud has public names off, and
// otherwise 5 minutes doubled up to 6 hours.
func (p *Public) failed(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var ae *apiError
	state, wait := PublicFailed, p.wait*2
	if wait < publicFirstBackoff {
		wait = publicFirstBackoff
	}
	wait = min(wait, publicMaxBackoff)
	switch {
	case errors.As(err, &ae) && ae.Status == http.StatusTooManyRequests:
		state = PublicBusy
		wait = max(ae.RetryAfter, time.Minute)
	case errors.As(err, &ae) && ae.Code == "direct_off":
		wait = publicMaxBackoff
	default:
		p.wait = wait
	}
	p.next = p.now().Add(wait)
	p.st.State, p.st.Error = state, err.Error()
	if ae != nil && ae.Code != "" {
		p.st.Error = ae.Code
	}
	p.log().Warn("public name: the cloud", "err", err, "wait", wait.String(), "event", "public_name_failed")
}
