package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/inventory"
)

// previewed is a plugin_data_deletions row of plugin, previewed now, whose confirm token is
// tok.
func previewed(t *testing.T, db *sql.DB, plugin, items, tok string) string {
	t.Helper()
	did := uuid.NewString()
	sum := sha256.Sum256([]byte(tok))
	if _, err := db.Exec(`INSERT INTO plugin_data_deletions (id, plugin_id, items, state, requested_by, previewed_at, token_hash,
		counted) VALUES ($1, $2, $3, 'previewed', $4, now(), $5, '{}')`, did, plugin, items, uuid.NewString(),
		hex.EncodeToString(sum[:])); err != nil {
		t.Fatal(err)
	}
	return did
}

func (f *lcFixture) video(t *testing.T, desc string) string {
	t.Helper()
	var id string
	hash := strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")[:64]
	if err := f.db.QueryRow(`INSERT INTO videos (library_id, content_hash, path, filename, size_bytes, mtime, title, duration_sec, description)
		VALUES ($1, $2, '/x/'||$2, 'a.mp4', 1, now(), 'T', 60, $3) RETURNING id::text`, f.lib, hash, desc).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *lcFixture) write(t *testing.T, target, subject, field string, before, after any) int64 {
	t.Helper()
	js := func(v any) any {
		if v == nil {
			return nil
		}
		if s, ok := v.(string); ok {
			return fmt.Sprintf("%q", s)
		}
		return v
	}
	var id int64
	if err := f.db.QueryRow(`INSERT INTO plugin_writes (plugin_id, version, target, subject_id, field, before, after)
		VALUES ($1, '1.0.0', $2, $3, $4, $5, $6) RETURNING id`, lcPlugin, target, subject, field, js(before), js(after)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Story 62.06 §2 (acceptance): a plugin with 40 writes, 7 of them changed since by a person:
// the dry run says 33 revertible and 7 changed, the detail splits them, the state filter
// lists each, and an undo of all of them reverts the 33 and leaves the 7.
func TestRevertDryRunSplitsRevertibleAndChanged(t *testing.T) {
	f := newLC(t)
	ctx := context.Background()
	f.allowUnreviewed(t)
	if _, err := f.l.Install(ctx, InstallRequest{ConfirmName: "Lifecycle", Package: bytes.NewReader(lcManifest("1.0.0", nil, []string{"metadata.write"}, 1))}, admin); err != nil {
		t.Fatal(err)
	}
	var vids []string
	for i := 0; i < 40; i++ {
		v := f.video(t, fmt.Sprintf("from the plugin %d", i))
		f.write(t, "videos", v, "description", "mine", fmt.Sprintf("from the plugin %d", i))
		vids = append(vids, v)
	}
	for _, v := range vids[:7] {
		if _, err := f.db.Exec(`UPDATE videos SET description = 'a person''s' WHERE id = $1`, v); err != nil {
			t.Fatal(err)
		}
	}
	c, err := f.l.RevertDryRun(ctx, lcPlugin)
	if err != nil || c.Revertible != 33 || c.Changed != 7 || c.Undone != 0 {
		t.Fatalf("dry run %+v %v", c, err)
	}
	d, err := f.l.Show(ctx, lcPlugin)
	if err != nil || d.WritesRevertible != 33 || d.WritesChanged != 7 || d.Writes != 40 {
		t.Fatalf("detail %+v %v", d, err)
	}
	changed, err := f.l.Writes(ctx, lcPlugin, inventory.WriteChanged, 0, 200)
	if err != nil || len(changed) != 7 || changed[0].State != inventory.WriteChanged {
		t.Fatalf("changed %d %v", len(changed), err)
	}
	if _, err := f.l.Writes(ctx, lcPlugin, "all", 0, 10); asProblem(err) == nil {
		t.Fatalf("a bad state: %v", err)
	}
	n, err := f.l.Revert(ctx, lcPlugin, nil, admin)
	if err != nil || n != 33 {
		t.Fatalf("undo reverted %d: %v", n, err)
	}
	if f.count(t, `SELECT count(*) FROM videos WHERE description = 'mine'`) != 33 ||
		f.count(t, `SELECT count(*) FROM videos WHERE description = 'a person''s'`) != 7 {
		t.Fatal("the undo touched a changed write, or missed a revertible one")
	}
	if c, _ := f.l.RevertDryRun(ctx, lcPlugin); c.Revertible != 0 || c.Changed != 7 || c.Undone != 33 {
		t.Fatalf("after the undo %+v", c)
	}
	undone, _ := f.l.Writes(ctx, lcPlugin, inventory.WriteUndone, 0, 200)
	if len(undone) != 33 {
		t.Fatalf("undone %d", len(undone))
	}
}

// The dry run's test is revertOne's, for every target a plugin writes: each write it calls
// revertible is reverted by Revert, and each it calls changed is not.
func TestRevertDryRunAgreesWithRevertForEveryTarget(t *testing.T) {
	f := newLC(t)
	ctx := context.Background()
	type tc struct {
		name   string
		id     int64
		expect string
	}
	var cases []tc
	add := func(name string, id int64, expect string) { cases = append(cases, tc{name, id, expect}) }
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, kept := range []bool{true, false} {
		want := inventory.WriteRevertible
		if !kept {
			want = inventory.WriteChanged
		}
		// a description
		v := f.video(t, "plugin's")
		add("description", f.write(t, "videos", v, "description", "mine", "plugin's"), want)
		if !kept {
			exec(`UPDATE videos SET description = 'person' WHERE id = $1`, v)
		}
		// a poster
		v = f.video(t, "")
		exec(`UPDATE videos SET poster_path = '/a/poster.png' WHERE id = $1`, v)
		add("poster", f.write(t, "videos", v, "poster_path", nil, "/a/poster.png"), want)
		if !kept {
			exec(`UPDATE videos SET poster_path = '/b/mine.png' WHERE id = $1`, v)
		}
		// a metadata field, with no value before it
		v = f.video(t, "")
		exec(`UPDATE videos SET metadata = '{"ext": {"genre": "drama"}}' WHERE id = $1`, v)
		add("metadata", f.write(t, "videos", v, "ext.genre", nil, "drama"), want)
		if !kept {
			exec(`UPDATE videos SET metadata = '{"ext": {"genre": "comedy"}}' WHERE id = $1`, v)
		}
		// a tag
		v = f.video(t, "")
		tag := "tag-" + uuid.NewString()[:8]
		var tagID string
		if err := f.db.QueryRow(`INSERT INTO tags (name, name_norm) VALUES ($1, $1) RETURNING id::text`, tag).Scan(&tagID); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO video_tags (video_id, tag_id) VALUES ($1, $2)`, v, tagID)
		add("tag", f.write(t, "video_tags", v, tag, nil, nil), want)
		if !kept {
			exec(`DELETE FROM video_tags WHERE video_id = $1`, v)
		}
		// chapters
		v = f.video(t, "")
		exec(`INSERT INTO chapters (video_id, seq, start_sec, title, source) VALUES ($1, 0, 0, 'One', 'plugin'),
			($1, 1, 12.5, 'Two', 'plugin')`, v)
		add("chapters", f.write(t, "chapters", v, "", "[]",
			`[{"start_ms": 0, "title": "One"}, {"start_ms": 12500, "title": "Two"}]`), want)
		if !kept {
			exec(`UPDATE chapters SET title = 'Renamed' WHERE video_id = $1 AND seq = 1`, v)
		}
		// a subtitle file
		v = f.video(t, "")
		p := filepath.Join(t.TempDir(), "s.srt")
		_ = os.WriteFile(p, []byte("1"), 0o644)
		exec(`INSERT INTO subtitle_files (video_id, language, format, source, path) VALUES ($1, 'ar', 'srt', 'generated', $2)`, v, p)
		add("subtitle", f.write(t, "subtitle_files", v, "ar", nil, p), want)
		if !kept {
			exec(`UPDATE subtitle_files SET deleted_at = now() WHERE video_id = $1`, v)
		}
	}
	// chapters' after is JSON, not a string: written as is
	exec(`UPDATE plugin_writes SET after = (after #>> '{}')::jsonb WHERE target = 'chapters' AND jsonb_typeof(after) = 'string'`)
	exec(`UPDATE plugin_writes SET before = '[]' WHERE target = 'chapters'`)
	listed, err := f.l.Writes(ctx, lcPlugin, "", 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	state := map[int64]string{}
	for _, w := range listed {
		state[w.ID] = w.State
	}
	for _, c := range cases {
		if state[c.id] != c.expect {
			t.Errorf("%s (%s): the dry run says %s", c.name, c.expect, state[c.id])
		}
		n, err := f.l.Revert(ctx, lcPlugin, []int64{c.id}, admin)
		if err != nil {
			t.Fatal(err)
		}
		if (n == 1) != (c.expect == inventory.WriteRevertible) {
			t.Errorf("%s (%s): Revert reverted %d", c.name, c.expect, n)
		}
	}
}
