package authz

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

// fakeReview is a ReviewSource: who holds the review right, and each user's libraries where
// their role is write or admin.
type fakeReview struct {
	rights   map[string]bool
	writable map[string][]string
	err      error
}

func (f fakeReview) HasRight(_ context.Context, userID, name string) (bool, error) {
	return name == RightReview && f.rights[userID], f.err
}

func (f fakeReview) WritableLibraries(_ context.Context, userID string) ([]string, error) {
	return f.writable[userID], nil
}

const (
	libA = "00000000-0000-4000-8000-00000000000a"
	libB = "00000000-0000-4000-8000-00000000000b"
)

// The review rule (story 62.03) for each kind of person: an admin reviews every library; the
// review right with write or admin on a library reviews that library; read alone, or no
// right, reviews nothing; a cloud-linked or restricted sign-in that is not an admin, and a
// cast grant, review nothing whatever the account holds.
func TestCanReviewAndReviewLibraries(t *testing.T) {
	src := fakeReview{
		rights: map[string]bool{"writer": true, "libadmin": true, "reader": true},
		writable: map[string][]string{
			"writer": {libA}, "libadmin": {libA, libB}, "reader": nil, "noright": {libA},
		},
	}
	cases := []struct {
		name  string
		p     *principal.Principal
		libs  []string // nil: every library
		canA  bool
		canB  bool
		home  bool // the whole home (no library)
		may   bool
		admin bool
	}{
		{name: "admin", p: &principal.Principal{UserID: "admin", IsAdmin: true}, libs: nil, canA: true, canB: true, home: true, may: true, admin: true},
		{name: "review right, write on A", p: &principal.Principal{UserID: "writer"}, libs: []string{libA}, canA: true, may: true},
		{name: "review right, admin role on A and B", p: &principal.Principal{UserID: "libadmin"}, libs: []string{libA, libB}, canA: true, canB: true, may: true},
		{name: "review right, read only", p: &principal.Principal{UserID: "reader"}, libs: []string{}, may: true},
		{name: "write on A, no right", p: &principal.Principal{UserID: "noright"}, libs: []string{}},
		{name: "cloud-linked sign-in", p: &principal.Principal{UserID: "writer", CloudScope: principal.CloudScopePlay}, libs: []string{}},
		{name: "cloud-linked admin (manage)", p: &principal.Principal{UserID: "admin", IsAdmin: true, CloudScope: principal.CloudScopeManage}, libs: nil, canA: true, canB: true, home: true, may: true, admin: true},
		{name: "restricted TV", p: &principal.Principal{UserID: "writer", Restricted: true}, libs: []string{}},
		{name: "cast grant", p: &principal.Principal{UserID: "writer", Cast: &principal.CastScope{}}, libs: []string{}},
		{name: "no user id", p: &principal.Principal{}, libs: []string{}},
		{name: "no one", p: nil, libs: []string{}},
	}
	ctx := context.Background()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			libs, err := ReviewLibraries(ctx, src, c.p)
			if err != nil {
				t.Fatal(err)
			}
			if c.admin != (libs == nil) || strings.Join(libs, ",") != strings.Join(c.libs, ",") {
				t.Fatalf("libraries = %#v, want %#v", libs, c.libs)
			}
			for lib, want := range map[string]bool{libA: c.canA, libB: c.canB, "": c.home, strings.ToUpper(libA): c.canA} {
				if got, err := CanReview(ctx, src, c.p, lib); err != nil || got != want {
					t.Fatalf("CanReview(%q) = %v %v, want %v", lib, got, err, want)
				}
			}
			if got, err := MayReview(ctx, src, c.p); err != nil || got != c.may {
				t.Fatalf("MayReview = %v %v, want %v", got, err, c.may)
			}
		})
	}
}

// A nil source: admins only. A failing source: refused with the error, never allowed.
func TestReviewWithoutASource(t *testing.T) {
	ctx := context.Background()
	if ok, _ := CanReview(ctx, nil, &principal.Principal{UserID: "a", IsAdmin: true}, libA); !ok {
		t.Fatal("an admin without a source")
	}
	if ok, _ := MayReview(ctx, nil, &principal.Principal{UserID: "writer"}); ok {
		t.Fatal("a user without a source")
	}
	if libs, err := ReviewLibraries(ctx, nil, &principal.Principal{UserID: "writer"}); err != nil || libs == nil || len(libs) != 0 {
		t.Fatalf("no source: %#v %v", libs, err)
	}
	boom := errors.New("boom")
	if ok, err := CanReview(ctx, fakeReview{err: boom}, &principal.Principal{UserID: "writer"}, libA); ok || !errors.Is(err, boom) {
		t.Fatalf("failing source: %v %v", ok, err)
	}
}

// sqliteRights is a SQLite database with users, libraries, library_acl and user_rights, made
// by their migrations' SQLite twins.
func sqliteRights(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "rights.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"0029_users.sqlite.sql", "0036_audit_log.sqlite.sql", "0245_user_rights.sqlite.sql"} {
		up, _ := gooseBlocks(t, f)
		for _, s := range up {
			if _, err := db.Exec(s); err != nil {
				t.Fatalf("%s: %v\n%s", f, err, s)
			}
		}
	}
	// slot 0054's columns (its SQLite twin's ADD COLUMN IF NOT EXISTS is not SQLite's)
	for _, c := range []string{"actor_source", "target_kind"} {
		if _, err := db.Exec(`ALTER TABLE audit_log ADD COLUMN ` + c + ` TEXT`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`CREATE TABLE library_acl (user_id TEXT NOT NULL, library_id TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'read', PRIMARY KEY (user_id, library_id))`); err != nil {
		t.Fatal(err)
	}
	return db
}

// gooseBlocks splits a migration file into its Up and Down statements.
func gooseBlocks(t *testing.T, name string) (up, down []string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "shared", "db", "migrations", name))
	if err != nil {
		t.Fatal(err)
	}
	upPart, downPart, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatalf("%s has no Down section", name)
	}
	split := func(section string) []string {
		var out []string
		for _, chunk := range strings.Split(section, "-- +goose StatementBegin") {
			body, _, ok := strings.Cut(chunk, "-- +goose StatementEnd")
			if ok && strings.TrimSpace(body) != "" {
				out = append(out, strings.TrimSpace(body))
			}
		}
		return out
	}
	return split(upPart), split(downPart)
}

// Slot 0245 on SQLite: the store grants, lists and revokes; an unknown right is refused by
// the store and by the table; a deleted user's rights go with them; Down drops the table and
// Up runs twice.
func TestUserRightsOnSQLite(t *testing.T) {
	db := sqliteRights(t)
	ctx := context.Background()
	const u, admin = "00000000-0000-4000-8000-000000000101", "00000000-0000-4000-8000-000000000102"
	if _, err := db.Exec(`INSERT INTO users (id, username, pw_hash, is_admin) VALUES ($1, 'u', 'x', 0), ($2, 'a', 'x', 1)`, u, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO library_acl (user_id, library_id, role) VALUES ($1, $2, 'write'), ($1, $3, 'read')`, u, libA, libB); err != nil {
		t.Fatal(err)
	}
	s := &RightsStore{DB: db}
	if got, err := s.Rights(ctx, u); err != nil || len(got) != 0 || got == nil {
		t.Fatalf("no rights: %#v %v", got, err)
	}
	if added, err := s.Grant(ctx, u, RightReview, admin); err != nil || !added {
		t.Fatalf("grant: %v %v", added, err)
	}
	if added, err := s.Grant(ctx, u, RightReview, admin); err != nil || added {
		t.Fatalf("grant again: %v %v", added, err)
	}
	if _, err := s.Grant(ctx, u, "delete_everything", admin); !errors.Is(err, ErrUnknownRight) {
		t.Fatalf("unknown right: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO user_rights (user_id, name) VALUES ($1, 'delete_everything')`, u); err == nil {
		t.Fatal("the table took an unknown right")
	}
	if got, _ := s.Rights(ctx, u); strings.Join(got, ",") != "review" {
		t.Fatalf("rights = %v", got)
	}
	p := &principal.Principal{UserID: u}
	if libs, err := ReviewLibraries(ctx, s, p); err != nil || strings.Join(libs, ",") != libA {
		t.Fatalf("libraries = %v %v", libs, err)
	}
	if ok, _ := CanReview(ctx, s, p, libB); ok {
		t.Fatal("read only on B, reviewed B")
	}
	if removed, err := s.Revoke(ctx, u, RightReview, admin); err != nil || !removed {
		t.Fatalf("revoke: %v %v", removed, err)
	}
	if removed, err := s.Revoke(ctx, u, RightReview, admin); err != nil || removed {
		t.Fatalf("revoke again: %v %v", removed, err)
	}
	// one audit row per change, none for a call that changed nothing
	rows, err := db.Query(`SELECT category, action, actor_user_id, target_id, target_kind, payload FROM audit_log ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var audits []string
	for rows.Next() {
		var c, a, actor, target, kind, payload string
		if err := rows.Scan(&c, &a, &actor, &target, &kind, &payload); err != nil {
			t.Fatal(err)
		}
		audits = append(audits, strings.Join([]string{c, a, actor, target, kind, payload}, " "))
	}
	_ = rows.Close()
	want := []string{
		"admin user.right.grant " + admin + " " + u + ` user {"right":"review"}`,
		"admin user.right.revoke " + admin + " " + u + ` user {"right":"review"}`,
	}
	if strings.Join(audits, "\n") != strings.Join(want, "\n") {
		t.Fatalf("audit rows:\n%s\nwant\n%s", strings.Join(audits, "\n"), strings.Join(want, "\n"))
	}
	if ok, _ := CanReview(ctx, s, p, libA); ok {
		t.Fatal("revoked, still reviews A")
	}
	if _, err := s.Grant(ctx, u, RightReview, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM audit_log`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM users WHERE id = $1`, u); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM user_rights`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows after the user went: %d %v", n, err)
	}
	up, down := gooseBlocks(t, "0245_user_rights.sqlite.sql")
	for _, s := range append(down, append(up, up...)...) {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("down, up, up: %v\n%s", err, s)
		}
	}
}
