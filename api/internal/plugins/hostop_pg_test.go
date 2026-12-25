package plugins

import (
	"context"
	"database/sql"
	"net/http"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
)

// Story 62.09: trusted/hostop runs a host op the manifest lists and the registry marks
// Runner, for the job of the token (never one the input names), in a transaction; anything
// else is refused.
func TestTheHostOpRouteRunsOnlyARunnersListedOps(t *testing.T) {
	f := newFixture(t)
	// a third-party token never reaches it
	if code, c, _ := f.call(t, f.mint(t).Token, "trusted/hostop", map[string]any{"op": "review.fix_page"}); code != 403 || c != CodeCapability {
		t.Fatalf("a third-party token: %d %s", code, c)
	}

	type in struct {
		RunID string `json:"run_id"`
	}
	var got *hostops.Caller
	var gotIn *in
	f.s.HostOps = hostops.Registry{
		"review.fix_page": {Input: func() any { return new(in) }, Writes: true, Runner: true, Postgres: true,
			Run: func(ctx context.Context, c *hostops.Caller, x any) (any, any, error) {
				got, gotIn = c, x.(*in)
				if _, err := c.Tx.ExecContext(ctx, `UPDATE libraries SET name = 'paged' WHERE id = $1`, c.Job.SubjectID); err != nil {
					return nil, nil, err
				}
				if gotIn.RunID == "refuse" {
					return nil, nil, &hostops.Refusal{Status: 403, Code: "plugin_action_library", Detail: "not the job's"}
				}
				return map[string]any{"done": true}, nil, nil
			}},
		"review.fix_start": {Writes: true, Run: func(context.Context, *hostops.Caller, any) (any, any, error) {
			t.Fatal("a person's op ran for a runner")
			return nil, nil, nil
		}},
	}
	var job int64
	if err := f.db.QueryRow(`INSERT INTO processing_jobs (stage, state, subject_kind, subject_id, library_id)
		VALUES ('review_fix','running','library',$1,$1) RETURNING id`, f.libA).Scan(&job); err != nil {
		t.Fatal(err)
	}
	m, err := f.s.Tokens.Mint(context.Background(), job)
	if err != nil || m.PluginID != "tv.maktaba.review" {
		t.Fatalf("minted %+v %v", m, err)
	}
	name := func() string {
		var n string
		if err := f.db.QueryRow(`SELECT name FROM libraries WHERE id = $1`, f.libA).Scan(&n); err != nil && err != sql.ErrNoRows {
			t.Fatal(err)
		}
		return n
	}

	code, c, body := f.call(t, m.Token, "trusted/hostop", map[string]any{"op": "review.fix_page", "input": map[string]any{"run_id": "r1"}})
	if code != 200 || got == nil || got.Job == nil || got.Job.ID != job || got.Job.SubjectKind != "library" ||
		got.Job.SubjectID != f.libA || got.Job.Stage != "review_fix" || gotIn.RunID != "r1" || got.IsAdmin || got.Libraries != nil {
		t.Fatalf("the runner's op: %d %s %s %+v", code, c, body, got)
	}
	if name() != "paged" {
		t.Fatal("the op's transaction was not committed")
	}

	// a refusal answers its status and code, and rolls the op's writes back
	f.exec(t, `UPDATE libraries SET name = 'kept' WHERE id = $1`, f.libA)
	if code, c, _ := f.call(t, m.Token, "trusted/hostop", map[string]any{"op": "review.fix_page", "input": map[string]any{"run_id": "refuse"}}); code != 403 || c != "plugin_action_library" {
		t.Fatalf("a refusal: %d %s", code, c)
	}
	if name() != "kept" {
		t.Fatal("a refused op's writes stayed")
	}

	for label, tc := range map[string]struct {
		body map[string]any
		code int
		want string
	}{
		"not a runner's op":   {map[string]any{"op": "review.fix_start"}, 403, CodeCapability},
		"not in the manifest": {map[string]any{"op": "review.nope"}, 403, CodeCapability},
		"an unknown field":    {map[string]any{"op": "review.fix_page", "input": map[string]any{"library": f.libB}}, 400, CodeInvalid},
	} {
		if code, c, _ := f.call(t, m.Token, "trusted/hostop", tc.body); code != tc.code || c != tc.want {
			t.Errorf("%s: %d %s", label, code, c)
		}
	}

	// a SQLite home: Fix everywhere needs Postgres
	f.s.SQLite = func() bool { return true }
	if code, c, _ := f.call(t, m.Token, "trusted/hostop", map[string]any{"op": "review.fix_page", "input": map[string]any{"run_id": "r1"}}); code != http.StatusConflict || c != CodeNeedsPostgres {
		t.Fatalf("on SQLite: %d %s", code, c)
	}
}
