package libraryread

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
)

// The commands' connections refuse a write, whatever the code above them asks.
func TestOpenRefusesWrites(t *testing.T) {
	_, dsn := clustertest.ScratchDB(t)
	r, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, err = r.db.Exec(`INSERT INTO libraries (name, roots) VALUES ('x', '{/x}')`)
	if err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("a write: %v, want refused as read-only", err)
	}
}

// A server that takes the connection and never answers is one that does not run, in time.
func TestPingGivesUp(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	for dsn, stopped := range map[string]bool{
		"postgres://x@" + ln.Addr().String() + "/x?sslmode=disable": true,
		"postgres://x@127.0.0.1:1/x?sslmode=disable":                true,
		"postgres://x@no-such-host.invalid/x?sslmode=disable":       false,
	} {
		r, err := Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		limit := 2 * time.Second
		if strings.Contains(dsn, ln.Addr().String()) {
			limit = 200 * time.Millisecond // the one that waits it out
		}
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		start := time.Now()
		if err := r.Ping(ctx); err == nil || errors.Is(err, ErrNotRunning) != stopped {
			t.Errorf("%s: %v, want not running %v", dsn, err, stopped)
		}
		if time.Since(start) > 4*time.Second {
			t.Errorf("%s: %v past its deadline", dsn, time.Since(start))
		}
		cancel()
		_ = r.Close()
	}
}
