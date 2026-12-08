// Package review serves the word review routes (Epic 52), now the review plugin's
// (tv.maktaba.review, Epic 62 story 62.08). Its logic is the plugin's host operations
// (api/internal/plugins/hostops/review); this package mounts two kinds of route:
//
//   - the core's own, which the rest of Maktaba uses and which keep working with the plugin
//     off (exempt from component_off): a transcript edit's undo and a batch's, a video's
//     edit history, the video page's word fix, a sentence's clip, and the language packs.
//     They stay a home admin's, as they were.
//   - every other /api/review/*, /api/vocabulary and /api/libraries/{id}/word-review route,
//     an alias of one of the plugin's actions (actions.Door.Alias): the same checks as the
//     plugin's screens (the plugin on, the role, the libraries: a reviewer is served the
//     rows of their libraries) and the same audit row, for the Remote apps.
package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/actions"
	rops "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops/review"
)

// ComponentLister reads Epic 51's components (the language packs' page).
type ComponentLister func(ctx context.Context) ([]map[string]any, error)

// Handler serves word review's routes.
type Handler struct {
	DB         *sql.DB
	Service    *rops.Service
	Components ComponentLister
	// Door runs the aliases (the plugin's actions).
	Door *actions.Door
}

func (h *Handler) svc() *rops.Service {
	if h.Service != nil {
		return h.Service
	}
	return &rops.Service{}
}

// Core are the routes the core keeps, whatever the review plugin's state (the component
// exemption lists them).
var Core = []struct{ Method, Path string }{
	{"POST", "/api/review/edits/{id}/undo"}, {"POST", "/api/review/batches/{id}/undo"},
	{"GET", "/api/videos/{id}/transcript/edits"}, {"POST", "/api/videos/{id}/transcript/words"},
	{"GET", "/api/videos/{id}/transcript/segments/{seq}/clip"},
	{"GET", "/api/language-packs"},
}

// Routes lists every route (the role tests loop over them, placement lists them as
// home-only): the core's, then the aliases.
var Routes = func() []struct{ Method, Path string } {
	out := append([]struct{ Method, Path string }{}, Core...)
	for _, a := range aliases {
		out = append(out, struct{ Method, Path string }{a.method, a.path})
	}
	return out
}()

// Mount wires every word review route.
func (h *Handler) Mount(r chi.Router) {
	r.Post("/api/review/edits/{id}/undo", h.UndoEdit)
	r.Post("/api/review/batches/{id}/undo", h.UndoBatch)
	r.Get("/api/videos/{id}/transcript/edits", h.History)
	r.Post("/api/videos/{id}/transcript/words", h.FixWord)
	r.Get("/api/videos/{id}/transcript/segments/{seq}/clip", h.SegmentClip)
	r.Get("/api/language-packs", h.LanguagePacks)
	if h.Service != nil {
		// the plugin's ops sign their clips with this server's signer
		rops.Use(h.Service)
	}
	door := h.Door
	if door == nil {
		door = &actions.Door{DB: h.DB}
	}
	for _, a := range aliases {
		r.Method(a.method, a.path, door.Alias(actions.Alias{Plugin: rops.PluginID, Action: a.action,
			Input: a.input, Status: a.status, Upload: a.upload, File: a.file}))
	}
}

// inTx runs fn in a transaction and answers its result.
func (h *Handler) inTx(w http.ResponseWriter, r *http.Request, fn func(*sql.Tx) (any, error)) {
	tx, err := h.DB.BeginTx(r.Context(), nil)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("begin").Wrap(err))
		return
	}
	defer func() { _ = tx.Rollback() }()
	out, err := fn(tx)
	if err != nil {
		httperror.Write(w, r, rops.EditError(err))
		return
	}
	if err := tx.Commit(); err != nil {
		httperror.Write(w, r, httperror.Internal("commit").Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, out)
}

// UndoEdit implements POST /api/review/edits/{id}/undo (the video page's undo).
func (h *Handler) UndoEdit(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate(w, r); !ok {
		return
	}
	id := chi.URLParam(r, "id")
	h.inTx(w, r, func(tx *sql.Tx) (any, error) { return rops.UndoEdit(r.Context(), tx, id) })
}

// UndoBatch implements POST /api/review/batches/{id}/undo: reverses live batch edits in
// reverse batch_seq order and reports per-edit skips instead of failing the whole batch.
func (h *Handler) UndoBatch(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate(w, r); !ok {
		return
	}
	id := chi.URLParam(r, "id")
	h.inTx(w, r, func(tx *sql.Tx) (any, error) { return rops.UndoBatch(r.Context(), tx, id) })
}

// History implements GET /api/videos/{id}/transcript/edits: every fix of the video's
// transcripts, newest first.
func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate(w, r); !ok {
		return
	}
	out, err := rops.History(r.Context(), h.DB, chi.URLParam(r, "id"))
	if err != nil {
		httperror.Write(w, r, rops.EditError(err))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, out)
}

// FixWord implements POST /api/videos/{id}/transcript/words: the video page's word fix.
func (h *Handler) FixWord(w http.ResponseWriter, r *http.Request) {
	p, ok := gate(w, r)
	if !ok {
		return
	}
	var body rops.FixBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httperror.Write(w, r, httperror.BadRequest("a JSON body").With("code", "bad_body"))
		return
	}
	h.inTx(w, r, func(tx *sql.Tx) (any, error) {
		return h.svc().FixWord(r.Context(), tx, p.UserID, chi.URLParam(r, "id"), body)
	})
}

// SegmentClip implements GET /api/videos/{id}/transcript/segments/{seq}/clip?start=&end=.
func (h *Handler) SegmentClip(w http.ResponseWriter, r *http.Request) {
	p, ok := gate(w, r)
	if !ok {
		return
	}
	seq, err := strconv.Atoi(chi.URLParam(r, "seq"))
	if err != nil || seq < 0 {
		httperror.Write(w, r, httperror.BadRequest("malformed seq"))
		return
	}
	in := &rops.SegmentClipIn{Video: chi.URLParam(r, "id"), Seq: seq}
	for _, q := range []struct {
		name string
		to   **float64
	}{{"start", &in.Start}, {"end", &in.End}} {
		if raw := r.URL.Query().Get(q.name); raw != "" {
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				httperror.Write(w, r, httperror.InvalidQuery(q.name+" must be a non-negative number"))
				return
			}
			*q.to = &v
		}
	}
	out, err := h.svc().SegmentClip(r.Context(), h.DB, p.UserID, in)
	if err != nil {
		httperror.Write(w, r, rops.EditError(err))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, out)
}

// LanguagePacks implements GET /api/language-packs: the packs installed on this home
// (the language_packs report), the languages heard in the home's transcripts, and the
// lang.* components (their phase, from Epic 51) when a lister is wired. Read only: the
// switches are Epic 51's routes.
func (h *Handler) LanguagePacks(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate(w, r); !ok {
		return
	}
	ctx := r.Context()
	type pack struct {
		Code       string     `json:"code"`
		Component  *string    `json:"component"`
		Version    string     `json:"version"`
		DataSHA256 *string    `json:"data_sha256"`
		Tokenizer  *string    `json:"tokenizer"`
		State      string     `json:"state"`
		Error      *string    `json:"error"`
		LoadedAt   *time.Time `json:"loaded_at"`
	}
	packs := []pack{}
	rows, err := h.DB.QueryContext(ctx, `SELECT code, component, version, data_sha256, tokenizer, state, error, loaded_at
		FROM language_packs ORDER BY code`)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("packs").Wrap(err))
		return
	}
	for rows.Next() {
		var p pack
		if rows.Scan(&p.Code, &p.Component, &p.Version, &p.DataSHA256, &p.Tokenizer, &p.State, &p.Error, &p.LoadedAt) == nil {
			packs = append(packs, p)
		}
	}
	_ = rows.Close()
	heard := map[string]int{}
	if hr, err := h.DB.QueryContext(ctx, `SELECT COALESCE(NULLIF(detected_language, ''), language, 'und'), COUNT(*)
		FROM transcripts WHERE is_active GROUP BY 1`); err == nil {
		for hr.Next() {
			var l string
			var n int
			if hr.Scan(&l, &n) == nil {
				heard[l] += n
			}
		}
		_ = hr.Close()
	}
	var comps []map[string]any
	if h.Components != nil {
		all, err := h.Components(ctx)
		if err == nil {
			for _, c := range all {
				if id, _ := c["id"].(string); strings.HasPrefix(id, "lang.") || id == "runtime.lang" || id == "review.words" {
					comps = append(comps, c)
				}
			}
		}
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"packs": packs, "heard": heard, "components": comps})
}
