package statements

import (
	"context"
	"testing"
)

// The real database says how long it worked, and a plugin's statement is in its part.
func TestTheDatabaseSaysHowLongItWorked(t *testing.T) {
	w := newWorld(t)
	e := w.executor(t, false, Config{}, Statement{Name: "slow", Mode: "read", Scope: "catalog", Text: "SELECT pg_sleep(0.05)::text AS s"})
	e.sampleUse()
	if _, ref := e.Stmt(context.Background(), w.catalog(), Request{Name: "slow", Op: "fetch"}); ref != nil {
		t.Fatal(ref)
	}
	e.sampleUse()
	u := e.Use()
	if !u.OK || u.ByPlugin[w.a] < 50 || u.BusyMS < u.ByPlugin[w.a] {
		t.Fatalf("%+v", u)
	}
}
