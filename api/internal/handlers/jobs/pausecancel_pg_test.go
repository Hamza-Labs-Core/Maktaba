package jobs

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
)

// What pause, resume and cancel leave on the row, on a real database: a job no worker holds
// ends at once, a running one is asked to stop, and a pause stands until it is resumed.
func TestPauseAndCancelOnTheRow(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	r := chi.NewRouter()
	(&Handler{DB: db}).Mount(r)
	var lib string
	if err := db.QueryRow(`INSERT INTO libraries (name, roots) VALUES ('stop', '{}') RETURNING id`).Scan(&lib); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, state   string
		actions       []string
		want          string
		pause, cancel bool
		reason        string
		finished      bool
	}{
		{"cancel a waiting job", "pending", []string{"cancel"}, "cancelled", false, false, "", true},
		{"cancel a paused job", "paused", []string{"cancel"}, "cancelled", false, false, "", true},
		{"cancel a running job", "running", []string{"cancel"}, "running", false, true, "", false},
		{"cancel a claimed job", "claimed", []string{"cancel"}, "claimed", false, true, "", false},
		{"cancel a finished job", "done", []string{"cancel"}, "done", false, false, "", false},
		{"pause a running job", "running", []string{"pause"}, "running", true, false, "user", false},
		{"force pause", "running", []string{"pause?force=true"}, "paused", true, false, "user-force", false},
		{"resume before it stopped", "running", []string{"pause", "resume"}, "running", false, false, "", false},
		{"resume a waiting job", "pending", []string{"pause", "resume"}, "pending", false, false, "", false},
		{"resume a paused job", "running", []string{"pause?force=true", "resume"}, "pending", false, false, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec(`DELETE FROM processing_jobs WHERE subject_id = $1`, lib); err != nil {
				t.Fatal(err)
			}
			var id int64
			if err := db.QueryRow(`INSERT INTO processing_jobs (stage, state, subject_kind, subject_id, library_id)
				VALUES ('scan', $1, 'library', $2, $2) RETURNING id`, tc.state, lib).Scan(&id); err != nil {
				t.Fatal(err)
			}
			for _, a := range tc.actions {
				if rec := call(r, "POST", fmt.Sprintf("/api/jobs/%d/%s", id, a), true); rec.Code != 200 {
					t.Fatalf("%s: %d %s", a, rec.Code, rec.Body.String())
				}
			}
			var state string
			var pause, cancel, finished bool
			var reason sql.NullString
			if err := db.QueryRow(`SELECT state, pause_requested, cancel_requested, paused_reason, finished_at IS NOT NULL
				FROM processing_jobs WHERE id = $1`, id).Scan(&state, &pause, &cancel, &reason, &finished); err != nil {
				t.Fatal(err)
			}
			if state != tc.want || pause != tc.pause || cancel != tc.cancel || reason.String != tc.reason || finished != tc.finished {
				t.Fatalf("state %s pause %v cancel %v reason %q finished %v", state, pause, cancel, reason.String, finished)
			}
		})
	}
}
