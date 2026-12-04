// Package ml serves home-admin endpoints for custom ML models and A/B eval runs (Epic 61, Story 61.08).
package ml

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

const (
	// SettingKeyCustomSTTModel stores the active custom STT model ref ("custom:<slug>").
	SettingKeyCustomSTTModel = "rules.transcription.custom_model"
	// SettingKeyCustomEmbedModel stores the active custom search embedder ref ("custom:<slug>").
	SettingKeyCustomEmbedModel = "rules.search.custom_embed_model"
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$`)

// EnqueueFunc enqueues one video for scoped re-transcription or re-indexing when an operator
// explicitly requests reprocess_scope="library" or "videos" on model activation.
type EnqueueFunc func(ctx context.Context, stage, videoID, reason string) error

// Handler serves /api/ml/* endpoints for home admins.
type Handler struct {
	DB      *sql.DB
	Enqueue EnqueueFunc
	NowFunc func() time.Time
}

func (h *Handler) now() time.Time {
	if h.NowFunc != nil {
		return h.NowFunc().UTC()
	}
	return time.Now().UTC()
}

// Mount registers all custom ML model and eval-run routes.
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/ml/models", h.ListModels)
	r.Post("/api/ml/models", h.RegisterModel)
	r.Post("/api/ml/models/{id}/activate", h.ActivateModel)
	r.Get("/api/ml/eval-runs", h.ListEvalRuns)
}

// Routes lists every route served by Handler.
var Routes = []struct{ Method, Path string }{
	{"GET", "/api/ml/models"},
	{"POST", "/api/ml/models"},
	{"POST", "/api/ml/models/{id}/activate"},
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

// ModelRow is one custom_models record returned by GET /api/ml/models.
type ModelRow struct {
	ID                    string          `json:"id"`
	Slug                  string          `json:"slug"`
	Ref                   string          `json:"ref"`
	Kind                  string          `json:"kind"`
	Runtime               string          `json:"runtime"`
	BaseModel             string          `json:"base_model"`
	LocalPath             string          `json:"local_path"`
	SHA256Tree            string          `json:"sha256_tree"`
	DatasetManifestSHA256 *string         `json:"dataset_manifest_sha256,omitempty"`
	Status                string          `json:"status"`
	EvalMetrics           json.RawMessage `json:"eval_metrics"`
	Manifest              json.RawMessage `json:"manifest"`
	ActivatedAt           *string         `json:"activated_at,omitempty"`
	CreatedAt             string          `json:"created_at"`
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
	const baseQuery = `SELECT id, slug, kind, runtime, base_model, local_path, sha256_tree,
		dataset_manifest_sha256, status, eval_metrics, manifest, activated_at, created_at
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
		var dsSha, actAt sql.NullString
		var evalRaw, manRaw []byte
		if err := rows.Scan(
			&m.ID, &m.Slug, &m.Kind, &m.Runtime, &m.BaseModel, &m.LocalPath, &m.SHA256Tree,
			&dsSha, &m.Status, &evalRaw, &manRaw, &actAt, &m.CreatedAt,
		); err != nil {
			httperror.Write(w, r, httperror.Internal("scan custom model").Wrap(err))
			return
		}
		m.Ref = "custom:" + m.Slug
		if dsSha.Valid && dsSha.String != "" {
			s := dsSha.String
			m.DatasetManifestSHA256 = &s
		}
		if actAt.Valid && actAt.String != "" {
			s := actAt.String
			m.ActivatedAt = &s
		}
		m.EvalMetrics = nonEmptyJSON(evalRaw, "{}")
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
	Slug                  string          `json:"slug"`
	Kind                  string          `json:"kind"`
	Runtime               string          `json:"runtime"`
	BaseModel             string          `json:"base_model"`
	LocalPath             string          `json:"local_path"`
	SHA256Tree            string          `json:"sha256_tree"`
	DatasetManifestSHA256 string          `json:"dataset_manifest_sha256"`
	EvalMetrics           json.RawMessage `json:"eval_metrics"`
	Manifest              json.RawMessage `json:"manifest"`
}

// RegisterModel handles POST /api/ml/models: registers or updates a verified custom model manifest.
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
	if body.LocalPath == "" || len(body.SHA256Tree) != 64 {
		httperror.Write(w, r, httperror.BadRequest("local_path and 64-char sha256_tree are required"))
		return
	}

	evalJSON := string(nonEmptyJSON(body.EvalMetrics, "{}"))
	manJSON := string(nonEmptyJSON(body.Manifest, "{}"))
	var dsSha any
	if strings.TrimSpace(body.DatasetManifestSHA256) != "" {
		dsSha = strings.TrimSpace(body.DatasetManifestSHA256)
	}

	var existingID string
	err := h.DB.QueryRowContext(r.Context(), `SELECT id FROM custom_models WHERE slug = $1`, body.Slug).Scan(&existingID)
	nowStr := h.now().Format(time.RFC3339)

	if err == nil {
		if _, err := h.DB.ExecContext(r.Context(),
			`UPDATE custom_models SET kind = $1, runtime = $2, base_model = $3, local_path = $4,
			 sha256_tree = $5, dataset_manifest_sha256 = $6, eval_metrics = $7, manifest = $8,
			 updated_at = $9 WHERE id = $10`,
			body.Kind, body.Runtime, body.BaseModel, body.LocalPath,
			body.SHA256Tree, dsSha, evalJSON, manJSON, nowStr, existingID,
		); err != nil {
			httperror.Write(w, r, httperror.Internal("update custom model").Wrap(err))
			return
		}
		common.WriteJSON(w, r, http.StatusOK, map[string]any{
			"id":     existingID,
			"slug":   body.Slug,
			"ref":    "custom:" + body.Slug,
			"status": "updated",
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
		 (id, slug, kind, runtime, base_model, local_path, sha256_tree,
		  dataset_manifest_sha256, status, eval_metrics, manifest, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'imported', $9, $10, $11, $11)`,
		id, body.Slug, body.Kind, body.Runtime, body.BaseModel, body.LocalPath, body.SHA256Tree,
		dsSha, evalJSON, manJSON, nowStr,
	); err != nil {
		httperror.Write(w, r, httperror.Internal("insert custom model").Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusCreated, map[string]any{
		"id":     id,
		"slug":   body.Slug,
		"ref":    "custom:" + body.Slug,
		"status": "imported",
	})
}

// ActivateModelBody is POST /api/ml/models/{id}/activate's payload.
type ActivateModelBody struct {
	ReprocessScope string   `json:"reprocess_scope"`
	LibraryID      string   `json:"library_id"`
	VideoIDs       []string `json:"video_ids"`
}

// ActivateModel handles POST /api/ml/models/{id}/activate.
// Defaults to reprocess_scope="none" so activating a model NEVER triggers an unintended
// full-library re-transcription or re-indexing sweep.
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

	nowStr := h.now().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx,
		`UPDATE custom_models SET status = 'evaluated', updated_at = $1
		 WHERE kind = $2 AND status = 'active' AND id <> $3`,
		nowStr, kind, id,
	); err != nil {
		httperror.Write(w, r, httperror.Internal("deactivate prior model").Wrap(err))
		return
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE custom_models SET status = 'active', activated_at = $1, updated_at = $1 WHERE id = $2`,
		nowStr, id,
	); err != nil {
		httperror.Write(w, r, httperror.Internal("activate model").Wrap(err))
		return
	}

	ref := "custom:" + slug
	settingKey := SettingKeyCustomSTTModel
	stage := "transcribe"
	if kind == "embedding" {
		settingKey = SettingKeyCustomEmbedModel
		stage = "index"
	}
	refJSON, _ := json.Marshal(ref)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO app_settings (key, value, updated_at, updated_by)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by`,
		settingKey, string(refJSON), nowStr, p.UserID,
	); err != nil {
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

	common.WriteJSON(w, r, http.StatusOK, map[string]any{
		"id":              id,
		"slug":            slug,
		"ref":             ref,
		"kind":            kind,
		"setting_key":     settingKey,
		"reprocess_scope": scope,
		"enqueued":        enqueued,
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

// EvalRunRow is one eval_runs row returned by GET /api/ml/eval-runs.
type EvalRunRow struct {
	ID            string          `json:"id"`
	EvalSetID     string          `json:"eval_set_id"`
	ModelID       *string         `json:"model_id,omitempty"`
	ModelRef      string          `json:"model_ref"`
	BaselineRunID *string         `json:"baseline_run_id,omitempty"`
	Metrics       json.RawMessage `json:"metrics"`
	PerStratum    json.RawMessage `json:"per_stratum"`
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
	const baseQuery = `SELECT id, eval_set_id, model_id, model_ref, baseline_run_id, metrics, per_stratum, created_at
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
		var metricsRaw, stratumRaw []byte
		if err := rows.Scan(
			&row.ID, &row.EvalSetID, &modelID, &row.ModelRef, &baseID,
			&metricsRaw, &stratumRaw, &row.CreatedAt,
		); err != nil {
			httperror.Write(w, r, httperror.Internal("scan eval run").Wrap(err))
			return
		}
		if modelID.Valid && modelID.String != "" {
			s := modelID.String
			row.ModelID = &s
		}
		if baseID.Valid && baseID.String != "" {
			s := baseID.String
			row.BaselineRunID = &s
		}
		row.Metrics = nonEmptyJSON(metricsRaw, "{}")
		row.PerStratum = nonEmptyJSON(stratumRaw, "{}")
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
