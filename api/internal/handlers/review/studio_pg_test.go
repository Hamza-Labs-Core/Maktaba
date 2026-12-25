package review

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	rops "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops/review"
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
		Items []rops.EvalItemRow `json:"items"`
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

	// 4. Undo the edit from segment 0 via /api/review/edits/{id}/undo resets the eval item too.
	f.json(f.do(http.MethodPost, "/api/review/edits/"+*res0.EditID+"/undo", "", admin), http.StatusOK, nil)
	var restored string
	if err := f.db.QueryRow(`SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0`, f.w.TranscriptID).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	if restored != "قال الشيخ رحمه الله" {
		t.Fatalf("after undo text = %q", restored)
	}
	f.json(f.do(http.MethodGet, "/api/review/eval-sets/"+created.ID+"/items", "", admin), http.StatusOK, &list)
	if list.Items[0].Status != "pending" || list.Items[0].RefText != nil || list.Items[0].EditCount != 0 {
		t.Fatalf("after edit undo eval item 0 = %+v, want pending/nil ref_text/0 edits", list.Items[0])
	}

	// 5. Re-verify item 0 with an edit, then undo through the eval-aware endpoint.
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+list.Items[0].ID+"/verify",
		`{"action":"verify","text":"قال الإمام رحمه الله","before":"قال الشيخ رحمه الله"}`, admin), http.StatusOK, &res0)
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+list.Items[0].ID+"/undo", "", admin), http.StatusOK, nil)
	f.json(f.do(http.MethodGet, "/api/review/eval-sets/"+created.ID+"/items", "", admin), http.StatusOK, &list)
	if list.Items[0].Status != "pending" || list.Items[0].RefText != nil || list.Items[0].EditCount != 0 {
		t.Fatalf("after eval undo item 0 = %+v", list.Items[0])
	}
	// Undo item 1 (verified without edit) through the eval-aware endpoint too.
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+list.Items[1].ID+"/undo", "", admin), http.StatusOK, nil)

	// 6. Eval set summary reflects 0 verified, 2 pending items.
	var sets struct {
		Items []rops.EvalSetRow `json:"items"`
	}
	f.json(f.do(http.MethodGet, "/api/review/eval-sets", "", admin), http.StatusOK, &sets)
	if len(sets.Items) != 1 || sets.Items[0].VerifiedItems != 0 || sets.Items[0].PendingItems != 2 {
		t.Fatalf("eval sets summary = %+v", sets.Items)
	}
}

func TestEvalSetValidationFrozenAndRetranscription(t *testing.T) {
	f := newPG(t,
		tt.Sentence{Start: 1.0, Text: "قال الشيخ رحمه الله", WithWords: true},
		tt.Sentence{Start: 20.0, Text: "الحمد لله رب العالمين", WithWords: true},
	)
	admin := f.w.AdminID

	// 1. CreateEvalSet rejects spoofed library_id, original_text, timing, and missing segment.
	badCases := []string{
		fmt.Sprintf(`{"name":"bad-lib","items":[{"video_id":%q,"transcript_id":%q,"segment_seq":0,"library_id":%q}]}`,
			f.w.VideoID, f.w.TranscriptID, uuid.NewString()),
		fmt.Sprintf(`{"name":"bad-text","items":[{"video_id":%q,"transcript_id":%q,"segment_seq":0,"original_text":"مختلف"}]}`,
			f.w.VideoID, f.w.TranscriptID),
		fmt.Sprintf(`{"name":"bad-time","items":[{"video_id":%q,"transcript_id":%q,"segment_seq":0,"start_sec":99.0,"end_sec":105.0}]}`,
			f.w.VideoID, f.w.TranscriptID),
		fmt.Sprintf(`{"name":"bad-seq","items":[{"video_id":%q,"transcript_id":%q,"segment_seq":99}]}`,
			f.w.VideoID, f.w.TranscriptID),
	}
	for _, body := range badCases {
		rec := f.do(http.MethodPost, "/api/review/eval-sets", body, admin)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("CreateEvalSet(%s) = %d %s, want 400", body, rec.Code, rec.Body.String())
		}
	}

	// Create valid set relying on DB-authoritative fields.
	var created struct {
		ID    string `json:"id"`
		Items int    `json:"items"`
	}
	f.json(f.do(http.MethodPost, "/api/review/eval-sets",
		fmt.Sprintf(`{"name":"ar-retrans","items":[{"video_id":%q,"transcript_id":%q,"segment_seq":0},{"video_id":%q,"transcript_id":%q,"segment_seq":1}]}`,
			f.w.VideoID, f.w.TranscriptID, f.w.VideoID, f.w.TranscriptID), admin), http.StatusCreated, &created)
	if created.Items != 2 {
		t.Fatalf("created items = %d, want 2", created.Items)
	}

	// 2. Simulate re-transcription: old transcript becomes inactive; new active transcript
	// aligns with segment 0 ([1.0, 6.0] -> seq 0 [1.2, 6.1]) but drops segment 1 ([20.0, 25.0]).
	newTID := uuid.NewString()
	var trackID int64
	if err := f.db.QueryRow(`SELECT audio_track_id FROM transcripts WHERE id = $1`, f.w.TranscriptID).Scan(&trackID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE transcripts SET is_active = false WHERE id = $1`, f.w.TranscriptID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model, word_level, diarized, is_active)
		VALUES ($1, $2, $3, 'ar', 'mlx-batched', 'm2', true, false, true)`, newTID, f.w.VideoID, trackID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO transcript_segments (transcript_id, seq, start_sec, end_sec, text, confidence, word_data)
		VALUES ($1, 0, 1.2, 6.1, 'قال الشيخ رحمه الله', 0.95, $2)`, newTID, tt.WordData("قال الشيخ رحمه الله")); err != nil {
		t.Fatal(err)
	}

	var list struct {
		Items []rops.EvalItemRow `json:"items"`
	}
	f.json(f.do(http.MethodGet, "/api/review/eval-sets/"+created.ID+"/items", "", admin), http.StatusOK, &list)
	if len(list.Items) != 2 {
		t.Fatalf("items = %d", len(list.Items))
	}
	if list.Items[0].TranscriptID != newTID || list.Items[0].Stale {
		t.Fatalf("item 0 should follow active transcript %s, got %+v", newTID, list.Items[0])
	}
	if !list.Items[1].Stale {
		t.Fatalf("item 1 should be marked stale when no active segment aligns, got %+v", list.Items[1])
	}

	// Verify item 0 succeeds against the new active transcript (no 409).
	var v0 struct {
		Status string  `json:"status"`
		EditID *string `json:"edit_id"`
		Text   string  `json:"text"`
		Stale  bool    `json:"stale"`
	}
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+list.Items[0].ID+"/verify",
		`{"action":"verify","text":"قال العالم رحمه الله","before":"قال الشيخ رحمه الله"}`, admin), http.StatusOK, &v0)
	if v0.Status != "verified" || v0.EditID == nil || v0.Stale {
		t.Fatalf("verify aligned item = %+v", v0)
	}
	var updatedActive string
	if err := f.db.QueryRow(`SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0`, newTID).Scan(&updatedActive); err != nil {
		t.Fatal(err)
	}
	if updatedActive != "قال العالم رحمه الله" {
		t.Fatalf("new active transcript text = %q", updatedActive)
	}

	// Verify item 1 (unaligned stale item) still records ref_text without 409.
	var v1 struct {
		Status string  `json:"status"`
		EditID *string `json:"edit_id"`
		Text   string  `json:"text"`
		Stale  bool    `json:"stale"`
	}
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+list.Items[1].ID+"/verify",
		`{"action":"verify","text":"الحمد لله رب العالمين حقا"}`, admin), http.StatusOK, &v1)
	if v1.Status != "verified" || v1.EditID != nil || !v1.Stale {
		t.Fatalf("verify stale item = %+v", v1)
	}

	// 3. Frozen eval set refuses verify, skip, and undo with 409.
	if _, err := f.db.Exec(`UPDATE eval_sets SET status = 'frozen', frozen_at = now() WHERE id = $1`, created.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, body string }{
		{"/api/review/eval-sets/" + created.ID + "/items/" + list.Items[0].ID + "/verify", `{"action":"verify","text":"x"}`},
		{"/api/review/eval-sets/" + created.ID + "/items/" + list.Items[0].ID + "/verify", `{"action":"skip"}`},
		{"/api/review/eval-sets/" + created.ID + "/items/" + list.Items[0].ID + "/undo", ``},
	} {
		rec := f.do(http.MethodPost, tc.path, tc.body, admin)
		if rec.Code != http.StatusConflict {
			t.Fatalf("frozen %s = %d %s, want 409", tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestUndoEvalItemResetsPendingOnNotActiveAndChangedSince(t *testing.T) {
	f := newPG(t,
		tt.Sentence{Start: 1.0, Text: "قال الشيخ رحمه الله", WithWords: true},
		tt.Sentence{Start: 6.0, Text: "الحمد لله رب العالمين", WithWords: true},
	)
	admin := f.w.AdminID

	var created struct {
		ID string `json:"id"`
	}
	f.json(f.do(http.MethodPost, "/api/review/eval-sets",
		fmt.Sprintf(`{"name":"ar-undo-skip","items":[{"video_id":%q,"transcript_id":%q,"segment_seq":0},{"video_id":%q,"transcript_id":%q,"segment_seq":1}]}`,
			f.w.VideoID, f.w.TranscriptID, f.w.VideoID, f.w.TranscriptID), admin), http.StatusCreated, &created)

	var list struct {
		Items []rops.EvalItemRow `json:"items"`
	}
	f.json(f.do(http.MethodGet, "/api/review/eval-sets/"+created.ID+"/items", "", admin), http.StatusOK, &list)
	item0, item1 := list.Items[0].ID, list.Items[1].ID

	// Verify both items with transcript edits.
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+item0+"/verify",
		`{"action":"verify","text":"قال الإمام رحمه الله","before":"قال الشيخ رحمه الله"}`, admin), http.StatusOK, nil)
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+item1+"/verify",
		`{"action":"verify","text":"الحمد لله رب السماوات","before":"الحمد لله رب العالمين"}`, admin), http.StatusOK, nil)

	// 1. Apply a later edit to segment 1 so Undo returns ErrChangedSince -> item 1 still resets to pending.
	f.json(f.do(http.MethodPost, "/api/review/similar/apply", fmt.Sprintf(`{"replacement":"الأرض","items":[
		{"transcript_id":%q,"segment_seq":1,"char_start":13,"char_len":8,"before":"السماوات"}
	]}`, f.w.TranscriptID), admin), http.StatusOK, nil)

	var undo1 struct {
		Status          string  `json:"status"`
		UndoneEditID    *string `json:"undone_edit_id"`
		SkippedEditUndo string  `json:"skipped_edit_undo"`
	}
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+item1+"/undo", "", admin), http.StatusOK, &undo1)
	if undo1.Status != "pending" || undo1.UndoneEditID != nil || undo1.SkippedEditUndo != "changed_since" {
		t.Fatalf("undo after changed_since = %+v, want pending + skipped_edit_undo=changed_since", undo1)
	}

	// 2. Re-transcribe (supersede the old transcript so Undo returns ErrNotActive) -> item 0 resets to pending.
	if _, err := f.db.Exec(`UPDATE transcripts SET is_active = false WHERE id = $1`, f.w.TranscriptID); err != nil {
		t.Fatal(err)
	}
	var undo0 struct {
		Status          string  `json:"status"`
		UndoneEditID    *string `json:"undone_edit_id"`
		SkippedEditUndo string  `json:"skipped_edit_undo"`
	}
	f.json(f.do(http.MethodPost, "/api/review/eval-sets/"+created.ID+"/items/"+item0+"/undo", "", admin), http.StatusOK, &undo0)
	if undo0.Status != "pending" || undo0.UndoneEditID != nil || undo0.SkippedEditUndo != "not_active" {
		t.Fatalf("undo after re-transcription = %+v, want pending + skipped_edit_undo=not_active", undo0)
	}

	f.json(f.do(http.MethodGet, "/api/review/eval-sets/"+created.ID+"/items", "", admin), http.StatusOK, &list)
	for _, it := range list.Items {
		if it.Status != "pending" || it.RefText != nil {
			t.Fatalf("eval item %s not reset to pending: %+v", it.ID, it)
		}
	}
}
