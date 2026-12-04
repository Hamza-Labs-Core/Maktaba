package review

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// RuleRow is one learned correction_rules row (Epic 61, story 61.03).
type RuleRow struct {
	ID        string    `json:"id"`
	Scope     string    `json:"scope"`
	ScopeID   *string   `json:"scope_id"`
	Language  string    `json:"language"`
	Wrong     string    `json:"wrong"`
	WrongKey  string    `json:"wrong_key"`
	RightText string    `json:"right_text"`
	MatchMode string    `json:"match_mode"`
	Action    string    `json:"action"`
	Enabled   bool      `json:"enabled"`
	Hits      int       `json:"hits"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RuleBody creates or updates a correction rule.
type RuleBody struct {
	Scope     string `json:"scope"`
	ScopeID   string `json:"scope_id"`
	Language  string `json:"language"`
	Wrong     string `json:"wrong"`
	RightText string `json:"right_text"`
	MatchMode string `json:"match_mode"`
	Action    string `json:"action"`
	Enabled   *bool  `json:"enabled"`
}

func (b *RuleBody) validate() (string, string) {
	b.Wrong = strings.TrimSpace(b.Wrong)
	b.RightText = strings.TrimSpace(b.RightText)
	if b.Scope == "" {
		b.Scope = "global"
	}
	if b.Language == "" {
		b.Language = "ar"
	}
	if b.MatchMode == "" {
		b.MatchMode = "folded"
	}
	if b.Action == "" {
		b.Action = "suggest"
	}
	switch {
	case b.Wrong == "":
		return "wrong", "required"
	case b.RightText == "":
		return "right_text", "required"
	case !in([]string{"global", "library", "channel", "speaker"}, b.Scope):
		return "scope", "global, library, channel or speaker"
	case b.Scope == "global" && b.ScopeID != "":
		return "scope_id", "must be empty for global scope"
	case b.Scope != "global":
		if _, err := uuid.Parse(b.ScopeID); err != nil {
			return "scope_id", "a UUID is required for scoped rules"
		}
	}
	if b.MatchMode != "exact" && b.MatchMode != "folded" {
		return "match_mode", "exact or folded"
	}
	if b.Action != "suggest" && b.Action != "auto_apply" {
		return "action", "suggest or auto_apply"
	}
	return "", ""
}

func (b RuleBody) scopeIDParam() any {
	if b.Scope == "global" {
		return nil
	}
	return b.ScopeID
}

// ListRules implements GET /api/review/rules.
func (h *Handler) ListRules(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate(w, r); !ok {
		return
	}
	q := r.URL.Query()
	where, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	for _, f := range []string{"scope", "language", "action"} {
		if v := q.Get(f); v != "" {
			add(f+" = $%d", v)
		}
	}
	if v := q.Get("enabled"); v == "true" || v == "false" {
		add("enabled = $%d", v == "true")
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		add("(wrong ILIKE '%%' || $%[1]d || '%%' OR right_text ILIKE '%%' || $%[1]d || '%%' OR wrong_key = $%[2]d)", v)
		args = append(args, Key(v))
	}
	rows, err := h.DB.QueryContext(r.Context(), `SELECT id::text, scope, scope_id::text, language, wrong, wrong_key,
		right_text, match_mode, action, enabled, hits, created_at, updated_at
		FROM correction_rules WHERE `+strings.Join(where, " AND ")+` ORDER BY hits DESC, created_at DESC LIMIT 500`, args...)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("rules").Wrap(err))
		return
	}
	defer func() { _ = rows.Close() }()
	out := []RuleRow{}
	for rows.Next() {
		var row RuleRow
		if err := rows.Scan(&row.ID, &row.Scope, &row.ScopeID, &row.Language, &row.Wrong, &row.WrongKey,
			&row.RightText, &row.MatchMode, &row.Action, &row.Enabled, &row.Hits, &row.CreatedAt, &row.UpdatedAt); err != nil {
			httperror.Write(w, r, httperror.Internal("rules").Wrap(err))
			return
		}
		out = append(out, row)
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"items": out})
}

// CreateRule implements POST /api/review/rules.
func (h *Handler) CreateRule(w http.ResponseWriter, r *http.Request) {
	p, ok := gate(w, r)
	if !ok {
		return
	}
	var b RuleBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		httperror.Write(w, r, httperror.BadRequest("a JSON body").With("code", "bad_body"))
		return
	}
	if field, why := b.validate(); field != "" {
		httperror.Write(w, r, httperror.BadRequest(field+": "+why).With("code", "invalid").With("field", field))
		return
	}
	enabled := true
	if b.Enabled != nil {
		enabled = *b.Enabled
	}
	id := uuid.NewString()
	key := Key(b.Wrong)
	if _, err := h.DB.ExecContext(r.Context(), `INSERT INTO correction_rules
		(id, scope, scope_id, language, wrong, wrong_key, right_text, match_mode, action, enabled, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		id, b.Scope, b.scopeIDParam(), b.Language, b.Wrong, key, b.RightText, b.MatchMode, b.Action, enabled, nullable(p.UserID)); err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			httperror.Write(w, r, httperror.Conflict("", "rule already exists"))
			return
		}
		httperror.Write(w, r, httperror.Internal("create rule").Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusCreated, map[string]any{"id": id, "wrong_key": key})
}

// UpdateRule implements PUT /api/review/rules/{id}.
func (h *Handler) UpdateRule(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate(w, r); !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		httperror.Write(w, r, httperror.NotFound("rule"))
		return
	}
	var b struct {
		RightText *string `json:"right_text"`
		MatchMode *string `json:"match_mode"`
		Action    *string `json:"action"`
		Enabled   *bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		httperror.Write(w, r, httperror.BadRequest("a JSON body"))
		return
	}
	if b.MatchMode != nil && *b.MatchMode != "exact" && *b.MatchMode != "folded" {
		httperror.Write(w, r, httperror.BadRequest("match_mode: exact or folded"))
		return
	}
	if b.Action != nil && *b.Action != "suggest" && *b.Action != "auto_apply" {
		httperror.Write(w, r, httperror.BadRequest("action: suggest or auto_apply"))
		return
	}
	var rt any
	if b.RightText != nil {
		trimmed := strings.TrimSpace(*b.RightText)
		if trimmed == "" {
			httperror.Write(w, r, httperror.BadRequest("right_text cannot be empty"))
			return
		}
		rt = trimmed
	}
	res, err := h.DB.ExecContext(r.Context(), `UPDATE correction_rules SET
		right_text = COALESCE($2, right_text),
		match_mode = COALESCE($3, match_mode),
		action = COALESCE($4, action),
		enabled = COALESCE($5, enabled),
		updated_at = now()
		WHERE id = $1`, id, rt, b.MatchMode, b.Action, b.Enabled)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("update rule").Wrap(err))
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httperror.Write(w, r, httperror.NotFound("rule"))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"id": id})
}

// DeleteRule implements DELETE /api/review/rules/{id}.
func (h *Handler) DeleteRule(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate(w, r); !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		httperror.Write(w, r, httperror.NotFound("rule"))
		return
	}
	res, err := h.DB.ExecContext(r.Context(), `DELETE FROM correction_rules WHERE id = $1`, id)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("delete rule").Wrap(err))
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httperror.Write(w, r, httperror.NotFound("rule"))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"deleted": id})
}
