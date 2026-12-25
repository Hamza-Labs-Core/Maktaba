package systemstatus

// Video files: does each file still hold what Maktaba read when it added it? The home's
// pipeline reads the start and end of every file about once a week (story 24.7,
// maktaba_pipeline/integrity/sweep.py) and records a file whose content or size changed
// while its date did not: its disk lost bytes, or something rewrote it. The home itself
// works, so the line is ok and asks for the admin; it clears when a later check of the
// file is good. No line until the first check has run.

import (
	"context"
	"database/sql"
	"fmt"
	"path"
	"strings"
	"time"
)

const (
	// fileCheckNamed is how many files the line names; fileCheckListed how many the
	// details hold.
	fileCheckNamed  = 3
	fileCheckListed = 50
)

// the damaged prefix is integrity/sweep.py's DAMAGED; only a video's latest check counts
const (
	fileCheckLastSQL = `SELECT checked_at FROM integrity_checks ORDER BY checked_at DESC LIMIT 1`

	fileCheckDamagedSQL = `
SELECT v.id, v.path, c.error, c.checked_at, count(*) OVER ()
  FROM integrity_checks c
  JOIN videos v ON v.id = c.video_id
 WHERE c.error LIKE 'damaged:%' AND v.deleted_at IS NULL
   AND NOT EXISTS (SELECT 1 FROM integrity_checks n
                    WHERE n.video_id = c.video_id AND n.checked_at > c.checked_at)
 ORDER BY v.path LIMIT $1`
)

type damagedFile struct {
	VideoID   string     `json:"video_id"`
	Path      string     `json:"path"`
	Error     string     `json:"error"`
	CheckedAt *time.Time `json:"checked_at"`
}

func damagedFiles(ctx context.Context, db *sql.DB) ([]damagedFile, int, error) {
	rows, err := db.QueryContext(ctx, fileCheckDamagedSQL, fileCheckListed)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out, total := []damagedFile{}, 0
	for rows.Next() {
		var f damagedFile
		var at flexTime
		if err := rows.Scan(&f.VideoID, &f.Path, &f.Error, &at, &total); err != nil {
			return nil, 0, err
		}
		f.Error = strings.TrimSpace(strings.TrimPrefix(f.Error, "damaged:"))
		f.CheckedAt = at.ptr()
		out = append(out, f)
	}
	return out, total, rows.Err()
}

func checkFiles(ctx context.Context, e *env) []Item {
	if e.h.DB == nil {
		return nil
	}
	it := base("file_check", GroupDependencies, KindFileCheck, "Video files")
	unreadable := func(err error) []Item {
		it.set(StatusDegraded, "file_check_unreadable", map[string]any{"detail": errText(err)},
			"The file checks cannot be read: "+errText(err))
		return one(it)
	}
	var last flexTime
	switch err := e.h.DB.QueryRowContext(ctx, fileCheckLastSQL).Scan(&last); {
	case err == sql.ErrNoRows:
		return nil
	case err != nil:
		return unreadable(err)
	}
	it.LastChecked = last.t
	files, total, err := damagedFiles(ctx, e.h.DB)
	if err != nil {
		return unreadable(err)
	}
	if total == 0 {
		it.set(StatusOK, "file_check_ok", nil, "Read about once a week: no damaged file found.")
		return one(it)
	}
	names := []string{}
	for _, f := range files[:min(len(files), fileCheckNamed)] {
		names = append(names, path.Base(strings.ReplaceAll(f.Path, `\`, "/")))
	}
	list := strings.Join(names, ", ")
	if total > len(names) {
		list += ", …"
	}
	it.Attention = true
	it.Details = map[string]any{"files": files}
	it.set(StatusOK, "file_check_damaged", map[string]any{"total": total, "names": list},
		fmt.Sprintf("%d video files may be damaged: %s.", total, list))
	return one(it)
}
