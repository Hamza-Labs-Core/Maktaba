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
	if _, err := searchindex.EnsureSimilar(context.Background(), f.db); err != nil {
		t.Fatalf("EnsureSimilar: %v", err)
	}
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
	// chooses the GIN index (transcript_segments_norm_tsv_idx) and keyset pagination pages through them.
	sentences := make([]tt.Sentence, 0, 303)
	for i := range 300 {
		txt := fmt.Sprintf("هذا كلام عادي رقم %d في الدرس اليومي عن الفقه والأصول", i)
		if i == 10 || i == 150 || i == 290 {
			txt = fmt.Sprintf("روى الإمام البخارى الحديث رقم %d في الصحيح", i)
		}
		sentences = append(sentences, tt.Sentence{Start: float64(i * 6), Text: txt})
	}
	f := newPG(t, sentences...)
	ctx := context.Background()
	if _, err := searchindex.EnsureSimilar(ctx, f.db); err != nil {
		t.Fatalf("EnsureSimilar: %v", err)
	}
	if _, err := f.db.Exec(`ANALYZE transcript_segments; ANALYZE transcripts; ANALYZE videos`); err != nil {
		t.Fatal(err)
	}

	// Verify EXPLAIN plan uses transcript_segments_norm_tsv_idx (GIN Bitmap Index Scan), not Seq Scan.
	var planJSON string
	if err := f.db.QueryRow(`EXPLAIN (FORMAT JSON)
		SELECT s.id FROM transcript_segments s
		WHERE public.maktaba_tsv(s.text) @@ to_tsquery('public.maktaba_search', 'البخاري')`).Scan(&planJSON); err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	if !strings.Contains(planJSON, searchindex.SimilarIndexName) {
		t.Fatalf("expected query plan to use %s, got:\n%s", searchindex.SimilarIndexName, planJSON)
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
