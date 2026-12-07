package authz

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

// Rights a user may hold beside is_admin (slot 0245, Epic 62 story 62.03). An admin holds
// every right without a row.
const (
	// RightReview: correcting transcripts in the libraries the user may change.
	RightReview = "review"
)

// KnownRights is every right user_rights accepts, in the order the API lists them.
var KnownRights = []string{RightReview}

// IsRight reports whether name is a right user_rights accepts.
func IsRight(name string) bool {
	for _, r := range KnownRights {
		if r == name {
			return true
		}
	}
	return false
}

// ErrUnknownRight is returned for a right user_rights does not accept.
var ErrUnknownRight = errors.New("unknown right")

// ReviewSource answers the two facts the review rule reads. *RightsStore is the database's;
// tests give their own.
type ReviewSource interface {
	// HasRight reports whether the user holds the right (a row in user_rights).
	HasRight(ctx context.Context, userID, name string) (bool, error)
	// WritableLibraries lists the libraries where the user's library_acl role is write or
	// admin.
	WritableLibraries(ctx context.Context, userID string) ([]string, error)
}

// MayReview reports whether p reviews at all: a home admin, or a person holding the review
// right on a sign-in of their own. A sign-in through Maktaba Cloud or a restricted TV whose
// admin role was cleared, and a cast grant, are refused, whatever the account holds. A nil
// src: admins only.
func MayReview(ctx context.Context, src ReviewSource, p *principal.Principal) (bool, error) {
	if p == nil {
		return false, nil
	}
	if p.IsAdmin {
		return true, nil
	}
	if src == nil || p.UserID == "" || p.ViaCloud() || p.Restricted || p.Cast != nil {
		return false, nil
	}
	return src.HasRight(ctx, p.UserID, RightReview)
}

// CanReview is the one review rule (Epic 62 story 62.03): p may review library when it is a
// home admin, or it holds the review right and its library_acl role for library is write or
// admin. An empty library is the whole home (a route that is not scoped to one library):
// only an admin reviews it. The action door (plugins/actions) and the /api/review routes
// both ask it.
func CanReview(ctx context.Context, src ReviewSource, p *principal.Principal, library string) (bool, error) {
	if p != nil && p.IsAdmin {
		return true, nil
	}
	if library == "" {
		return false, nil
	}
	libs, err := ReviewLibraries(ctx, src, p)
	if err != nil {
		return false, err
	}
	for _, l := range libs {
		if strings.EqualFold(l, library) {
			return true, nil
		}
	}
	return false, nil
}

// ReviewLibraries is the set a reviewer's session scope binds: nil for an admin (every
// library), the libraries where the person's role is write or admin when they hold the
// review right, and an empty set for anyone else (never nil, which would mean every
// library).
func ReviewLibraries(ctx context.Context, src ReviewSource, p *principal.Principal) ([]string, error) {
	if p != nil && p.IsAdmin {
		return nil, nil
	}
	ok, err := MayReview(ctx, src, p)
	if err != nil || !ok {
		return []string{}, err
	}
	libs, err := src.WritableLibraries(ctx, p.UserID)
	if libs == nil {
		libs = []string{}
	}
	return libs, err
}

// RightsStore reads and writes user_rights.
type RightsStore struct {
	DB *sql.DB
}

// HasRight reports whether the user holds the right.
func (s *RightsStore) HasRight(ctx context.Context, userID, name string) (bool, error) {
	var ok bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM user_rights
		WHERE CAST(user_id AS TEXT) = $1 AND name = $2)`, userID, name).Scan(&ok)
	return ok, err
}

// Rights lists the rights the user holds (rows only: an admin's implicit rights are the
// caller's to add), in KnownRights order, never nil.
func (s *RightsStore) Rights(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT name FROM user_rights
		WHERE CAST(user_id AS TEXT) = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	held := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		held[n] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []string{}
	for _, r := range KnownRights {
		if held[r] {
			out = append(out, r)
		}
	}
	return out, nil
}

// Audit actions of a right granted or revoked (audit_log category admin).
const (
	AuditRightGrant  = "user.right.grant"
	AuditRightRevoke = "user.right.revoke"
)

// Grant gives the user the right; true when it was not held before, and then one audit_log
// row (category admin, action user.right.grant, target the user) in the same transaction.
// by is the admin who grants it ("" or not a user id: none recorded).
func (s *RightsStore) Grant(ctx context.Context, userID, name, by string) (bool, error) {
	actor := userOrNil(by)
	return s.change(ctx, AuditRightGrant, userID, name, actor,
		`INSERT INTO user_rights (user_id, name, granted_by) VALUES ($1, $2, $3)
		 ON CONFLICT (user_id, name) DO NOTHING`, userID, name, actor)
}

// Revoke takes the right from the user; true when it was held, and then one audit_log row
// (category admin, action user.right.revoke) in the same transaction.
func (s *RightsStore) Revoke(ctx context.Context, userID, name, by string) (bool, error) {
	return s.change(ctx, AuditRightRevoke, userID, name, userOrNil(by),
		`DELETE FROM user_rights WHERE CAST(user_id AS TEXT) = $1 AND name = $2`, userID, name)
}

// userOrNil is id when it is a user id, else nil (no actor recorded).
func userOrNil(id string) any {
	if _, err := uuid.Parse(id); err == nil {
		return id
	}
	return nil
}

// change runs q and, when it changed a row, writes the audit row, in one transaction.
func (s *RightsStore) change(ctx context.Context, action, userID, name string, actor any, q string, args ...any) (bool, error) {
	if !IsRight(name) {
		return false, ErrUnknownRight
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	payload, _ := json.Marshal(map[string]string{"right": name})
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_log (category, action, actor_user_id, target_id,
		target_kind, actor_source, payload) VALUES ('admin', $1, $2, $3, 'user', 'admin', $4)`,
		action, actor, userID, string(payload)); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// WritableLibraries lists the libraries where the user's library_acl role is write or admin.
func (s *RightsStore) WritableLibraries(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT CAST(library_id AS TEXT) FROM library_acl
		WHERE CAST(user_id AS TEXT) = $1 AND role IN ('write', 'admin') ORDER BY 1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
