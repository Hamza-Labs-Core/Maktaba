package directaccess

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// HomeID is the home's stable direct-name label: the first 32 hex characters of
// SHA-256("direct-v1" ‖ server_id) (the cloud's direct.HomeID).
func HomeID(serverID string) string {
	sum := sha256.Sum256([]byte("direct-v1" + serverID))
	return hex.EncodeToString(sum[:])[:32]
}

// Name is the home's certificate name as the cloud assigned it.
type Name struct {
	Domain string `json:"domain"`
	HomeID string `json:"home_id"`
}

// Wildcard is *.<home id>.<domain>, the only name the certificate carries.
func (n Name) Wildcard() string { return "*." + n.HomeID + "." + n.Domain }

// Files keeps the home's key, its name and its chain in a directory of its own (0700): key.pem
// (0600, never sent anywhere), name.json and chain.pem. The last good chain is kept when a
// renewal fails.
type Files struct {
	Dir string

	mu   sync.Mutex
	key  crypto.Signer
	cert *tls.Certificate
	pub  *tls.Certificate
}

// The public name's files (story 50.37), beside the tunnel's: the same key, its own name and
// chain. PublicWebFile is the chain the supervisor's web port presents by SNI while the
// public name is on (cmd/maktaba-server serve_https.go keeps the same name), with key.pem.
const (
	publicNameFile  = "public-name.json"
	publicChainFile = "public-chain.pem"
	PublicWebFile   = "public-web.pem"
	KeyFile         = "key.pem"
)

func (f *Files) path(name string) string { return filepath.Join(f.Dir, name) }

// Key loads the home's key, making it on first use.
func (f *Files) Key() (crypto.Signer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.keyLocked()
}

func (f *Files) keyLocked() (crypto.Signer, error) {
	if f.key != nil {
		return f.key, nil
	}
	p := f.path(KeyFile)
	if b, err := os.ReadFile(p); err == nil {
		blk, _ := pem.Decode(b)
		if blk == nil {
			return nil, fmt.Errorf("directaccess: %s is not PEM", p)
		}
		k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
		if err != nil {
			return nil, err
		}
		s, ok := k.(crypto.Signer)
		if !ok {
			return nil, errors.New("directaccess: the key can't sign")
		}
		f.key = s
		return s, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(f.Dir, 0o700); err != nil {
		return nil, err
	}
	if err := writeAtomic(p, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		return nil, err
	}
	f.key = k
	return k, nil
}

// CSR is a request for n's wildcard, signed by the home's key (DER).
func (f *Files) CSR(n Name) ([]byte, error) {
	k, err := f.Key()
	if err != nil {
		return nil, err
	}
	return x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: n.Wildcard()},
		DNSNames: []string{n.Wildcard()},
	}, k)
}

// Name is the name the cloud assigned over the tunnel (zero: none yet).
func (f *Files) Name() Name { return f.readName("name.json") }

// SetName keeps the name assigned over the tunnel.
func (f *Files) SetName(n Name) error { return f.writeName("name.json", n) }

// PublicName is the public name (story 50.37; zero: none yet).
func (f *Files) PublicName() Name { return f.readName(publicNameFile) }

// SetPublicName keeps the public name (zero: forgets it).
func (f *Files) SetPublicName(n Name) error {
	if n == (Name{}) {
		err := os.Remove(f.path(publicNameFile))
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return err
	}
	return f.writeName(publicNameFile, n)
}

func (f *Files) readName(file string) Name {
	var n Name
	if b, err := os.ReadFile(f.path(file)); err == nil {
		_ = json.Unmarshal(b, &n)
	}
	return n
}

func (f *Files) writeName(file string, n Name) error {
	if err := os.MkdirAll(f.Dir, 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(n)
	return writeAtomic(f.path(file), b, 0o600)
}

// Cert is the tunnel name's certificate (nil: none yet).
func (f *Files) Cert() *tls.Certificate { return f.loaded(&f.cert, "chain.pem") }

// PublicCert is the public name's certificate (nil: none yet).
func (f *Files) PublicCert() *tls.Certificate { return f.loaded(&f.pub, publicChainFile) }

func (f *Files) loaded(slot **tls.Certificate, file string) *tls.Certificate {
	f.mu.Lock()
	defer f.mu.Unlock()
	if *slot != nil {
		return *slot
	}
	b, err := os.ReadFile(f.path(file))
	if err != nil {
		return nil
	}
	c, err := f.pairLocked(b)
	if err != nil {
		return nil
	}
	*slot = c
	return c
}

func (f *Files) pairLocked(chainPEM []byte) (*tls.Certificate, error) {
	k, err := f.keyLocked()
	if err != nil {
		return nil, err
	}
	var c tls.Certificate
	for rest := chainPEM; ; {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			break
		}
		if blk.Type == "CERTIFICATE" {
			c.Certificate = append(c.Certificate, blk.Bytes)
		}
	}
	if len(c.Certificate) == 0 {
		return nil, errors.New("directaccess: no certificate in the chain")
	}
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		return nil, err
	}
	pub, ok := k.Public().(interface{ Equal(crypto.PublicKey) bool })
	if !ok || !pub.Equal(leaf.PublicKey) {
		return nil, errors.New("directaccess: the chain is not for this home's key")
	}
	c.PrivateKey, c.Leaf = k, leaf
	return &c, nil
}

// SetChain keeps a chain the cloud delivered over the tunnel when it is for this home's key
// and n's name; anything else is refused and the last good one stays.
func (f *Files) SetChain(chainPEM []byte, n Name) error {
	return f.keep(&f.cert, "chain.pem", chainPEM, n)
}

// SetPublicChain keeps the public name's chain on the same terms.
func (f *Files) SetPublicChain(chainPEM []byte, n Name) error {
	return f.keep(&f.pub, publicChainFile, chainPEM, n)
}

func (f *Files) keep(slot **tls.Certificate, file string, chainPEM []byte, n Name) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.pairLocked(chainPEM)
	if err != nil {
		return err
	}
	if err := c.Leaf.VerifyHostname("x." + n.HomeID + "." + n.Domain); err != nil {
		return fmt.Errorf("directaccess: the chain is not for %s: %w", n.Wildcard(), err)
	}
	if err := writeAtomic(f.path(file), chainPEM, 0o600); err != nil {
		return err
	}
	*slot = c
	return nil
}

// ShowPublic puts the public chain where the web port presents it (on), or takes it away
// (off). The chain and the key stay in either case.
func (f *Files) ShowPublic(on bool) error {
	dst := f.path(PublicWebFile)
	if !on {
		err := os.Remove(dst)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return err
	}
	b, err := os.ReadFile(f.path(publicChainFile))
	if err != nil {
		return err
	}
	if cur, err := os.ReadFile(dst); err == nil && bytes.Equal(cur, b) {
		return nil
	}
	return writeAtomic(dst, b, 0o600)
}

// RenewDue says whether c should be renewed now: at two thirds of its life, or once it no
// longer names n.
func RenewDue(c *tls.Certificate, n Name, now time.Time) bool {
	if c == nil || c.Leaf == nil {
		return true
	}
	if c.Leaf.VerifyHostname("x."+n.HomeID+"."+n.Domain) != nil {
		return true
	}
	life := c.Leaf.NotAfter.Sub(c.Leaf.NotBefore)
	return !now.Before(c.Leaf.NotBefore.Add(life * 2 / 3))
}

func writeAtomic(path string, b []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

// firstDER is the first certificate of a PEM chain (nil: none).
func firstDER(chainPEM string) []byte {
	for rest := []byte(chainPEM); ; {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			return nil
		}
		if blk.Type == "CERTIFICATE" {
			return blk.Bytes
		}
	}
}
