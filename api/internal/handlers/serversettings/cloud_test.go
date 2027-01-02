package serversettings

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

const goodConnect = `{"claim_code":"ABCD2345","slug":"our-house","name":"Our house","extra":1}`

// cloudFixture answers /config/cloud as maktaba-server does, over a home seeded before it was
// connected: cloud.link off, and cloud.relay off and stopped.
func cloudFixture(t *testing.T) (http.Handler, *atomic.Int32, *[]string, *Handler) {
	t.Helper()
	calls, bodies := &atomic.Int32{}, &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		*bodies = append(*bodies, string(b))
		w.Header().Set("Content-Type", "application/json")
		var in struct{ Slug string }
		_ = json.Unmarshal(b, &in)
		switch r.Method + " " + r.URL.Path {
		case "GET /config/cloud":
			_, _ = io.WriteString(w, `{"configured":false,"claimed":false,"enabled":false,"slug":"","name":"","can_connect":true,"can_restart":true}`)
		case "POST /config/cloud/connect":
			switch in.Slug {
			case "-bad":
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = io.WriteString(w, `{"errors":[{"field":"slug","message":"no"}]}`)
			case "claimed":
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":"already_claimed","detail":"x"}`)
			default:
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, `{"restarting":true}`)
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	tf := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tf, []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	db := testDB(t)
	db.SetMaxOpenConns(1) // as the API opens SQLite: a second connection inside the change would hang
	for _, q := range []string{
		`ALTER TABLE audit_log ADD COLUMN target_kind TEXT`,
		`ALTER TABLE audit_log ADD COLUMN actor_source TEXT`,
		`CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT NOT NULL)`,
		`INSERT INTO users VALUES ('` + adminID + `', 'sara')`,
		`CREATE TABLE components (id TEXT PRIMARY KEY, want TEXT NOT NULL, hold_by TEXT, hold_at TEXT,
			generation INTEGER NOT NULL DEFAULT 1, updated_by TEXT NOT NULL)`,
		`INSERT INTO components (id, want, updated_by) VALUES ('cloud.link', 'installed', 'seed'), ('cloud.direct', 'installed', 'seed')`,
		`INSERT INTO components (id, want, hold_by, hold_at, updated_by) VALUES ('cloud.relay', 'installed', 'sara', '2027-01-01T00:00:00Z', 'seed')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	h := &Handler{Supervisor: &Supervisor{URL: srv.URL, TokenFile: tf}, DB: db}
	r := chi.NewRouter()
	h.Mount(r)
	return r, calls, bodies, h
}

// wants is "id=want" of each component, with "(held)" on a stopped one.
func wants(t *testing.T, db *sql.DB) string {
	t.Helper()
	var s string
	if err := db.QueryRow(`SELECT group_concat(id || '=' || want || CASE WHEN hold_by IS NULL THEN '' ELSE '(held)' END, ' ')
		FROM (SELECT * FROM components ORDER BY id)`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

const wantsBefore = "cloud.direct=installed cloud.link=installed cloud.relay=installed(held)"

func TestCloudRefusesNonAdmins(t *testing.T) {
	r, calls, _, h := cloudFixture(t)
	viewer := &principal.Principal{UserID: "u2", Libraries: []string{"lib"}}
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/server/cloud", ""}, {"POST", "/api/server/cloud/connect", goodConnect},
	} {
		for _, p := range []*principal.Principal{nil, viewer} {
			if rec := call(r, p, c.method, c.path, c.body); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s as %v: %d, want 403", c.method, c.path, p, rec.Code)
			}
		}
	}
	if n := calls.Load(); n != 0 || wants(t, h.DB) != wantsBefore {
		t.Errorf("the supervisor was called %d times; components %s", n, wants(t, h.DB))
	}
}

// A connect reaches the supervisor and turns the cloud link on: on a home seeded before it
// was connected the component is off, and the relay agent would not start.
func TestCloudConnectForAnAdmin(t *testing.T) {
	r, _, bodies, h := cloudFixture(t)
	rec := call(r, admin, "GET", "/api/server/cloud", "")
	var doc map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &doc) != nil || doc["available"] != true || doc["can_connect"] != true {
		t.Fatalf("GET %d %s", rec.Code, rec.Body)
	}
	rec = call(r, admin, "POST", "/api/server/cloud/connect", goodConnect)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"restarting":true`) {
		t.Fatalf("connect %d %s", rec.Code, rec.Body)
	}
	if last := (*bodies)[len(*bodies)-1]; last != `{"claim_code":"ABCD2345","slug":"our-house","name":"Our house"}` {
		t.Errorf("the supervisor got %s", last)
	}
	if got := wants(t, h.DB); got != "cloud.direct=installed cloud.link=enabled cloud.relay=enabled" {
		t.Errorf("components: %s", got)
	}
	var payload, actor string
	if err := h.DB.QueryRow(`SELECT payload, actor_user_id FROM audit_log WHERE category = 'server' AND action = ?`, ActionCloudConnect).
		Scan(&payload, &actor); err != nil || actor != adminID || !strings.Contains(payload, `"our-house"`) {
		t.Errorf("audit %q by %q: %v", payload, actor, err)
	}
	var leaked int
	if err := h.DB.QueryRow(`SELECT count(*) FROM audit_log WHERE payload LIKE '%ABCD2345%'`).Scan(&leaked); err != nil || leaked != 0 {
		t.Errorf("the claim code is in %d audit rows (%v)", leaked, err)
	}
}

// What the supervisor refuses goes back as it gave it, and changes and audits nothing.
func TestCloudConnectRefused(t *testing.T) {
	r, _, _, h := cloudFixture(t)
	for _, c := range []struct {
		body, says string
		code       int
	}{
		{`{"claim_code":"ABCD2345","slug":"-bad"}`, `"field":"slug"`, http.StatusUnprocessableEntity},
		{`{"claim_code":"ABCD2345","slug":"claimed"}`, `already_claimed`, http.StatusConflict},
		{`not json`, ``, http.StatusBadRequest},
	} {
		if rec := call(r, admin, "POST", "/api/server/cloud/connect", c.body); rec.Code != c.code || !strings.Contains(rec.Body.String(), c.says) {
			t.Errorf("%s: %d %s", c.body, rec.Code, rec.Body)
		}
	}
	h.Supervisor.TokenFile = filepath.Join(t.TempDir(), "none")
	if rec := call(r, admin, "POST", "/api/server/cloud/connect", goodConnect); rec.Code != http.StatusBadGateway {
		t.Errorf("no answer: %d", rec.Code)
	}
	var n int
	if err := h.DB.QueryRow(`SELECT count(*) FROM audit_log`).Scan(&n); err != nil || n != 0 || wants(t, h.DB) != wantsBefore {
		t.Errorf("%d audit rows (%v), components %s", n, err, wants(t, h.DB))
	}
}

func TestCloudWithoutASupervisor(t *testing.T) {
	r := chi.NewRouter()
	(&Handler{}).Mount(r)
	rec := call(r, admin, "GET", "/api/server/cloud", "")
	var doc map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &doc) != nil || doc["available"] != false {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := call(r, admin, "POST", "/api/server/cloud/connect", goodConnect); rec.Code != http.StatusConflict {
		t.Errorf("connect %d", rec.Code)
	}
}
