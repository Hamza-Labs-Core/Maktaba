package review

import (
	"fmt"
	"net/http"
	"testing"

	tt "github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript/transcripttest"
)

func TestSegmentClipAndEvalVerificationFlow(t *testing.T) {
	f := newPG(t,
		tt.Sentence{Start: 1.0, Text: "قال الشيخ رحمه الله", WithWords: true},
		tt.Sentence{Start: 6.0, Text: "الحمد لله رب العالمين", WithWords: true},
	)
	admin := f.w.AdminID

	// 1. Segment clip signs a 30s-capable mode=segment clip URL.
	var clip struct {
		URL   string  `json:"url"`
		Start float64 `json:"start"`
		End   float64 `json:"end"`
	}
	f.json(f.do(http.MethodGet, fmt.Sprintf("/api/videos/%s/transcript/segments/0/clip", f.w.VideoID), "", admin), http.StatusOK, &clip)
	if clip.Start != 0.75 || clip.End != 6.25 {
		t.Fatalf("clip window [%.2f, %.2f], want [0.75, 6.25]", clip.Start, clip.End)
	}

	// 2. Create an eval set with both segments.
	body := fmt.Sprintf(`{"name":"ar-eval-v1","kind":"asr","language":"ar","items":[
		{"video_id":%q,"transcript_id":%q,"segment_seq":0,"start_sec":1.0,"end_sec":6.0,"library_id":%q,"original_text":"قال الشيخ رحمه الله"},
		{"video_id":%q,"transcript_id":%q,"segment_seq":1,"start_sec":6.0,"end_sec":11.0,"library_id":%q,"original_text":"الحمد لله رب العالمين"}
	]}`, f.w.VideoID, f.w.TranscriptID, f.w.LibraryID, f.w.VideoID, f.w.TranscriptID, f.w.LibraryID)
	var created struct {
		ID    string `json:"id"`
		Items int    `json:"items"`
	}
	f.json(f.do(http.MethodPost, "/api/review/eval-sets", body, admin), http.StatusCreated, &created)
	if created.Items != 2 {
		t.Fatalf("created items = %d, want 2", created.Items)
	}

	// 3. List items and verify segment 0 with an edit and segment 1 without an edit.
	var list struct {
		Items []EvalItemRow `json:"items"`
	}
	f.json(f.do(http.MethodGet, "/api/review/eval-sets/"+created.ID+"/items", "", admin), http.StatusOK, &list)
	if len(list.Items) != 2 || list.Items[0].Direction != "rtl" {
		t.Fatalf("list items = %+v", list.Items)
	}
	var res0 struct {
		Status string  `json:"status"`
		EditID *string `json:"edit_id"`
		Text   string  `json:"text"`
	}
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+list.Items[0].ID+"/verify",
		`{"action":"verify","text":"قال الإمام رحمه الله","before":"قال الشيخ رحمه الله"}`, admin), http.StatusOK, &res0)
	if res0.Status != "verified" || res0.EditID == nil || *res0.EditID == "" || res0.Text != "قال الإمام رحمه الله" {
		t.Fatalf("verify with edit = %+v", res0)
	}

	var res1 struct {
		Status string  `json:"status"`
		EditID *string `json:"edit_id"`
		Text   string  `json:"text"`
	}
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+list.Items[1].ID+"/verify",
		`{"action":"verify"}`, admin), http.StatusOK, &res1)
	if res1.Status != "verified" || res1.EditID != nil {
		t.Fatalf("verify unmodified should not create edit: %+v", res1)
	}

	// 4. Undo the edit from segment 0 cleanly via existing /api/review/edits/{id}/undo.
	f.json(f.do(http.MethodPost, "/api/review/edits/"+*res0.EditID+"/undo", "", admin), http.StatusOK, nil)
	var restored string
	if err := f.db.QueryRow(`SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0`, f.w.TranscriptID).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	if restored != "قال الشيخ رحمه الله" {
		t.Fatalf("after undo text = %q", restored)
	}

	// 5. Eval set summary reflects 2 verified items.
	var sets struct {
		Items []EvalSetRow `json:"items"`
	}
	f.json(f.do(http.MethodGet, "/api/review/eval-sets", "", admin), http.StatusOK, &sets)
	if len(sets.Items) != 1 || sets.Items[0].VerifiedItems != 2 {
		t.Fatalf("eval sets summary = %+v", sets.Items)
	}
}
