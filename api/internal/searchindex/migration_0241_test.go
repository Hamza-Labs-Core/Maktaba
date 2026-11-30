package searchindex

// Slot 0241 (story 5.8): search_translations, the search queries' translations, up and
// down on Postgres and on its SQLite twin: its key takes one translation per query,
// languages and model, a new model id is a new row, and maktaba_worker has no rights on it.

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
)

const translationsInsert = `INSERT INTO search_translations
	(query_norm, source_lang, target_lang, model, translation, created_at_ms)
	VALUES ($1, 'en', 'ar', $2, $3, 1)
	ON CONFLICT (query_norm, source_lang, target_lang, model) DO NOTHING`

// checkTranslationsKey: the second write of a key is dropped, another model's is a row.
func checkTranslationsKey(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, row := range [][3]string{
		{"patience", "m1", "الصبر"},
		{"patience", "m1", "something else"}, // the same key: kept as first written
		{"patience", "m2", "صبر"},            // a new model: its own row
	} {
		if _, err := db.Exec(translationsInsert, row[0], row[1], row[2]); err != nil {
			t.Fatalf("insert %v: %v", row, err)
		}
	}
	if n := scalar[int](t, db, `SELECT count(*) FROM search_translations`); n != 2 {
		t.Fatalf("%d rows, want 2", n)
	}
	if got := scalar[string](t, db, `SELECT translation FROM search_translations WHERE model = 'm1'`); got != "الصبر" {
		t.Fatalf("m1's translation = %q", got)
	}
}

func TestSlot0241UpAndDownOnPostgres(t *testing.T) {
	db, _ := clustertest.ScratchDB(t) // migrated to the head: 0241 is up
	up, down := gooseStatements(t, "0241_search_translations.sql")
	exists := `SELECT count(*) FROM information_schema.tables WHERE table_name = 'search_translations'`
	if n := scalar[int](t, db, exists); n != 1 {
		t.Fatal("at the head: no search_translations")
	}
	checkTranslationsKey(t, db)
	if n := scalar[int](t, db, `SELECT count(*) FROM pg_roles WHERE rolname = 'maktaba_worker'`); n == 1 {
		if scalar[bool](t, db, `SELECT has_table_privilege('maktaba_worker', 'search_translations', 'SELECT')`) {
			t.Fatal("maktaba_worker may read search_translations: only the home API does")
		}
	}
	run(t, db, "down", down)
	if n := scalar[int](t, db, exists); n != 0 {
		t.Fatal("after down: the table is still there")
	}
	run(t, db, "up", up)
	run(t, db, "up twice", up)
	if n := scalar[int](t, db, exists); n != 1 {
		t.Fatal("after up again: no table")
	}
}

func TestSlot0241OnSQLite(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	up, down := gooseStatements(t, "0241_search_translations.sqlite.sql")
	run(t, db, "up", up)
	run(t, db, "up twice", up)
	checkTranslationsKey(t, db)
	run(t, db, "down", down)
	if n := scalar[int](t, db, `SELECT count(*) FROM sqlite_master WHERE name = 'search_translations'`); n != 0 {
		t.Fatal("after down: the table is still there")
	}
}

func TestManifestListsSlot0241(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(migrationsDir(t), "MANIFEST.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "| `0241` | `0241_search_translations.sql` |") {
		t.Fatal("MANIFEST.md has no row for slot 0241")
	}
}
