// Package review is the review plugin's host operations (Epic 62 story 62.08): the word
// review, Studio, Find Similar, correction rules, vocabulary and settings logic that
// api/internal/handlers/review served as admin-only routes, moved here unchanged as the
// operations of tv.maktaba.review's screens and actions. The door
// (api/internal/plugins/actions) runs them: signed in, the plugin on, the role, the input,
// the libraries, then the op, a write in one transaction with its audit row. The old
// /api/review/* routes are aliases of the same ops through the same door
// (api/internal/handlers/review), for the Remote apps.
//
// The core keeps its own routes (the video page's word fix and its undo, a video's edit
// history, the segment clip, the language packs): handlers/review serves them, calling the
// same functions here, and the thin ops transcript.* and clip.segment let a screen call them
// audited.
//
// Libraries: an op resolves every library it touches from ids on the server
// (hostops.Op.Libraries). A reviewer who is not an admin (Caller.Libraries is their set;
// nil for an admin, meaning every library) sees only rows of their libraries in every list,
// and a write to a library not theirs is refused by the door (403 plugin_action_library).
// What spans libraries (a global, channel or speaker rule, a home-wide vocabulary word, an
// eval set's creation, a library's settings) is an admin's alone: its Libraries answers
// AdminOnly, which no reviewer's set holds.
package review

import (
	"context"
	"database/sql"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
)

// PluginID is the review plugin's id.
const PluginID = "tv.maktaba.review"

// AdminOnly is the library an op names when what it touches spans libraries: no reviewer
// holds it, so the door answers 403 plugin_action_library to anyone but a home admin.
var AdminOnly = uuid.Nil

// ClipTTL is how long a clip URL works.
const ClipTTL = 5 * time.Minute

// ClipSigner signs a streaming URL for the video (signedurl.Minter in production).
type ClipSigner interface {
	SignStreamURL(rawURL, sessionID, userID, libraryID string, ttl time.Duration) (string, time.Time, error)
}

// Service is the ops' own state: the clip signer and the clock. The database is the
// caller's (hostops.Caller.DB, and Tx for a write).
type Service struct {
	Signer  ClipSigner
	NowFunc func() time.Time
}

func (s *Service) now() time.Time {
	if s.NowFunc != nil {
		return s.NowFunc().UTC()
	}
	return time.Now().UTC()
}

// current is the service the registered ops use (Use sets it when the router is built).
var current atomic.Pointer[Service]

// Use sets the service the registered ops run with (the API's clip signer).
func Use(s *Service) { current.Store(s) }

func svc() *Service {
	if s := current.Load(); s != nil {
		return s
	}
	return &Service{}
}

// querier is a database or a transaction.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// scoped reports whether the caller sees only some libraries, and which.
func scoped(c *hostops.Caller) (pq.StringArray, bool) {
	if c.Libraries == nil {
		return nil, false
	}
	return pq.StringArray(append([]string{}, c.Libraries...)), true
}

// mayTouch reports whether the caller may change a library.
func mayTouch(c *hostops.Caller, lib string) bool {
	if c.Libraries == nil {
		return true
	}
	for _, l := range c.Libraries {
		if a, err := uuid.Parse(l); err == nil && a.String() == lib {
			return true
		}
	}
	return false
}

// ids reads uuids, skipping what is not one.
func ids(list ...string) []uuid.UUID {
	var out []uuid.UUID
	for _, s := range list {
		if u, err := uuid.Parse(s); err == nil {
			out = append(out, u)
		}
	}
	return out
}

// libraryOf answers the library of one row (none when the row is not there: the op itself
// answers its 404).
func libraryOf(ctx context.Context, db *sql.DB, query string, args ...any) ([]uuid.UUID, error) {
	var lib sql.NullString
	err := db.QueryRowContext(ctx, query, args...).Scan(&lib)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !lib.Valid {
		return []uuid.UUID{}, nil
	}
	if err != nil {
		return nil, err
	}
	return ids(lib.String), nil
}

// librariesOf answers the libraries of several rows.
func librariesOf(ctx context.Context, db *sql.DB, query string, args ...any) ([]uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []uuid.UUID{}
	for rows.Next() {
		var lib sql.NullString
		if err := rows.Scan(&lib); err != nil {
			return nil, err
		}
		if lib.Valid {
			out = append(out, ids(lib.String)...)
		}
	}
	return out, rows.Err()
}

// none is the Libraries of a read that filters by the caller's set itself.
func none(context.Context, *sql.DB, any) ([]uuid.UUID, error) { return []uuid.UUID{}, nil }

// adminOnly is the Libraries of an op that spans libraries.
func adminOnly(context.Context, *sql.DB, any) ([]uuid.UUID, error) {
	return []uuid.UUID{AdminOnly}, nil
}

// optional is the library a filter names, when it names one.
func optional(lib string) []uuid.UUID {
	if lib == "" {
		return []uuid.UUID{}
	}
	if u, err := uuid.Parse(lib); err == nil {
		return []uuid.UUID{u}
	}
	return []uuid.UUID{}
}

// typed is an op whose input is *In: it runs fn with the service the router set.
func typed[In any](fn func(s *Service, ctx context.Context, c *hostops.Caller, in *In) (any, any, error)) func(context.Context, *hostops.Caller, any) (any, any, error) {
	return func(ctx context.Context, c *hostops.Caller, in any) (any, any, error) {
		return fn(svc(), ctx, c, in.(*In))
	}
}

// libs is an op's Libraries over its typed input.
func libs[In any](fn func(ctx context.Context, db *sql.DB, in *In) ([]uuid.UUID, error)) func(context.Context, *sql.DB, any) ([]uuid.UUID, error) {
	return func(ctx context.Context, db *sql.DB, in any) ([]uuid.UUID, error) {
		return fn(ctx, db, in.(*In))
	}
}

func input[In any]() func() any { return func() any { return new(In) } }
