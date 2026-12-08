package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/actions"
	rops "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops/review"
	tt "github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript/transcripttest"
)

// Story 62.08 through the plugin's door: the aliases and the screens' actions.

// reviewerOf makes a person with the review right and write on the library: a reviewer
// who is not an admin.
func reviewerOf(t *testing.T, f *pgf, lib string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := f.db.Exec(`INSERT INTO users (id, username, pw_hash, is_admin) VALUES ($1, $2, 'x', false)`, id, "rev"+id[:6]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO user_rights (user_id, name) VALUES ($1, 'review')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO library_acl (user_id, library_id, role) VALUES ($1, $2, 'write')`, id, lib); err != nil {
		t.Fatal(err)
	}
	return id
}

// as sends a request as a person who is not an admin.
func (f *pgf) as(method, path, body, user string, libs ...string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{UserID: user, Libraries: libs,
		Source: principal.SourceCookie}))
	rec := httptest.NewRecorder()
	f.r.ServeHTTP(rec, req)
	return rec
}

func problemCode(rec *httptest.ResponseRecorder) string {
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	s, _ := out["code"].(string)
	return s
}

// A reviewer with one library sees only its rows and its library's rules; a global rule,
// another library's flag or rule, and the settings are refused with 403.
func TestAReviewerIsScopedToTheirLibraries(t *testing.T) {
	f := newPG(t, tt.Sentence{Text: "قال الصلوة خير", WithWords: true})
	other := tt.Seed(t, f.db, tt.Sentence{Text: "thw sky", WithWords: true})
	mine := tt.Flag(t, f.db, f.w, 0, 4, 6, "الصلوة", "الصلوه", "ar", 0.9)
	theirs := tt.Flag(t, f.db, other, 0, 0, 3, "thw", "thw", "en", 0.5)
	rev := reviewerOf(t, f, f.w.LibraryID)

	var page struct{ Items []rops.Flag }
	f.json(f.as("GET", "/api/review/flags", "", rev, f.w.LibraryID), 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != mine {
		t.Fatalf("a reviewer's queue %+v", page.Items)
	}
	f.json(f.do("GET", "/api/review/flags", "", f.w.AdminID), 200, &page)
	if len(page.Items) != 2 {
		t.Fatalf("an admin's queue %+v", page.Items)
	}
	if rec := f.as("GET", "/api/review/flags/"+theirs, "", rev, f.w.LibraryID); rec.Code != 403 || problemCode(rec) != actions.CodeLibrary {
		t.Fatalf("another library's flag: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.as("POST", "/api/review/flags/"+theirs+"/resolve", `{"action":"accept"}`, rev, f.w.LibraryID); rec.Code != 403 {
		t.Fatalf("resolving another library's flag: %d", rec.Code)
	}
	// rules: a global one is an admin's, a library one the library's reviewer's
	rule := func(scope, scopeID string) string {
		return fmt.Sprintf(`{"scope":%q,"scope_id":%q,"language":"ar","wrong":"الصلوة","right_text":"الصلاة","match_mode":"folded","action":"suggest"}`, scope, scopeID)
	}
	if rec := f.as("POST", "/api/review/rules", rule("global", ""), rev, f.w.LibraryID); rec.Code != 403 || problemCode(rec) != actions.CodeLibrary {
		t.Fatalf("a reviewer's global rule: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.as("POST", "/api/review/rules", rule("library", other.LibraryID), rev, f.w.LibraryID); rec.Code != 403 {
		t.Fatalf("another library's rule: %d", rec.Code)
	}
	var created struct{ ID string }
	f.json(f.as("POST", "/api/review/rules", rule("library", f.w.LibraryID), rev, f.w.LibraryID), 201, &created)
	f.json(f.do("POST", "/api/review/rules", strings.Replace(rule("global", ""), "الصلوة", "الزكوة", 1), f.w.AdminID), 201, nil)
	f.json(f.do("POST", "/api/review/rules", strings.Replace(rule("library", other.LibraryID), "الصلوة", "الحيوة", 1), f.w.AdminID), 201, nil)
	var rules struct{ Items []rops.RuleRow }
	f.json(f.as("GET", "/api/review/rules", "", rev, f.w.LibraryID), 200, &rules)
	if len(rules.Items) != 1 || rules.Items[0].ID != created.ID {
		t.Fatalf("a reviewer's rules %+v", rules.Items)
	}
	f.json(f.do("GET", "/api/review/rules", "", f.w.AdminID), 200, &rules)
	if len(rules.Items) != 3 {
		t.Fatalf("an admin's rules %+v", rules.Items)
	}
	// a library's settings are an admin's
	if rec := f.as("PUT", "/api/libraries/"+f.w.LibraryID+"/word-review", `{"enabled":true}`, rev, f.w.LibraryID); rec.Code != 403 {
		t.Fatalf("a reviewer's settings: %d", rec.Code)
	}
	// the core's own routes stay an admin's
	if rec := f.as("GET", "/api/videos/"+f.w.VideoID+"/transcript/edits", "", rev, f.w.LibraryID); rec.Code != 403 {
		t.Fatalf("a reviewer's history (the core's): %d", rec.Code)
	}
	// every write through the door left its audit row, made by the screen's door
	var n int
	_ = f.db.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'plugin.action' AND actor_source = 'screen'
		AND target_id = $1`, rops.PluginID).Scan(&n)
	if n != 3 {
		t.Fatalf("%d audit rows, want 3 (the rules)", n)
	}
}

// doorPG is the plugin's door for the screens' actions, uploads and downloads.
func doorPG(t *testing.T, f *pgf) chi.Router {
	r := chi.NewRouter()
	(&actions.Door{DB: f.db, DataDir: t.TempDir()}).Mount(r)
	return r
}

func act(t *testing.T, r http.Handler, user string, admin bool, name string, args any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(args)
	req := httptest.NewRequest("POST", "/api/plugins/"+rops.PluginID+"/actions/"+name, bytes.NewReader(b))
	req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{UserID: user, IsAdmin: admin,
		AccessAllLibraries: admin, Source: principal.SourceCookie}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// The queue's Enter: the sentence as the reviewer left it is the action (unchanged accepts
// the word, changed corrects what changed), and its undo is the edit's. The studio's Enter
// saves a sentence through the core's word fix, and an unchanged one changes nothing.
func TestScreenLinesAreTheirFix(t *testing.T) {
	f := newPG(t, tt.Sentence{Text: "قال الصلوة خير", WithWords: true}, tt.Sentence{Text: "thw sky", Start: 5, WithWords: true})
	r := doorPG(t, f)
	flag := tt.Flag(t, f.db, f.w, 0, 4, 6, "الصلوة", "الصلوه", "ar", 0.9)
	got, out := act(t, r, f.w.AdminID, true, "flags.resolve", map[string]any{"id": flag, "line": "قال الصلاة خير"})
	res, _ := out["result"].(map[string]any)
	undo, _ := out["undo_args"].(map[string]any)
	if got != 200 || res["status"] != "corrected" || undo["edit_id"] == nil {
		t.Fatalf("resolve with a line: %d %v", got, out)
	}
	var text string
	_ = f.db.QueryRow(`SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0`, f.w.TranscriptID).Scan(&text)
	if text != "قال الصلاة خير" {
		t.Fatalf("text %q", text)
	}
	if got, out := act(t, r, f.w.AdminID, true, "transcript.undo", undo); got != 200 {
		t.Fatalf("undo: %d %v", got, out)
	}
	// the studio: an unchanged sentence is no edit; a changed one is
	if got, out := act(t, r, f.w.AdminID, true, "transcript.fix", map[string]any{"video": f.w.VideoID, "segment_seq": 1, "line": "thw sky"}); got != 200 || out["result"].(map[string]any)["edit_id"] != nil {
		t.Fatalf("an unchanged sentence: %d %v", got, out)
	}
	got, out = act(t, r, f.w.AdminID, true, "transcript.fix", map[string]any{"video": f.w.VideoID, "segment_seq": 1, "line": "the sky"})
	if got != 200 || out["result"].(map[string]any)["text"] != "the sky" || out["undo_args"] == nil {
		t.Fatalf("a changed sentence: %d %v", got, out)
	}
}

// Find Similar's Fix checked: the checked matches' keys with the search, applied as one
// batch with the rule, undone as one.
func TestFixCheckedByKeys(t *testing.T) {
	f := newPG(t, tt.Sentence{Start: 1.0, Text: "روى البخارى الحديث", WithWords: true},
		tt.Sentence{Start: 6.0, Text: "قال البخارى ثم", WithWords: true})
	r := doorPG(t, f)
	got, out := act(t, r, f.w.AdminID, true, "similar.search", map[string]any{"query": "البخارى", "match_modes": []string{"exact"}})
	items, _ := out["result"].(map[string]any)["items"].([]any)
	if got != 200 || len(items) != 2 {
		t.Fatalf("search: %d %v", got, out)
	}
	var keys []string
	for _, it := range items {
		keys = append(keys, it.(map[string]any)["id"].(string))
	}
	if got, out := act(t, r, f.w.AdminID, true, "similar.search", map[string]any{"blank_ok": true}); got != 200 || len(out["result"].(map[string]any)["items"].([]any)) != 0 {
		t.Fatalf("a blank search on a screen: %d %v", got, out)
	}
	got, out = act(t, r, f.w.AdminID, true, "similar.apply", map[string]any{"keys": keys, "query": "البخارى",
		"library": f.w.LibraryID, "fix": map[string]any{"replacement": "البخاري", "save_rule": true}})
	res, _ := out["result"].(map[string]any)
	if got != 200 || res["applied"] != float64(2) || res["rule_id"] == nil || out["undo_args"] == nil {
		t.Fatalf("fix checked: %d %v", got, out)
	}
	// the sentences changed since: the keys are stale
	if _, err := f.db.Exec(`UPDATE transcript_segments SET text = 'روى مسلم الحديث' WHERE transcript_id = $1`, f.w.TranscriptID); err != nil {
		t.Fatal(err)
	}
	got, out = act(t, r, f.w.AdminID, true, "similar.apply", map[string]any{"keys": keys, "query": "البخارى",
		"fix": map[string]any{"replacement": "البخاري"}})
	if got != 200 || out["result"].(map[string]any)["skipped_stale"] != float64(2) {
		t.Fatalf("stale keys: %d %v", got, out)
	}
	if got, out := act(t, r, f.w.AdminID, true, "transcript.undo_batch", out["undo_args"]); got == 200 {
		t.Fatalf("no batch to undo: %d %v", got, out)
	}
	if got, out := act(t, r, f.w.AdminID, true, "transcript.undo_batch", map[string]any{"batch_id": res["batch_id"]}); got != 200 {
		t.Fatalf("undo the batch: %d %v", got, out)
	}
}

// Vocabulary import of a 7 MiB CSV works through an upload, and the export downloads once.
func TestVocabularyImportAndExportThroughFiles(t *testing.T) {
	f := newPG(t, tt.Sentence{Text: "x"})
	r := doorPG(t, f)
	var csv bytes.Buffer
	csv.WriteString("term,kind,language,variants\n")
	for i := 0; csv.Len() < 7<<20; i++ {
		fmt.Fprintf(&csv, "كلمة%07d,word,ar,\n", i)
	}
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="words.csv"`)
	h.Set("Content-Type", "text/csv")
	part, _ := mw.CreatePart(h)
	_, _ = part.Write(csv.Bytes())
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/plugins/"+rops.PluginID+"/uploads", &form)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{UserID: f.w.AdminID, IsAdmin: true}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var up struct {
		UploadID string `json:"upload_id"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &up) != nil || up.UploadID == "" {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	got, out := act(t, r, f.w.AdminID, true, "vocabulary.import", map[string]any{"form": map[string]any{"upload_id": up.UploadID}})
	if got != 200 || out["result"].(map[string]any)["added"].(float64) < 250000 {
		t.Fatalf("import: %d %v", got, out)
	}
	got, out = act(t, r, f.w.AdminID, true, "vocabulary.export", map[string]any{})
	url, _ := out["result"].(map[string]any)["url"].(string)
	if got != 200 || url == "" {
		t.Fatalf("export: %d %v", got, out)
	}
	fetch := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", url, nil)
		req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{UserID: f.w.AdminID, IsAdmin: true}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	if rec := fetch(); rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "term,kind,language") {
		t.Fatalf("download: %d", rec.Code)
	}
	if rec := fetch(); rec.Code != 404 {
		t.Fatalf("a second download: %d", rec.Code)
	}
}
