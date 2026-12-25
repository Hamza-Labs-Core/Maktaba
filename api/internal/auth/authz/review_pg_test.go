package authz

import (
	"context"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
)

// Slot 0245 on Postgres (story 62.03): the store and the rule against library_acl; an
// unknown right refused by the table; a deleted user's rights go (cascade) while their edits
// keep their user id (transcript_edits has no key to users); Down drops the table, Up runs
// twice.
func TestUserRightsOnPostgres(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	ctx := context.Background()
	const u, admin, reader = "00000000-0000-4000-8000-000000000201", "00000000-0000-4000-8000-000000000202", "00000000-0000-4000-8000-000000000203"
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO users (id, username, pw_hash, is_admin) VALUES ($1, 'u', 'x', false), ($2, 'a', 'x', true), ($3, 'r', 'x', false)`, u, admin, reader)
	exec(`INSERT INTO libraries (id, name, roots) VALUES ($1, 'A', '{}'), ($2, 'B', '{}')`, libA, libB)
	exec(`INSERT INTO library_acl (user_id, library_id, role) VALUES ($1, $2, 'write'), ($1, $3, 'read'), ($4, $2, 'read'), ($4, $3, 'admin')`,
		u, libA, libB, reader)

	s := &RightsStore{DB: db}
	if added, err := s.Grant(ctx, u, RightReview, admin); err != nil || !added {
		t.Fatalf("grant: %v %v", added, err)
	}
	if added, err := s.Grant(ctx, u, RightReview, admin); err != nil || added {
		t.Fatalf("grant again: %v %v", added, err)
	}
	if _, err := db.Exec(`INSERT INTO user_rights (user_id, name) VALUES ($1, 'everything')`, u); err == nil {
		t.Fatal("the table took an unknown right")
	}
	var by string
	if err := db.QueryRow(`SELECT CAST(granted_by AS text) FROM user_rights WHERE user_id = $1`, u).Scan(&by); err != nil || by != admin {
		t.Fatalf("granted_by = %q %v", by, err)
	}
	if libs, err := ReviewLibraries(ctx, s, &principal.Principal{UserID: u}); err != nil || strings.Join(libs, ",") != libA {
		t.Fatalf("u's libraries = %v %v", libs, err)
	}
	// the admin role on B without the right: nothing; with it: B
	if libs, _ := ReviewLibraries(ctx, s, &principal.Principal{UserID: reader}); len(libs) != 0 {
		t.Fatalf("no right, libraries %v", libs)
	}
	if _, err := s.Grant(ctx, reader, RightReview, admin); err != nil {
		t.Fatal(err)
	}
	if ok, _ := CanReview(ctx, s, &principal.Principal{UserID: reader}, libB); !ok {
		t.Fatal("the admin role on B with the right")
	}
	if ok, _ := CanReview(ctx, s, &principal.Principal{UserID: reader}, libA); ok {
		t.Fatal("read on A with the right")
	}

	// an edit by u, then u deleted
	var video, track, transcript string
	one := func(dst *string, q string, a ...any) {
		t.Helper()
		if err := db.QueryRow(q, a...).Scan(dst); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	one(&video, `INSERT INTO videos (library_id, path, filename, size_bytes, mtime, content_hash)
		VALUES ($1, '/m/r.mp4', 'r.mp4', 1, now(), md5('r') || md5('r')) RETURNING id::text`, libA)
	one(&track, `INSERT INTO audio_tracks (video_id, track_index) VALUES ($1, 0) RETURNING id::text`, video)
	one(&transcript, `INSERT INTO transcripts (video_id, audio_track_id, language, backend, model)
		VALUES ($1, $2, 'ar', 'b', 'm') RETURNING id::text`, video, track)
	exec(`INSERT INTO transcript_edits (id, transcript_id, segment_seq, char_start, char_len, before, after, user_id)
		VALUES (gen_random_uuid(), $1, 0, 0, 1, 'a', 'b', $2)`, transcript, u)
	exec(`DELETE FROM library_acl WHERE user_id = $1`, u)
	exec(`DELETE FROM users WHERE id = $1`, u)
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM user_rights WHERE user_id = $1`, u).Scan(&n); err != nil || n != 0 {
		t.Fatalf("u's rights after the delete: %d %v", n, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM transcript_edits WHERE user_id = $1`, u).Scan(&n); err != nil || n != 1 {
		t.Fatalf("u's edits after the delete: %d %v", n, err)
	}

	up, down := gooseBlocks(t, "0245_user_rights.sql")
	for _, q := range down {
		exec(q)
	}
	if err := db.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_name = 'user_rights'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("after down: %d %v", n, err)
	}
	for _, q := range append(up, up...) {
		exec(q)
	}
	if got, err := s.Rights(ctx, reader); err != nil || len(got) != 0 {
		t.Fatalf("after down and up: %v %v", got, err)
	}
}
