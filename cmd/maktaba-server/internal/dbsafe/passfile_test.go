package dbsafe

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/dsn"
)

func touch(t *testing.T, dir, name string, mod time.Time) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

// The sweep removes the rehearsals' passfiles that are old enough, and nothing else.
func TestSweepRehearsePassFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old, fresh := now.Add(-3*time.Hour), now.Add(-time.Hour)
	gone := []string{
		"pgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_0a1b2c3d",
		"pgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_deadbeef+maktaba@127.0.0.1-54329-maktaba",
		"pgpass-a@h-1-maktaba+maktaba_admin@127.0.0.1-54329-maktaba_rehearse_01234567",
	}
	for _, n := range gone {
		touch(t, dir, n, old)
	}
	kept := []string{
		"pgpass-maktaba@127.0.0.1-54329-maktaba",
		"pgpass-maktaba@127.0.0.1-54329-tvheld_1a2b3c4d",
		"copy.pgpass",
		"pgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_dead",       // not 8 hex
		"pgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_DEADBEEF",   // not lowercase
		"pgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_deadbeef0",  // 9 chars
		"pgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_deadbeef_x", // more after it
		"xpgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_deadbeef",
		"secrets.key",
	}
	for _, n := range kept {
		touch(t, dir, n, old)
	}
	// a rehearsal running now keeps its own
	running := "pgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_feedface"
	touch(t, dir, running, fresh)
	kept = append(kept, running)
	// a directory of such a name is not a passfile
	sub := "pgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_cafebabe"
	if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
		t.Fatal(err)
	}
	touch(t, filepath.Join(dir, sub), "pgpass-maktaba_admin@127.0.0.1-54329-maktaba_rehearse_00000000", old)
	if err := os.Chtimes(filepath.Join(dir, sub), old, old); err != nil {
		t.Fatal(err)
	}
	kept = append(kept, sub)

	n, err := SweepRehearsePassFiles(dir, 2*time.Hour, now)
	if err != nil || n != len(gone) {
		t.Fatalf("removed %d (%v), want %d", n, err, len(gone))
	}
	sort.Strings(kept)
	if got := names(t, dir); !equal(got, kept) {
		t.Fatalf("left %v\nwant %v", got, kept)
	}
	if got := names(t, filepath.Join(dir, sub)); len(got) != 1 {
		t.Fatalf("the sweep went into a directory: %v", got)
	}
	// later, the running one's too
	if n, err := SweepRehearsePassFiles(dir, 2*time.Hour, now.Add(2*time.Hour)); err != nil || n != 1 {
		t.Fatalf("later: removed %d (%v)", n, err)
	}
	// no keys dir: nothing to do
	if n, err := SweepRehearsePassFiles(filepath.Join(dir, "none"), time.Hour, now); err != nil || n != 0 {
		t.Fatalf("no dir: %d %v", n, err)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A rehearsal removes the passfile dsn.ProcessEnv wrote for its migrate, never one that
// is not the scratch database's.
func TestRemoveScratchPassFile(t *testing.T) {
	dir := t.TempDir()
	scratch := RehearsePrefix + "0a1b2c3d"
	env, err := dsn.ProcessEnv([]string{"PATH=/bin",
		"DATABASE_URL=postgres://maktaba_admin:pw@127.0.0.1:54329/" + scratch}, dir)
	if err != nil {
		t.Fatal(err)
	}
	other, err := dsn.ProcessEnv([]string{"DATABASE_URL=postgres://maktaba:pw@127.0.0.1:54329/maktaba"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); len(got) != 2 {
		t.Fatalf("passfiles %v", got)
	}
	// another database's passfile is never removed for this scratch database
	removeScratchPassFile(other, scratch)
	removeScratchPassFile(env, RehearsePrefix+"ffffffff")
	if got := names(t, dir); len(got) != 2 {
		t.Fatalf("removed a passfile not the scratch one's: %v", got)
	}
	removeScratchPassFile(env, scratch)
	if got := names(t, dir); !equal(got, []string{"pgpass-maktaba@127.0.0.1-54329-maktaba"}) {
		t.Fatalf("left %v", got)
	}
	// an env with no passfile, or one already gone: nothing happens
	removeScratchPassFile([]string{"PATH=/bin"}, scratch)
	removeScratchPassFile(env, scratch)
}
