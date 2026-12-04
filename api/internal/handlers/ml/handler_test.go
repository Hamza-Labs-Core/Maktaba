package ml

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	_ "modernc.org/sqlite"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	stmts := []string{
		`CREATE TABLE custom_models (
			id TEXT PRIMARY KEY,
			slug TEXT NOT NULL UNIQUE,
			kind TEXT NOT NULL,
			runtime TEXT NOT NULL,
			base_model TEXT NOT NULL DEFAULT '',
			local_path TEXT NOT NULL,
			sha256_tree TEXT NOT NULL,
			dataset_manifest_sha256 TEXT,
			status TEXT NOT NULL DEFAULT 'imported',
			eval_metrics TEXT NOT NULL DEFAULT '{}',
			manifest TEXT NOT NULL DEFAULT '{}',
			activated_at TEXT,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE eval_runs (
			id TEXT PRIMARY KEY,
			eval_set_id TEXT NOT NULL,
			model_id TEXT,
			model_ref TEXT NOT NULL,
			baseline_run_id TEXT,
			metrics TEXT NOT NULL DEFAULT '{}',
			per_stratum TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TEXT,
			updated_by TEXT
		)`,
		`CREATE TABLE videos (
			id TEXT PRIMARY KEY,
			library_id TEXT NOT NULL
		)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("schema stmt failed: %v", err)
		}
	}
	return db
}

func withPrincipal(req *http.Request, p *principal.Principal) *http.Request {
	if p == nil {
		return req
	}
	return req.WithContext(principal.WithPrincipal(req.Context(), p))
}

func TestMLModelsAuthRegisterActivateAndEvalRuns(t *testing.T) {
	db := openTestDB(t)
	var enqueued []string
	h := &Handler{
		DB: db,
		Enqueue: func(_ context.Context, stage, videoID, reason string) error {
			enqueued = append(enqueued, stage+":"+videoID+":"+reason)
			return nil
		},
		NowFunc: func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) },
	}
	r := chi.NewRouter()
	h.Mount(r)

	admin := &principal.Principal{UserID: "u-admin", IsAdmin: true}
	member := &principal.Principal{UserID: "u-member", IsAdmin: false}

	// 1. Auth gate: 401 without session, 403 for non-admin
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ml/models", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth GET = %d, want 401", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodGet, "/api/ml/models", nil), member))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("member GET = %d, want 403", rec.Code)
	}

	// 2. Register a custom STT model (invalid slug rejected, valid accepted)
	badReq := httptest.NewRequest(http.MethodPost, "/api/ml/models", strings.NewReader(`{"slug":"BAD!","kind":"stt","runtime":"ct2","local_path":"/m","sha256_tree":"`+strings.Repeat("a", 64)+`"}`))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(badReq, admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad slug POST = %d, want 400", rec.Code)
	}

	validBody := `{
		"slug": "whisper-ar-v1-ct2",
		"kind": "stt",
		"runtime": "ct2",
		"base_model": "openai/whisper-large-v3-turbo",
		"local_path": "/cache/custom/whisper-ar-v1-ct2",
		"sha256_tree": "` + strings.Repeat("a", 64) + `",
		"eval_metrics": {"wer_norm": 0.07}
	}`
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models", strings.NewReader(validBody)), admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("register POST = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	var regResp struct {
		ID  string `json:"id"`
		Ref string `json:"ref"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &regResp); err != nil {
		t.Fatal(err)
	}
	if regResp.Ref != "custom:whisper-ar-v1-ct2" {
		t.Fatalf("ref = %q, want custom:whisper-ar-v1-ct2", regResp.Ref)
	}

	// 3. Activate with default reprocess_scope="none" -> zero enqueued jobs, app_settings updated
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+regResp.ID+"/activate", strings.NewReader(`{}`)), admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("activate default = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if len(enqueued) != 0 {
		t.Fatalf("expected 0 enqueued jobs for default scope=none, got %v", enqueued)
	}
	var savedSetting string
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, SettingKeyCustomSTTModel).Scan(&savedSetting); err != nil {
		t.Fatalf("app_settings missing: %v", err)
	}
	if savedSetting != `"custom:whisper-ar-v1-ct2"` {
		t.Fatalf("saved setting = %q, want %q", savedSetting, `"custom:whisper-ar-v1-ct2"`)
	}

	// 4. Activate with reprocess_scope="library" -> enqueues only that library's videos
	libID := "11111111-1111-1111-1111-111111111111"
	vid1 := "22222222-2222-2222-2222-222222222222"
	vid2 := "33333333-3333-3333-3333-333333333333"
	_, _ = db.Exec(`INSERT INTO videos (id, library_id) VALUES (?, ?), (?, ?)`, vid1, libID, vid2, "99999999-9999-9999-9999-999999999999")

	actLibBody := `{"reprocess_scope":"library","library_id":"` + libID + `"}`
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+regResp.ID+"/activate", strings.NewReader(actLibBody)), admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("activate library = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if len(enqueued) != 1 || !strings.HasPrefix(enqueued[0], "transcribe:"+vid1+":") {
		t.Fatalf("unexpected enqueued list: %v", enqueued)
	}

	// 5. List models & eval runs
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodGet, "/api/ml/models?kind=stt", nil), admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("list models = %d, want 200", rec.Code)
	}
	var listResp struct {
		Items []ModelRow `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Items) != 1 || listResp.Items[0].Status != "active" {
		t.Fatalf("unexpected models: %+v", listResp.Items)
	}

	evalSetID := "44444444-4444-4444-4444-444444444444"
	_, _ = db.Exec(
		`INSERT INTO eval_runs (id, eval_set_id, model_id, model_ref, metrics) VALUES (?, ?, ?, ?, ?)`,
		"55555555-5555-5555-5555-555555555555", evalSetID, regResp.ID, "custom:whisper-ar-v1-ct2", `{"wer_norm":0.07}`,
	)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodGet, "/api/ml/eval-runs?eval_set_id="+evalSetID, nil), admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("list eval-runs = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var runsResp struct {
		Items []EvalRunRow `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runsResp); err != nil {
		t.Fatal(err)
	}
	if len(runsResp.Items) != 1 || runsResp.Items[0].ModelRef != "custom:whisper-ar-v1-ct2" {
		t.Fatalf("unexpected eval runs: %+v", runsResp.Items)
	}
}
