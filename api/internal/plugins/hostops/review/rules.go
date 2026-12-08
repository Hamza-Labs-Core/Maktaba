package review

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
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
	if b.Action == "" {
		b.Action = "suggest"
	}
	if b.MatchMode == "" {
		if b.Action == "auto_apply" {
			b.MatchMode = "exact"
		} else {
			b.MatchMode = "folded"
		}
	}
	switch {
	case b.Wrong == "":
		return "wrong", "required"
	case b.RightText == "":
		return "right_text", "required"
	case !oneOf([]string{"global", "library", "channel", "speaker"}, b.Scope):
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
	if b.Action == "auto_apply" && b.MatchMode != "exact" {
		return "match_mode", "auto_apply rules require exact match_mode to avoid Arabic homograph collisions"
	}
	return "", ""
}

func (b RuleBody) scopeIDParam() any {
	if b.Scope == "global" {
		return nil
	}
	return b.ScopeID
}

// ruleLibrary is the library a rule of scope and scopeID touches: its library for a
// library rule, AdminOnly for a global, channel or speaker rule (and for a scope the op
// refuses itself, which only an admin reaches).
func ruleLibrary(scope, scopeID string) []uuid.UUID {
	if scope == "" {
		scope = "global"
	}
	if scope == "library" {
		if u, err := uuid.Parse(scopeID); err == nil {
			return []uuid.UUID{u}
		}
	}
	return []uuid.UUID{AdminOnly}
}

// RulesIn is review.rules_list's input (GET /api/review/rules's query).
type RulesIn struct {
	Scope    string `json:"scope"`
	Language string `json:"language"`
	Action   string `json:"action"`
	Enabled  string `json:"enabled"`
	Q        string `json:"q"`
}

// Rules is review.rules_list: by hits. A reviewer who is not an admin sees only the
// library rules of their libraries; global, channel and speaker rules are an admin's.
func (s *Service) Rules(ctx context.Context, c *hostops.Caller, in *RulesIn) (any, error) {
	where, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	for _, f := range []struct{ name, val string }{{"scope", in.Scope}, {"language", in.Language}, {"action", in.Action}} {
		if f.val != "" {
			add(f.name+" = $%d", f.val)
		}
	}
	if in.Enabled == "true" || in.Enabled == "false" {
		add("enabled = $%d", in.Enabled == "true")
	}
	if set, ok := scoped(c); ok {
		where = append(where, "scope = 'library'")
		add("scope_id::text = ANY($%d)", set)
	}
	if v := strings.TrimSpace(in.Q); v != "" {
		args = append(args, v, FoldKey(v))
		where = append(where, fmt.Sprintf("(wrong ILIKE '%%' || $%d || '%%' OR right_text ILIKE '%%' || $%d || '%%' OR wrong_key = $%d)",
			len(args)-1, len(args)-1, len(args)))
	}
	rows, err := c.DB.QueryContext(ctx, `SELECT id::text, scope, scope_id::text, language, wrong, wrong_key,
		right_text, match_mode, action, enabled, hits, created_at, updated_at
		FROM correction_rules WHERE `+strings.Join(where, " AND ")+` ORDER BY hits DESC, created_at DESC LIMIT 500`, args...)
	if err != nil {
		return nil, httperror.Internal("rules").Wrap(err)
	}
	defer func() { _ = rows.Close() }()
	out := []RuleRow{}
	for rows.Next() {
		var row RuleRow
		if err := rows.Scan(&row.ID, &row.Scope, &row.ScopeID, &row.Language, &row.Wrong, &row.WrongKey,
			&row.RightText, &row.MatchMode, &row.Action, &row.Enabled, &row.Hits, &row.CreatedAt, &row.UpdatedAt); err != nil {
			return nil, httperror.Internal("rules").Wrap(err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, httperror.Internal("rules").Wrap(err)
	}
	return map[string]any{"items": out}, nil
}

func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return true
	}
	return strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "UNIQUE constraint")
}

// RuleCreate is review.rule_create (POST /api/review/rules): validated (RuleBody.validate),
// keyed with FoldKey. Its undo deletes it.
func (s *Service) RuleCreate(ctx context.Context, c *hostops.Caller, b *RuleBody) (any, any, error) {
	if field, why := b.validate(); field != "" {
		return nil, nil, httperror.BadRequest(field+": "+why).With("code", "invalid").With("field", field)
	}
	enabled := true
	if b.Enabled != nil {
		enabled = *b.Enabled
	}
	id := uuid.NewString()
	key := FoldKey(b.Wrong)
	// a savepoint, so a duplicate leaves the op's transaction usable for its answer
	if _, err := c.Tx.ExecContext(ctx, "SAVEPOINT sp_rule"); err != nil {
		return nil, nil, httperror.Internal("savepoint").Wrap(err)
	}
	if _, err := c.Tx.ExecContext(ctx, `INSERT INTO correction_rules
		(id, scope, scope_id, language, wrong, wrong_key, right_text, match_mode, action, enabled, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		id, b.Scope, b.scopeIDParam(), b.Language, b.Wrong, key, b.RightText, b.MatchMode, b.Action, enabled, nullable(c.UserID)); err != nil {
		_, _ = c.Tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_rule")
		if isUniqueViolation(err) {
			return nil, nil, httperror.Conflict("", "rule already exists")
		}
		return nil, nil, httperror.Internal("create rule").Wrap(err)
	}
	c.Note([]string{id}, map[string]int{"rules": 1})
	return map[string]any{"id": id, "wrong_key": key}, map[string]any{"id": id}, nil
}

// RuleUpdateIn is review.rule_update's input (PUT /api/review/rules/{id}).
type RuleUpdateIn struct {
	ID        string  `json:"id"`
	RightText *string `json:"right_text"`
	MatchMode *string `json:"match_mode"`
	Action    *string `json:"action"`
	Enabled   *bool   `json:"enabled"`
}

// ruleIDLibrary is the library an op on a rule touches.
func ruleIDLibrary(ctx context.Context, db *sql.DB, id string) ([]uuid.UUID, error) {
	if _, err := uuid.Parse(id); err != nil {
		return []uuid.UUID{}, nil
	}
	var scope string
	var scopeID sql.NullString
	err := db.QueryRowContext(ctx, `SELECT scope, scope_id::text FROM correction_rules WHERE id = $1`, id).Scan(&scope, &scopeID)
	if errors.Is(err, sql.ErrNoRows) {
		return []uuid.UUID{}, nil
	}
	if err != nil {
		return nil, err
	}
	return ruleLibrary(scope, scopeID.String), nil
}

// RuleUpdate is review.rule_update.
func (s *Service) RuleUpdate(ctx context.Context, c *hostops.Caller, b *RuleUpdateIn) (any, any, error) {
	id := b.ID
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil, httperror.NotFound("rule")
	}
	if b.MatchMode != nil && *b.MatchMode != "exact" && *b.MatchMode != "folded" {
		return nil, nil, httperror.BadRequest("match_mode: exact or folded")
	}
	if b.Action != nil && *b.Action != "suggest" && *b.Action != "auto_apply" {
		return nil, nil, httperror.BadRequest("action: suggest or auto_apply")
	}
	var rt any
	if b.RightText != nil {
		trimmed := strings.TrimSpace(*b.RightText)
		if trimmed == "" {
			return nil, nil, httperror.BadRequest("right_text cannot be empty")
		}
		rt = trimmed
	}
	var curMode, curAction string
	if err := c.Tx.QueryRowContext(ctx,
		`SELECT match_mode, action FROM correction_rules WHERE id = $1`, id).
		Scan(&curMode, &curAction); errors.Is(err, sql.ErrNoRows) {
		return nil, nil, httperror.NotFound("rule")
	} else if err != nil {
		return nil, nil, httperror.Internal("load rule").Wrap(err)
	}
	effMode, effAction := curMode, curAction
	if b.MatchMode != nil {
		effMode = *b.MatchMode
	}
	if b.Action != nil {
		effAction = *b.Action
	}
	if effAction == "auto_apply" && effMode != "exact" {
		return nil, nil, httperror.BadRequest("match_mode: auto_apply rules require exact match_mode to avoid Arabic homograph collisions").
			With("code", "invalid").With("field", "match_mode")
	}
	if _, err := c.Tx.ExecContext(ctx, "SAVEPOINT sp_rule"); err != nil {
		return nil, nil, httperror.Internal("savepoint").Wrap(err)
	}
	res, err := c.Tx.ExecContext(ctx, `UPDATE correction_rules SET
		right_text = COALESCE($2, right_text),
		match_mode = COALESCE($3, match_mode),
		action = COALESCE($4, action),
		enabled = COALESCE($5, enabled),
		updated_at = now()
		WHERE id = $1`, id, rt, b.MatchMode, b.Action, b.Enabled)
	if err != nil {
		_, _ = c.Tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_rule")
		if isUniqueViolation(err) {
			return nil, nil, httperror.Conflict("", "rule already exists")
		}
		return nil, nil, httperror.Internal("update rule").Wrap(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil, httperror.NotFound("rule")
	}
	c.Note([]string{id}, map[string]int{"rules": 1})
	return map[string]any{"id": id}, nil, nil
}

// RuleDelete is review.rule_delete (DELETE /api/review/rules/{id}).
func (s *Service) RuleDelete(ctx context.Context, c *hostops.Caller, in *IDIn) (any, any, error) {
	id := in.ID
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil, httperror.NotFound("rule")
	}
	res, err := c.Tx.ExecContext(ctx, `DELETE FROM correction_rules WHERE id = $1`, id)
	if err != nil {
		return nil, nil, httperror.Internal("delete rule").Wrap(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil, httperror.NotFound("rule")
	}
	c.Note([]string{id}, map[string]int{"rules": 1})
	return map[string]any{"deleted": id}, nil, nil
}
