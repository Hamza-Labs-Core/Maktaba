package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
)

// A batch writes every row and its audit (with the batch id and who) in one
// transaction, sets the bundle, and hands the plan the rows as they are.
func TestSetDesiredBatchWritesAllWithAudit(t *testing.T) {
	db := sqliteDB(t)
	s := New(db)
	if _, err := s.SetDesired(ctx, Desired{ID: "llm", Want: components.WantEnabled}, audit("component.enable")); err != nil {
		t.Fatal(err)
	}
	var seen map[string]Desired
	var seenRev int64
	a := Audit{By: "maya", ActorSource: "web", Action: "component.bundle_apply", BatchID: "b-1"}
	out, err := s.SetDesiredBatch(ctx, func(cur map[string]Desired, rev int64) (BatchPlan, error) {
		seen, seenRev = cur, rev
		return BatchPlan{Bundle: "core", Writes: []BatchWrite{
			{Desired{ID: "llm", Want: components.WantInstalled}, a},
			{Desired{ID: "youtube", Want: components.WantEnabled, Hold: &Hold{By: "maya"}}, a},
		}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen["llm"].Want != components.WantEnabled || seenRev != 1 {
		t.Fatalf("plan saw %v at %d", seen, seenRev)
	}
	if len(out) != 2 || out[0].Want != components.WantInstalled || out[0].Generation != 2 ||
		out[1].Hold == nil || out[1].Hold.By != "maya" {
		t.Fatalf("answered %+v", out)
	}
	m, err := s.Meta(ctx)
	if err != nil || m.Bundle != "core" {
		t.Fatalf("bundle %q %v", m.Bundle, err)
	}
	rows, err := s.AuditOf(ctx, "llm", 20)
	if err != nil || len(rows) != 2 {
		t.Fatalf("audit of llm: %v %v", rows, err)
	}
	if rows[0].Action != "component.bundle_apply" || rows[0].ActorSource != "web" {
		t.Fatalf("newest first: %+v", rows[0])
	}
	var p map[string]any
	if err := json.Unmarshal(rows[0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p["batch_id"] != "b-1" || p["by"] != "maya" || p["before"] == nil || p["after"] == nil {
		t.Fatalf("payload %v", p)
	}
	if rows[1].Action != "component.enable" {
		t.Fatalf("older row %+v", rows[1])
	}
	if one, _ := s.AuditOf(ctx, "llm", 1); len(one) != 1 {
		t.Fatalf("limit: %d rows", len(one))
	}
}

// A plan's error, or a bad row anywhere in the batch, writes nothing.
func TestSetDesiredBatchAllOrNone(t *testing.T) {
	db := sqliteDB(t)
	s := New(db)
	refused := errors.New("refused")
	if _, err := s.SetDesiredBatch(ctx, func(map[string]Desired, int64) (BatchPlan, error) {
		return BatchPlan{}, refused
	}); !errors.Is(err, refused) {
		t.Fatalf("plan error answered %v", err)
	}
	_, err := s.SetDesiredBatch(ctx, func(map[string]Desired, int64) (BatchPlan, error) {
		return BatchPlan{Bundle: "core", Writes: []BatchWrite{
			{Desired{ID: "llm", Want: components.WantEnabled}, audit("component.enable")},
			{Desired{ID: "youtube", Want: components.WantEnabled}, audit("component.enable")},
			{Desired{ID: "telemetry", Want: "on"}, audit("component.enable")},
		}}, nil
	})
	if err == nil {
		t.Fatal("a bad third row was written")
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM components`).Scan(&n)
	var a int
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&a)
	m, _ := s.Meta(ctx)
	if n != 0 || a != 0 || m.Bundle != "" || m.Revision != 0 {
		t.Fatalf("rows %d, audit %d, bundle %q, revision %d after a refused batch", n, a, m.Bundle, m.Revision)
	}
}

// AfterWrite runs in the batch's transaction after each row, with the row as written; its
// error rolls back every row of the batch (story 51.07: the mirrors commit with the rows).
func TestSetDesiredBatchAfterWriteInTheTransaction(t *testing.T) {
	db := sqliteDB(t)
	s := New(db)
	var seen []Desired
	if _, err := s.SetDesiredBatch(ctx, func(map[string]Desired, int64) (BatchPlan, error) {
		return BatchPlan{Writes: []BatchWrite{
			{Desired{ID: "llm", Want: components.WantEnabled}, audit("component.enable")},
			{Desired{ID: "youtube", Want: components.WantInstalled}, audit("component.disable")},
		}, AfterWrite: func(ctx context.Context, tx *sql.Tx, d Desired) error {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM components WHERE id = $1`, d.ID).Scan(&n); err != nil || n != 1 {
				t.Errorf("%s not visible in the transaction: %d %v", d.ID, n, err)
			}
			seen = append(seen, d)
			return nil
		}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0].ID != "llm" || seen[0].Generation != 1 || seen[1].Want != components.WantInstalled {
		t.Fatalf("AfterWrite saw %+v", seen)
	}
	failed := errors.New("mirror failed")
	_, err := s.SetDesiredBatch(ctx, func(map[string]Desired, int64) (BatchPlan, error) {
		return BatchPlan{Writes: []BatchWrite{
			{Desired{ID: "llm", Want: components.WantInstalled}, audit("component.disable")},
			{Desired{ID: "youtube", Want: components.WantEnabled}, audit("component.enable")},
		}, AfterWrite: func(_ context.Context, _ *sql.Tx, d Desired) error {
			if d.ID == "youtube" {
				return failed
			}
			return nil
		}}, nil
	})
	if !errors.Is(err, failed) {
		t.Fatalf("answered %v", err)
	}
	if d, _ := s.DesiredOf(ctx, "llm"); d.Want != components.WantEnabled {
		t.Fatalf("llm written although the batch failed: %+v", d)
	}
}

// Last runs once, in the batch's transaction, after every row: also when there is no row to
// write. What it writes and the rows are kept together, or neither is (story 54.45: what is
// kept of a plugin's store package, with its component's want).
func TestSetDesiredBatchLastIsKeptWithTheRowsOrNotAtAll(t *testing.T) {
	db := sqliteDB(t)
	s := New(db)
	if _, err := db.Exec(`CREATE TABLE kept (note TEXT)`); err != nil {
		t.Fatal(err)
	}
	keep := func(tx *sql.Tx, note string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO kept (note) VALUES ($1)`, note)
		return err
	}
	notes := func() (n int) {
		t.Helper()
		if err := db.QueryRow(`SELECT COUNT(*) FROM kept`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	batch := func(last func(context.Context, *sql.Tx) error, writes ...BatchWrite) error {
		_, err := s.SetDesiredBatch(ctx, func(map[string]Desired, int64) (BatchPlan, error) {
			return BatchPlan{Writes: writes, Last: last}, nil
		})
		return err
	}
	row := func(id, want string) BatchWrite {
		return BatchWrite{Desired{ID: id, Want: want}, audit("component.install")}
	}

	calls := 0
	if err := batch(func(_ context.Context, tx *sql.Tx) error {
		calls++
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM components WHERE id IN ('llm', 'youtube')`).Scan(&n); err != nil || n != 2 {
			t.Errorf("Last saw %d of the 2 rows: %v", n, err)
		}
		return keep(tx, "with rows")
	}, row("llm", components.WantEnabled), row("youtube", components.WantInstalled)); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || notes() != 1 {
		t.Fatalf("Last ran %d times and kept %d", calls, notes())
	}

	if err := batch(func(_ context.Context, tx *sql.Tx) error { return keep(tx, "no row") }); err != nil {
		t.Fatal(err)
	}
	if notes() != 2 {
		t.Fatal("a batch with no row to write did not keep what Last wrote")
	}

	failed := errors.New("not kept")
	if err := batch(func(_ context.Context, tx *sql.Tx) error {
		if err := keep(tx, "rolled back"); err != nil {
			t.Error(err)
		}
		return failed
	}, row("llm", components.WantInstalled)); !errors.Is(err, failed) {
		t.Fatalf("answered %v", err)
	}
	if d, _ := s.DesiredOf(ctx, "llm"); d.Want != components.WantEnabled || notes() != 2 {
		t.Fatalf("a failed Last left llm %+v and %d notes", d, notes())
	}

	// a row that is refused: Last never runs
	if err := batch(func(context.Context, *sql.Tx) error { calls++; return nil }, row("telemetry", "on")); err == nil || calls != 1 {
		t.Fatalf("a refused row: %v, Last ran %d times", err, calls)
	}
}
