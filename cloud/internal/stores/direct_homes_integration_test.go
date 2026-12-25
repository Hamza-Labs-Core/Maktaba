//go:build integration

package stores

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/db/dbtest"
	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/direct"
)

// Story 50.37: a home named by its key once, the same ever after; its first certificate counts
// against its domain's week as a linked home's does; a binding attaches it to one server only
// and then serves that server's LAN entries; a home with no account is forgotten when it lapses.
func TestKeyHomes(t *testing.T) {
	pool := dbtest.Migrated(t)
	ctx := context.Background()
	d := NewDirect(pool.DB)
	owner, err := NewUsers(pool.DB).Create(ctx, "o-"+uuid.NewString()+"@example.com", "x", "O", false)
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
	domains := []string{"direct-a.example", "direct-b.example"}
	pick := func(use []direct.DomainUse) (string, string, bool) { return direct.Pick(domains, use, 1) }
	now := time.Now()
	since := now.Add(-time.Minute)

	a, b := direct.KeyHomeID([]byte("key-a")), direct.KeyHomeID([]byte("key-b"))
	ha, created, _, err := d.NameKeyHome(ctx, a, []byte("key-a"), pick, now)
	if err != nil || !created || ha.Domain != "direct-a.example" || ha.CA != direct.CALetsEncrypt {
		t.Fatalf("a new home: %+v %v %v", ha, created, err)
	}
	again, created, _, err := d.NameKeyHome(ctx, a, []byte("key-a"), pick, now)
	if err != nil || created || again.Domain != ha.Domain {
		t.Fatalf("named again: %+v %v %v", again, created, err)
	}
	if n, _ := d.NewKeyHomesSince(ctx, since); n != 1 {
		t.Fatalf("new today: %d", n)
	}
	if _, err := d.KeyHome(ctx, b); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("an unknown home: %v", err)
	}

	// its CSR waits for the worker; its first chain counts against direct-a's week (budget 1)
	if err := d.PutKeyHomeCSR(ctx, a, []byte("csr-a")); err != nil {
		t.Fatal(err)
	}
	if p, _ := d.PendingKeyHomes(ctx, 10); len(p) != 1 || p[0].HomeID != a || string(p[0].CSR) != "csr-a" || !p[0].CSRAt.Valid {
		t.Fatalf("pending: %+v", p)
	}
	if err := d.SetKeyHomeIssued(ctx, a, direct.CALetsEncrypt, "CHAIN-A", now.Add(90*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if p, _ := d.PendingKeyHomes(ctx, 10); len(p) != 0 {
		t.Fatalf("still pending: %+v", p)
	}
	hb, _, _, err := d.NameKeyHome(ctx, b, []byte("key-b"), pick, now)
	if err != nil || hb.Domain != "direct-b.example" {
		t.Fatalf("the next home goes where there is room: %+v %v", hb, err)
	}
	// a failure drops the CSR (the home sends another when it reads it)
	_ = d.PutKeyHomeCSR(ctx, b, []byte("csr-b"))
	_ = d.SetKeyHomeIssueError(ctx, b, "refused")
	if h, _ := d.KeyHome(ctx, b); h.CSR != nil || h.Error != "refused" {
		t.Fatalf("a failure: %+v", h)
	}

	// the binding: a's key to server s1; never to another server after
	s1, s2 := server(), server()
	if ok, err := d.BindKeyHome(ctx, a, s1); !ok || err != nil {
		t.Fatalf("bind: %v %v", ok, err)
	}
	if ok, _ := d.BindKeyHome(ctx, a, s2); ok {
		t.Fatal("a bound name moved to another server")
	}
	_ = d.SetEndpoints(ctx, s1, netip.MustParseAddr("81.2.3.4"), 32443, "on")
	_ = d.SetLAN(ctx, s1, []netip.AddrPort{netip.MustParseAddrPort("192.168.1.20:8444")})
	lan, err := d.LANFor(ctx, []string{s1})
	if err != nil || lan[s1].HomeID != a || lan[s1].Domain != "direct-a.example" {
		t.Fatalf("the bound name serves the LAN entries: %+v %v", lan, err)
	}
	// a new key of s1's: the old row lets go
	c := direct.KeyHomeID([]byte("key-c"))
	_, _, _, _ = d.NameKeyHome(ctx, c, []byte("key-c"), pick, now)
	if ok, err := d.BindKeyHome(ctx, c, s1); !ok || err != nil {
		t.Fatalf("a new key: %v %v", ok, err)
	}
	if h, _ := d.KeyHome(ctx, a); h.ServerID.Valid {
		t.Fatalf("the old key's row is still bound: %+v", h)
	}
	if ok, _ := d.BindKeyHome(ctx, a, s2); !ok {
		t.Fatal("a free row binds")
	}

	// lapsed: b and c with no server 121 days ago; a is bound
	if _, err := pool.DB.ExecContext(ctx, `UPDATE direct_homes SET last_seen_at = now() - interval '121 days'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.DB.ExecContext(ctx, `UPDATE direct_homes SET server_id = NULL WHERE home_id = $1`, c); err != nil {
		t.Fatal(err)
	}
	n, err := d.PurgeKeyHomes(ctx, now.Add(-120*24*time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("purged %d %v", n, err)
	}
	if _, err := d.KeyHome(ctx, a); err != nil {
		t.Fatalf("a bound home was purged: %v", err)
	}
}
