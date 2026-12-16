//go:build integration

package relay

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/db/dbtest"
	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/direct"
	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/stores"
)

// Story 50.15: a home's META_ENDPOINTS through DBDirect. The public address is the tunnel's
// source; a router reporting a shared external address is cgnat; the listener's private LAN
// addresses are kept for the home list's LAN entries (§3), a bad one dropped.
func TestDBDirectEndpoints(t *testing.T) {
	pool := dbtest.Migrated(t)
	ctx := context.Background()
	st := stores.NewDirect(pool.DB)
	owner, err := stores.NewUsers(pool.DB).Create(ctx, "o-"+uuid.NewString()+"@example.com", "x", "O", false)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if _, err := pool.DB.ExecContext(ctx, `INSERT INTO servers (id, owner_user_id, name, slug, server_secret_hash) VALUES ($1, $2, 'h', $3, 'x')`,
		id, owner.ID, "s"+id[:8]); err != nil {
		t.Fatal(err)
	}
	d := &DBDirect{Store: st, Domains: func() []string { return []string{"direct-a.example"} }}
	if _, err := d.Name(ctx, id); err != nil {
		t.Fatal(err)
	}
	_ = st.SetIssued(ctx, id, "letsencrypt", "CHAIN", time.Now().Add(90*24*time.Hour))

	err = d.Endpoints(ctx, id, netip.MustParseAddr("81.2.3.4"), EndpointsPayload{Port: 32443, State: "on",
		LAN: []string{"192.168.1.20:8444", "not an address", "81.2.3.4:8444"}, External: "81.2.3.4"})
	if err != nil {
		t.Fatal(err)
	}
	var state string
	var ip, port any
	_ = pool.DB.QueryRowContext(ctx, `SELECT direct_state, host(direct_ip), direct_port FROM servers WHERE id = $1`, id).Scan(&state, &ip, &port)
	if state != "on" || ip != "81.2.3.4" {
		t.Fatalf("state %q ip %v port %v", state, ip, port)
	}
	got, err := st.LANFor(ctx, []string{id})
	if err != nil || len(got[id].LAN) != 1 || got[id].LAN[0] != netip.MustParseAddrPort("192.168.1.20:8444") {
		t.Fatalf("lan: %+v %v", got, err)
	}

	// the router's external address is carrier-grade NAT: cgnat, and the LAN still listed
	if err := d.Endpoints(ctx, id, netip.MustParseAddr("81.2.3.4"), EndpointsPayload{Port: 32443, State: "on",
		LAN: []string{"192.168.1.20:8444"}, External: "100.64.0.9"}); err != nil {
		t.Fatal(err)
	}
	_ = pool.DB.QueryRowContext(ctx, `SELECT direct_state FROM servers WHERE id = $1`, id).Scan(&state)
	if state != direct.CheckCGNAT {
		t.Fatalf("state %q, want cgnat", state)
	}
	if got, _ := st.LANFor(ctx, []string{id}); len(got[id].LAN) != 1 {
		t.Fatalf("cgnat lan: %+v", got)
	}
}

// Story 50.37: a linked home's endpoints bind its key's name to its server (T05): the binding's
// CSR names this server, and its key's name then serves the home list in place of the tunnel's;
// a binding for another server, or by another key's CSR for a bound name, changes nothing.
func TestDBDirectKeyBinding(t *testing.T) {
	pool := dbtest.Migrated(t)
	ctx := context.Background()
	st := stores.NewDirect(pool.DB)
	owner, err := stores.NewUsers(pool.DB).Create(ctx, "o-"+uuid.NewString()+"@example.com", "x", "O", false)
	if err != nil {
		t.Fatal(err)
	}
	server := func() string {
		id := uuid.NewString()
		if _, err := pool.DB.ExecContext(ctx, `INSERT INTO servers (id, owner_user_id, name, slug, server_secret_hash) VALUES ($1, $2, 'h', $3, 'x')`,
			id, owner.ID, "s"+id[:8]); err != nil {
			t.Fatal(err)
		}
		return id
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	bindCSR := func(k *ecdsa.PrivateKey, serverID string) []byte {
		der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "bind:" + serverID}}, k)
		if err != nil {
			t.Fatal(err)
		}
		return der
	}
	spki, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	homeID := direct.KeyHomeID(spki)
	pick := func(use []direct.DomainUse) (string, string, bool) {
		return direct.Pick([]string{"direct-b.example"}, use, 45)
	}
	if _, _, _, err := st.NameKeyHome(ctx, homeID, spki, pick, time.Now()); err != nil {
		t.Fatal(err)
	}
	_ = st.SetKeyHomeIssued(ctx, homeID, "letsencrypt", "CHAIN", time.Now().Add(90*24*time.Hour))

	s1, s2 := server(), server()
	d := &DBDirect{Store: st, Domains: func() []string { return []string{"direct-a.example"} }}
	report := func(serverID string, csr []byte) {
		if err := d.Endpoints(ctx, serverID, netip.MustParseAddr("81.2.3.4"), EndpointsPayload{Port: 32443, State: "on",
			LAN: []string{"192.168.1.20:8444"}, KeyCSR: csr}); err != nil {
			t.Fatal(err)
		}
	}
	// a binding that names another server binds nothing
	report(s1, bindCSR(key, s2))
	if got, _ := st.LANFor(ctx, []string{s1}); len(got) != 0 {
		t.Fatalf("bound by a CSR for another server: %+v", got)
	}
	report(s1, bindCSR(key, s1))
	got, _ := st.LANFor(ctx, []string{s1})
	if got[s1].HomeID != homeID || got[s1].Domain != "direct-b.example" {
		t.Fatalf("bound: %+v", got)
	}
	// s2 can't take it with the same key's CSR for itself: a bound name never moves
	report(s2, bindCSR(key, s2))
	if got, _ := st.LANFor(ctx, []string{s2}); len(got) != 0 {
		t.Fatalf("a bound name moved: %+v", got)
	}
}
