//go:build integration && darwin

package pgbundle

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/testport"
)

// TestRealOpenEINTR: the bundled PostgreSQL 18 (a payload's postgres-18/, MAKTABA_TEST_PG18_HOME)
// survives open() failing with EINTR on its WAL segments and relation files. macOS returns
// EINTR from an open() that sleeps (a vnode table at kern.maxvnodes) when a signal lands, and
// PostgreSQL 18.7 does not retry it: the live home PANICked on a WAL segment's open twice on
// 2026-11-30. tools/release/mac-app/postgres-server.sh builds the payload's bin/postgres with
// postgres-patches/18-0001-retry-open-on-eintr.patch, which retries.
//
// testdata/eintr_open.c, inserted with DYLD_INSERT_LIBRARIES, fails every open() of a
// pg_wal/ or base/ path with EINTR three times before letting one through. Under it the
// server starts (its WAL read at startup), takes enough writes and WAL switches to create and
// open new segments, checkpoints, and answers from new backends (each opens the relation
// files afresh): no PANIC, no crash restart, no error, and the interposer's log shows it did
// interrupt both kinds of open.
//
// With MAKTABA_TEST_PG18_UNPATCHED_POSTGRES (the theseus-rs build's own bin/postgres, which
// CI keeps beside the payload) two controls show the interposer reproduces the failures, so
// the pass above means the patch: interrupted from the start, that server does not start;
// interrupted only once it is up (the live home's case), it PANICs on a WAL segment's open
// ("Interrupted system call").
// A hardened-runtime binary ignores DYLD_INSERT_LIBRARIES; CI's payload is unsigned.
func TestRealOpenEINTR(t *testing.T) {
	home := os.Getenv("MAKTABA_TEST_PG18_HOME")
	if home == "" {
		t.Skip("MAKTABA_TEST_PG18_HOME unset (a payload's postgres-18/)")
	}
	if os.Geteuid() == 0 {
		t.Skip("postgres refuses to run as root")
	}
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no cc to build the interposer")
	}
	work := t.TempDir()
	dylib := filepath.Join(work, "eintr_open.dylib")
	if out, err := exec.Command(cc, "-dynamiclib", "-o", dylib, filepath.Join("testdata", "eintr_open.c")).CombinedOutput(); err != nil {
		t.Fatalf("building the interposer: %v\n%s", err, out)
	}

	t.Run("patched", func(t *testing.T) {
		r := eintrRun(t, home, filepath.Join(home, "bin", "postgres"), dylib, false)
		if r.err != nil {
			t.Fatalf("under EINTR on open(): %v\nserver log:\n%s", r.err, r.log)
		}
		for _, bad := range []string{"PANIC", "Interrupted system call", "terminated by signal", "server process", "database system is in recovery mode"} {
			if strings.Contains(r.log, bad) {
				t.Errorf("the server log has %q:\n%s", bad, r.log)
			}
		}
		if r.wal == 0 || r.rel == 0 {
			t.Fatalf("the interposer interrupted %d WAL and %d relation opens: both must be > 0 for the test to mean anything", r.wal, r.rel)
		}
		t.Logf("survived %d interrupted WAL opens and %d interrupted relation opens", r.wal, r.rel)
	})

	unpatched := os.Getenv("MAKTABA_TEST_PG18_UNPATCHED_POSTGRES")
	t.Run("unpatched, from the start", func(t *testing.T) {
		if unpatched == "" {
			t.Skip("MAKTABA_TEST_PG18_UNPATCHED_POSTGRES unset (the theseus-rs build's own bin/postgres)")
		}
		r := eintrRun(t, home, unpatched, dylib, false)
		if r.err == nil || !strings.Contains(r.log, "Interrupted system call") {
			t.Fatalf("the unpatched postgres did not fail with EINTR (err %v, %d WAL and %d relation opens interrupted): the interposer does not reproduce the failure\nserver log:\n%s",
				r.err, r.wal, r.rel, r.log)
		}
		t.Logf("the unpatched postgres failed: %v", r.err)
	})
	t.Run("unpatched, once up", func(t *testing.T) {
		if unpatched == "" {
			t.Skip("MAKTABA_TEST_PG18_UNPATCHED_POSTGRES unset (the theseus-rs build's own bin/postgres)")
		}
		r := eintrRun(t, home, unpatched, dylib, true)
		if r.err == nil || !strings.Contains(r.log, "PANIC") || !strings.Contains(r.log, "Interrupted system call") {
			t.Fatalf("the unpatched postgres did not PANIC with EINTR (err %v, %d WAL and %d relation opens interrupted): the interposer does not reproduce the crash\nserver log:\n%s",
				r.err, r.wal, r.rel, r.log)
		}
		for _, line := range strings.Split(r.log, "\n") {
			if strings.Contains(line, "PANIC") {
				t.Logf("the unpatched postgres crashed as the live home did: %s", strings.TrimSpace(line))
				break
			}
		}
	})
}

type eintrResult struct {
	err      error  // the first thing that went wrong: start, a statement, the server dying
	log      string // the server's stderr
	wal, rel int    // opens the interposer interrupted, of pg_wal/ and base/ paths
}

// eintrRun makes a cluster with home's initdb (no interposer), runs postgres (bin) on it
// under the interposer, and puts it through WAL segment and relation file opens. With
// armLater the interposer interrupts nothing until the server is up.
func eintrRun(t *testing.T, home, bin, dylib string, armLater bool) eintrResult {
	t.Helper()
	// a short directory: the socket's path must fit in 104 bytes
	root, err := os.MkdirTemp("/tmp", "eintr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	data := filepath.Join(root, "data")
	if out, err := exec.Command(filepath.Join(home, "bin", "initdb"), "-D", data, "-U", "postgres",
		"--auth=trust", "--no-sync", "-E", "UTF8", "--locale=C").CombinedOutput(); err != nil {
		t.Fatalf("initdb: %v\n%s", err, out)
	}
	eintrLog := filepath.Join(root, "eintr.log")
	arm := filepath.Join(root, "armed")
	if !armLater {
		if err := os.WriteFile(arm, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	serverLog := filepath.Join(root, "server.log")
	lf, err := os.Create(serverLog)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	port := testport.Free(t)
	// postgres itself, not pg_ctl: pg_ctl starts it through /bin/sh, which (SIP) drops
	// DYLD_INSERT_LIBRARIES
	cmd := exec.Command(bin, "-D", data, "-k", root, "-p", strconv.Itoa(port),
		"-c", "listen_addresses=", "-c", "fsync=on", "-c", "max_wal_size=64MB", "-c", "min_wal_size=32MB")
	cmd.Env = append(os.Environ(),
		"DYLD_INSERT_LIBRARIES="+dylib,
		"EINTR_OPEN_MATCH=pg_wal/:base/",
		"EINTR_OPEN_TIMES=3",
		"EINTR_OPEN_LOG="+eintrLog,
		"EINTR_OPEN_ARM="+arm)
	cmd.Stdout, cmd.Stderr = lf, lf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	stop := func() {
		if cmd.ProcessState != nil {
			return
		}
		_ = cmd.Process.Signal(syscall.SIGINT) // a fast shutdown
		select {
		case <-exited:
		case <-time.After(30 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-exited
		}
	}
	t.Cleanup(stop)

	r := eintrResult{}
	r.err = eintrWorkload(root, port, exited, arm)
	stop()
	logText, _ := os.ReadFile(serverLog)
	r.log = string(logText)
	if b, err := os.ReadFile(eintrLog); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			switch {
			case strings.Contains(line, "pg_wal/"):
				r.wal++
			case strings.Contains(line, "base/"):
				r.rel++
			}
		}
	}
	return r
}

// eintrWorkload: the server up, the interposer armed, then writes and WAL switches (new segments created and
// opened), a checkpoint (the checkpointer opens the written relation files), and reads from
// new backends (each opens the relation files itself), with the postmaster alive throughout
// and never restarted.
func eintrWorkload(sock string, port int, exited <-chan error, arm string) error {
	dsn := fmt.Sprintf("host=%s port=%d user=postgres dbname=postgres sslmode=disable", sock, port)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	// one value, on a new connection
	exec1 := func(q string) (string, error) {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			return "", err
		}
		defer db.Close()
		var out sql.NullString
		if err := db.QueryRowContext(ctx, q).Scan(&out); err != nil {
			return "", fmt.Errorf("%s: %w", q, err)
		}
		return out.String, nil
	}
	var started string
	deadline := time.Now().Add(60 * time.Second)
	for {
		select {
		case err := <-exited:
			return fmt.Errorf("the server exited while starting: %v", err)
		default:
		}
		at, err := exec1("SELECT pg_postmaster_start_time()::text")
		if err == nil {
			started = at
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the server did not start: %w", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err := os.WriteFile(arm, nil, 0o600); err != nil {
		return err
	}
	// each statement on a new connection (a new backend, which opens the files afresh)
	do := func(q string) error {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			return err
		}
		defer db.Close()
		if _, err := db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
		return nil
	}
	steps := []string{
		"CREATE TABLE eintr_t (i int, s text) WITH (fillfactor = 50)",
		"CREATE INDEX ON eintr_t (i)",
	}
	for i := 0; i < 4; i++ {
		steps = append(steps,
			// ~10 MB of WAL each, then a switch: new segments are created and opened
			fmt.Sprintf("INSERT INTO eintr_t SELECT g, repeat('x', 200) FROM generate_series(%d, %d) g", i*40000, i*40000+39999),
			"SELECT pg_switch_wal()",
		)
	}
	steps = append(steps,
		"CHECKPOINT",
		"SELECT count(*) FROM eintr_t",
		"SELECT count(*) FROM eintr_t WHERE i % 7 = 0",
		"VACUUM eintr_t",
		"SELECT sum(i) FROM eintr_t",
		"CHECKPOINT",
	)
	for _, q := range steps {
		if err := do(q); err != nil {
			return err
		}
	}
	if got, err := exec1("SELECT count(*)::text FROM eintr_t"); err != nil || got != "160000" {
		return fmt.Errorf("the table has %q rows, want 160000 (%v)", got, err)
	}
	// the same postmaster throughout (the log checks catch a crash restart)
	if now, err := exec1("SELECT pg_postmaster_start_time()::text"); err != nil || now != started {
		return fmt.Errorf("the postmaster restarted (%q, then %q, %v)", started, now, err)
	}
	select {
	case err := <-exited:
		return fmt.Errorf("the server exited: %v", err)
	default:
	}
	return nil
}
