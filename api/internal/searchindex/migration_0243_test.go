package searchindex

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
)

func TestSlot0243OnSQLite(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "m0243.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TABLE transcripts (id TEXT PRIMARY KEY);`); err != nil {
		t.Fatal(err)
	}
	stripIfNotExists := func(stmts []string) []string {
		out := make([]string, 0, len(stmts))
		for _, s := range stmts {
			out = append(out, strings.Replace(s, "ADD COLUMN IF NOT EXISTS", "ADD COLUMN", 1))
		}
		return out
	}
	up187, _ := gooseStatements(t, "0187_transcript_edits.sqlite.sql")
	run(t, db, "0187 up", stripIfNotExists(up187))

	up, down := gooseStatements(t, "0243_review_similar_and_batch_seq.sqlite.sql")
	run(t, db, "0243 up", stripIfNotExists(up))
	if _, err := db.Exec(`INSERT INTO transcripts (id) VALUES ('t1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO transcript_edits (id, transcript_id, segment_seq, char_start, char_len, before, after, batch_id, batch_seq)
		VALUES ('e1', 't1', 0, 0, 1, 'a', 'b', 'b1', 3)`); err != nil {
		t.Fatalf("insert with batch_seq: %v", err)
	}
	var seq int
	if err := db.QueryRow(`SELECT batch_seq FROM transcript_edits WHERE id = 'e1'`).Scan(&seq); err != nil || seq != 3 {
		t.Fatalf("batch_seq = %d (%v)", seq, err)
	}
	run(t, db, "0243 down", down)
	run(t, db, "0243 up again", stripIfNotExists(up))
}

func TestSlot0243And0244UpDownOnPostgres(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)

	// Slot 0243: column and index exist after migrate up; no automatic GIN index on transcript_segments.
	if !scalar[bool](t, db, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'transcript_edits' AND column_name = 'batch_seq')`) {
		t.Fatal("transcript_edits.batch_seq missing after migration")
	}
	if scalar[bool](t, db, `SELECT to_regprocedure('public.maktaba_similar_index_statements()') IS NOT NULL`) {
		t.Fatal("maktaba_similar_index_statements must not exist")
	}

	// Slot 0243 Down cleanly removes index and column; Up restores idempotently.
	up243, down243 := gooseStatements(t, "0243_review_similar_and_batch_seq.sql")
	run(t, db, "0243 down", down243)
	if scalar[bool](t, db, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'transcript_edits' AND column_name = 'batch_seq')`) {
		t.Fatal("batch_seq still present after down")
	}
	run(t, db, "0243 up again", up243)
	run(t, db, "0243 up twice", up243)

	// Slot 0244: maktaba_fp_transcription has SELECT on speakers, SELECT+UPDATE (not INSERT/DELETE)
	// on correction_rules.
	if scalar[bool](t, db, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_transcription')`) {
		for _, tc := range []struct {
			table, priv string
			want        bool
		}{
			{"speakers", "SELECT", true},
			{"speakers", "INSERT", false},
			{"correction_rules", "SELECT", true},
			{"correction_rules", "UPDATE", true},
			{"correction_rules", "INSERT", false},
			{"correction_rules", "DELETE", false},
		} {
			got := scalar[bool](t, db, `SELECT has_table_privilege('maktaba_fp_transcription', $1, $2)`, tc.table, tc.priv)
			if got != tc.want {
				t.Errorf("maktaba_fp_transcription %s on %s = %v, want %v", tc.priv, tc.table, got, tc.want)
			}
		}
	}
}

func TestManifestListsSlots0243And0244(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(migrationsDir(t), "MANIFEST.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "| `0243` | `0243_review_similar_and_batch_seq.sql` |") {
		t.Fatal("MANIFEST.md does not list slot 0243")
	}
	if !strings.Contains(string(raw), "| `0244` | `0244_fp_roles.sql` |") {
		t.Fatal("MANIFEST.md does not list slot 0244")
	}
}
