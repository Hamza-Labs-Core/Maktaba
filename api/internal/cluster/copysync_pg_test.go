package cluster

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/testpg"
)

// A machine's table copy that stops moving mid-COPY is ended by the home, Postgres starts
// its worker again, the table is copied anew and its table-sync slot goes, so the WAL it
// held is let go; a table-sync slot the machine's subscription no longer needs is dropped,
// and one it needs is kept. The publisher and the subscriber are two databases of one
// Postgres (MAKTABA_TEST_PG_URL, wal_level=logical); the subscriber's copy of the table is
// held mid-COPY by a trigger, as the live machine's copies were held on 2026-11-30.
func TestAStalledTableCopyIsEndedAndItsOrphanDropped(t *testing.T) {
	base := testpg.Get()
	if base == "" {
		t.Skip("MAKTABA_TEST_PG_URL unset")
	}
	if testing.Short() {
		t.Skip("copies a table between two databases")
	}
	admin, err := sql.Open("postgres", base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var level string
	if err := admin.QueryRowContext(ctx, `SHOW wal_level`).Scan(&level); err != nil {
		t.Skipf("scratch Postgres unreachable: %v", err)
	}
	if level != "logical" {
		// the replica job's servers run with it (and run this test); the integration tier's not
		t.Skip("the server does not run with wal_level=logical")
	}
	suffix := strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	homeName, subName := "t_sync_home_"+suffix, "t_sync_sub_"+suffix
	nodeID := uuid.NewString()
	hex := strings.ReplaceAll(nodeID, "-", "")
	rep, slot := "maktaba_rep_"+hex, "maktaba_copy_"+hex
	exec := func(db *sql.DB, q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(admin, `CREATE ROLE `+rep+` LOGIN REPLICATION PASSWORD 'rep-pass'`)
	exec(admin, `CREATE DATABASE `+homeName)
	exec(admin, `CREATE DATABASE `+subName)
	home, err := sql.Open("postgres", clustertest.DSN(t, base, homeName, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	sub, err := sql.Open("postgres", clustertest.DSN(t, base, subName, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = sub.ExecContext(c, `ALTER SUBSCRIPTION s DISABLE`)
		_, _ = sub.ExecContext(c, `ALTER SUBSCRIPTION s SET (slot_name = NONE)`)
		_, _ = sub.ExecContext(c, `DROP SUBSCRIPTION IF EXISTS s`)
		_ = sub.Close()
		_ = home.Close()
		_, _ = admin.ExecContext(c, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = $1`, rep)
		time.Sleep(200 * time.Millisecond)
		_, _ = admin.ExecContext(c, `SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots
		    WHERE database = $1 AND NOT active`, homeName)
		for _, db := range []string{subName, homeName} {
			_, _ = admin.ExecContext(c, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1`, db)
			if _, err := admin.ExecContext(c, `DROP DATABASE IF EXISTS `+db); err != nil {
				t.Logf("drop %s: %v", db, err)
			}
		}
		_, _ = admin.ExecContext(c, `DROP ROLE IF EXISTS `+rep)
	})

	// the home: its machines (as the migrations make cluster_nodes, the columns read here),
	// a table of some 45 MB, its publication and the machine's slot
	exec(home, `CREATE TABLE cluster_nodes (id uuid PRIMARY KEY, name text, state text, full_node boolean,
	    replica jsonb, replica_reported_at timestamptz)`)
	exec(home, `INSERT INTO cluster_nodes VALUES ($1, 'windows-pc', 'approved', true, '{}', now())`, nodeID)
	exec(home, `CREATE TABLE big (id int PRIMARY KEY, pad text)`)
	exec(home, `INSERT INTO big SELECT g, repeat('x', 200) FROM generate_series(1, 200000) g`)
	exec(home, `CREATE TABLE churn (id bigserial PRIMARY KEY, pad text)`)
	exec(home, `GRANT SELECT ON big TO `+rep)
	exec(home, `CREATE PUBLICATION pub FOR TABLE big`)
	exec(home, `SELECT pg_create_logical_replication_slot($1, 'pgoutput')`, slot)

	// the machine: its copy of the table, held at its first row while stall.held
	exec(sub, `CREATE TABLE big (id int PRIMARY KEY, pad text)`)
	exec(sub, `CREATE TABLE stall (held boolean)`)
	exec(sub, `INSERT INTO stall VALUES (true)`)
	exec(sub, `CREATE FUNCTION hold() RETURNS trigger LANGUAGE plpgsql AS $$
	BEGIN
	    -- a subscription's worker runs with an empty search_path
	    WHILE (SELECT held FROM public.stall) LOOP PERFORM pg_sleep(0.1); END LOOP;
	    RETURN NEW;
	END $$`)
	exec(sub, `CREATE TRIGGER hold BEFORE INSERT ON big FOR EACH ROW EXECUTE FUNCTION hold()`)
	exec(sub, `ALTER TABLE big ENABLE ALWAYS TRIGGER hold`)
	u, err := url.Parse(clustertest.DSN(t, base, homeName, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	conn := fmt.Sprintf("host=%s port=%s dbname=%s user=%s password=rep-pass sslmode=disable",
		u.Hostname(), u.Port(), homeName, rep)
	if h := u.Query().Get("host"); h != "" {
		conn = fmt.Sprintf("host=%s port=%s dbname=%s user=%s password=rep-pass", h, u.Query().Get("port"), homeName, rep)
	}
	exec(sub, `CREATE SUBSCRIPTION s CONNECTION `+pq.QuoteLiteral(conn)+` PUBLICATION pub
	    WITH (slot_name = `+pq.QuoteLiteral(slot)+`, create_slot = false, copy_data = true)`)
	var subID, system string
	if err := sub.QueryRowContext(ctx, `SELECT s.oid::text, (SELECT system_identifier::text FROM pg_control_system())
	    FROM pg_subscription s WHERE subname = 's'`).Scan(&subID, &system); err != nil {
		t.Fatal(err)
	}
	var relID string
	if err := sub.QueryRowContext(ctx, `SELECT 'big'::regclass::oid::text`).Scan(&relID); err != nil {
		t.Fatal(err)
	}
	syncSlot := fmt.Sprintf("pg_%s_sync_%s_%s", subID, relID, system)
	// the machine's report, as of at
	report := func(syncs string, at time.Time) {
		t.Helper()
		exec(home, `UPDATE cluster_nodes SET replica = jsonb_build_object('state', 'copying', 'sync_sub', $2::text,
		    'sync_system', $3::text, 'syncs', $4::jsonb), replica_reported_at = $5 WHERE id = $1`,
			nodeID, subID, system, syncs, at)
	}
	copying := `[{"table": "big", "state": "copying", "slot": "` + syncSlot + `", "bytes": 0}]`
	report(copying, time.Now())

	// the COPY stops: the home's sends nothing more once the machine stopped reading
	sent := func() (int64, bool) {
		var n int64
		err := home.QueryRowContext(ctx, `SELECT p.bytes_processed FROM pg_stat_activity a
		    JOIN pg_stat_progress_copy p ON p.pid = a.pid WHERE a.usename = $1`, rep).Scan(&n)
		return n, err == nil
	}
	waitUntil(t, "the machine's COPY to stop moving", 2*time.Minute, func() bool {
		a, ok := sent()
		if !ok {
			return false
		}
		time.Sleep(1500 * time.Millisecond)
		b, ok := sent()
		return ok && a == b && a > 0
	})
	// the home changes meanwhile: the table-sync slot holds it
	exec(home, `INSERT INTO churn (pad) SELECT repeat('y', 500) FROM generate_series(1, 40000)`)
	heldBy := func(name string) int64 {
		var n sql.NullInt64
		_ = home.QueryRowContext(ctx, `SELECT pg_wal_lsn_diff(pg_current_wal_lsn(), restart_lsn)::bigint
		    FROM pg_replication_slots WHERE slot_name = $1`, name).Scan(&n)
		return n.Int64
	}
	if held := heldBy(syncSlot); held < 10<<20 {
		var all []string
		rows, _ := home.QueryContext(ctx, `SELECT slot_name || ' ' || COALESCE(restart_lsn::text, '-') FROM pg_replication_slots`)
		for rows != nil && rows.Next() {
			var s string
			_ = rows.Scan(&s)
			all = append(all, s)
		}
		t.Fatalf("the table-sync slot %s holds %d bytes, want the churn's (slots: %v)", syncSlot, held, all)
	}

	now := time.Now()
	c := &Copies{DB: home, Logger: slog.Default(), Now: func() time.Time { return now }}
	h, err := c.Health(ctx, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Tables) != 1 || h.Tables[0].Sent <= 0 || h.Tables[0].HeldBytes < 10<<20 {
		t.Fatalf("health while copying: %+v", h)
	}
	if done, err := c.mendSyncs(ctx, SyncStallAfter, ""); err != nil || len(done) != 0 {
		t.Fatalf("a COPY just seen: %+v %v", done, err)
	}
	now = now.Add(RepairStallAfter)
	report(copying, now)
	if h, err = c.Health(ctx, nodeID); err != nil || h.Tables[0].State != "stuck" {
		t.Fatalf("health of a stuck COPY: %+v %v", h, err)
	}
	var kinds []string
	for _, s := range h.Slots {
		kinds = append(kinds, s.Kind+":"+s.Name)
	}
	if len(h.Slots) != 2 || h.Slots[0].Kind != "copy" || h.Slots[1].Kind != "sync" || h.Slots[1].Table != "big" {
		t.Fatalf("slots: %v", kinds)
	}
	// the admin's repair ends it
	h, err = c.Repair(ctx, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Actions) != 1 || h.Actions[0].Kind != "ended_stalled" || h.Actions[0].Table != "big" || h.Actions[0].Error != "" {
		t.Fatalf("repair: %+v", h.Actions)
	}
	waitUntil(t, "the stalled COPY's walsender to end", 30*time.Second, func() bool {
		_, ok := sent()
		return !ok
	})

	// the machine reads again: its worker finds the connection gone, Postgres starts it
	// again, and the table is copied anew from a slot made anew
	exec(sub, `UPDATE stall SET held = false`)
	exec(sub, `ALTER TABLE big DISABLE TRIGGER hold`)
	waitUntil(t, "the table to be copied", 3*time.Minute, func() bool {
		var st string
		var n int
		_ = sub.QueryRowContext(ctx, `SELECT srsubstate::text FROM pg_subscription_rel WHERE srrelid = 'big'::regclass`).Scan(&st)
		_ = sub.QueryRowContext(ctx, `SELECT count(*) FROM big`).Scan(&n)
		return st == "r" && n == 200000
	})
	var syncs int
	if err := home.QueryRowContext(ctx, `SELECT count(*) FROM pg_replication_slots WHERE slot_name ~ '^pg_[0-9]+_sync_'`).Scan(&syncs); err != nil || syncs != 0 {
		t.Fatalf("table-sync slots left: %d %v", syncs, err)
	}
	// the copy follows: what it holds is let go
	exec(home, `INSERT INTO big VALUES (200001, 'after')`)
	waitUntil(t, "the copy to follow", time.Minute, func() bool {
		var n int
		_ = sub.QueryRowContext(ctx, `SELECT count(*) FROM big WHERE id = 200001`).Scan(&n)
		return n == 1
	})
	waitUntil(t, "the copy's slot to let the churn go", 2*time.Minute, func() bool {
		// a change to confirm, and a snapshot of the running transactions to move the slot's
		// restart to (Postgres writes one every 15 s by itself)
		_, _ = home.ExecContext(ctx, `INSERT INTO big VALUES ((SELECT max(id) + 1 FROM big), 'tick')`)
		_, _ = home.ExecContext(ctx, `SELECT pg_log_standby_snapshot()`)
		return heldBy(slot) < 10<<20
	})

	// a table-sync slot the subscription does not need (its worker gone between making it
	// and dropping it): dropped once a report since says so; one no machine claims is kept
	orphan := fmt.Sprintf("pg_%s_sync_999999_%s", subID, system)
	stranger := "pg_1_sync_2_3"
	exec(home, `SELECT pg_create_logical_replication_slot($1, 'pgoutput')`, orphan)
	exec(home, `SELECT pg_create_logical_replication_slot($1, 'pgoutput')`, stranger)
	exec(home, `INSERT INTO churn (pad) SELECT repeat('z', 500) FROM generate_series(1, 20000)`)
	if heldBy(orphan) < 5<<20 {
		t.Fatalf("the orphan holds %d bytes", heldBy(orphan))
	}
	c.Now = nil
	report(`[]`, time.Now())
	if done, err := c.mendSyncs(ctx, SyncStallAfter, ""); err != nil || len(done) != 0 {
		t.Fatalf("an orphan seen once: %+v %v", done, err)
	}
	if h, err = c.Health(ctx, nodeID); err != nil {
		t.Fatal(err)
	}
	var shown bool
	for _, s := range h.Slots {
		shown = shown || (s.Name == orphan && s.Kind == "orphan" && s.HeldBytes >= 5<<20)
	}
	if !shown {
		t.Fatalf("the orphan is not shown: %+v", h.Slots)
	}
	time.Sleep(1100 * time.Millisecond)
	report(`[]`, time.Now())
	done, err := c.mendSyncs(ctx, SyncStallAfter, "")
	if err != nil || len(done) != 1 || done[0].Kind != "dropped_orphan" || done[0].Slot != orphan || done[0].HeldBytes < 5<<20 {
		t.Fatalf("the orphan: %+v %v", done, err)
	}
	var left []string
	rows, err := home.QueryContext(ctx, `SELECT slot_name FROM pg_replication_slots WHERE database = $1 ORDER BY 1`, homeName)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		left = append(left, s)
	}
	_ = rows.Close()
	if b, _ := json.Marshal(left); len(left) != 2 || left[0] != slot || left[1] != stranger {
		t.Fatalf("slots after: %s", b)
	}
	exec(home, `SELECT pg_drop_replication_slot($1)`, stranger)
}

func waitUntil(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !ok() {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
