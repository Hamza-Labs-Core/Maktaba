package direct

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Story 50.37: a home with no account is known by its key. Its home ID is the first 32 hex
// characters of SHA-256("direct-key-v1" ‖ SubjectPublicKeyInfo DER), which anyone can compute
// from a CSR and only the key's holder can sign one for. (A linked home named over the tunnel
// before it keeps HomeID(server_id).)

// KeyHomeID is the home ID of a public key, given as its SubjectPublicKeyInfo (DER).
func KeyHomeID(spki []byte) string {
	sum := sha256.Sum256(append([]byte("direct-key-v1"), spki...))
	return hex.EncodeToString(sum[:])[:32]
}

// ErrBadCSR is a CSR that is not one a home may send: unreadable, badly signed, of a key the
// CAs and the home don't use, or for another name.
var ErrBadCSR = errors.New("direct: a bad CSR")

// SignedCSR is a CSR whose signature was checked, with its key's home ID.
type SignedCSR struct {
	CSR    *x509.CertificateRequest
	DER    []byte
	SPKI   []byte
	HomeID string
}

// MaxCSR is the largest CSR a home may send.
const MaxCSR = 16 << 10

// ParseSignedCSR reads der, checks its signature (the proof that the sender holds the key) and
// that its key is an ECDSA P-256 or P-384 key, as a home makes.
func ParseSignedCSR(der []byte) (SignedCSR, error) {
	if len(der) == 0 || len(der) > MaxCSR {
		return SignedCSR{}, fmt.Errorf("%w: of no size or too big", ErrBadCSR)
	}
	csr, err := x509.ParseCertificateRequest(der)
	if err != nil {
		return SignedCSR{}, fmt.Errorf("%w: %v", ErrBadCSR, err)
	}
	if err := csr.CheckSignature(); err != nil {
		return SignedCSR{}, fmt.Errorf("%w: its signature: %v", ErrBadCSR, err)
	}
	k, ok := csr.PublicKey.(*ecdsa.PublicKey)
	if !ok || (k.Curve != elliptic.P256() && k.Curve != elliptic.P384()) {
		return SignedCSR{}, fmt.Errorf("%w: not an ECDSA P-256 or P-384 key", ErrBadCSR)
	}
	spki, err := x509.MarshalPKIXPublicKey(csr.PublicKey)
	if err != nil {
		return SignedCSR{}, fmt.Errorf("%w: %v", ErrBadCSR, err)
	}
	return SignedCSR{CSR: csr, DER: der, SPKI: spki, HomeID: KeyHomeID(spki)}, nil
}

// noExtras says the CSR asks for nothing but DNS names (no IPs, emails or URIs).
func (s SignedCSR) noExtras() bool {
	return len(s.CSR.IPAddresses) == 0 && len(s.CSR.EmailAddresses) == 0 && len(s.CSR.URIs) == 0
}

// For checks that s asks for exactly *.<its home id>.<domain>, the one name a home's
// certificate carries.
func (s SignedCSR) For(domain string) error {
	want := Wildcard(s.HomeID, domain)
	if !s.noExtras() || len(s.CSR.DNSNames) != 1 || !strings.EqualFold(s.CSR.DNSNames[0], want) {
		return fmt.Errorf("%w: it must name %s and nothing else", ErrBadCSR, want)
	}
	if cn := s.CSR.Subject.CommonName; cn != "" && !strings.EqualFold(cn, want) {
		return fmt.Errorf("%w: its subject is not %s", ErrBadCSR, want)
	}
	return nil
}

// BindPrefix starts the subject of a linked home's binding CSR: CN=bind:<server_id>.
const BindPrefix = "bind:"

// Binds checks that s is a binding for serverID: subject CN=bind:<server_id>, no names.
func (s SignedCSR) Binds(serverID string) error {
	if !s.noExtras() || len(s.CSR.DNSNames) != 0 || s.CSR.Subject.CommonName != BindPrefix+serverID {
		return fmt.Errorf("%w: not a binding for this server", ErrBadCSR)
	}
	return nil
}
