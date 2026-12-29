package libraryread

import (
	"context"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
)

// The commands' connections refuse a write, whatever the code above them asks.
func TestOpenRefusesWrites(t *testing.T) {
	_, dsn := clustertest.ScratchDB(t)
	r, err := Open(context.Background(), dsn)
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
