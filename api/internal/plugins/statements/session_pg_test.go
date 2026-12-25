package statements

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/lib/pq"
)

// The session and inventory scopes on Postgres (story 62.02 §3): a screen's statement runs
// under the plugin's role over the person's libraries only, whatever the screen sent; a row
// it names must be of one of them; an inventory statement is never served.

func sessionWorld(t *testing.T) (*world, [2]string) {
	t.Helper()
	w := newWorld(t)
	var series [2]string
	for i, l := range []string{w.library, w.otherLib} {
		if err := w.db.QueryRow(`INSERT INTO series (library_id, name) VALUES ($1, $2) RETURNING id::text`,
			l, fmt.Sprintf("S%d-%s", i, w.a)).Scan(&series[i]); err != nil {
			t.Fatal(err)
		}
	}
	ra := pq.QuoteIdentifier(Role(w.a))
	if _, err := w.db.Exec(`GRANT SELECT ON series TO ` + ra); err != nil {
		t.Fatal(err)
	}
	reg := append(append([]Statement{}, w.reg...),
		Statement{Name: "s.videos", Mode: "read", Scope: ScopeLibraries, ScopeArg: 1, Reads: []string{"videos"},
			Text: `SELECT CAST(id AS text) AS id FROM videos WHERE library_id = ANY($1) ORDER BY 1`},
		Statement{Name: "s.series", Mode: "read", Scope: ScopeLibraries, ScopeArg: 1, Also: []Check{{"series", 2}}, Reads: []string{"series"},
			Text: `SELECT CAST(id AS text) AS id FROM series WHERE id = $2 AND library_id = ANY($1)`},
		Statement{Name: "s.delete", Mode: "write", Scope: ScopeInventory, Writes: []string{"fp_a"},
			Text: `DELETE FROM fp_a WHERE id IN (SELECT id FROM fp_a WHERE id > $2 ORDER BY id LIMIT $1)`},
	)
	if err := w.e.Register(w.a, reg); err != nil {
		t.Fatal(err)
	}
	return w, series
}

func (w *world) session(libs []string) Scope {
	return Scope{Invocation: SessionInvocation("u-" + w.a), PluginID: w.a, Version: "0.9.0", Libraries: libs}
}

func ids(t *testing.T, out *Response) string {
	t.Helper()
	var l []string
	for _, r := range out.Rows {
		l = append(l, fmt.Sprint(r[0]))
	}
	sort.Strings(l)
	return strings.Join(l, ",")
}

// AC2: a reviewer with write on A only, listing through a session-scoped statement, gets A's
// rows only, even when the screen sends B's library in the libraries argument.
func TestASessionReadsItsOwnLibrariesOnly(t *testing.T) {
	w, _ := sessionWorld(t)
	ctx := context.Background()
	mine := func(libs []string, sent any) string {
		t.Helper()
		out, err := w.e.Stmt(ctx, w.session(libs), Request{Name: "s.videos", Op: "fetch", Args: args(sent)})
		if err != nil {
			t.Fatalf("%v: %v", libs, err)
		}
		return ids(t, out)
	}
	both := []string{w.video, w.other}
	sort.Strings(both)
	if got := mine([]string{w.library}, []string{w.otherLib}); got != w.video {
		t.Fatalf("A's reviewer, sending B: %s", got)
	}
	if got := mine([]string{w.otherLib}, nil); got != w.other {
		t.Fatalf("B's reviewer: %s", got)
	}
	if got := mine([]string{}, []string{w.library, w.otherLib}); got != "" {
		t.Fatalf("a reviewer of no library: %s", got)
	}
	if got := mine(nil, nil); !strings.Contains(got, w.video) || !strings.Contains(got, w.other) {
		t.Fatalf("an admin: %s", got)
	}
}

// A row a session's statement names must be of one of its libraries.
func TestASessionsRowChecksUseItsLibraries(t *testing.T) {
	w, series := sessionWorld(t)
	ctx := context.Background()
	run := func(libs []string, s string) *Error {
		_, err := w.e.Stmt(ctx, w.session(libs), Request{Name: "s.series", Op: "fetch", Args: args(nil, s)})
		return err
	}
	if err := run([]string{w.library}, series[0]); err != nil {
		t.Fatalf("A's series: %v", err)
	}
	if err := run([]string{w.library}, series[1]); err == nil || err.Code != CodeScope {
		t.Fatalf("B's series from A's session: %v", err)
	}
	if err := run(nil, series[1]); err != nil {
		t.Fatalf("an admin: %v", err)
	}
}

// The refusals on Postgres: a session's call to an unscoped statement or to a job's kinds,
// and an inventory statement through any token, before anything runs.
func TestSessionAndInventoryRefusalsOnPostgres(t *testing.T) {
	w, _ := sessionWorld(t)
	ctx := context.Background()
	for _, c := range []struct {
		sc   Scope
		name string
	}{
		{w.session(nil), "a.read"},
		{w.session(nil), "a.video"},
		{w.session(nil), "a.insert"},
		{w.session(nil), "s.delete"},
		{w.scope(w.a), "s.delete"},
		{w.scope(w.a), "s.videos"},
	} {
		if _, err := w.e.Stmt(ctx, c.sc, Request{Name: c.name, Op: "fetch", Args: args(1, 0)}); err == nil || err.Code != CodeScope {
			t.Errorf("%s as %s: %v", c.name, c.sc.Invocation, err)
		}
	}
	var n int
	if err := w.db.QueryRow(`SELECT count(*) FROM fp_a`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("fp_a: %d %v", n, err)
	}
}
