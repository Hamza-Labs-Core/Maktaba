package statements

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// The session and inventory scopes on SQLite (story 62.02 §3): every refusal comes before a
// connection is taken, and the libraries a session binds are read from the home's own
// libraries table. (A statement runs under its plugin's role on Postgres only:
// session_pg_test.go runs them.)

const (
	libA = "0b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0a1"
	libB = "0b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0b2"
)

func sqliteExecutor(t *testing.T) *Executor {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "home.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, q := range []string{`CREATE TABLE libraries (id TEXT PRIMARY KEY, name TEXT)`,
		`INSERT INTO libraries (id, name) VALUES ('` + libB + `', 'B'), ('` + libA + `', 'A')`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	e := New(db)
	t.Cleanup(e.Close)
	if err := e.Register("tv.maktaba.review", []Statement{
		{Name: "r.list", Mode: "read", Scope: ScopeLibraries, ScopeArg: 2, Text: `SELECT id FROM word_flags WHERE status = $1 AND library_id = ANY($2)`},
		{Name: "r.unscoped", Mode: "read", Scope: "catalog", Text: `SELECT id FROM word_flags`},
		{Name: "r.subject", Mode: "read", Scope: ScopeLibraries, ScopeArg: 1, Also: []Check{{"subject", 2}},
			Text: `SELECT id FROM word_flags WHERE library_id = ANY($1) AND video_id = $2`},
		{Name: "r.library", Mode: "read", Scope: ScopeLibraries, ScopeArg: 1, Also: []Check{{"library", 2}},
			Text: `SELECT id FROM word_flags WHERE library_id = ANY($1) AND library_id = $2`},
		{Name: "r.delete", Mode: "write", Scope: ScopeInventory, Writes: []string{"word_flags"},
			Text: `DELETE FROM word_flags WHERE id IN (SELECT id FROM word_flags WHERE id > $2 ORDER BY id LIMIT $1)`},
	}); err != nil {
		t.Fatal(err)
	}
	return e
}

func session(libs []string) Scope {
	return Scope{Invocation: SessionInvocation("u1"), PluginID: "tv.maktaba.review", Version: "1.0.0", Libraries: libs}
}

func job() Scope {
	return Scope{Invocation: "inv_1", PluginID: "tv.maktaba.review", Version: "1.0.0", SubjectKind: "library", LibraryID: libA}
}

func TestSessionScopeRefusals(t *testing.T) {
	e := sqliteExecutor(t)
	ctx := context.Background()
	for _, c := range []struct {
		name string
		sc   Scope
		st   string
		why  string
	}{
		{"a session call to a statement without the libraries header", session([]string{libA}), "r.unscoped", "scope: libraries"},
		{"a session call checked by subject", session([]string{libA}), "r.subject", "a job's"},
		{"a session call checked by library", session(nil), "r.library", "a job's"},
		{"a job's call to a screen's statement", job(), "r.list", "only for a session"},
		{"an inventory statement through a session", session(nil), "r.delete", "inventory"},
		{"an inventory statement through a runner's token", job(), "r.delete", "inventory"},
	} {
		_, err := e.Stmt(ctx, c.sc, Request{Name: c.st, Op: "fetch", Args: args("open", nil)})
		if err == nil || err.Status != 403 || err.Code != CodeScope || !strings.Contains(err.Detail, c.why) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// a job's statements keep working as they did
	if ref := sessionRules(job(), e.Lookup("tv.maktaba.review", "r.unscoped")); ref != nil {
		t.Fatalf("a job's catalog read: %v", ref)
	}
}

func TestSessionBindsItsLibrariesWhateverWasSent(t *testing.T) {
	e := sqliteExecutor(t)
	ctx := context.Background()
	st := e.Lookup("tv.maktaba.review", "r.list")
	forged := "{" + libB + "}"
	for _, c := range []struct {
		name string
		libs []string
		want string
	}{
		{"an admin binds every library", nil, "{" + libA + "," + libB + "}"},
		{"a reviewer binds their own", []string{libA}, "{" + libA + "}"},
		{"a reviewer who may change none binds none", []string{}, "{}"},
	} {
		got, ref := e.bindLibraries(ctx, session(c.libs), st, []any{"open", forged})
		if ref != nil {
			t.Fatalf("%s: %v", c.name, ref)
		}
		if got[0] != "open" || got[1] != c.want {
			t.Errorf("%s: %v, want $2 = %s", c.name, got, c.want)
		}
	}
	// an argument list shorter than the header's $n is filled up to it
	got, ref := e.bindLibraries(ctx, session([]string{libA}), st, nil)
	if ref != nil || len(got) != 2 || got[0] != nil || got[1] != "{"+libA+"}" {
		t.Fatalf("short arguments: %v %v", got, ref)
	}
}

func TestRegisterTakesTheSessionAndInventoryKinds(t *testing.T) {
	e := New(nil)
	defer e.Close()
	for _, st := range []Statement{
		{Name: "x", Mode: "write", Scope: ScopeInventory, ScopeArg: 1},
		{Name: "x", Mode: "write", Scope: ScopeInventory, Also: []Check{{"library", 1}}},
		{Name: "x", Mode: "read", Scope: ScopeLibraries, ScopeArg: 0},
	} {
		if err := e.Register("tv.maktaba.x", []Statement{st}); err == nil {
			t.Errorf("registered %+v", st)
		}
	}
	ok := []Statement{{Name: "a", Mode: "write", Scope: ScopeInventory}, {Name: "b", Mode: "read", Scope: ScopeLibraries, ScopeArg: 3}}
	if err := e.Register("tv.maktaba.x", ok); err != nil {
		t.Fatal(err)
	}
	if ok[0].Checks() != nil || ok[0].LibrariesArg() != 0 || ok[1].LibrariesArg() != 3 {
		t.Fatalf("checks %v, libraries args %d %d", ok[0].Checks(), ok[0].LibrariesArg(), ok[1].LibrariesArg())
	}
	if !session(nil).Session() || job().Session() || SessionInvocation("u") != "session:u" {
		t.Fatal("session scope")
	}
	if !inLibraries(strings.ToUpper(libA), []string{libA}) || inLibraries(libB, []string{libA}) || !inLibraries(libB, nil) ||
		inLibraries(libA, []string{}) {
		t.Fatal("inLibraries")
	}
}
