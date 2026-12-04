package review

import (
	"fmt"
	"net/http"
	"testing"

	tt "github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript/transcripttest"
)

func TestSimilarSearchBulkApplyUndoAndRules(t *testing.T) {
	f := newPG(t,
		tt.Sentence{Start: 1.0, Text: "روى الامام البُخاري هذا الحديث", WithWords: true},
		tt.Sentence{Start: 6.0, Text: "وفي صحيح البخارى باب العلم", WithWords: true},
	)
	admin := f.w.AdminID

	// 1. Search folded matches across active transcript segments.
	var found struct {
		Items []SimilarMatch `json:"items"`
		Total int            `json:"total"`
	}
	f.json(f.do(http.MethodPost, "/api/review/similar/search",
		`{"query":"البخاري","language":"ar","match_modes":["exact","folded","fuzzy"]}`, admin),
		http.StatusOK, &found)
	if found.Total != 2 {
		t.Fatalf("found %d matches, want 2: %+v", found.Total, found.Items)
	}
	if found.Items[0].ClipURL == "" || found.Items[0].Direction != "rtl" {
		t.Fatalf("match missing clip_url or rtl: %+v", found.Items[0])
	}

	// 2. Apply all found matches in one batch AND create a learned global rule.
	applyBody := fmt.Sprintf(`{"replacement":"البخاري","items":[
		{"transcript_id":%q,"segment_seq":%d,"char_start":%d,"char_len":%d,"before":%q},
		{"transcript_id":%q,"segment_seq":%d,"char_start":%d,"char_len":%d,"before":%q}
	],"create_rule":{"scope":"global","language":"ar","wrong":"البخارى","right_text":"البخاري","match_mode":"folded","action":"auto_apply"}}`,
		found.Items[0].TranscriptID, found.Items[0].SegmentSeq, found.Items[0].CharStart, found.Items[0].CharLen, found.Items[0].MatchedText,
		found.Items[1].TranscriptID, found.Items[1].SegmentSeq, found.Items[1].CharStart, found.Items[1].CharLen, found.Items[1].MatchedText)
	var applied struct {
		BatchID string  `json:"batch_id"`
		Applied int     `json:"applied"`
		Skipped int     `json:"skipped_stale"`
		RuleID  *string `json:"rule_id"`
	}
	f.json(f.do(http.MethodPost, "/api/review/similar/apply", applyBody, admin), http.StatusOK, &applied)
	if applied.Applied != 2 || applied.Skipped != 0 || applied.BatchID == "" || applied.RuleID == nil {
		t.Fatalf("apply result = %+v", applied)
	}

	// 3. Undo the entire batch in one call via existing /api/review/batches/{id}/undo.
	f.json(f.do(http.MethodPost, "/api/review/batches/"+applied.BatchID+"/undo", "", admin), http.StatusOK, nil)
	var restored string
	if err := f.db.QueryRow(`SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 1`, f.w.TranscriptID).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	if restored != "وفي صحيح البخارى باب العلم" {
		t.Fatalf("after batch undo seq 1 = %q", restored)
	}

	// 4. Rules CRUD: list, update, delete.
	var rules struct {
		Items []RuleRow `json:"items"`
	}
	f.json(f.do(http.MethodGet, "/api/review/rules", "", admin), http.StatusOK, &rules)
	if len(rules.Items) != 1 || rules.Items[0].Action != "auto_apply" {
		t.Fatalf("rules list = %+v", rules.Items)
	}
	f.json(f.do(http.MethodPut, "/api/review/rules/"+rules.Items[0].ID, `{"enabled":false,"action":"suggest"}`, admin), http.StatusOK, nil)
	f.json(f.do(http.MethodDelete, "/api/review/rules/"+rules.Items[0].ID, "", admin), http.StatusOK, nil)
}
