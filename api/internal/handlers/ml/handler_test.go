package ml

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	_ "modernc.org/sqlite"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

func applyReal0242SQLite(t *testing.T, db *sql.DB) {
	t.Helper()
	migPath := filepath.Join("..", "..", "..", "..", "shared", "db", "migrations", "0242_ml_training.sqlite.sql")
	raw, err := os.ReadFile(migPath)
	if err != nil {
		t.Fatalf("read 0242 migration: %v", err)
	}
	upPart, _, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatal("0242 migration missing -- +goose Down")
	}
	for _, chunk := range strings.Split(upPart, "-- +goose StatementBegin") {
		body, _, hasEnd := strings.Cut(chunk, "-- +goose StatementEnd")
		if !hasEnd {
			continue
		}
		stmt := strings.TrimSpace(body)
		if stmt == "" {
			continue
		}
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("apply 0242 stmt failed: %v\n%s", err, stmt)
		}
	}
}

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		t.Fatal(err)
	}
	applyReal0242SQLite(t, db)
	for _, s := range []string{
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
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("aux table stmt failed: %v", err)
		}
	}
	return db
}

func makeModelBundleOnDisk(t *testing.T, root, slug, kind, runtime string, files map[string][]byte, extra map[string]any) (string, string) {
	t.Helper()
	dir := filepath.Join(root, slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fileMeta := map[string]map[string]any{}
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, rel := range keys {
		raw := files[rel]
		fp := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fp, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		hexSum := hex.EncodeToString(sum[:])
		fileMeta[rel] = map[string]any{"sha256": hexSum, "size_bytes": len(raw)}
		lines = append(lines, fmt.Sprintf("%s:%s:%d", rel, hexSum, len(raw)))
	}
	treeSum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	treeHex := hex.EncodeToString(treeSum[:])
	man := map[string]any{
		"schema_version": 1,
		"slug":           slug,
		"name":           "Model " + slug,
		"kind":           kind,
		"runtime":        runtime,
		"base_model":     "openai/whisper-large-v3-turbo",
		"files":          fileMeta,
	}
	for k, v := range extra {
		man[k] = v
	}
	rawMan, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, manifestFilename), rawMan, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, treeHex
}

func withPrincipal(req *http.Request, p *principal.Principal) *http.Request {
	if p == nil {
		return req
	}
	return req.WithContext(principal.WithPrincipal(req.Context(), p))
}

func TestMLModelsAuthRegisterABGateActivateAndEvalRuns(t *testing.T) {
	db := openTestDB(t)
	modelsRoot := filepath.Join(t.TempDir(), "custom")
	if err := os.MkdirAll(modelsRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	var enqueued []string
	h := &Handler{
		DB:         db,
		ModelsRoot: modelsRoot,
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

	// 2. RegisterModel rejects unverified/arbitrary paths and wrong embedding_dim / pickle weights
	arbitraryReq := httptest.NewRequest(http.MethodPost, "/api/ml/models", strings.NewReader(`{
		"slug":"arbitrary-model","kind":"stt","runtime":"ct2","local_path":"/etc/passwd","sha256_tree":"`+strings.Repeat("a", 64)+`"
	}`))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(arbitraryReq, admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("arbitrary local_path POST = %d (%s), want 400", rec.Code, rec.Body.String())
	}

	// A path written inside the root that climbs out of it ("<root>/../x") is refused before
	// the file system is touched.
	escapeReq := httptest.NewRequest(http.MethodPost, "/api/ml/models", strings.NewReader(fmt.Sprintf(
		`{"slug":"escape-model","kind":"stt","runtime":"ct2","local_path":%q,"sha256_tree":%q}`,
		filepath.Join(modelsRoot, "..", "escape-model"), strings.Repeat("a", 64))))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(escapeReq, admin))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "inside the custom models cache directory") {
		t.Fatalf("escaping local_path POST = %d (%s), want 400 naming the models directory", rec.Code, rec.Body.String())
	}

	badPickleDir, badPickleTree := makeModelBundleOnDisk(t, modelsRoot, "e5-pickle-bad", "embedding", "sentence_transformers", map[string][]byte{
		"config.json":       []byte(`{"hidden_size":384}`),
		"pytorch_model.bin": []byte("PICKLE"),
	}, map[string]any{"embedding_dim": 384})
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models", strings.NewReader(
		fmt.Sprintf(`{"slug":"e5-pickle-bad","kind":"embedding","runtime":"sentence_transformers","local_path":%q,"sha256_tree":%q}`, badPickleDir, badPickleTree),
	)), admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("pickle weights POST = %d (%s), want 400", rec.Code, rec.Body.String())
	}

	badDimDir, badDimTree := makeModelBundleOnDisk(t, modelsRoot, "e5-dim-768", "embedding", "sentence_transformers", map[string][]byte{
		"config.json":       []byte(`{"hidden_size":768}`),
		"model.safetensors": []byte("SAFE"),
	}, map[string]any{"embedding_dim": 768})
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models", strings.NewReader(
		fmt.Sprintf(`{"slug":"e5-dim-768","kind":"embedding","runtime":"sentence_transformers","local_path":%q,"sha256_tree":%q}`, badDimDir, badDimTree),
	)), admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong dim POST = %d (%s), want 400", rec.Code, rec.Body.String())
	}

	// 3. Valid on-disk STT bundle registers cleanly into real 0242 schema
	sttDir, sttTree := makeModelBundleOnDisk(t, modelsRoot, "whisper-ar-v1-ct2", "stt", "ct2", map[string][]byte{
		"config.json": []byte(`{"arch":"whisper"}`),
		"model.bin":   []byte("CT2WEIGHTS"),
	}, nil)
	validBody := fmt.Sprintf(`{
		"slug": "whisper-ar-v1-ct2",
		"name": "Whisper Arabic v1",
		"kind": "stt",
		"runtime": "ct2",
		"base_model": "openai/whisper-large-v3-turbo",
		"local_path": %q,
		"sha256_tree": %q
	}`, sttDir, sttTree)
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

	// 4. A/B gate: activation WITHOUT eval_runs fails 409 Conflict
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+regResp.ID+"/activate", strings.NewReader(`{}`)), admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("activate without eval_run = %d (%s), want 409", rec.Code, rec.Body.String())
	}

	// Seed eval_set + baseline + regressing candidate run -> still fails 409
	evalSetID := "44444444-4444-4444-4444-444444444444"
	baseRunID := "55555555-5555-5555-5555-555555555551"
	badCandRunID := "55555555-5555-5555-5555-555555555552"
	if _, err := db.Exec(`INSERT INTO eval_sets (id, name, kind) VALUES (?, 'ar-eval-v1', 'asr')`, evalSetID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO eval_runs (id, eval_set_id, model_ref, metrics, created_at) VALUES (?, ?, 'openai/whisper-large-v3-turbo', '{"wer_norm":0.10}', '2026-12-01T10:00:00Z')`, baseRunID, evalSetID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO eval_runs (id, eval_set_id, model_ref, custom_model_id, baseline_run_id, metrics, created_at) VALUES (?, ?, 'custom:whisper-ar-v1-ct2', ?, ?, '{"wer_norm":0.14,"delta":{"wer_norm":0.04}}', '2026-12-01T11:00:00Z')`, badCandRunID, evalSetID, regResp.ID, baseRunID); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+regResp.ID+"/activate", strings.NewReader(`{}`)), admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("activate with regressing eval_run = %d (%s), want 409", rec.Code, rec.Body.String())
	}

	// 5. Seed non-regressing candidate run -> activation succeeds, writes rules.transcription JSON object
	goodCandRunID := "55555555-5555-5555-5555-555555555553"
	if _, err := db.Exec(`INSERT INTO eval_runs (id, eval_set_id, model_ref, custom_model_id, baseline_run_id, metrics, created_at) VALUES (?, ?, 'custom:whisper-ar-v1-ct2', ?, ?, '{"wer_norm":0.07,"delta":{"wer_norm":-0.03}}', '2026-12-01T12:00:00Z')`, goodCandRunID, evalSetID, regResp.ID, baseRunID); err != nil {
		t.Fatal(err)
	}
	// Pre-populate rules.transcription with another field to confirm merge preserves existing rules.
	if _, err := db.Exec(`INSERT INTO app_settings (key, value) VALUES (?, '{"relisten_tries":8}')`, RulesKeyTranscription); err != nil {
		t.Fatal(err)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+regResp.ID+"/activate", strings.NewReader(`{}`)), admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("activate with passing eval_run = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if len(enqueued) != 0 {
		t.Fatalf("expected 0 enqueued jobs for default scope=none, got %v", enqueued)
	}
	var savedSetting string
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, RulesKeyTranscription).Scan(&savedSetting); err != nil {
		t.Fatalf("app_settings missing: %v", err)
	}
	var rulesObj map[string]any
	if err := json.Unmarshal([]byte(savedSetting), &rulesObj); err != nil {
		t.Fatal(err)
	}
	if rulesObj[RulesFieldCustomSTTModel] != "custom:whisper-ar-v1-ct2" {
		t.Fatalf("rules.transcription.custom_model = %v, want custom:whisper-ar-v1-ct2", rulesObj[RulesFieldCustomSTTModel])
	}
	if rulesObj["relisten_tries"] != float64(8) {
		t.Fatalf("existing rules.transcription field lost: %v", rulesObj)
	}
	var savedVer string
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = 'rules_version.transcription'`).Scan(&savedVer); err != nil {
		t.Fatalf("rules_version.transcription missing after activation: %v", err)
	}
	if !strings.Contains(savedVer, `"major"`) {
		t.Fatalf("unexpected rules_version.transcription: %s", savedVer)
	}

	// 6. Overwriting an active slug via POST /api/ml/models is refused with 409
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models", strings.NewReader(validBody)), admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("overwrite active slug = %d (%s), want 409", rec.Code, rec.Body.String())
	}

	// 7. Activate with reprocess_scope="library" -> enqueues only that library's videos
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
	var actLibResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &actLibResp)
	if actLibResp["reprocess_mode"] != "scoped_and_lazy" {
		t.Fatalf("activate library reprocess_mode = %v, want scoped_and_lazy", actLibResp["reprocess_mode"])
	}
	if len(enqueued) != 1 || !strings.HasPrefix(enqueued[0], "transcribe:"+vid1+":") {
		t.Fatalf("unexpected enqueued list: %v", enqueued)
	}

	// 8. Embedding model registers cleanly (for offline compare), but live activate/deactivate
	// return 409 embedder_activation_unsupported pointing at story 61.09 (even with force=true).
	embDir, embTree := makeModelBundleOnDisk(t, modelsRoot, "e5-ar-v1", "embedding", "sentence_transformers", map[string][]byte{
		"config.json":       []byte(`{"hidden_size":384}`),
		"model.safetensors": []byte("E5SAFE"),
	}, map[string]any{"embedding_dim": 384, "base_model": "intfloat/multilingual-e5-small"})
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models", strings.NewReader(
		fmt.Sprintf(`{"slug":"e5-ar-v1","kind":"embedding","runtime":"sentence_transformers","local_path":%q,"sha256_tree":%q}`, embDir, embTree),
	)), admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("register embedder = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	var embResp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &embResp)

	for _, body := range []string{`{}`, `{"force":true}`} {
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+embResp.ID+"/activate", strings.NewReader(body)), admin))
		if rec.Code != http.StatusConflict {
			t.Fatalf("activate embedder (%s) = %d (%s), want 409", body, rec.Code, rec.Body.String())
		}
		var errResp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("decode 409 body: %v", err)
		}
		if errResp["code"] != CodeEmbedderActivationUnsupported {
			t.Fatalf("embedder activate error code = %v, want %q", errResp["code"], CodeEmbedderActivationUnsupported)
		}
		if detail, _ := errResp["detail"].(string); !strings.Contains(detail, "61.09") {
			t.Fatalf("embedder activate detail = %q, want mention of story 61.09", detail)
		}
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+embResp.ID+"/deactivate", nil), admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("deactivate embedder = %d (%s), want 409", rec.Code, rec.Body.String())
	}
	var embDeactErr map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &embDeactErr)
	if embDeactErr["code"] != CodeEmbedderActivationUnsupported {
		t.Fatalf("embedder deactivate error code = %v, want %q", embDeactErr["code"], CodeEmbedderActivationUnsupported)
	}
	var embStatus string
	if err := db.QueryRow(`SELECT status FROM custom_models WHERE id = ?`, embResp.ID).Scan(&embStatus); err != nil {
		t.Fatalf("query embedder status: %v", err)
	}
	if embStatus != "imported" {
		t.Fatalf("embedder status changed to %q, want imported", embStatus)
	}

	// 8b. Deactivate active STT model -> resets rules.transcription.custom_model while preserving relisten_tries
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+regResp.ID+"/deactivate", nil), admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("deactivate STT = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var deactResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &deactResp)
	if deactResp["deactivated"] != true || deactResp["status"] != "evaluated" {
		t.Fatalf("deactivate response = %v, want deactivated=true status=evaluated", deactResp)
	}
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, RulesKeyTranscription).Scan(&savedSetting); err != nil {
		t.Fatalf("rules.transcription missing after deactivate: %v", err)
	}
	rulesObj = map[string]any{}
	_ = json.Unmarshal([]byte(savedSetting), &rulesObj)
	if _, stillSet := rulesObj[RulesFieldCustomSTTModel]; stillSet {
		t.Fatalf("rules.transcription.custom_model still present after deactivate: %v", rulesObj)
	}
	if rulesObj["relisten_tries"] != float64(8) {
		t.Fatalf("rules.transcription.relisten_tries lost after deactivate: %v", rulesObj)
	}
	// Second deactivate is idempotent
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+regResp.ID+"/deactivate", nil), admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("repeat deactivate = %d, want 200", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &deactResp)
	if deactResp["deactivated"] != false {
		t.Fatalf("repeat deactivate should report deactivated=false, got %v", deactResp)
	}

	// 8c. Corrupted rules.transcription JSON must fail activation rather than silently wiping rules.transcription
	_, _ = db.Exec(`UPDATE app_settings SET value = '{not-valid-json' WHERE key = ?`, RulesKeyTranscription)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+regResp.ID+"/activate", strings.NewReader(`{"force":true}`)), admin))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("activate over corrupted rules.transcription = %d (%s), want 500", rec.Code, rec.Body.String())
	}
	var rawAfter string
	_ = db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, RulesKeyTranscription).Scan(&rawAfter)
	if rawAfter != "{not-valid-json" {
		t.Fatalf("corrupted rules.transcription was overwritten: %q", rawAfter)
	}

	// Restore valid rules.transcription and re-activate STT so list assertion checks active state
	_, _ = db.Exec(`UPDATE app_settings SET value = '{"relisten_tries":8}' WHERE key = ?`, RulesKeyTranscription)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/ml/models/"+regResp.ID+"/activate", strings.NewReader(`{}`)), admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("re-activate STT = %d (%s), want 200", rec.Code, rec.Body.String())
	}

	// 9. List models & eval runs against real 0242 columns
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
	if len(listResp.Items) != 1 || listResp.Items[0].Status != "active" || listResp.Items[0].Name != "Whisper Arabic v1" {
		t.Fatalf("unexpected models: %+v", listResp.Items)
	}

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
	if len(runsResp.Items) != 3 || runsResp.Items[0].CustomModelID == nil {
		t.Fatalf("unexpected eval runs: %+v", runsResp.Items)
	}
}
