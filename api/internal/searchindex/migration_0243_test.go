package searchindex

import (
	"context"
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

func TestSlot0243UpDownAndEnsureSimilarOnPostgres(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	ctx := context.Background()

	// Column and index exist after migrate up.
	if !scalar[bool](t, db, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'transcript_edits' AND column_name = 'batch_seq')`) {
		t.Fatal("transcript_edits.batch_seq missing after migration")
	}
	if !scalar[bool](t, db, `SELECT to_regprocedure('public.maktaba_similar_index_statements()') IS NOT NULL`) {
		t.Fatal("maktaba_similar_index_statements missing after migration")
	}

	// EnsureSimilar builds transcript_segments_norm_tsv_idx CONCURRENTLY, is idempotent,
	// and recovers from an invalid partial index.
	ran, err := EnsureSimilar(ctx, db)
	if err != nil || len(ran) != 1 || !strings.HasPrefix(ran[0], "CREATE INDEX CONCURRENTLY IF NOT EXISTS transcript_segments_norm_tsv_idx") {
		t.Fatalf("EnsureSimilar = %q (%v)", ran, err)
	}
	ready, err := SimilarReady(ctx, db)
	if err != nil || !ready {
		t.Fatalf("SimilarReady = %v (%v)", ready, err)
	}
	if ran2, err := EnsureSimilar(ctx, db); err != nil || len(ran2) != 0 {
		t.Fatalf("second EnsureSimilar = %q (%v)", ran2, err)
	}
	// Simulate an interrupted CONCURRENTLY build (indisvalid=false).
	if _, err := db.Exec(`UPDATE pg_index SET indisvalid = false WHERE indexrelid = 'public.transcript_segments_norm_tsv_idx'::regclass`); err != nil {
		t.Fatal(err)
	}
	ran3, err := EnsureSimilar(ctx, db)
	if err != nil || len(ran3) != 2 || !strings.HasPrefix(ran3[0], "DROP INDEX CONCURRENTLY IF EXISTS public.transcript_segments_norm_tsv_idx") {
		t.Fatalf("EnsureSimilar recovery = %q (%v)", ran3, err)
	}

	// Down cleanly removes function, indexes, and column; Up restores idempotently.
	up, down := gooseStatements(t, "0243_review_similar_and_batch_seq.sql")
	run(t, db, "0243 down", down)
	if scalar[bool](t, db, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'transcript_edits' AND column_name = 'batch_seq')`) {
		t.Fatal("batch_seq still present after down")
	}
	if scalar[bool](t, db, `SELECT to_regclass('public.transcript_segments_norm_tsv_idx') IS NOT NULL`) {
		t.Fatal("transcript_segments_norm_tsv_idx still present after down")
	}
	run(t, db, "0243 up again", up)
	run(t, db, "0243 up twice", up)
}

func TestManifestListsSlot0243(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(migrationsDir(t), "MANIFEST.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "| `0243` | `0243_review_similar_and_batch_seq.sql` |") {
		t.Fatal("MANIFEST.md does not list slot 0243")
	}
}
