package review

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/searchindex"
	tt "github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript/transcripttest"
)

func TestSimilarSearchBulkApplyUndoAndRules(t *testing.T) {
	f := newPG(t,
		tt.Sentence{Start: 1.0, Text: "روى الامام البُخاري هذا الحديث", WithWords: true},
		tt.Sentence{Start: 6.0, Text: "وفي صحيح «البخارى»، ثم قال البخارى، باب العلم", WithWords: true},
	)
	admin := f.w.AdminID

	// 1. Search folded matches across active transcript segments (3 spans total: 1 in seq 0, 2 in seq 1).
	var found struct {
		Items      []SimilarMatch `json:"items"`
		Total      int            `json:"total"`
		NextCursor *string        `json:"next_cursor"`
	}
	f.json(f.do(http.MethodPost, "/api/review/similar/search",
		`{"query":"البخاري","language":"ar","match_modes":["exact","folded","fuzzy"]}`, admin),
		http.StatusOK, &found)
	if found.Total != 3 {
		t.Fatalf("found %d matches, want 3: %+v", found.Total, found.Items)
	}
	if found.Items[0].ClipURL == "" || found.Items[0].Direction != "rtl" {
		t.Fatalf("match missing clip_url or rtl: %+v", found.Items[0])
	}
	// Punctuation around seq 1's two matches («البخارى»، and البخارى،) must be excluded from MatchedText.
	if found.Items[1].MatchedText != "البخارى" || found.Items[2].MatchedText != "البخارى" {
		t.Fatalf("punctuation not trimmed from matches: %+v", found.Items[1:])
	}

	// 2. Apply all 3 matches (including TWO matches in seq 1, sent in ascending char_start order)
	// AND create an exact auto_apply rule.
	applyBody := fmt.Sprintf(`{"replacement":"البخاري","items":[
		{"transcript_id":%q,"segment_seq":%d,"char_start":%d,"char_len":%d,"before":%q},
		{"transcript_id":%q,"segment_seq":%d,"char_start":%d,"char_len":%d,"before":%q},
		{"transcript_id":%q,"segment_seq":%d,"char_start":%d,"char_len":%d,"before":%q}
	],"create_rule":{"scope":"global","language":"ar","wrong":"البخارى","right_text":"البخاري","match_mode":"exact","action":"auto_apply"}}`,
		found.Items[0].TranscriptID, found.Items[0].SegmentSeq, found.Items[0].CharStart, found.Items[0].CharLen, found.Items[0].MatchedText,
		found.Items[1].TranscriptID, found.Items[1].SegmentSeq, found.Items[1].CharStart, found.Items[1].CharLen, found.Items[1].MatchedText,
		found.Items[2].TranscriptID, found.Items[2].SegmentSeq, found.Items[2].CharStart, found.Items[2].CharLen, found.Items[2].MatchedText)
	var applied struct {
		BatchID string  `json:"batch_id"`
		Applied int     `json:"applied"`
		Skipped int     `json:"skipped_stale"`
		RuleID  *string `json:"rule_id"`
	}
	f.json(f.do(http.MethodPost, "/api/review/similar/apply", applyBody, admin), http.StatusOK, &applied)
	if applied.Applied != 3 || applied.Skipped != 0 || applied.BatchID == "" || applied.RuleID == nil {
		t.Fatalf("apply result = %+v", applied)
	}
	var afterSeq1 string
	if err := f.db.QueryRow(`SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 1`, f.w.TranscriptID).Scan(&afterSeq1); err != nil {
		t.Fatal(err)
	}
	if afterSeq1 != "وفي صحيح «البخاري»، ثم قال البخاري، باب العلم" {
		t.Fatalf("seq 1 after two-match apply = %q", afterSeq1)
	}

	// 3. Undo the entire 3-edit batch in one call (two edits in seq 1 must undo in reverse batch_seq).
	var undone struct {
		Undone  int `json:"undone"`
		Skipped []struct {
			EditID string `json:"edit_id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	}
	f.json(f.do(http.MethodPost, "/api/review/batches/"+applied.BatchID+"/undo", "", admin), http.StatusOK, &undone)
	if undone.Undone != 3 || len(undone.Skipped) != 0 {
		t.Fatalf("batch undo = %+v", undone)
	}
	var restored string
	if err := f.db.QueryRow(`SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 1`, f.w.TranscriptID).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	if restored != "وفي صحيح «البخارى»، ثم قال البخارى، باب العلم" {
		t.Fatalf("after batch undo seq 1 = %q", restored)
	}

	// Re-upserting the same rule via ApplySimilar returns the EXISTING rule_id (RETURNING id).
	var applied2 struct {
		RuleID *string `json:"rule_id"`
	}
	f.json(f.do(http.MethodPost, "/api/review/similar/apply", fmt.Sprintf(`{"replacement":"البخاري","items":[
		{"transcript_id":%q,"segment_seq":0,"char_start":0,"char_len":3,"before":"روى"}
	],"create_rule":{"scope":"global","language":"ar","wrong":"البخارى","right_text":"البخاري","match_mode":"exact","action":"auto_apply"}}`, f.w.TranscriptID), admin), http.StatusOK, &applied2)
	if applied2.RuleID == nil || *applied2.RuleID != *applied.RuleID {
		t.Fatalf("ON CONFLICT DO UPDATE rule_id = %v, want existing %v", applied2.RuleID, *applied.RuleID)
	}

	// 4. ListRules?q= works (matches wrong, right_text, and folded wrong_key) without 500!
	var rules struct {
		Items []RuleRow `json:"items"`
	}
	f.json(f.do(http.MethodGet, "/api/review/rules?q=البخاري", "", admin), http.StatusOK, &rules)
	if len(rules.Items) != 1 || rules.Items[0].ID != *applied.RuleID {
		t.Fatalf("ListRules?q= = %+v", rules.Items)
	}

	// 5. UpdateRule: rejecting folded + auto_apply -> 400; unique conflict -> 409.
	recBad := f.do(http.MethodPut, "/api/review/rules/"+rules.Items[0].ID, `{"match_mode":"folded"}`, admin)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("UpdateRule folded+auto_apply = %d %s, want 400", recBad.Code, recBad.Body.String())
	}
	// Create a second rule (folded, suggest) on the same wrong_key, then try updating first rule to match it -> 409.
	var r2 struct {
		ID string `json:"id"`
	}
	f.json(f.do(http.MethodPost, "/api/review/rules",
		`{"scope":"global","language":"ar","wrong":"البخارى","right_text":"البخاري","match_mode":"folded","action":"suggest"}`, admin),
		http.StatusCreated, &r2)
	recDup := f.do(http.MethodPut, "/api/review/rules/"+rules.Items[0].ID, `{"match_mode":"folded","action":"suggest"}`, admin)
	if recDup.Code != http.StatusConflict {
		t.Fatalf("UpdateRule duplicate conflict = %d %s, want 409", recDup.Code, recDup.Body.String())
	}
	f.json(f.do(http.MethodPut, "/api/review/rules/"+rules.Items[0].ID, `{"enabled":false,"action":"suggest"}`, admin), http.StatusOK, nil)
	f.json(f.do(http.MethodDelete, "/api/review/rules/"+rules.Items[0].ID, "", admin), http.StatusOK, nil)
	f.json(f.do(http.MethodDelete, "/api/review/rules/"+r2.ID, "", admin), http.StatusOK, nil)
}

func TestApplySimilarFlagOwnershipAndItemCap(t *testing.T) {
	f := newPG(t,
		tt.Sentence{Start: 1.0, Text: "قال البخارى الحديث", WithWords: true},
		tt.Sentence{Start: 6.0, Text: "قال الشيخ الحديث", WithWords: true},
	)
	admin := f.w.AdminID
	// Seed a flag on segment 1, then attempt to pass it while editing segment 0.
	flagOnSeq1 := tt.Flag(t, f.db, f.w, 1, 4, 5, "الشيخ", "الشيخ", "ar", 0.8)

	var applied struct {
		Applied int `json:"applied"`
		Skipped int `json:"skipped_stale"`
	}
	f.json(f.do(http.MethodPost, "/api/review/similar/apply", fmt.Sprintf(`{"replacement":"البخاري","items":[
		{"transcript_id":%q,"segment_seq":0,"char_start":4,"char_len":7,"before":"البخارى","flag_id":%q}
	]}`, f.w.TranscriptID, flagOnSeq1), admin), http.StatusOK, &applied)
	if applied.Applied != 0 || applied.Skipped != 1 {
		t.Fatalf("foreign flag_id should be skipped: %+v", applied)
	}
	var status string
	if err := f.db.QueryRow(`SELECT status FROM word_flags WHERE id = $1`, flagOnSeq1).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "open" {
		t.Fatalf("unrelated flag status = %q, want open", status)
	}

	// Over MaxApplySimilarItems (501 items) -> 400 Bad Request.
	items := make([]ApplySimilarItem, MaxApplySimilarItems+1)
	for i := range items {
		items[i] = ApplySimilarItem{TranscriptID: uuid.NewString(), SegmentSeq: 0, CharStart: 0, CharLen: 1, Before: "x"}
	}
	raw, _ := json.Marshal(ApplySimilarBody{Replacement: "y", Items: items})
	rec := f.do(http.MethodPost, "/api/review/similar/apply", string(raw), admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("501 items = %d, want 400", rec.Code)
	}
}

func TestSearchSimilarUsesGINIndexAndKeysetPagination(t *testing.T) {
	// Seed 300 filler segments plus 3 target segments spaced across the table so Postgres
	// chooses the existing GIN index (transcript_segments_search_tsv_idx) on the fallback
	// path and keyset pagination pages through them without skipping mid-segment spans.
	sentences := make([]tt.Sentence, 0, 303)
	for i := range 300 {
		txt := fmt.Sprintf("هذا كلام عادي رقم %d في الدرس اليومي عن الفقه والأصول", i)
		if i == 10 || i == 150 || i == 290 {
			txt = fmt.Sprintf("روى الإمام البخارى الحديث رقم %d في الصحيح", i)
		}
		sentences = append(sentences, tt.Sentence{Start: float64(i * 6), Text: txt})
	}
	f := newPG(t, sentences...)
	if _, err := f.db.Exec(`ANALYZE transcript_segments; ANALYZE transcripts; ANALYZE videos`); err != nil {
		t.Fatal(err)
	}

	// Verify EXPLAIN plan can use existing transcript_segments_search_tsv_idx (GIN) rather
	// than requiring a full scan. Disable seqscan for the EXPLAIN tx since a 300-row test
	// table fits in a few heap pages.
	exTx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exTx.Rollback() }()
	if _, err := exTx.Exec(`SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	var planJSON string
	if err := exTx.QueryRow(`EXPLAIN (FORMAT JSON)
		SELECT s.id FROM transcript_segments s
		WHERE s.search_tsv @@ to_tsquery('maktaba_search', 'البخاري | الب:*')`).Scan(&planJSON); err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	_ = exTx.Rollback()
	if !strings.Contains(planJSON, "transcript_segments_search_tsv_idx") {
		t.Fatalf("expected query plan to use transcript_segments_search_tsv_idx, got:\n%s", planJSON)
	}

	// Page through all 3 matches with limit=1 using next_cursor (keyset pagination).
	admin := f.w.AdminID
	var collected []int
	var cur *string
	for page := range 5 {
		req := map[string]any{
			"query":       "البخاري",
			"language":    "ar",
			"match_modes": []string{"folded"},
			"limit":       1,
		}
		if cur != nil {
			req["cursor"] = *cur
		}
		body, _ := json.Marshal(req)
		var resp struct {
			Items      []SimilarMatch `json:"items"`
			Total      int            `json:"total"`
			NextCursor *string        `json:"next_cursor"`
		}
		f.json(f.do(http.MethodPost, "/api/review/similar/search", string(body), admin), http.StatusOK, &resp)
		for _, it := range resp.Items {
			collected = append(collected, it.SegmentSeq)
		}
		if resp.NextCursor == nil {
			break
		}
		cur = resp.NextCursor
		if page == 4 {
			t.Fatalf("pagination did not terminate: collected=%v", collected)
		}
	}
	if len(collected) != 3 || collected[0] != 10 || collected[1] != 150 || collected[2] != 290 {
		t.Fatalf("paginated seqs = %v, want [10 150 290]", collected)
	}
}

func TestSearchSimilarMidSegmentPagination(t *testing.T) {
	// Segment 0 has 3 matches; segment 1 has 1 match (4 total). Paging with limit=1 and
	// limit=2 must return every span in order without dropping mid-segment matches.
	f := newPG(t,
		tt.Sentence{Start: 1.0, Text: "قال البخارى ثم البخارى ثم البُخاري"},
		tt.Sentence{Start: 6.0, Text: "وفي صحيح البخارى حديث آخر"},
	)
	admin := f.w.AdminID
	for _, pageSize := range []int{1, 2} {
		var keys []string
		var cur *string
		for page := range 10 {
			req := map[string]any{
				"query":       "البخاري",
				"language":    "ar",
				"match_modes": []string{"exact", "folded"},
				"limit":       pageSize,
			}
			if cur != nil {
				req["cursor"] = *cur
			}
			body, _ := json.Marshal(req)
			var resp struct {
				Items      []SimilarMatch `json:"items"`
				NextCursor *string        `json:"next_cursor"`
			}
			f.json(f.do(http.MethodPost, "/api/review/similar/search", string(body), admin), http.StatusOK, &resp)
			for _, it := range resp.Items {
				keys = append(keys, fmt.Sprintf("%d:%d", it.SegmentSeq, it.CharStart))
			}
			if resp.NextCursor == nil {
				break
			}
			cur = resp.NextCursor
			if page == 9 {
				t.Fatalf("limit=%d pagination did not terminate: %v", pageSize, keys)
			}
		}
		if len(keys) != 4 {
			t.Fatalf("limit=%d returned %d matches %v, want all 4 spans", pageSize, len(keys), keys)
		}
		// All 4 positions must be distinct (3 in seq 0 + 1 in seq 1).
		seen := map[string]bool{}
		for _, k := range keys {
			if seen[k] {
				t.Fatalf("limit=%d duplicate span %s in %v", pageSize, k, keys)
			}
			seen[k] = true
		}
	}
}

func TestSearchSimilarUsesVideoSearchDocsBM25(t *testing.T) {
	f := newPG(t,
		tt.Sentence{Start: 1.0, Text: "قال بُخاري الحديث الأول"},
		tt.Sentence{Start: 6.0, Text: "ثم ذكر بُخاري في الباب"},
	)
	ctx := context.Background()
	var hasPGTextsearch bool
	if err := f.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM pg_available_extensions WHERE name = 'pg_textsearch')
		AND current_setting('shared_preload_libraries') ~ '(^|[\s,])pg_textsearch([\s,]|$)'`).Scan(&hasPGTextsearch); err != nil {
		t.Fatal(err)
	}
	if !hasPGTextsearch {
		t.Skip("no pg_textsearch on this Postgres server")
	}
	for _, q := range []string{
		`CREATE SCHEMA IF NOT EXISTS textsearch`,
		`CREATE EXTENSION IF NOT EXISTS pg_textsearch SCHEMA textsearch`,
		`DO $$ BEGIN EXECUTE format('ALTER DATABASE %I SET search_path TO "$user", public, textsearch', current_database()); END $$`,
	} {
		if _, err := f.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	f.db.SetMaxIdleConns(0)
	f.db.SetMaxIdleConns(2)

	// Populate video_search_docs for the video (and 50 distractor videos) and build the existing BM25 indexes.
	if _, err := f.db.ExecContext(ctx, `INSERT INTO video_search_docs (video_id, library_id, language, title, body, transcript_id, doc_version)
		SELECT v.id, v.library_id, 'ar', coalesce(v.title, ''), string_agg(s.text, E'\n' ORDER BY s.seq), t.id, 1
		FROM videos v JOIN transcripts t ON t.video_id = v.id AND t.is_active
		JOIN transcript_segments s ON s.transcript_id = t.id
		WHERE v.id = $1 GROUP BY v.id, t.id`, f.w.VideoID); err != nil {
		t.Fatal(err)
	}
	for i := range 50 {
		vid := uuid.NewString()
		tid := uuid.NewString()
		if _, err := f.db.ExecContext(ctx, `INSERT INTO videos (id, library_id, path, filename, size_bytes, mtime, content_hash)
			VALUES ($1, $2, $3, $3, 1, now(), md5($3) || md5($3))`, vid, f.w.LibraryID, fmt.Sprintf("/d/%d.mp4", i)); err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.ExecContext(ctx, `INSERT INTO video_search_docs (video_id, library_id, language, title, body, transcript_id, doc_version)
			VALUES ($1, $2, 'ar', 'درس عادي', 'كلام مختلف لا يحتوي على الكلمة المطلوبة', $3, 1)`, vid, f.w.LibraryID, tid); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := searchindex.BuildOnce(ctx, f.db); err != nil {
		t.Fatalf("BuildOnce: %v", err)
	}
	if _, err := f.db.ExecContext(ctx, `ANALYZE video_search_docs`); err != nil {
		t.Fatal(err)
	}

	// Verify EXPLAIN uses the existing video_search_docs_bm25_text index.
	exTx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exTx.Rollback() }()
	if _, err := exTx.ExecContext(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	var planJSON string
	if err := exTx.QueryRowContext(ctx, `EXPLAIN (FORMAT JSON)
		SELECT d.video_id::text
		FROM video_search_docs d
		ORDER BY d.search_text OPERATOR(textsearch.<@>) textsearch.to_bm25query(public.maktaba_normalize('بخاري'), 'video_search_docs_bm25_text')
		LIMIT 10`).Scan(&planJSON); err != nil {
		t.Fatalf("EXPLAIN BM25: %v", err)
	}
	_ = exTx.Rollback()
	if !strings.Contains(planJSON, "video_search_docs_bm25_text") {
		t.Fatalf("expected BM25 plan to use video_search_docs_bm25_text, got:\n%s", planJSON)
	}

	// Harakat on the first letter (بُخاري) is NOT matched by un-normalized search_tsv prefix,
	// proving SearchSimilar narrowed via video_search_docs.search_text BM25!
	var found struct {
		Items []SimilarMatch `json:"items"`
		Total int            `json:"total"`
	}
	f.json(f.do(http.MethodPost, "/api/review/similar/search",
		`{"query":"بخاري","language":"ar","match_modes":["folded"]}`, f.w.AdminID),
		http.StatusOK, &found)
	if found.Total != 2 {
		t.Fatalf("BM25 video_search_docs search found %d, want 2: %+v", found.Total, found.Items)
	}
}

func TestApplySimilarPartialFailureReturnsBatchIDAndIsUndoable(t *testing.T) {
	f := newPG(t,
		tt.Sentence{Start: 1.0, Text: "قال البخارى الحديث الأول", WithWords: true},
		tt.Sentence{Start: 6.0, Text: "قال البخارى الحديث الثاني", WithWords: true},
	)
	admin := f.w.AdminID

	// 1. Force rule upsert failure AFTER edits commit: 500 must still return batch_id + applied count,
	// and /api/review/batches/{batch_id}/undo must cleanly reverse the committed edits.
	if _, err := f.db.Exec(`CREATE OR REPLACE FUNCTION fail_rule_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'simulated rule failure'; END $$;
		CREATE TRIGGER trg_fail_rule BEFORE INSERT ON correction_rules FOR EACH ROW EXECUTE FUNCTION fail_rule_insert();`); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"replacement":"البخاري","items":[
		{"transcript_id":%q,"segment_seq":0,"char_start":4,"char_len":7,"before":"البخارى"}
	],"create_rule":{"scope":"global","language":"ar","wrong":"البخارى","right_text":"البخاري","match_mode":"exact","action":"suggest"}}`, f.w.TranscriptID)
	rec := f.do(http.MethodPost, "/api/review/similar/apply", body, admin)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("rule failure status = %d %s, want 500", rec.Code, rec.Body.String())
	}
	var errResp struct {
		BatchID    string `json:"batch_id"`
		Applied    int    `json:"applied"`
		Failed     int    `json:"failed"`
		RuleFailed bool   `json:"rule_failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode 500 body: %v (%s)", err, rec.Body.String())
	}
	if errResp.BatchID == "" || errResp.Applied != 1 || errResp.Failed != 0 || !errResp.RuleFailed {
		t.Fatalf("rule failure payload = %+v", errResp)
	}
	// Undo the committed batch via the returned batch_id.
	var undone struct {
		Undone int `json:"undone"`
	}
	f.json(f.do(http.MethodPost, "/api/review/batches/"+errResp.BatchID+"/undo", "", admin), http.StatusOK, &undone)
	if undone.Undone != 1 {
		t.Fatalf("undo partial batch = %d, want 1", undone.Undone)
	}
	var restored string
	if err := f.db.QueryRow(`SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0`, f.w.TranscriptID).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	if restored != "قال البخارى الحديث الأول" {
		t.Fatalf("seq 0 after undo = %q", restored)
	}
	if _, err := f.db.Exec(`DROP TRIGGER trg_fail_rule ON correction_rules; DROP FUNCTION fail_rule_insert()`); err != nil {
		t.Fatal(err)
	}

	// 2. Force chunk 2 commit failure after chunk 1 commits (chunk size = 1):
	// response carries batch_id, applied=1, failed=1, and batch undo reverses chunk 1.
	origChunk := applySimilarChunkSize
	applySimilarChunkSize = 1
	t.Cleanup(func() { applySimilarChunkSize = origChunk })
	// Add a DEFERRABLE INITIALLY DEFERRED constraint trigger on transcript_edits that fails only on chunk 2 (segment_seq = 1).
	if _, err := f.db.Exec(`CREATE OR REPLACE FUNCTION fail_chunk2_commit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.segment_seq = 1 THEN
				RAISE EXCEPTION 'simulated commit failure on chunk 2';
			END IF;
			RETURN NEW;
		END $$;
		CREATE CONSTRAINT TRIGGER trg_fail_chunk2 AFTER INSERT ON transcript_edits
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fail_chunk2_commit();`); err != nil {
		t.Fatal(err)
	}
	body2 := fmt.Sprintf(`{"replacement":"البخاري","items":[
		{"transcript_id":%q,"segment_seq":0,"char_start":4,"char_len":7,"before":"البخارى"},
		{"transcript_id":%q,"segment_seq":1,"char_start":4,"char_len":7,"before":"البخارى"}
	]}`, f.w.TranscriptID, f.w.TranscriptID)
	rec2 := f.do(http.MethodPost, "/api/review/similar/apply", body2, admin)
	if rec2.Code != http.StatusInternalServerError {
		t.Fatalf("chunk 2 commit failure = %d %s, want 500", rec2.Code, rec2.Body.String())
	}
	var errResp2 struct {
		BatchID string `json:"batch_id"`
		Applied int    `json:"applied"`
		Failed  int    `json:"failed"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &errResp2); err != nil {
		t.Fatalf("decode chunk 2 500: %v (%s)", err, rec2.Body.String())
	}
	if errResp2.BatchID == "" || errResp2.Applied != 1 || errResp2.Failed != 1 {
		t.Fatalf("chunk 2 failure payload = %+v, want batch_id + applied=1 + failed=1", errResp2)
	}
	if _, err := f.db.Exec(`DROP TRIGGER trg_fail_chunk2 ON transcript_edits; DROP FUNCTION fail_chunk2_commit()`); err != nil {
		t.Fatal(err)
	}
	var undone2 struct {
		Undone int `json:"undone"`
	}
	f.json(f.do(http.MethodPost, "/api/review/batches/"+errResp2.BatchID+"/undo", "", admin), http.StatusOK, &undone2)
	if undone2.Undone != 1 {
		t.Fatalf("undo chunk 1 batch = %d, want 1", undone2.Undone)
	}
}
