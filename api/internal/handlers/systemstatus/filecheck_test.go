package systemstatus

import (
	"context"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues/queuestest"
)

func fileCheckDB(damaged [][]driver.Value) *queuestest.DB {
	return queuestest.New(
		// text, as SQLite answers
		&queuestest.Rule{Match: "select checked_at from integrity_checks", Cols: []string{"checked_at"},
			Rows: [][]driver.Value{{t0.Add(-time.Hour).Format("2006-01-02T15:04:05.000Z07:00")}}},
		&queuestest.Rule{Match: "c.error like 'damaged:%'", Cols: []string{"id", "path", "error", "checked_at", "count"},
			Rows: damaged},
	)
}

// Damaged files ask for the admin; the home itself is fine.
func TestFileCheckNamesTheDamagedFiles(t *testing.T) {
	at := t0.Add(-2 * time.Hour)
	row := func(id, path string) []driver.Value {
		return []driver.Value{id, path, "damaged: hash mismatch", at, int64(4)}
	}
	db := fileCheckDB([][]driver.Value{
		row("v1", "/lib/a.mp4"), row("v2", `\\nas\lib\b.mp4`), row("v3", "/lib/c.mp4"), row("v4", "/lib/d.mp4")})
	it := byID(checkFiles(context.Background(), newEnv(&Handler{DB: db.DB})))["file_check"]
	want(t, it, StatusOK, "file_check_damaged")
	if !it.Attention || it.Params["total"] != 4 || it.Params["names"] != "a.mp4, b.mp4, c.mp4, …" ||
		!it.LastChecked.Equal(t0.Add(-time.Hour)) {
		t.Fatalf("item %+v", it)
	}
	files, _ := it.Details["files"].([]damagedFile)
	if len(files) != 4 || files[0].Error != "hash mismatch" || files[1].VideoID != "v2" {
		t.Fatalf("files %+v", files)
	}
}

func TestFileCheckIsQuietWhenFilesAreGood(t *testing.T) {
	it := byID(checkFiles(context.Background(), newEnv(&Handler{DB: fileCheckDB(nil).DB})))["file_check"]
	want(t, it, StatusOK, "file_check_ok")
	if it.Attention {
		t.Fatal("nothing to do")
	}
	// no line before the first check, and one that says so when the checks cannot be read
	none := queuestest.New(&queuestest.Rule{Match: "integrity_checks", Cols: []string{"checked_at"}})
	if got := checkFiles(context.Background(), newEnv(&Handler{DB: none.DB})); len(got) != 0 {
		t.Fatalf("no check has run: %+v", got)
	}
	broken := queuestest.New(&queuestest.Rule{Match: "integrity_checks", Err: errors.New("no table")})
	want(t, checkFiles(context.Background(), newEnv(&Handler{DB: broken.DB}))[0], StatusDegraded, "file_check_unreadable")
}

// The pipeline writes what this package looks for (integrity/sweep.py's DAMAGED).
func TestFileCheckReadsThePipelinesPrefix(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "pipeline", "src", "maktaba_pipeline", "integrity", "sweep.py"))
	if err != nil {
		t.Skipf("pipeline/ is not in this checkout: %v", err)
	}
	if !strings.Contains(string(b), "\nDAMAGED = \"damaged: \"\n") || !strings.Contains(fileCheckDamagedSQL, "LIKE 'damaged:%'") {
		t.Fatal("sweep.py's DAMAGED and filecheck.go's prefix differ")
	}
}
