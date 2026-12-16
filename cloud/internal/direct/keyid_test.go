package direct

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"testing"
)

// fixedSPKI is the public key of a fixed scalar, SHA-256("maktaba direct-key-v1 test"): the home's
// Go (directaccess.KeyHomeID's test) builds the same key and holds the same home ID, so the two
// never drift apart. No private key is kept in the repository.
func fixedSPKI(t *testing.T) []byte {
	t.Helper()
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
	return spki
}

func fixed(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func csrOf(t *testing.T, key any, cn string, names ...string) []byte {
	t.Helper()
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: cn}, DNSNames: names}, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// T01: a fixed key's home ID; a CSR gives its key's; another key another one.
func TestKeyHomeID(t *testing.T) {
	const want = "706f72dd6f5b9c89e59d881815bef9f8"
	if got := KeyHomeID(fixedSPKI(t)); got != want {
		t.Fatalf("KeyHomeID drifted: %s, want %s (the home's directaccess.KeyHomeID test holds the same)", got, want)
	}
	k := fixed(t)
	spki, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	s, err := ParseSignedCSR(csrOf(t, k, "maktaba-name-request"))
	if err != nil || s.HomeID != KeyHomeID(spki) || !IsHomeID(s.HomeID) {
		t.Fatalf("from a CSR: %q %v", s.HomeID, err)
	}
	o, _ := ParseSignedCSR(csrOf(t, fixed(t), "x"))
	if o.HomeID == s.HomeID {
		t.Fatal("two keys, one home ID")
	}
}

func TestSignedCSRChecks(t *testing.T) {
	k := fixed(t)
	s, _ := ParseSignedCSR(csrOf(t, k, "maktaba-name-request"))
	name := Wildcard(s.HomeID, "direct-a.example")

	good, err := ParseSignedCSR(csrOf(t, k, name, name))
	if err != nil || good.For("direct-a.example") != nil {
		t.Fatalf("its own name: %v %v", err, good.For("direct-a.example"))
	}
	for what, der := range map[string][]byte{
		"another home's name": csrOf(t, k, "", Wildcard(HomeID("someone"), "direct-a.example")),
		"another domain":      csrOf(t, k, "", Wildcard(s.HomeID, "direct-b.example")),
		"a second name":       csrOf(t, k, "", name, "x."+s.HomeID+".direct-a.example"),
		"no name":             csrOf(t, k, name),
	} {
		c, err := ParseSignedCSR(der)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.For("direct-a.example"); !errors.Is(err, ErrBadCSR) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	// a bad signature: the last byte changed
	der := csrOf(t, k, name, name)
	der[len(der)-1] ^= 1
	if _, err := ParseSignedCSR(der); !errors.Is(err, ErrBadCSR) {
		t.Fatalf("a bad signature: %v", err)
	}
	// a key the home never makes
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := ParseSignedCSR(csrOf(t, ed, "x")); !errors.Is(err, ErrBadCSR) {
		t.Fatalf("an Ed25519 key: %v", err)
	}
	if _, err := ParseSignedCSR(nil); !errors.Is(err, ErrBadCSR) {
		t.Fatal("an empty CSR")
	}
	// the binding: its server's id, no names
	b, _ := ParseSignedCSR(csrOf(t, k, "bind:6f1c9f1e-0000-4000-8000-000000000001"))
	if b.Binds("6f1c9f1e-0000-4000-8000-000000000001") != nil || b.Binds("6f1c9f1e-0000-4000-8000-000000000002") == nil {
		t.Fatal("a binding names its server")
	}
	if c, _ := ParseSignedCSR(csrOf(t, k, "bind:s1", "x.example")); c.Binds("s1") == nil {
		t.Fatal("a binding with a name")
	}
}
