// Package inventory is a plugin's declared data inventory (Epic 62 story 62.05, README §6):
// what a plugin keeps, estimated cheaply, counted exactly on request, and deleted in pages.
//
//	GET  /api/plugins/{id}/data                              the categories, estimated
//	POST /api/plugins/{id}/data/deletions                    start a preview (exact counts)
//	GET  /api/plugins/{id}/data/deletions                    the records, newest first
//	GET  /api/plugins/{id}/data/deletions/{did}              one record; the confirm token, once
//	POST /api/plugins/{id}/data/deletions/{did}/confirm      run it (with the token)
//	POST /api/plugins/{id}/data/deletions/{did}/cancel       stop it
//
// Admins only. Deleting is always a separate choice: a deletion starts as a preview (state
// counting); the core stage plugin_data_delete counts each item exactly and moves it to
// previewed; its requester reads the confirm token once; a confirm within 10 minutes of the
// preview queues it, and the same stage deletes it in batches, leaf tables first, storing
// its running totals and keyset cursor after every batch. The page never counts a large
// table on demand: rows_about and bytes_about are the planner's estimates (Postgres:
// pg_class.reltuples and pg_total_relation_size; SQLite: count(*) under 100,000 rows, else
// sqlite_stat1), shown as "about".
//
// It works with the plugin enabled, off or removed: the categories come from the manifest
// embedded in this release (firstparty.json), and no plugin code runs. The examples and
// groups reads run here, read-only, as the plugin's own role on Postgres (never wider), with
// a 5 s limit; past it the answer says complete: false.
package inventory

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
)

// Problem codes.
const (
	// CodeToken is a confirm with a wrong or expired token, or of a row not previewed.
	CodeToken = "plugin_delete_token"
	// CodeInvalid is a deletion request naming no category, an unknown one or a bad group.
	CodeInvalid = "plugin_action_invalid"
	// CodeUnknown is a plugin or deletion this home does not know.
	CodeUnknown = "plugin_action_unknown"
)

// Stage is the core stage that counts and deletes (pipeline
// engine/stages/plugin_data_delete.py).
const Stage = "plugin_data_delete"

// CatalogID is the engine's catalog subject (pipeline engine/graph.py CATALOG_ID).
const CatalogID = "00000000-0000-0000-0000-00000000ca7a"

// ActionRecords is the built-in category of a plugin's plugin.action audit rows (§6.4).
const ActionRecords = "action_records"

// TokenTTL is how long after the preview its confirm token is good.
const TokenTTL = 10 * time.Minute

// ExamplesTimeout limits each examples or groups read.
const ExamplesTimeout = 5 * time.Second

// Limits of a request.
const (
	MaxItems    = 20
	MaxBody     = 16 << 10
	ListLimit   = 50
	GroupsLimit = 500
)

// The states of a deletion (slot 0246).
const (
	StateCounting  = "counting"
	StatePreviewed = "previewed"
	StateQueued    = "queued"
	StateRunning   = "running"
	StateDone      = "done"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
	StateExpired   = "expired"
)

// Service serves the inventory routes.
type Service struct {
	DB *sql.DB
	// Plugins answers the first-party plugins (nil: firstparty.Plugins).
	Plugins func() ([]*firstparty.FirstParty, error)
	// Caps says which components are on (nil: every plugin is on).
	Caps *components.Capabilities
	// Enqueue queues the stage plugin_data_delete in tx (nil: processing_jobs_enqueue on
	// Postgres, a plain insert on SQLite).
	Enqueue func(ctx context.Context, tx *sql.Tx) error
	// RoleUsable reports whether this login may take the plugin's role (nil: pg_has_role).
	RoleUsable func(ctx context.Context, role string) bool
	// ArtifactsDir is <data>/plugins/artifacts, where a plugin's files are (story 62.06;
	// "": the files category is empty).
	ArtifactsDir string
	// Label names a plugin that is not one of Maktaba's own, in lang ("": its id).
	Label  func(ctx context.Context, id, lang string) string
	Logger *slog.Logger
	Now    func() time.Time
}

// Mount adds the routes, admin only.
func (s *Service) Mount(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(adminOnly)
		r.Get("/api/plugins/data-kept", s.keptList)
		r.Get("/api/plugins/{id}/data", s.inventory)
		r.Post("/api/plugins/{id}/data/deletions", s.request)
		r.Get("/api/plugins/{id}/data/deletions", s.list)
		r.Get("/api/plugins/{id}/data/deletions/{did}", s.one)
		r.Post("/api/plugins/{id}/data/deletions/{did}/confirm", s.confirm)
		r.Post("/api/plugins/{id}/data/deletions/{did}/cancel", s.cancel)
	})
}

func adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principal.FromContext(r.Context())
		if p == nil {
			httperror.Write(w, r, problem(http.StatusUnauthorized, "auth_required", "sign in as an admin"))
			return
		}
		if !p.IsAdmin {
			httperror.Write(w, r, httperror.Forbidden("", "admin-only"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// problem is a refusal with its code; its type is the code's registry entry, else the
// status's generic one.
func problem(status int, code, detail string) *httperror.Error {
	typ := httperror.TypeForCode(code)
	if !httperror.Registered(typ) {
		typ = httperror.GenericType(status)
	}
	return (&httperror.Error{Type: typ, Title: strings.ReplaceAll(code, "_", " "), Status: status, Detail: detail}).
		With("code", code)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Service) sqlite() bool { return isSQLite(s.DB) }

func isSQLite(db *sql.DB) bool {
	return db != nil && strings.Contains(strings.ToLower(fmt.Sprintf("%T", db.Driver())), "sqlite")
}

// plugin answers the first-party plugin with this id (nil: none; another plugin has only
// the built-in categories).
func (s *Service) plugin(id string) *firstparty.FirstParty {
	get := s.Plugins
	if get == nil {
		get = firstparty.Plugins
	}
	l, err := get()
	if err != nil {
		s.log().Error("plugin_firstparty_invalid", "err", err)
		return nil
	}
	for _, fp := range l {
		if fp.ID == id {
			return fp
		}
	}
	return nil
}

var pluginIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.\-]{0,127}$`)

// pluginOf reads {id}: a first-party plugin, or any well-formed id (its action records).
func (s *Service) pluginOf(w http.ResponseWriter, r *http.Request) (string, *firstparty.FirstParty, bool) {
	id := chi.URLParam(r, "id")
	if !pluginIDRe.MatchString(id) {
		httperror.Write(w, r, problem(http.StatusNotFound, CodeUnknown, "no plugin "+id))
		return "", nil, false
	}
	return id, s.plugin(id), true
}

func category(fp *firstparty.FirstParty, id string) *firstparty.DataCategory {
	if fp == nil {
		return nil
	}
	for i := range fp.Trusted.Data {
		if fp.Trusted.Data[i].ID == id {
			return &fp.Trusted.Data[i]
		}
	}
	return nil
}

// word is a string of the plugin's in lang (English when it has none, the key when neither).
func word(fp *firstparty.FirstParty, lang, key string) string {
	if fp == nil || key == "" {
		return key
	}
	if v := fp.Strings[lang][key]; v != "" {
		return v
	}
	if v := fp.Strings["en"][key]; v != "" {
		return v
	}
	return key
}

func langOf(r *http.Request) string {
	if l := r.URL.Query().Get("lang"); l == "ar" || l == "en" {
		return l
	}
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "ar") {
		return "ar"
	}
	return "en"
}

// state is enabled, off or absent: the plugin's component (absent: its want is absent, or
// a plugin of no install).
func (s *Service) state(ctx context.Context, id string, fp *firstparty.FirstParty) string {
	if fp == nil {
		if s.DB == nil {
			return "absent"
		}
		if ok, err := Installed(ctx, s.DB, id); err != nil || !ok {
			return "absent"
		}
		var want string
		_ = s.DB.QueryRowContext(ctx, `SELECT want FROM components WHERE id = $1`, "plugin."+id).Scan(&want)
		switch want {
		case "absent":
			return "absent"
		case "enabled":
			if s.Caps != nil {
				if _, off := s.Caps.Snapshot().ComponentOff("plugin." + id); off {
					return "off"
				}
			}
			return "enabled"
		}
		return "off"
	}
	comp := fp.Trusted.Component
	if comp != "" && s.DB != nil {
		var want string
		if err := s.DB.QueryRowContext(ctx, `SELECT want FROM components WHERE id = $1`, comp).Scan(&want); err == nil && want == "absent" {
			return "absent"
		}
	}
	if s.Caps != nil && comp != "" {
		if _, off := s.Caps.Snapshot().ComponentOff(comp); off {
			return "off"
		}
	}
	return "enabled"
}

// ---- deletions ------------------------------------------------------------------------

// Item is one thing a deletion deletes: a category, or one group of it.
type Item struct {
	Category string  `json:"category"`
	Group    *string `json:"group"`
}

// Key is the item's key in counted and deleted: the category, or category:group.
func (it Item) Key() string {
	if it.Group != nil {
		return it.Category + ":" + *it.Group
	}
	return it.Category
}

// Record is one plugin_data_deletions row as the API answers it.
type Record struct {
	ID          string          `json:"id"`
	Plugin      string          `json:"plugin"`
	State       string          `json:"state"`
	Items       []Item          `json:"items"`
	Counted     json.RawMessage `json:"counted"`
	Deleted     json.RawMessage `json:"deleted"`
	Cursor      json.RawMessage `json:"cursor"`
	RequestedBy string          `json:"requested_by"`
	RequestedAt *time.Time      `json:"requested_at"`
	PreviewedAt *time.Time      `json:"previewed_at"`
	ConfirmedAt *time.Time      `json:"confirmed_at"`
	FinishedAt  *time.Time      `json:"finished_at"`
	Error       *string         `json:"error"`
	// Waiting: a deletion behind another (the stage runs them one at a time, oldest first).
	Waiting bool `json:"waiting"`
	// Token is the confirm token, answered once to the requester of a previewed row.
	Token string `json:"token,omitempty"`

	tokenHash sql.NullString
}

var errNotFound = errors.New("no such deletion")

const recordCols = `id, plugin_id, state, items, counted, deleted, cursor, requested_by, requested_at,
	previewed_at, confirmed_at, finished_at, error, token_hash`

type scanner interface{ Scan(dest ...any) error }

func scanRecord(sc scanner) (*Record, error) {
	var rec Record
	var id, by string
	var items, counted, deleted, cursor sql.NullString
	var req, prev, conf, fin nullTime
	var errText sql.NullString
	if err := sc.Scan(&id, &rec.Plugin, &rec.State, &items, &counted, &deleted, &cursor, &by, &req, &prev, &conf, &fin,
		&errText, &rec.tokenHash); err != nil {
		return nil, err
	}
	rec.ID, rec.RequestedBy = id, by
	_ = json.Unmarshal([]byte(items.String), &rec.Items)
	if rec.Items == nil {
		rec.Items = []Item{}
	}
	rec.Counted = rawOrNull(counted)
	rec.Deleted = rawOrNull(deleted)
	rec.Cursor = rawOrNull(cursor)
	rec.RequestedAt, rec.PreviewedAt, rec.ConfirmedAt, rec.FinishedAt = req.ptr(), prev.ptr(), conf.ptr(), fin.ptr()
	if errText.Valid {
		e := errText.String
		rec.Error = &e
	}
	return &rec, nil
}

func rawOrNull(v sql.NullString) json.RawMessage {
	if !v.Valid || strings.TrimSpace(v.String) == "" || !json.Valid([]byte(v.String)) {
		return json.RawMessage("null")
	}
	return json.RawMessage(v.String)
}

// nullTime scans a timestamp stored natively (Postgres) or as text (SQLite).
type nullTime struct {
	T     time.Time
	Valid bool
}

func (n *nullTime) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		n.Valid = false
	case time.Time:
		n.T, n.Valid = x.UTC(), true
	case string:
		return n.parse(x)
	case []byte:
		return n.parse(string(x))
	default:
		return fmt.Errorf("inventory: a time of type %T", v)
	}
	return nil
}

func (n *nullTime) parse(s string) error {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999Z", "2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			n.T, n.Valid = t.UTC(), true
			return nil
		}
	}
	return fmt.Errorf("inventory: a time %q", s)
}

func (n nullTime) ptr() *time.Time {
	if !n.Valid {
		return nil
	}
	t := n.T
	return &t
}

// ts is a time as the database stores it: native on Postgres, ISO text on SQLite.
func (s *Service) ts(t time.Time) any {
	if s.sqlite() {
		return t.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	return t
}

func (s *Service) load(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, plugin, id string) (*Record, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, errNotFound
	}
	rec, err := scanRecord(q.QueryRowContext(ctx, `SELECT `+recordCols+` FROM plugin_data_deletions
		WHERE id = $1 AND plugin_id = $2`, id, plugin))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	return rec, err
}

// waiting marks each live row behind another live one (any plugin's: the stage drains them
// one at a time, oldest first).
func (s *Service) waiting(ctx context.Context, recs []*Record) error {
	var first nullTime
	var firstID sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, requested_at FROM plugin_data_deletions
		WHERE state IN ('counting', 'queued', 'running') ORDER BY requested_at, id LIMIT 1`).Scan(&firstID, &first)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, rec := range recs {
		switch rec.State {
		case StateCounting, StateQueued:
			rec.Waiting = !strings.EqualFold(rec.ID, firstID.String)
		}
	}
	return nil
}

// expire moves a previewed row past its 10 minutes to expired.
func (s *Service) expire(ctx context.Context, rec *Record) error {
	if rec.State != StatePreviewed || rec.PreviewedAt == nil || s.now().Sub(*rec.PreviewedAt) <= TokenTTL {
		return nil
	}
	now := s.now()
	if _, err := s.DB.ExecContext(ctx, `UPDATE plugin_data_deletions SET state = 'expired', finished_at = $2
		WHERE id = $1 AND state = 'previewed'`, rec.ID, s.ts(now)); err != nil {
		return err
	}
	rec.State, rec.FinishedAt = StateExpired, &now
	return nil
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// enqueue queues the stage (one live job per subject: a request while it runs sets
// rerun_requested, so a follow-up job drains what it missed).
func (s *Service) enqueue(ctx context.Context, tx *sql.Tx) error {
	if s.Enqueue != nil {
		return s.Enqueue(ctx, tx)
	}
	if s.sqlite() {
		return enqueueSQLite(ctx, tx)
	}
	res, err := queues.Enqueue(ctx, tx, queues.EnqueueParams{SubjectKind: "catalog", SubjectID: CatalogID, Stage: Stage,
		Reason: queues.ReasonFor(ctx, "plugin data deletion", nil)})
	if err != nil {
		return err
	}
	if !res.Accepted() {
		return fmt.Errorf("enqueue %s: %s", Stage, res.Outcome)
	}
	return nil
}

// enqueueSQLite is processing_jobs_enqueue's rule for this one job on SQLite: a pending job
// takes it, a live one is asked to run again, else a new job.
func enqueueSQLite(ctx context.Context, tx *sql.Tx) error {
	var id int64
	var state string
	err := tx.QueryRowContext(ctx, `SELECT id, state FROM processing_jobs
		WHERE subject_kind = 'catalog' AND subject_id = $1 AND stage = $2
		  AND state IN ('pending', 'claimed', 'running', 'resuming', 'paused') LIMIT 1`, CatalogID, Stage).Scan(&id, &state)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		reasons, _ := json.Marshal([]any{queues.ReasonFor(ctx, "plugin data deletion", nil)})
		_, err = tx.ExecContext(ctx, `INSERT INTO processing_jobs (subject_kind, subject_id, stage, state, priority,
			max_attempts, reasons) VALUES ('catalog', $1, $2, 'pending', 100, 3, $3)`, CatalogID, Stage, string(reasons))
		return err
	case err != nil:
		return err
	case state == "pending":
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE processing_jobs SET rerun_requested = 1 WHERE id = $1`, id)
	return err
}

// audit writes one audit_log row about a deletion (category data, target the plugin): its
// action is never plugin.action, so it is never itself deletable.
func (s *Service) audit(ctx context.Context, tx *sql.Tx, r *http.Request, p *principal.Principal, plugin, action string,
	payload map[string]any) error {
	b, _ := json.Marshal(payload)
	var actor, ip any
	if _, err := uuid.Parse(p.UserID); err == nil {
		actor = p.UserID
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if net.ParseIP(host) != nil {
		ip = host
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (category, action, actor_user_id, actor_ip, actor_source,
		target_kind, target_id, payload) VALUES ('data', $1, $2, $3, 'admin', 'plugin', $4, $5)`,
		action, actor, ip, plugin, string(b))
	return err
}

// ---- handlers -------------------------------------------------------------------------

func (s *Service) request(w http.ResponseWriter, r *http.Request) {
	id, fp, ok := s.pluginOf(w, r)
	if !ok {
		return
	}
	p := principal.FromContext(r.Context())
	if _, err := uuid.Parse(p.UserID); err != nil {
		httperror.Write(w, r, httperror.Forbidden("", "a deletion is asked by a signed-in admin"))
		return
	}
	var body struct {
		Items []Item `json:"items"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		httperror.Write(w, r, problem(http.StatusUnprocessableEntity, CodeInvalid, "a body of {items: [{category, group}]}"))
		return
	}
	items, detail := checkItems(fp, body.Items)
	if detail != "" {
		httperror.Write(w, r, problem(http.StatusUnprocessableEntity, CodeInvalid, detail))
		return
	}
	ctx := r.Context()
	for _, it := range items {
		if it.Category != Grants {
			continue
		}
		// a plugin's grants go only once it is removed (README §6.4)
		installed, err := Installed(ctx, s.DB, id)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if installed || (fp != nil && s.state(ctx, id, fp) != "absent") {
			httperror.Write(w, r, problem(http.StatusUnprocessableEntity, CodeInvalid, "a plugin's grants are deleted only once it is removed"))
			return
		}
	}
	did := uuid.NewString()
	raw, _ := json.Marshal(items)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO plugin_data_deletions (id, plugin_id, items, state, requested_by, requested_at)
		VALUES ($1, $2, $3, 'counting', $4, $5)`, did, id, string(raw), p.UserID, s.ts(s.now())); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.audit(ctx, tx, r, p, id, "plugin.data_delete.requested", map[string]any{"deletion_id": did, "items": items}); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.enqueue(ctx, tx); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"deletion_id": did})
}

// checkItems answers the request's items, each a known category (or the action records)
// and a group only where the category has groups, each once; or why not.
func checkItems(fp *firstparty.FirstParty, in []Item) ([]Item, string) {
	if len(in) == 0 || len(in) > MaxItems {
		return nil, fmt.Sprintf("1 to %d items", MaxItems)
	}
	seen := map[string]bool{}
	out := make([]Item, 0, len(in))
	for _, it := range in {
		if IsBuiltin(it.Category) {
			if d := checkBuiltinGroup(it); d != "" {
				return nil, d
			}
		} else {
			c := category(fp, it.Category)
			if c == nil {
				return nil, "no data category " + it.Category
			}
			if it.Group != nil && (c.Groups == "" || *it.Group == "" || len(*it.Group) > 200) {
				return nil, "category " + it.Category + " has no group " + *it.Group
			}
		}
		if seen[it.Key()] {
			return nil, "item " + it.Key() + " twice"
		}
		seen[it.Key()] = true
		out = append(out, it)
	}
	return out, ""
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.pluginOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	rows, err := s.DB.QueryContext(ctx, `SELECT `+recordCols+` FROM plugin_data_deletions WHERE plugin_id = $1
		ORDER BY requested_at DESC, id DESC LIMIT `+fmt.Sprint(ListLimit), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []*Record{}
	for rows.Next() {
		rec, err := scanRecord(rows)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		s.fail(w, r, err)
		return
	}
	_ = rows.Close()
	for _, rec := range out {
		if err := s.expire(ctx, rec); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if err := s.waiting(ctx, out); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deletions": out})
}

func (s *Service) one(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.pluginOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	rec, err := s.load(ctx, s.DB, id, chi.URLParam(r, "did"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.expire(ctx, rec); err != nil {
		s.fail(w, r, err)
		return
	}
	p := principal.FromContext(ctx)
	if rec.State == StatePreviewed && !rec.tokenHash.Valid && strings.EqualFold(p.UserID, rec.RequestedBy) {
		// the confirm token, once: minted now, its hash kept
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			s.fail(w, r, err)
			return
		}
		tok := hex.EncodeToString(b)
		res, err := s.DB.ExecContext(ctx, `UPDATE plugin_data_deletions SET token_hash = $2
			WHERE id = $1 AND state = 'previewed' AND token_hash IS NULL`, rec.ID, hashToken(tok))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if n, _ := res.RowsAffected(); n == 1 {
			rec.Token = tok
		}
	}
	if err := s.waiting(ctx, []*Record{rec}); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Service) confirm(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.pluginOf(w, r)
	if !ok {
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBody)).Decode(&body); err != nil {
		httperror.Write(w, r, problem(http.StatusUnprocessableEntity, CodeInvalid, "a body of {token}"))
		return
	}
	ctx := r.Context()
	rec, err := s.load(ctx, s.DB, id, chi.URLParam(r, "did"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if rec.State != StatePreviewed {
		httperror.Write(w, r, problem(http.StatusConflict, CodeToken, "this deletion is "+rec.State+", not waiting for its confirm"))
		return
	}
	if err := s.expire(ctx, rec); err != nil {
		s.fail(w, r, err)
		return
	}
	if rec.State == StateExpired {
		httperror.Write(w, r, problem(http.StatusConflict, CodeToken, "the confirm token is older than 10 minutes: count again"))
		return
	}
	if !rec.tokenHash.Valid || body.Token == "" ||
		subtle.ConstantTimeCompare([]byte(hashToken(body.Token)), []byte(rec.tokenHash.String)) != 1 {
		httperror.Write(w, r, problem(http.StatusConflict, CodeToken, "not this deletion's confirm token"))
		return
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE plugin_data_deletions SET state = 'queued', confirmed_at = $2
		WHERE id = $1 AND state = 'previewed'`, rec.ID, s.ts(s.now()))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		httperror.Write(w, r, problem(http.StatusConflict, CodeToken, "this deletion changed meanwhile"))
		return
	}
	if err := s.enqueue(ctx, tx); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.fail(w, r, err)
		return
	}
	s.answer(w, r, id, rec.ID)
}

func (s *Service) cancel(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.pluginOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	rec, err := s.load(ctx, s.DB, id, chi.URLParam(r, "did"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// a running deletion stops after its batch: the stage's next progress write finds the
	// row cancelled, rolls that batch back and writes the finished record
	res, err := s.DB.ExecContext(ctx, `UPDATE plugin_data_deletions SET state = 'cancelled', finished_at = $2
		WHERE id = $1 AND state IN ('counting', 'previewed', 'queued', 'running')`, rec.ID, s.ts(s.now()))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		httperror.Write(w, r, problem(http.StatusConflict, "plugin_delete_finished", "this deletion has already ended"))
		return
	}
	s.answer(w, r, id, rec.ID)
}

func (s *Service) answer(w http.ResponseWriter, r *http.Request, plugin, did string) {
	rec, err := s.load(r.Context(), s.DB, plugin, did)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.waiting(r.Context(), []*Record{rec}); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errNotFound) {
		httperror.Write(w, r, problem(http.StatusNotFound, CodeUnknown, "no such deletion"))
		return
	}
	s.log().Error("plugin_data_failed", "err", err)
	httperror.Write(w, r, httperror.Internal("the data inventory failed"))
}
