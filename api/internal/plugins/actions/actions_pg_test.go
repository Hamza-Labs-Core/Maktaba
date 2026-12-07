package actions

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
)

// The door end to end on Postgres (story 62.02): the real executor under the plugin's role,
// the reviewer's right from user_rights and libraries from library_acl (story 62.03), the
// audit rows.

// arabic are the fixture's words a person types: no audit row may hold any of them.
var arabic = []string{"العسل", "الكتاب", "قال"}

type pgWorld struct {
	*world
	db           *sql.DB
	flagA, flagB string
}

// newPGWorld is a fresh database with the fixture's libraries, videos and users (their ids are
// the fixture's, so who answers them), the reviewer with write on A and read on B, the viewer
// with read on A, and the plugin under a role of its own.
func newPGWorld(t *testing.T) *pgWorld {
	t.Helper()
	db, _ := clustertest.ScratchDB(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)
	fp := fixture(t)
	fp.ID = "tv.maktaba.rv" + suffix
	w := &pgWorld{db: db}
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`CREATE TABLE fp_flags (id uuid PRIMARY KEY, library_id uuid NOT NULL, video_id uuid, word text, status text NOT NULL DEFAULT 'open')`)
	role := pq.QuoteIdentifier(statements.Role(fp.ID))
	exec(`CREATE ROLE ` + role + ` NOLOGIN`)
	t.Cleanup(func() {
		_, _ = db.Exec(`DROP OWNED BY ` + role)
		_, _ = db.Exec(`DROP ROLE IF EXISTS ` + role)
	})
	exec(`GRANT USAGE ON SCHEMA public TO ` + role)
	exec(`GRANT SELECT, UPDATE ON fp_flags TO ` + role)
	exec(`INSERT INTO libraries (id, name, roots) VALUES ($1, 'A', '{}'), ($2, 'B', '{}')`, libA, libB)
	for i, v := range [][2]string{{videoA, libA}, {videoB, libB}} {
		path := fmt.Sprintf("/m/%d.mp4", i)
		exec(`INSERT INTO videos (id, library_id, path, filename, size_bytes, mtime, content_hash)
			VALUES ($1, $2, $3, $3, 1, now(), md5($3) || md5($3))`, v[0], v[1], path)
	}
	w.flagA, w.flagB = uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO fp_flags (id, library_id, video_id, word) VALUES ($1, $2, $3, 'a'), ($4, $5, $6, 'b')`,
		w.flagA, libA, videoA, w.flagB, libB, videoB)
	exec(`INSERT INTO users (id, username, pw_hash, is_admin) VALUES ($1, 'a', 'x', true), ($2, 'r', 'x', false), ($3, 'v', 'x', false)`,
		adminID, reviewer, viewerID)
	exec(`INSERT INTO library_acl (user_id, library_id, role) VALUES ($1, $2, 'write'), ($1, $3, 'read'), ($4, $2, 'read')`,
		reviewer, libA, libB, viewerID)
	// story 62.03: the reviewer holds the review right (user_rights, slot 0245)
	exec(`INSERT INTO user_rights (user_id, name, granted_by) VALUES ($1, 'review', $2)`, reviewer, adminID)

	fp.Statements = []statements.Statement{
		{Name: "review.flags.list", Mode: "read", Scope: statements.ScopeLibraries, ScopeArg: 2, Reads: []string{"fp_flags"},
			Text: `SELECT CAST(id AS text) AS id, word FROM fp_flags WHERE status = $1 AND library_id = ANY($2) ORDER BY id`},
		{Name: "review.flags.resolve", Mode: "write", Scope: statements.ScopeLibraries, ScopeArg: 1, Writes: []string{"fp_flags"},
			Text: `UPDATE fp_flags SET word = $3, status = 'resolved' WHERE id = $2 AND library_id = ANY($1)`},
	}
	fp.Trusted.Actions = append(fp.Trusted.Actions, firstparty.Action{Name: "video.mark", Kind: "host", Op: "test.mark",
		Role: RoleReviewer, Input: "actions/video.json", DB: "any"})
	w.world = newWorld(t, fp)
	exe := statements.New(db)
	t.Cleanup(exe.Close)
	w.door.DB = db
	w.door.Stmts = exe
	w.door.HasRight = nil // user_rights
	w.door.Writable = nil // library_acl
	w.door.Ops["test.mark"] = hostops.Op{Writes: true, Input: func() any { return &videoIn{} },
		Libraries: func(ctx context.Context, db *sql.DB, in any) ([]uuid.UUID, error) {
			var lib string
			err := db.QueryRowContext(ctx, `SELECT CAST(library_id AS text) FROM videos WHERE id = $1`, in.(*videoIn).Video).Scan(&lib)
			if err != nil {
				return nil, err
			}
			return []uuid.UUID{uuid.MustParse(lib)}, nil
		},
		Run: func(ctx context.Context, c *hostops.Caller, in any) (any, any, error) {
			v := in.(*videoIn)
			res, err := c.Tx.ExecContext(ctx, `UPDATE fp_flags SET word = $2, status = 'marked' WHERE video_id = $1`, v.Video, v.Text)
			if err != nil {
				return nil, nil, err
			}
			n, _ := res.RowsAffected()
			c.Note([]string{v.Video}, map[string]int{"flags": int(n)})
			return map[string]any{"marked": n}, nil, nil
		}}
	return w
}

func (w *pgWorld) audits(t *testing.T) []map[string]any {
	t.Helper()
	rows, err := w.db.Query(`SELECT category, action, target_kind, target_id, CAST(actor_user_id AS text), host(actor_ip),
		actor_source, payload::text FROM audit_log WHERE target_id = $1 ORDER BY id`, w.plugin)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []map[string]any
	for rows.Next() {
		var cat, action, kind, target, actor, ip, source, payload sql.NullString
		if err := rows.Scan(&cat, &action, &kind, &target, &actor, &ip, &source, &payload); err != nil {
			t.Fatal(err)
		}
		for _, word := range arabic {
			if strings.Contains(payload.String, word) {
				t.Fatalf("an audit payload holds the person's text %q: %s", word, payload.String)
			}
		}
		var p map[string]any
		_ = json.Unmarshal([]byte(payload.String), &p)
		out = append(out, map[string]any{"category": cat.String, "action": action.String, "kind": kind.String,
			"target": target.String, "actor": actor.String, "ip": ip.String, "source": source.String, "payload": p})
	}
	return out
}

func TestPGReviewerSeesOnlyTheirLibraryAndIsRefusedB(t *testing.T) {
	w := newPGWorld(t)
	got, out := w.act(t, "reviewer", "flags.list", map[string]any{"status": "open", "library": libB})
	if got != http.StatusOK {
		t.Fatalf("%d %v", got, out)
	}
	rows := out["result"].(map[string]any)["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["id"] != w.flagA {
		t.Fatalf("A's reviewer sees %v", rows)
	}
	if _, out := w.act(t, "admin", "flags.list", map[string]any{"status": "open"}); len(out["result"].(map[string]any)["rows"].([]any)) != 2 {
		t.Fatalf("an admin sees %v", out)
	}
	if got, out := w.act(t, "reviewer", "video.mark", map[string]any{"video": videoB, "text": arabic[0]}); got != http.StatusForbidden || code(out) != CodeLibrary {
		t.Fatalf("B's video: %d %v", got, out)
	}
	if got, out := w.act(t, "viewer", "flags.list", map[string]any{"status": "open"}); got != http.StatusForbidden || code(out) != CodeForbidden {
		t.Fatalf("a viewer: %d %v", got, out)
	}
	if a := w.audits(t); len(a) != 0 {
		t.Fatalf("audit rows for refused or read actions: %v", a)
	}
	var word string
	if err := w.db.QueryRow(`SELECT word FROM fp_flags WHERE id = $1`, w.flagB).Scan(&word); err != nil || word != "b" {
		t.Fatalf("B's flag changed: %q %v", word, err)
	}
}

func TestPGEveryWriteIsAuditedWithIdsAndCountsOnly(t *testing.T) {
	w := newPGWorld(t)
	got, out := w.act(t, "reviewer", "flags.resolve", map[string]any{"flag": w.flagA, "text": arabic[1]})
	if got != http.StatusOK || out["result"].(map[string]any)["count"] != float64(1) ||
		out["undo_args"].(map[string]any)["flag"] != w.flagA {
		t.Fatalf("resolve: %d %v", got, out)
	}
	// B's flag through A's session matches no row: the libraries are the session's
	if _, out := w.act(t, "reviewer", "flags.resolve", map[string]any{"flag": w.flagB, "text": arabic[1]}); out["result"].(map[string]any)["count"] != float64(0) {
		t.Fatalf("B's flag: %v", out)
	}
	if got, out := w.act(t, "reviewer", "video.mark", map[string]any{"video": videoA, "text": arabic[2]}); got != http.StatusOK ||
		out["result"].(map[string]any)["marked"] != float64(1) {
		t.Fatalf("mark: %d %v", got, out)
	}
	a := w.audits(t)
	if len(a) != 3 {
		t.Fatalf("%d audit rows: %v", len(a), a)
	}
	for i, row := range a {
		if row["category"] != "data" || row["action"] != AuditAction || row["kind"] != "plugin" || row["target"] != w.plugin ||
			row["actor"] != reviewer || row["ip"] != "192.0.2.7" || row["source"] != "screen" {
			t.Fatalf("row %d: %v", i, row)
		}
	}
	p0, p2 := a[0]["payload"].(map[string]any), a[2]["payload"].(map[string]any)
	if p0["action"] != "flags.resolve" || fmt.Sprint(p0["ids"]) != "["+w.flagA+"]" || p0["counts"].(map[string]any)["rows"] != float64(1) {
		t.Fatalf("resolve's payload: %v", p0)
	}
	if p2["action"] != "video.mark" || fmt.Sprint(p2["ids"]) != "["+videoA+"]" || p2["counts"].(map[string]any)["flags"] != float64(1) {
		t.Fatalf("mark's payload: %v", p2)
	}
	// the plugin off: nothing is written, nothing audited
	w.door.Caps = capsWith(false)
	if got, out := w.act(t, "reviewer", "video.mark", map[string]any{"video": videoA, "text": "x"}); got != http.StatusConflict || code(out) != CodeOff {
		t.Fatalf("off: %d %v", got, out)
	}
	if got, _ := w.act(t, "admin", "flags.resolve", map[string]any{"flag": w.flagA, "text": "x"}); got != http.StatusConflict {
		t.Fatalf("off, admin: %d", got)
	}
	if len(w.audits(t)) != 3 {
		t.Fatal("an off plugin's action was audited")
	}
	var word string
	if err := w.db.QueryRow(`SELECT word FROM fp_flags WHERE id = $1`, w.flagA).Scan(&word); err != nil || word != arabic[2] {
		t.Fatalf("A's flag: %q %v", word, err)
	}
}

// An op that fails writes nothing: its changes and its audit row roll back together.
func TestPGAFailedOpLeavesNoRowAndNoAudit(t *testing.T) {
	w := newPGWorld(t)
	op := w.door.Ops["test.mark"]
	run := op.Run
	op.Run = func(ctx context.Context, c *hostops.Caller, in any) (any, any, error) {
		if _, _, err := run(ctx, c, in); err != nil {
			return nil, nil, err
		}
		return nil, nil, &hostops.Refusal{Status: http.StatusConflict, Code: CodeInvalid, Detail: "changed meanwhile"}
	}
	w.door.Ops["test.mark"] = op
	if got, _ := w.act(t, "reviewer", "video.mark", map[string]any{"video": videoA, "text": arabic[0]}); got != http.StatusConflict {
		t.Fatalf("%d", got)
	}
	var word string
	if err := w.db.QueryRow(`SELECT word FROM fp_flags WHERE id = $1`, w.flagA).Scan(&word); err != nil || word != "a" {
		t.Fatalf("A's flag: %q %v", word, err)
	}
	if len(w.audits(t)) != 0 {
		t.Fatal("a failed op was audited")
	}
}

// Story 62.03: a user with the review right and write on A is offered the review screens and
// their actions work on A's items; read alone on B keeps B out of their scope; the right
// revoked, the next action answers 403 and the screens go.
func TestPGTheReviewRightFromTheDatabase(t *testing.T) {
	w := newPGWorld(t)
	screens := func(as string) string {
		t.Helper()
		got, out, _ := w.do(t, as, http.MethodGet, "/api/plugin-screens", nil, "")
		if got != http.StatusOK {
			t.Fatalf("screens as %s: %d %v", as, got, out)
		}
		var ids []string
		for _, s := range out["screens"].([]any) {
			ids = append(ids, s.(map[string]any)["id"].(string))
		}
		return strings.Join(ids, ",")
	}
	if got := screens("reviewer"); got != "queue,similar" {
		t.Fatalf("the reviewer is offered %q", got)
	}
	if got, out := w.act(t, "reviewer", "video.mark", map[string]any{"video": videoA, "text": arabic[0]}); got != http.StatusOK {
		t.Fatalf("A's video: %d %v", got, out)
	}
	if got, out := w.act(t, "reviewer", "video.mark", map[string]any{"video": videoB, "text": arabic[0]}); got != http.StatusForbidden || code(out) != CodeLibrary {
		t.Fatalf("B's video (read only): %d %v", got, out)
	}
	if got := screens("viewer"); got != "" {
		t.Fatalf("a viewer without the right is offered %q", got)
	}

	if _, err := w.db.Exec(`DELETE FROM user_rights WHERE user_id = $1`, reviewer); err != nil {
		t.Fatal(err)
	}
	if got, out := w.act(t, "reviewer", "video.mark", map[string]any{"video": videoA, "text": arabic[1]}); got != http.StatusForbidden || code(out) != CodeForbidden {
		t.Fatalf("after the revoke: %d %v", got, out)
	}
	if got := screens("reviewer"); got != "" {
		t.Fatalf("after the revoke the reviewer is offered %q", got)
	}
}
