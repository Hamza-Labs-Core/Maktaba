package plugins

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"

	pl "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/inventory"
)

// Epic 62 story 62.11: removing Review & correct and installing it again deletes nothing.
// With a fix run running, a rule, an evaluation set, a queued review_fix job and ten queued
// word_check jobs, the removal parks the jobs and names the data page; every table the plugin
// owns holds the same rows, byte for byte, after the removal and after the install; the jobs
// still wait; the run keeps its cursor.
func TestReviewIsRemovedAndInstalledAgainKeepingEveryRow(t *testing.T) {
	f := newPub(t)
	db := f.s.Store.DB
	const id = "tv.maktaba.review"
	var lib, vid string
	if err := db.QueryRow(`INSERT INTO libraries (name, roots) VALUES ('Lessons', '{}') RETURNING id::text`).Scan(&lib); err != nil {
		t.Fatal(err)
	}
	video := func(n int) string {
		var v string
		if err := db.QueryRow(`INSERT INTO videos (library_id, content_hash, path, filename, size_bytes, mtime, title, duration_sec)
			VALUES ($1, repeat(md5($2), 2), '/x/' || $2 || '.mp4', $2 || '.mp4', 1, now(), $2, 60) RETURNING id::text`,
			lib, fmt.Sprintf("v%d", n)).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	vid = video(0)
	for _, q := range []string{
		`INSERT INTO review_fix_runs (id, group_id, library_id, language, before_text, after_text, match_mode,
			batch_id, listed, cursor, state, videos_done, videos_total, applied, created_by)
		 VALUES (gen_random_uuid(), gen_random_uuid(), $1, 'ar', 'teh', 'the', 'exact',
			gen_random_uuid(), true, $2, 'running', 1, 3, 4, '00000000-0000-0000-0000-0000000000a1')`,
		`INSERT INTO review_fix_run_videos (run_id, video_id) SELECT id, $2::uuid FROM review_fix_runs WHERE library_id = $1`,
		`INSERT INTO correction_rules (id, scope, scope_id, wrong, wrong_key, right_text, match_mode, action)
		 SELECT gen_random_uuid(), 'library', $1, 'teh', 'teh', 'the', 'exact', 'auto_apply' WHERE $2::text IS NOT NULL`,
		`INSERT INTO eval_sets (id, name, kind, status, video_ids)
		 SELECT gen_random_uuid(), 'eval-test', 'asr', 'active', ARRAY[$2::uuid] WHERE $1::text IS NOT NULL`,
		`INSERT INTO processing_jobs (subject_kind, subject_id, stage, state) SELECT 'library', $1, 'review_fix', 'pending'
		 WHERE $2::text IS NOT NULL`,
	} {
		if _, err := db.Exec(q, lib, vid); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for i := 1; i <= 10; i++ {
		v := video(i)
		if _, err := db.Exec(`INSERT INTO processing_jobs (video_id, subject_kind, subject_id, stage, state) VALUES ($1, 'video', $1, 'word_check', 'pending')`, v); err != nil {
			t.Fatal(err)
		}
	}
	fp := pl.Published(id)
	if fp == nil || len(fp.Trusted.Owns) < 9 {
		t.Fatalf("the review plugin's owned tables: %v", fp)
	}
	// each owned table's row count and a checksum of its rows' text
	sums := func() map[string]string {
		out := map[string]string{}
		for _, tb := range fp.Trusted.Owns {
			var n int
			var sum sql.NullString
			if err := db.QueryRow(`SELECT count(*), md5(string_agg(t::text, '|' ORDER BY t::text)) FROM `+tb+` t`).Scan(&n, &sum); err != nil {
				t.Fatalf("%s: %v", tb, err)
			}
			out[tb] = fmt.Sprintf("%d:%s", n, sum.String)
		}
		return out
	}
	waiting := func() int {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM processing_jobs WHERE stage IN ('word_check', 'review_fix') AND state = 'pending'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	same := func(when string, a, b map[string]string) {
		t.Helper()
		for k, v := range a {
			if b[k] != v {
				t.Fatalf("%s: %s changed: %s -> %s", when, k, v, b[k])
			}
		}
	}
	before := sums()
	if !strings.HasPrefix(before["review_fix_runs"], "1:") || !strings.HasPrefix(before["eval_sets"], "1:") || waiting() != 11 {
		t.Fatalf("the fixture: %v, %d waiting", before, waiting())
	}
	if code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/"+id+"?purge=true"); code != http.StatusConflict || got["code"] != inventory.CodeItemised {
		t.Fatalf("purge: %d %v", code, got)
	}
	code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/"+id)
	if code != http.StatusAccepted || got["want"] != "absent" || got["queued_jobs_parked"] != float64(11) ||
		got["data_page"] != "/settings/plugins/tv.maktaba.review/data" {
		t.Fatalf("remove: %d %v", code, got)
	}
	same("removed", before, sums())
	if n := waiting(); n != 11 {
		t.Fatalf("removed: %d jobs wait, want 11 (parked, not dropped)", n)
	}
	code, got = f.send(f.admin, http.MethodPost, "/api/plugins/"+id+"/install", `{"enable": true}`)
	if code != http.StatusOK || got["want"] != "enabled" {
		t.Fatalf("install again: %d %v", code, got)
	}
	same("installed again", before, sums())
	if n := waiting(); n != 11 {
		t.Fatalf("installed again: %d jobs wait, want 11", n)
	}
	var cursor string
	if err := db.QueryRow(`SELECT cursor::text FROM review_fix_runs WHERE library_id = $1`, lib).Scan(&cursor); err != nil || cursor != vid {
		t.Fatalf("the run's cursor: %q %v", cursor, err)
	}
}
