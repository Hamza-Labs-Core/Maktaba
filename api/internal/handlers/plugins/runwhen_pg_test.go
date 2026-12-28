package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	pl "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/runwhen"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
)

// Story 54.54: when background work runs, one choice for all and one for each part. Only
// what nobody waits on is listed or takes a choice; only an admin chooses, and it is audited.
func TestRunWhen(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	adminID := "00000000-0000-0000-0000-0000000000a1"
	if _, err := db.Exec(`INSERT INTO users (id, username, pw_hash, is_admin) VALUES ($1, 'owner', 'x', true)`, adminID); err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	(&Admin{L: &pl.Lifecycle{DB: db}}).Mount(r)
	call := func(p *principal.Principal, method, body string) (int, pl.RunWhen) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/plugins/run-when", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(principal.WithPrincipal(req.Context(), p))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var out pl.RunWhen
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	admin := &principal.Principal{UserID: adminID, IsAdmin: true, AccessAllLibraries: true}
	viewer := &principal.Principal{UserID: "00000000-0000-0000-0000-0000000000c1"}
	if code, _ := call(viewer, http.MethodPut, `{"part": "", "choice": "quiet"}`); code != http.StatusForbidden {
		t.Fatalf("a viewer: %d, want 403", code)
	}
	choices := func(rw pl.RunWhen) map[string]string {
		m := map[string]string{}
		for _, p := range rw.Parts {
			m[p.ID] = p.Choice
		}
		return m
	}
	code, got := call(admin, http.MethodGet, "")
	m := choices(got)
	if code != http.StatusOK || got.All != "any" || got.Watching || m["parental.detect"] != "all" || m["transcription"] != "all" {
		t.Fatalf("at first: %d %+v", code, got)
	}
	for _, id := range []string{"review.words", "livetv", "search.semantic", "core.pipeline", "llm"} {
		if _, listed := m[id]; listed {
			t.Errorf("%s never waits, and is listed", id)
		}
	}
	for _, bad := range []string{
		`{"part": "", "choice": "all"}`, `{"part": "", "choice": "x"}`, `{"part": "review.words", "choice": "quiet"}`,
		`{"part": "core.pipeline", "choice": "quiet"}`, `{"part": "nope", "choice": "any"}`,
	} {
		if code, _ := call(admin, http.MethodPut, bad); code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d, want 422", bad, code)
		}
	}
	if code, got = call(admin, http.MethodPut, `{"part": "", "choice": "quiet"}`); code != http.StatusOK || got.All != "quiet" {
		t.Fatalf("all: %d %+v", code, got)
	}
	if _, got = call(admin, http.MethodPut, `{"part": "transcription", "choice": "any"}`); choices(got)["transcription"] != "any" || got.All != "quiet" {
		t.Fatalf("one: %+v", got)
	}

	held := func() map[string]bool {
		t.Helper()
		h, err := runwhen.Held(context.Background(), db, components.Live(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	if h := held(); len(h) != 0 {
		t.Fatalf("nobody is watching: %v", h)
	}
	if _, err := db.Exec(`WITH l AS (INSERT INTO libraries (name, roots) VALUES ('Films', '{}') RETURNING id),
		v AS (INSERT INTO videos (library_id, content_hash, path, filename, size_bytes, mtime, title, duration_sec) SELECT id, repeat('ab', 32), '/l/a.mp4', 'a.mp4', 1, now(), 'a', 60 FROM l RETURNING id)
		INSERT INTO playback_state (user_id, video_id, position_sec, updated_at) SELECT $1::uuid, id, 5, now() FROM v`, adminID); err != nil {
		t.Fatal(err)
	}
	if h := held(); !h["content_screen"] || h["transcribe"] || h["word_check"] || h["scan"] {
		t.Fatalf("somebody is watching: %v", h)
	}
	if _, got = call(admin, http.MethodPut, `{"part": "transcription", "choice": "all"}`); !got.Watching || choices(got)["transcription"] != "all" {
		t.Fatalf("back to all: %+v", got)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'plugin.run_when'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("audited %d times (%v), want 3", n, err)
	}
}
