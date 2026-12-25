// Package ml serves home-admin endpoints for custom ML models and A/B eval runs (Epic 61, Story 61.08).
package ml

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/rules"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

const (
	// RulesKeyTranscription is the app_settings JSON object for rules.transcription.
	RulesKeyTranscription = "rules.transcription"
	// RulesFieldCustomSTTModel is the field inside rules.transcription holding "custom:<slug>".
	RulesFieldCustomSTTModel = "custom_model"

	// SettingKeyCustomSTTModel is the logical setting path reported in API responses.
	SettingKeyCustomSTTModel = RulesKeyTranscription + "." + RulesFieldCustomSTTModel

	// CodeEmbedderActivationUnsupported is returned with 409 Conflict when an operator attempts
	// to activate or deactivate a custom embedding model before story 61.09's side-table rollout.
	CodeEmbedderActivationUnsupported = "embedder_activation_unsupported"

	manifestFilename     = "maktaba-model.json"
	expectedEmbeddingDim = 384
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$`)

// EnqueueFunc enqueues one video for scoped re-transcription when an operator
// explicitly requests reprocess_scope="library" or "videos" on STT model activation.
type EnqueueFunc func(ctx context.Context, stage, videoID, reason string) error

// Handler serves /api/ml/* endpoints for home admins.
type Handler struct {
	DB         *sql.DB
	Enqueue    EnqueueFunc
	NowFunc    func() time.Time
	ModelsRoot string // override for custom models root directory (<cache>/custom); empty reads env/default
}

func (h *Handler) now() time.Time {
	if h.NowFunc != nil {
		return h.NowFunc().UTC()
	}
	return time.Now().UTC()
}

func (h *Handler) modelsRoot() (string, error) {
	if strings.TrimSpace(h.ModelsRoot) != "" {
		return filepath.Clean(h.ModelsRoot), nil
	}
	if env := strings.TrimSpace(os.Getenv("MAKTABA_MODEL_CACHE_DIR")); env != "" {
		return filepath.Join(env, "custom"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".maktaba", "models", "custom"), nil
}

// Mount registers all custom ML model and eval-run routes.
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/ml/models", h.ListModels)
	r.Post("/api/ml/models", h.RegisterModel)
	r.Post("/api/ml/models/{id}/activate", h.ActivateModel)
	r.Post("/api/ml/models/{id}/deactivate", h.DeactivateModel)
	r.Get("/api/ml/eval-runs", h.ListEvalRuns)
}

// Routes lists every route served by Handler.
var Routes = []struct{ Method, Path string }{
	{"GET", "/api/ml/models"},
	{"POST", "/api/ml/models"},
	{"POST", "/api/ml/models/{id}/activate"},
	{"POST", "/api/ml/models/{id}/deactivate"},
	{"GET", "/api/ml/eval-runs"},
}

func requireAdmin(w http.ResponseWriter, r *http.Request) (*principal.Principal, bool) {
	p := principal.FromContext(r.Context())
	if p == nil {
		httperror.Write(w, r, &httperror.Error{
			Type:   httperror.TypeUnauthorized,
			Title:  "unauthorized",
			Status: http.StatusUnauthorized,
			Detail: "sign in",
		})
		return nil, false
	}
	if !p.IsAdmin {
		httperror.Write(w, r, httperror.Forbidden(httperror.TypeForbidden, "only home admins manage ML models"))
		return nil, false
	}
	return p, true
}

// ModelRow is one custom_models record returned by GET /api/ml/models (matching migration 0242).
type ModelRow struct {
	ID          string          `json:"id"`
	Slug        string          `json:"slug"`
	Ref         string          `json:"ref"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	Runtime     string          `json:"runtime"`
	BaseModel   string          `json:"base_model"`
	LocalPath   string          `json:"local_path"`
	SHA256Tree  string          `json:"sha256_tree"`
	Status      string          `json:"status"`
	Manifest    json.RawMessage `json:"manifest"`
	ActivatedAt *string         `json:"activated_at,omitempty"`
	CreatedAt   string          `json:"created_at"`
}

// ListModels handles GET /api/ml/models.
func (h *Handler) ListModels(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	var (
		rows *sql.Rows
		err  error
	)
	const baseQuery = `SELECT id, slug, kind, runtime, name, base_model, local_path,
		manifest, sha256_tree, status, created_at, activated_at
		FROM custom_models`
	if kind != "" {
		if kind != "stt" && kind != "embedding" {
			httperror.Write(w, r, httperror.BadRequest("kind must be 'stt' or 'embedding'"))
			return
		}
		rows, err = h.DB.QueryContext(r.Context(), baseQuery+` WHERE kind = $1 ORDER BY created_at DESC`, kind)
	} else {
		rows, err = h.DB.QueryContext(r.Context(), baseQuery+` ORDER BY created_at DESC`)
	}
	if err != nil {
		httperror.Write(w, r, httperror.Internal("list custom models").Wrap(err))
		return
	}
	defer func() { _ = rows.Close() }()

	items := []ModelRow{}
	for rows.Next() {
		var m ModelRow
		var actAt sql.NullString
		var manRaw []byte
		if err := rows.Scan(
			&m.ID, &m.Slug, &m.Kind, &m.Runtime, &m.Name, &m.BaseModel, &m.LocalPath,
			&manRaw, &m.SHA256Tree, &m.Status, &m.CreatedAt, &actAt,
		); err != nil {
			httperror.Write(w, r, httperror.Internal("scan custom model").Wrap(err))
			return
		}
		m.Ref = "custom:" + m.Slug
		if actAt.Valid && actAt.String != "" {
			s := actAt.String
			m.ActivatedAt = &s
		}
		m.Manifest = nonEmptyJSON(manRaw, "{}")
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		httperror.Write(w, r, httperror.Internal("iterate custom models").Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// RegisterModelBody is POST /api/ml/models's payload.
type RegisterModelBody struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Runtime    string `json:"runtime"`
	BaseModel  string `json:"base_model"`
	LocalPath  string `json:"local_path"`
	SHA256Tree string `json:"sha256_tree"`
}

type diskManifestFile struct {
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

type diskManifest struct {
	SchemaVersion int                         `json:"schema_version"`
	Slug          string                      `json:"slug"`
	Name          string                      `json:"name"`
	Kind          string                      `json:"kind"`
	Runtime       string                      `json:"runtime"`
	BaseModel     string                      `json:"base_model"`
	EmbeddingDim  *int                        `json:"embedding_dim"`
	Files         map[string]diskManifestFile `json:"files"`
}

type verifiedDiskModel struct {
	ResolvedPath string
	Name         string
	BaseModel    string
	SHA256Tree   string
	ManifestJSON string
}

func (h *Handler) verifyModelOnDisk(body RegisterModelBody) (*verifiedDiskModel, error) {
	root, err := h.modelsRoot()
	if err != nil {
		return nil, fmt.Errorf("resolve custom models root: %w", err)
	}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("custom models root unavailable: %w", err)
	}
	// Refuse a path outside the models root before touching the file system at all: the
	// symlink-resolved check below then catches a link inside the root pointing out of it.
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve custom models root: %w", err)
	}
	absPath, err := filepath.Abs(body.LocalPath)
	if err != nil || !strings.HasPrefix(absPath, absRoot+string(filepath.Separator)) {
		return nil, errors.New("local_path must reside inside the custom models cache directory")
	}
	targetReal, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return nil, fmt.Errorf("local_path not found: %w", err)
	}
	relToRoot, err := filepath.Rel(rootReal, targetReal)
	if err != nil || relToRoot == "." || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return nil, errors.New("local_path must reside inside the custom models cache directory")
	}

	manifestPath := filepath.Join(targetReal, manifestFilename)
	rawBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("missing %s: %w", manifestFilename, err)
	}
	var man diskManifest
	if err := json.Unmarshal(rawBytes, &man); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", manifestFilename, err)
	}
	if man.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported schema_version %d (expected 1)", man.SchemaVersion)
	}
	if strings.TrimSpace(man.Slug) != body.Slug {
		return nil, fmt.Errorf("manifest slug %q does not match request slug %q", man.Slug, body.Slug)
	}
	if strings.TrimSpace(man.Kind) != body.Kind || strings.TrimSpace(man.Runtime) != body.Runtime {
		return nil, errors.New("manifest kind/runtime does not match request")
	}
	if len(man.Files) == 0 {
		return nil, errors.New("manifest files map must be non-empty")
	}

	keys := make([]string, 0, len(man.Files))
	fileSet := make(map[string]bool, len(man.Files))
	for k := range man.Files {
		keys = append(keys, k)
		fileSet[k] = true
	}
	sort.Strings(keys)

	// Reject pickle weight formats and enforce safetensors-only for MLX and SentenceTransformers.
	for _, rel := range keys {
		low := strings.ToLower(rel)
		if strings.HasSuffix(low, ".pkl") || strings.HasSuffix(low, ".pickle") ||
			strings.HasSuffix(low, ".pt") || strings.HasSuffix(low, ".pth") {
			return nil, fmt.Errorf("unsafe pickle weight file rejected: %q", rel)
		}
		if body.Runtime != "ct2" && (strings.HasSuffix(low, ".bin") || filepath.Base(low) == "pytorch_model.bin") {
			return nil, fmt.Errorf("pytorch/pickle binary weight file rejected: %q (safetensors required)", rel)
		}
	}
	switch body.Runtime {
	case "ct2":
		if !fileSet["config.json"] || !fileSet["model.bin"] {
			return nil, errors.New("ct2 model missing config.json or model.bin")
		}
	case "mlx":
		if !fileSet["config.json"] || !fileSet["weights.safetensors"] {
			return nil, errors.New("mlx model must include config.json and weights.safetensors")
		}
	case "sentence_transformers":
		if !fileSet["config.json"] || !fileSet["model.safetensors"] {
			return nil, errors.New("sentence_transformers model must include config.json and model.safetensors")
		}
	}

	canonicalLines := make([]string, 0, len(keys))
	for _, rel := range keys {
		if rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") || strings.ContainsRune(rel, 0) {
			return nil, fmt.Errorf("invalid relative path %q", rel)
		}
		clean := filepath.Clean(rel)
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("path traversal rejected: %q", rel)
		}
		fullPath := filepath.Join(targetReal, clean)
		resolvedFile, err := filepath.EvalSymlinks(fullPath)
		if err != nil {
			return nil, fmt.Errorf("declared file missing: %q", rel)
		}
		relCheck, err := filepath.Rel(targetReal, resolvedFile)
		if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("path escapes model directory: %q", rel)
		}

		info, err := os.Stat(resolvedFile)
		if err != nil || info.IsDir() {
			return nil, fmt.Errorf("declared file invalid: %q", rel)
		}
		want := man.Files[rel]
		wantSha := strings.ToLower(strings.TrimSpace(want.SHA256))
		if len(wantSha) != 64 || want.SizeBytes < 0 {
			return nil, fmt.Errorf("invalid metadata for %q", rel)
		}
		if info.Size() != want.SizeBytes {
			return nil, fmt.Errorf("size mismatch for %q: got %d want %d", rel, info.Size(), want.SizeBytes)
		}
		gotSha, err := sha256File(resolvedFile)
		if err != nil {
			return nil, fmt.Errorf("hash %q: %w", rel, err)
		}
		if gotSha != wantSha {
			return nil, fmt.Errorf("SHA-256 mismatch for %q", rel)
		}
		canonicalLines = append(canonicalLines, fmt.Sprintf("%s:%s:%d", rel, wantSha, want.SizeBytes))
	}

	if body.Kind == "embedding" {
		if err := verifyEmbeddingDim(targetReal, man.EmbeddingDim); err != nil {
			return nil, err
		}
	}

	sum := sha256.Sum256([]byte(strings.Join(canonicalLines, "\n")))
	computedTree := hex.EncodeToString(sum[:])
	if body.SHA256Tree != "" && body.SHA256Tree != computedTree {
		return nil, fmt.Errorf("sha256_tree mismatch: got %s, manifest tree is %s", body.SHA256Tree, computedTree)
	}

	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = strings.TrimSpace(man.Name)
	}
	if name == "" {
		name = body.Slug
	}
	baseModel := strings.TrimSpace(body.BaseModel)
	if baseModel == "" {
		baseModel = strings.TrimSpace(man.BaseModel)
	}

	// Keep the verified manifest JSON enriched with name and embedding_dim.
	rawMap := map[string]any{}
	_ = json.Unmarshal(rawBytes, &rawMap)
	rawMap["name"] = name
	if body.Kind == "embedding" {
		rawMap["embedding_dim"] = expectedEmbeddingDim
	}
	enrichedBytes, _ := json.Marshal(rawMap)

	return &verifiedDiskModel{
		ResolvedPath: targetReal,
		Name:         name,
		BaseModel:    baseModel,
		SHA256Tree:   computedTree,
		ManifestJSON: string(enrichedBytes),
	}, nil
}

func verifyEmbeddingDim(modelDir string, manifestDim *int) error {
	var configDim *int
	cfgBytes, err := os.ReadFile(filepath.Join(modelDir, "config.json"))
	if err == nil {
		var cfg struct {
			HiddenSize *int `json:"hidden_size"`
		}
		if json.Unmarshal(cfgBytes, &cfg) == nil && cfg.HiddenSize != nil {
			configDim = cfg.HiddenSize
		}
	}
	if manifestDim != nil && configDim != nil && *manifestDim != *configDim {
		return fmt.Errorf("embedding_dim mismatch: manifest=%d vs config.json hidden_size=%d", *manifestDim, *configDim)
	}
	dim := manifestDim
	if dim == nil {
		dim = configDim
	}
	if dim == nil {
		return fmt.Errorf("embedding model must declare embedding_dim=%d (or config.json hidden_size=%d)", expectedEmbeddingDim, expectedEmbeddingDim)
	}
	if *dim != expectedEmbeddingDim {
		return fmt.Errorf("unsupported embedding_dim=%d: segment_embeddings requires halfvec(%d)", *dim, expectedEmbeddingDim)
	}
	return nil
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RegisterModel handles POST /api/ml/models: cryptographically verifies local_path on disk
// against maktaba-model.json before inserting or updating custom_models.
func (h *Handler) RegisterModel(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var body RegisterModelBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httperror.Write(w, r, httperror.BadRequest("invalid JSON body"))
		return
	}
	body.Slug = strings.TrimSpace(body.Slug)
	body.Name = strings.TrimSpace(body.Name)
	body.Kind = strings.TrimSpace(body.Kind)
	body.Runtime = strings.TrimSpace(body.Runtime)
	body.LocalPath = strings.TrimSpace(body.LocalPath)
	body.SHA256Tree = strings.TrimSpace(strings.ToLower(body.SHA256Tree))

	if !slugRe.MatchString(body.Slug) {
		httperror.Write(w, r, httperror.BadRequest("invalid slug: must be lowercase alphanumeric/._- (3-64 chars)"))
		return
	}
	if !validKindRuntime(body.Kind, body.Runtime) {
		httperror.Write(w, r, httperror.BadRequest("incompatible kind and runtime"))
		return
	}
	if body.LocalPath == "" {
		httperror.Write(w, r, httperror.BadRequest("local_path is required"))
		return
	}
	if body.SHA256Tree != "" && len(body.SHA256Tree) != 64 {
		httperror.Write(w, r, httperror.BadRequest("sha256_tree must be a 64-char hex digest"))
		return
	}

	verified, err := h.verifyModelOnDisk(body)
	if err != nil {
		httperror.Write(w, r, httperror.BadRequest(err.Error()))
		return
	}

	var existingID, existingStatus string
	err = h.DB.QueryRowContext(r.Context(), `SELECT id, status FROM custom_models WHERE slug = $1`, body.Slug).
		Scan(&existingID, &existingStatus)
	nowStr := h.now().Format(time.RFC3339)

	if err == nil {
		if existingStatus == "active" {
			httperror.Write(w, r, httperror.Conflict(httperror.TypeConflict, "cannot overwrite active custom model; activate another model first"))
			return
		}
		if _, err := h.DB.ExecContext(r.Context(),
			`UPDATE custom_models
			 SET kind = $1, runtime = $2, name = $3, base_model = $4, local_path = $5,
			     manifest = $6, sha256_tree = $7, status = 'imported', activated_at = NULL
			 WHERE id = $8`,
			body.Kind, body.Runtime, verified.Name, verified.BaseModel, verified.ResolvedPath,
			verified.ManifestJSON, verified.SHA256Tree, existingID,
		); err != nil {
			httperror.Write(w, r, httperror.Internal("update custom model").Wrap(err))
			return
		}
		common.WriteJSON(w, r, http.StatusOK, map[string]any{
			"id":          existingID,
			"slug":        body.Slug,
			"name":        verified.Name,
			"ref":         "custom:" + body.Slug,
			"sha256_tree": verified.SHA256Tree,
			"status":      "imported",
		})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		httperror.Write(w, r, httperror.Internal("lookup custom model").Wrap(err))
		return
	}

	id := uuid.NewString()
	if _, err := h.DB.ExecContext(r.Context(),
		`INSERT INTO custom_models
		 (id, slug, kind, runtime, name, base_model, local_path, manifest, sha256_tree, status, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'imported', $10)`,
		id, body.Slug, body.Kind, body.Runtime, verified.Name, verified.BaseModel, verified.ResolvedPath,
		verified.ManifestJSON, verified.SHA256Tree, nowStr,
	); err != nil {
		httperror.Write(w, r, httperror.Internal("insert custom model").Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusCreated, map[string]any{
		"id":          id,
		"slug":        body.Slug,
		"name":        verified.Name,
		"ref":         "custom:" + body.Slug,
		"sha256_tree": verified.SHA256Tree,
		"status":      "imported",
	})
}

// ActivateModelBody is POST /api/ml/models/{id}/activate's payload.
//
// ReprocessScope defaults to "none", which enqueues no immediate re-processing jobs while
// still updating the stage input fingerprint so newly ingested videos and any later
// cascade/re-run use the newly activated model (reported as reprocess_mode="lazy").
// Passing "library" or "videos" additionally enqueues those targets immediately
// (reported as reprocess_mode="scoped_and_lazy").
type ActivateModelBody struct {
	ReprocessScope string   `json:"reprocess_scope"`
	LibraryID      string   `json:"library_id"`
	VideoIDs       []string `json:"video_ids"`
	Force          bool     `json:"force"`
}

func checkABGate(ctx context.Context, tx *sql.Tx, modelID, kind string) error {
	var candRaw, baseRaw []byte
	err := tx.QueryRowContext(ctx,
		`SELECT r.metrics, b.metrics
		 FROM eval_runs r
		 JOIN eval_runs b ON b.id = r.baseline_run_id
		 WHERE r.custom_model_id = $1 AND r.baseline_run_id IS NOT NULL
		 ORDER BY r.created_at DESC
		 LIMIT 1`,
		modelID,
	).Scan(&candRaw, &baseRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("activation requires a linked A/B eval_run against a baseline (or pass force: true)")
	}
	if err != nil {
		return fmt.Errorf("load eval_run for A/B gate: %w", err)
	}

	var candMap, baseMap map[string]any
	if err := json.Unmarshal(candRaw, &candMap); err != nil {
		return errors.New("candidate eval_run metrics JSON is invalid")
	}
	if err := json.Unmarshal(baseRaw, &baseMap); err != nil {
		return errors.New("baseline eval_run metrics JSON is invalid")
	}

	deltaMap, _ := candMap["delta"].(map[string]any)

	switch kind {
	case "stt":
		delta, ok := extractFloat(deltaMap, "wer_norm")
		if !ok {
			cVal, cOK := extractFloat(candMap, "wer_norm")
			bVal, bOK := extractFloat(baseMap, "wer_norm")
			if !cOK || !bOK {
				return errors.New("eval_run missing wer_norm comparison metrics (pass force: true to override)")
			}
			delta = cVal - bVal
		}
		if delta > 0 {
			return fmt.Errorf("candidate ASR model regresses wer_norm by %+.4f against baseline (pass force: true to override)", delta)
		}
		return nil
	default:
		return fmt.Errorf("unsupported model kind %q", kind)
	}
}

func extractFloat(m map[string]any, key string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	raw, ok := m[key]
	if !ok {
		return 0, false
	}
	f, ok := raw.(float64)
	return f, ok
}

func embedderActivationUnsupportedErr() *httperror.Error {
	return httperror.Conflict(
		httperror.TypeConflict,
		"live activation of custom embedding models is not yet supported; see story 61.09 for the side-table rollout",
	).With("code", CodeEmbedderActivationUnsupported)
}

// ActivateModel handles POST /api/ml/models/{id}/activate.
// Custom STT models require a linked non-regressing A/B eval_run against a baseline unless
// force=true, write rules.transcription.custom_model via the normal rules write path (version
// key, lock, validation), and default to reprocess_scope="none" (lazy: no immediate sweep;
// new videos and any later cascade use the new model). Custom embedding models return 409
// embedder_activation_unsupported (deferred to story 61.09's side-table rollout).
func (h *Handler) ActivateModel(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	if _, err := uuid.Parse(id); err != nil {
		httperror.Write(w, r, httperror.BadRequest("invalid model id"))
		return
	}

	var body ActivateModelBody
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httperror.Write(w, r, httperror.BadRequest("invalid JSON body"))
			return
		}
	}
	scope := strings.TrimSpace(body.ReprocessScope)
	if scope == "" {
		scope = "none"
	}
	switch scope {
	case "none":
	case "library":
		if _, err := uuid.Parse(strings.TrimSpace(body.LibraryID)); err != nil {
			httperror.Write(w, r, httperror.BadRequest("reprocess_scope='library' requires valid library_id"))
			return
		}
	case "videos":
		if len(body.VideoIDs) == 0 {
			httperror.Write(w, r, httperror.BadRequest("reprocess_scope='videos' requires non-empty video_ids"))
			return
		}
		for _, vid := range body.VideoIDs {
			if _, err := uuid.Parse(strings.TrimSpace(vid)); err != nil {
				httperror.Write(w, r, httperror.BadRequest("invalid video_id in video_ids"))
				return
			}
		}
	default:
		httperror.Write(w, r, httperror.BadRequest("reprocess_scope must be 'none', 'library', or 'videos'"))
		return
	}

	ctx := r.Context()
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("begin tx").Wrap(err))
		return
	}
	defer func() { _ = tx.Rollback() }()

	var slug, kind string
	if err := tx.QueryRowContext(ctx, `SELECT slug, kind FROM custom_models WHERE id = $1`, id).Scan(&slug, &kind); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httperror.Write(w, r, httperror.NotFound("custom model not found"))
			return
		}
		httperror.Write(w, r, httperror.Internal("load custom model").Wrap(err))
		return
	}

	if kind == "embedding" {
		httperror.Write(w, r, embedderActivationUnsupportedErr())
		return
	}
	if kind != "stt" {
		httperror.Write(w, r, httperror.BadRequest(fmt.Sprintf("unsupported model kind %q", kind)))
		return
	}

	if !body.Force {
		if err := checkABGate(ctx, tx, id, kind); err != nil {
			httperror.Write(w, r, httperror.Conflict(httperror.TypeConflict, err.Error()))
			return
		}
	}

	nowStr := h.now().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx,
		`UPDATE custom_models SET status = 'evaluated'
		 WHERE kind = $1 AND status = 'active' AND id <> $2`,
		kind, id,
	); err != nil {
		httperror.Write(w, r, httperror.Internal("deactivate prior model").Wrap(err))
		return
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE custom_models SET status = 'active', activated_at = $1 WHERE id = $2`,
		nowStr, id,
	); err != nil {
		httperror.Write(w, r, httperror.Internal("activate model").Wrap(err))
		return
	}

	ref := "custom:" + slug
	const (
		rulesSection = "transcription"
		rulesField   = RulesFieldCustomSTTModel
		settingKey   = SettingKeyCustomSTTModel
		stage        = "transcribe"
	)
	if err := rules.PatchInTx(ctx, tx, h.DB, rulesSection, map[string]any{rulesField: ref}, nil, h.now(), p.UserID); err != nil {
		httperror.Write(w, r, httperror.Internal("save active model setting").Wrap(err))
		return
	}

	if err := tx.Commit(); err != nil {
		httperror.Write(w, r, httperror.Internal("commit activation").Wrap(err))
		return
	}

	// Only enqueue scoped re-processing when explicitly requested.
	var targetVideos []string
	switch scope {
	case "videos":
		for _, v := range body.VideoIDs {
			targetVideos = append(targetVideos, strings.TrimSpace(v))
		}
	case "library":
		rows, err := h.DB.QueryContext(ctx, `SELECT id FROM videos WHERE library_id = $1`, strings.TrimSpace(body.LibraryID))
		if err != nil {
			httperror.Write(w, r, httperror.Internal("list library videos").Wrap(err))
			return
		}
		for rows.Next() {
			var vid string
			if err := rows.Scan(&vid); err == nil {
				targetVideos = append(targetVideos, vid)
			}
		}
		_ = rows.Close()
	}

	enqueued := 0
	reason := fmt.Sprintf("custom_model_activated:%s", slug)
	for _, vid := range targetVideos {
		if err := h.enqueueVideo(ctx, stage, vid, reason); err != nil {
			httperror.Write(w, r, httperror.Internal("enqueue scoped reprocess").Wrap(err))
			return
		}
		enqueued++
	}

	reprocessMode := "lazy"
	if scope != "none" {
		reprocessMode = "scoped_and_lazy"
	}

	common.WriteJSON(w, r, http.StatusOK, map[string]any{
		"id":              id,
		"slug":            slug,
		"ref":             ref,
		"kind":            kind,
		"setting_key":     settingKey,
		"forced":          body.Force,
		"reprocess_scope": scope,
		"reprocess_mode":  reprocessMode,
		"enqueued":        enqueued,
	})
}

// DeactivateModel handles POST /api/ml/models/{id}/deactivate: returns an active custom
// STT model from "active" to "evaluated" and resets rules.transcription.custom_model back
// to the built-in default via the normal rules path. Custom embedding models return 409
// embedder_activation_unsupported (deferred to story 61.09).
func (h *Handler) DeactivateModel(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	if _, err := uuid.Parse(id); err != nil {
		httperror.Write(w, r, httperror.BadRequest("invalid model id"))
		return
	}

	ctx := r.Context()
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("begin tx").Wrap(err))
		return
	}
	defer func() { _ = tx.Rollback() }()

	var slug, kind, status string
	if err := tx.QueryRowContext(ctx, `SELECT slug, kind, status FROM custom_models WHERE id = $1`, id).
		Scan(&slug, &kind, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httperror.Write(w, r, httperror.NotFound("custom model not found"))
			return
		}
		httperror.Write(w, r, httperror.Internal("load custom model").Wrap(err))
		return
	}

	if kind == "embedding" {
		httperror.Write(w, r, embedderActivationUnsupportedErr())
		return
	}
	if kind != "stt" {
		httperror.Write(w, r, httperror.BadRequest(fmt.Sprintf("unsupported model kind %q", kind)))
		return
	}

	ref := "custom:" + slug
	const (
		rulesSection = "transcription"
		rulesField   = RulesFieldCustomSTTModel
		settingKey   = SettingKeyCustomSTTModel
	)
	wasActive := status == "active"
	newStatus := status
	if wasActive {
		newStatus = "evaluated"
		if _, err := tx.ExecContext(ctx,
			`UPDATE custom_models SET status = 'evaluated', activated_at = NULL WHERE id = $1`, id,
		); err != nil {
			httperror.Write(w, r, httperror.Internal("deactivate model").Wrap(err))
			return
		}
		if err := rules.PatchInTx(ctx, tx, h.DB, rulesSection, nil, []string{rulesField}, h.now(), p.UserID); err != nil {
			httperror.Write(w, r, httperror.Internal("reset active model setting").Wrap(err))
			return
		}
	}

	if err := tx.Commit(); err != nil {
		httperror.Write(w, r, httperror.Internal("commit deactivation").Wrap(err))
		return
	}

	common.WriteJSON(w, r, http.StatusOK, map[string]any{
		"id":          id,
		"slug":        slug,
		"ref":         ref,
		"kind":        kind,
		"setting_key": settingKey,
		"status":      newStatus,
		"deactivated": wasActive,
	})
}

func (h *Handler) enqueueVideo(ctx context.Context, stage, videoID, reason string) error {
	if h.Enqueue != nil {
		return h.Enqueue(ctx, stage, videoID, reason)
	}
	_, err := queues.Enqueue(ctx, h.DB, queues.EnqueueParams{
		SubjectKind: queues.KindVideo,
		SubjectID:   videoID,
		Stage:       stage,
		Reason:      queues.ReasonFor(ctx, reason, nil),
	})
	return err
}

// EvalRunRow is one eval_runs row returned by GET /api/ml/eval-runs (matching migration 0242).
type EvalRunRow struct {
	ID            string          `json:"id"`
	EvalSetID     string          `json:"eval_set_id"`
	CustomModelID *string         `json:"custom_model_id,omitempty"`
	ModelRef      string          `json:"model_ref"`
	BaselineRunID *string         `json:"baseline_run_id,omitempty"`
	Metrics       json.RawMessage `json:"metrics"`
	PerStratum    json.RawMessage `json:"per_stratum"`
	SampleDiffs   json.RawMessage `json:"sample_diffs"`
	CreatedAt     string          `json:"created_at"`
}

// ListEvalRuns handles GET /api/ml/eval-runs.
func (h *Handler) ListEvalRuns(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	evalSetID := strings.TrimSpace(r.URL.Query().Get("eval_set_id"))
	limit, qErr := common.QueryInt(r, "limit", 50)
	if qErr != nil {
		httperror.Write(w, r, qErr)
		return
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}

	var (
		rows *sql.Rows
		err  error
	)
	const baseQuery = `SELECT id, eval_set_id, custom_model_id, model_ref, baseline_run_id,
		metrics, per_stratum, sample_diffs, created_at
		FROM eval_runs`
	if evalSetID != "" {
		if _, err := uuid.Parse(evalSetID); err != nil {
			httperror.Write(w, r, httperror.BadRequest("invalid eval_set_id"))
			return
		}
		rows, err = h.DB.QueryContext(r.Context(), baseQuery+` WHERE eval_set_id = $1 ORDER BY created_at DESC LIMIT $2`, evalSetID, limit)
	} else {
		rows, err = h.DB.QueryContext(r.Context(), baseQuery+` ORDER BY created_at DESC LIMIT $1`, limit)
	}
	if err != nil {
		httperror.Write(w, r, httperror.Internal("list eval runs").Wrap(err))
		return
	}
	defer func() { _ = rows.Close() }()

	items := []EvalRunRow{}
	for rows.Next() {
		var row EvalRunRow
		var modelID, baseID sql.NullString
		var metricsRaw, stratumRaw, diffsRaw []byte
		if err := rows.Scan(
			&row.ID, &row.EvalSetID, &modelID, &row.ModelRef, &baseID,
			&metricsRaw, &stratumRaw, &diffsRaw, &row.CreatedAt,
		); err != nil {
			httperror.Write(w, r, httperror.Internal("scan eval run").Wrap(err))
			return
		}
		if modelID.Valid && modelID.String != "" {
			s := modelID.String
			row.CustomModelID = &s
		}
		if baseID.Valid && baseID.String != "" {
			s := baseID.String
			row.BaselineRunID = &s
		}
		row.Metrics = nonEmptyJSON(metricsRaw, "{}")
		row.PerStratum = nonEmptyJSON(stratumRaw, "{}")
		row.SampleDiffs = nonEmptyJSON(diffsRaw, "[]")
		items = append(items, row)
	}
	if err := rows.Err(); err != nil {
		httperror.Write(w, r, httperror.Internal("iterate eval runs").Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func validKindRuntime(kind, runtime string) bool {
	switch kind {
	case "stt":
		return runtime == "ct2" || runtime == "mlx"
	case "embedding":
		return runtime == "sentence_transformers"
	default:
		return false
	}
}

func nonEmptyJSON(b []byte, fallback string) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage(fallback)
	}
	return json.RawMessage(b)
}
