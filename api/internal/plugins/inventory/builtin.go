package inventory

// The built-in categories every plugin has, third-party ones included (Epic 62 README §6.4,
// story 62.06 §1): what the core keeps for a plugin, shown item by item, whether the plugin
// is on, off or removed. Each answers what it holds (counted, at most BuiltinCap rows per
// table), examples, and the groups a deletion may name; the core stage
// plugin_data_delete counts each exactly for a preview and deletes it in batches, as the
// worker (core SQL, never the plugin's).
//
//	stored_data   plugin_data, by subject kind and key       deletes chosen kinds or keys
//	files         <data>/plugins/artifacts/<id>, by kind      deletes the files no live row uses
//	suggestions   plugin_suggestions: open, accepted, declined deletes open or decided ones
//	writes        plugin_writes: revertible, changed since,   undo is POST …/writes/revert; the
//	              undone, by target                           records of undone and changed ones
//	health        plugin_health, plugin_invocations,          deletes them (a live job's token
//	              plugin_compute_usage, plugin_write_lineage  stays)
//	action_records audit_log plugin.action rows (62.05)       deletes them
//	settings      the plugin's declared sections, each value  resets them to the defaults
//	grants        plugin_grants                               only once the plugin is removed

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	sharedplugins "github.com/Hamza-Labs-Core/Maktaba/shared/plugins"
)

// The built-in categories (README §6.4), in the order the page shows them.
const (
	StoredData  = "stored_data"
	Files       = "files"
	Suggestions = "suggestions"
	Writes      = "writes"
	Health      = "health"
	Settings    = "settings"
	Grants      = "grants"
)

// BuiltinOrder is every built-in category, in the page's order.
var BuiltinOrder = []string{StoredData, Files, Suggestions, Writes, Health, ActionRecords, Settings, Grants}

// IsBuiltin reports whether id is a built-in category's.
func IsBuiltin(id string) bool {
	for _, b := range BuiltinOrder {
		if b == id {
			return true
		}
	}
	return false
}

// BuiltinCap is the most rows (or files) the page reads of one built-in table; past it the
// category says more: true and its numbers are "at least".
const BuiltinCap = 100000

// keyGroupsLimit is the most stored-data keys listed as groups.
const keyGroupsLimit = 200

// usedFilesLimit is the most used files listed with the change that uses them.
const usedFilesLimit = 100

// The groups a built-in deletion may name.
const (
	GroupOpen    = "open"    // suggestions still open
	GroupDecided = "decided" // suggestions accepted or declined
	GroupUndone  = "undone"  // writes already undone (their records)
	GroupChanged = "changed" // writes someone changed since (their records)
	GroupKindPfx = "kind:"   // stored data of one subject kind: kind:<kind>
	GroupKeyPfx  = "key:"    // stored data of one key: key:<kind>:<key>
	GroupUnused  = "unused"  // files no live row uses
)

// The states of an attributed write (story 62.06 §2).
const (
	WriteRevertible = "revertible"
	WriteChanged    = "changed"
	WriteUndone     = "undone"
)

// RevertibleSQL is the boolean expression over the alias w (a plugin_writes row) that says
// its target still holds the plugin's value: the test revertOne makes before it undoes one
// (shared/plugins/write_revertible.sql). Postgres only.
var RevertibleSQL = "(" + stripComments(sharedplugins.WriteRevertible) + ")"

// StateSQL is a write's state over the alias w: undone, revertible or changed. On SQLite,
// where no plugin writes (the plugin API serves Postgres homes), a write not undone is
// counted as changed.
func StateSQL(sqlite bool) string {
	if sqlite {
		return `CASE WHEN w.reverted_at IS NOT NULL THEN 'undone' ELSE 'changed' END`
	}
	return `CASE WHEN w.reverted_at IS NOT NULL THEN 'undone' WHEN ` + RevertibleSQL + ` THEN 'revertible' ELSE 'changed' END`
}

func stripComments(s string) string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "--") {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// Part is one line of a built-in category's breakdown: a subject kind, a status, a table,
// a file kind or a write's target.
type Part struct {
	Name  string `json:"name"`
	Rows  int64  `json:"rows"`
	Bytes *int64 `json:"bytes,omitempty"`
	// a write target's split (writes only)
	Revertible *int64 `json:"revertible,omitempty"`
	Changed    *int64 `json:"changed,omitempty"`
	Undone     *int64 `json:"undone,omitempty"`
}

// BuiltinGroup is a part of a built-in category a deletion may name on its own.
type BuiltinGroup struct {
	Group string `json:"group"`
	Label string `json:"label"`
	Rows  int64  `json:"rows"`
	Bytes *int64 `json:"bytes,omitempty"`
}

// WriteCounts are a plugin's attributed writes by state (story 62.06 §2).
type WriteCounts struct {
	Revertible int64 `json:"revertible"`
	Changed    int64 `json:"changed"`
	Undone     int64 `json:"undone"`
}

// Setting is one of a plugin's settings as stored: its section, the app_settings key and
// the setting's name and current value (name "" when the stored value is not an object).
type Setting struct {
	Section string          `json:"section"`
	Key     string          `json:"key"`
	Name    string          `json:"name"`
	Value   json.RawMessage `json:"value"`
}

// GrantView is a plugin's grants row.
type GrantView struct {
	Capabilities []string `json:"capabilities"`
	Libraries    []string `json:"libraries"`
	AllLibraries bool     `json:"all_libraries"`
}

// UsedFile is a file a live row uses, with the change that made it: it goes only with
// undoing that change.
type UsedFile struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Bytes   int64  `json:"bytes"`
	Write   *int64 `json:"write,omitempty"`
	Target  string `json:"target"`
	Subject string `json:"subject"`
}

// Builtin is a built-in category as the page shows it.
type Builtin struct {
	ID     string `json:"id"`
	Rows   int64  `json:"rows"`
	Bytes  *int64 `json:"bytes,omitempty"`
	More   bool   `json:"more,omitempty"`
	Oldest any    `json:"oldest"`
	Newest any    `json:"newest"`
	// Parts is the breakdown; Groups what a deletion may name alone; Examples a few rows.
	Parts    []Part         `json:"parts"`
	Groups   []BuiltinGroup `json:"groups"`
	Examples []Example      `json:"examples"`
	// Deletable: a deletion may name the whole category now; Note why not (installed: the
	// grants of a plugin still installed; revertible_only: only writes that can be undone,
	// which Undo handles; nothing: none).
	Deletable bool   `json:"deletable"`
	Note      string `json:"note,omitempty"`
	// What the category holds, by kind.
	Writes    *WriteCounts `json:"writes,omitempty"`
	Settings  []Setting    `json:"settings,omitempty"`
	Grants    *GrantView   `json:"grants,omitempty"`
	UsedFiles []UsedFile   `json:"used_files,omitempty"`
}

// SettingsSection is one settings section a plugin declares, with its app_settings keys.
type SettingsSection struct {
	Section    string `json:"section"`
	Key        string `json:"key"`
	VersionKey string `json:"version_key"`
}

// SettingsSections are the plugin's declared settings sections: a first-party plugin's
// [trusted] settings (rules.<section>), any other's plugins.<id> (Epic 54 story 54.11).
// Resetting the Settings category resets exactly these keys.
func SettingsSections(id string, fp *firstparty.FirstParty) []SettingsSection {
	if fp != nil {
		out := make([]SettingsSection, 0, len(fp.Trusted.Settings))
		for _, s := range fp.Trusted.Settings {
			out = append(out, SettingsSection{Section: "rules." + s, Key: "rules." + s, VersionKey: "rules_version." + s})
		}
		return out
	}
	return []SettingsSection{{Section: "plugins." + id, Key: "plugins." + id, VersionKey: "plugins_version." + id}}
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// builtins are the built-in categories of plugin id.
func (s *Service) builtins(ctx context.Context, id string, fp *firstparty.FirstParty) ([]Builtin, error) {
	out := make([]Builtin, 0, len(BuiltinOrder))
	for _, b := range BuiltinOrder {
		var got Builtin
		var err error
		switch b {
		case StoredData:
			got, err = s.storedData(ctx, id)
		case Files:
			got, err = s.files(ctx, id)
		case Suggestions:
			got, err = s.suggestions(ctx, id)
		case Writes:
			got, err = s.writes(ctx, id)
		case Health:
			got, err = s.health(ctx, id)
		case ActionRecords:
			got, err = s.actionRecords(ctx, id)
		case Settings:
			got, err = s.settings(ctx, id, fp)
		case Grants:
			got, err = s.grants(ctx, id)
		}
		if err != nil {
			return nil, err
		}
		if got.Parts == nil {
			got.Parts = []Part{}
		}
		if got.Groups == nil {
			got.Groups = []BuiltinGroup{}
		}
		if got.Examples == nil {
			got.Examples = []Example{}
		}
		out = append(out, got)
	}
	return out, nil
}

func i64(v int64) *int64 { return &v }

func (s *Service) storedData(ctx context.Context, id string) (Builtin, error) {
	b := Builtin{ID: StoredData}
	rows, err := s.DB.QueryContext(ctx, `SELECT subject_kind, key, count(*), COALESCE(sum(bytes), 0), min(updated_at), max(updated_at)
		FROM (SELECT subject_kind, key, bytes, updated_at FROM plugin_data WHERE plugin_id = $1 LIMIT $2) d
		GROUP BY subject_kind, key ORDER BY subject_kind, key`, id, BuiltinCap+1)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	kinds := map[string]*Part{}
	var order []string
	var keys []BuiltinGroup
	var total, bytes int64
	var oldest, newest *time.Time
	for rows.Next() {
		var kind, key string
		var n, by int64
		var lo, hi nullTime
		if err := rows.Scan(&kind, &key, &n, &by, &lo, &hi); err != nil {
			return b, err
		}
		total += n
		bytes += by
		p := kinds[kind]
		if p == nil {
			p = &Part{Name: kind, Bytes: i64(0)}
			kinds[kind] = p
			order = append(order, kind)
		}
		p.Rows += n
		*p.Bytes += by
		if len(keys) < keyGroupsLimit {
			keys = append(keys, BuiltinGroup{Group: GroupKeyPfx + kind + ":" + key, Label: kind + " · " + key, Rows: n, Bytes: i64(by)})
		}
		if t := lo.ptr(); t != nil && (oldest == nil || t.Before(*oldest)) {
			oldest = t
		}
		if t := hi.ptr(); t != nil && (newest == nil || t.After(*newest)) {
			newest = t
		}
	}
	if err := rows.Err(); err != nil {
		return b, err
	}
	b.More = total > BuiltinCap
	b.Rows, b.Bytes = min(total, BuiltinCap), i64(bytes)
	for _, k := range order {
		p := kinds[k]
		b.Parts = append(b.Parts, *p)
		b.Groups = append(b.Groups, BuiltinGroup{Group: GroupKindPfx + k, Label: k, Rows: p.Rows, Bytes: p.Bytes})
	}
	b.Groups = append(b.Groups, keys...)
	b.Oldest, b.Newest = timeOf(oldest), timeOf(newest)
	ex, err := s.DB.QueryContext(ctx, `SELECT subject_kind, subject_id, key, bytes, updated_at FROM plugin_data
		WHERE plugin_id = $1 ORDER BY updated_at DESC LIMIT 5`, id)
	if err != nil {
		return b, err
	}
	defer ex.Close()
	for ex.Next() {
		var kind, subject, key string
		var by int64
		var at nullTime
		if err := ex.Scan(&kind, &subject, &key, &by, &at); err != nil {
			return b, err
		}
		b.Examples = append(b.Examples, Example{Title: key, Detail: kind + " " + subject, At: timeOf(at.ptr())})
	}
	b.Deletable = b.Rows > 0
	return b, ex.Err()
}

func timeOf(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

// FileKind is a plugin file's kind by its name: poster, panel, subtitle or other.
func FileKind(name string) string {
	base := strings.ToLower(filepath.Base(name))
	switch {
	case strings.HasPrefix(base, "poster."):
		return "poster"
	case strings.HasPrefix(base, "panel."):
		return "panel"
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".srt", ".vtt", ".ass", ".ssa", ".sub":
		return "subtitle"
	}
	return "other"
}

type pluginFile struct {
	rel, abs, video string
	bytes           int64
}

// walkFiles lists the plugin's artifact files (at most limit), sorted by path.
func walkFiles(root string, limit int) ([]pluginFile, bool, error) {
	var out []pluginFile
	more := false
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if len(out) == limit {
			more = true
			return filepath.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		video, _, _ := strings.Cut(rel, "/")
		out = append(out, pluginFile{rel: rel, abs: p, video: video, bytes: info.Size()})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, more, err
}

// PluginIDOK is an id that is one path element (a manifest id always is).
func PluginIDOK(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\`) && !strings.Contains(id, "..") && !strings.HasPrefix(id, ".")
}

func (s *Service) files(ctx context.Context, id string) (Builtin, error) {
	b := Builtin{ID: Files, Bytes: i64(0)}
	if s.ArtifactsDir == "" || !PluginIDOK(id) {
		return b, nil
	}
	list, more, err := walkFiles(filepath.Join(s.ArtifactsDir, id), BuiltinCap)
	if err != nil {
		return b, err
	}
	b.More = more
	used, err := s.usedFiles(ctx, id, list)
	if err != nil {
		return b, err
	}
	kinds := map[string]*Part{}
	var order []string
	var unused, unusedBytes int64
	for _, f := range list {
		b.Rows++
		*b.Bytes += f.bytes
		k := FileKind(f.rel)
		p := kinds[k]
		if p == nil {
			p = &Part{Name: k, Bytes: i64(0)}
			kinds[k] = p
			order = append(order, k)
		}
		p.Rows++
		*p.Bytes += f.bytes
		if u, ok := used[f.rel]; ok {
			if len(b.UsedFiles) < usedFilesLimit {
				u.Bytes = f.bytes
				b.UsedFiles = append(b.UsedFiles, u)
			}
			continue
		}
		unused++
		unusedBytes += f.bytes
		if len(b.Examples) < 5 {
			b.Examples = append(b.Examples, Example{Title: f.rel, Detail: k})
		}
	}
	sort.Strings(order)
	for _, k := range order {
		b.Parts = append(b.Parts, *kinds[k])
	}
	b.Groups = []BuiltinGroup{{Group: GroupUnused, Label: GroupUnused, Rows: unused, Bytes: i64(unusedBytes)}}
	b.Deletable = unused > 0
	if !b.Deletable && b.Rows > 0 {
		b.Note = "all_used"
	}
	return b, nil
}

// usedFiles are the files (by path relative to the plugin's folder) a live row uses: a
// video's poster, or a subtitle file not deleted; each with the unreverted write that made
// it, when there is one.
func (s *Service) usedFiles(ctx context.Context, id string, list []pluginFile) (map[string]UsedFile, error) {
	out := map[string]UsedFile{}
	byVideo := map[string][]pluginFile{}
	var videos []string
	for _, f := range list {
		if _, err := uuid.Parse(f.video); err != nil {
			continue // not a video's folder: no row uses it
		}
		if _, ok := byVideo[f.video]; !ok {
			videos = append(videos, f.video)
		}
		byVideo[f.video] = append(byVideo[f.video], f)
	}
	for start := 0; start < len(videos); start += 500 {
		chunk := videos[start:min(start+500, len(videos))]
		live, err := LivePaths(ctx, s.DB, chunk)
		if err != nil {
			return nil, err
		}
		writes, err := s.fileWrites(ctx, id, chunk)
		if err != nil {
			return nil, err
		}
		for _, v := range chunk {
			for _, f := range byVideo[v] {
				target, ok := live[f.abs]
				if !ok {
					continue
				}
				u := UsedFile{Path: f.rel, Kind: FileKind(f.rel), Target: target, Subject: v}
				if w, ok := writes[f.abs]; ok {
					u.Write = i64(w)
				}
				out[f.rel] = u
			}
		}
	}
	return out, nil
}

// LivePaths are the paths the videos' live rows use (path → its table: videos for a
// poster, subtitle_files for a subtitle not deleted).
func LivePaths(ctx context.Context, db *sql.DB, videos []string) (map[string]string, error) {
	out := map[string]string{}
	if len(videos) == 0 {
		return out, nil
	}
	var rows *sql.Rows
	var err error
	if isSQLite(db) {
		ids, _ := json.Marshal(videos)
		rows, err = db.QueryContext(ctx, `SELECT poster_path, 'videos' FROM videos WHERE id IN (SELECT value FROM json_each($1)) AND poster_path IS NOT NULL
			UNION ALL SELECT path, 'subtitle_files' FROM subtitle_files WHERE video_id IN (SELECT value FROM json_each($1)) AND deleted_at IS NULL`, string(ids))
	} else {
		rows, err = db.QueryContext(ctx, `SELECT poster_path, 'videos' FROM videos WHERE id = ANY($1::uuid[]) AND poster_path IS NOT NULL
			UNION ALL SELECT path, 'subtitle_files' FROM subtitle_files WHERE video_id = ANY($1::uuid[]) AND deleted_at IS NULL`, pq.Array(videos))
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p, table string
		if err := rows.Scan(&p, &table); err != nil {
			return nil, err
		}
		out[p] = table
	}
	return out, rows.Err()
}

// fileWrites are the plugin's unreverted writes of a file path on these videos (path →
// write id).
func (s *Service) fileWrites(ctx context.Context, id string, videos []string) (map[string]int64, error) {
	out := map[string]int64{}
	var rows *sql.Rows
	var err error
	q := `SELECT id, after FROM plugin_writes WHERE plugin_id = $1 AND reverted_at IS NULL
		AND (target = 'subtitle_files' OR (target = 'videos' AND field = 'poster_path')) AND `
	if s.sqlite() {
		ids, _ := json.Marshal(videos)
		rows, err = s.DB.QueryContext(ctx, q+`subject_id IN (SELECT value FROM json_each($2))`, id, string(ids))
	} else {
		rows, err = s.DB.QueryContext(ctx, q+`subject_id = ANY($2::uuid[])`, id, pq.Array(videos))
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var wid int64
		var after []byte
		if err := rows.Scan(&wid, &after); err != nil {
			return nil, err
		}
		var p string
		if json.Unmarshal(after, &p) == nil && p != "" {
			out[p] = wid
		}
	}
	return out, rows.Err()
}

func (s *Service) suggestions(ctx context.Context, id string) (Builtin, error) {
	b := Builtin{ID: Suggestions}
	rows, err := s.DB.QueryContext(ctx, `SELECT status, count(*), min(created_at), max(created_at)
		FROM (SELECT status, created_at FROM plugin_suggestions WHERE plugin_id = $1 LIMIT $2) x GROUP BY status ORDER BY status`,
		id, BuiltinCap+1)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	by := map[string]int64{}
	var oldest, newest *time.Time
	for rows.Next() {
		var status string
		var n int64
		var lo, hi nullTime
		if err := rows.Scan(&status, &n, &lo, &hi); err != nil {
			return b, err
		}
		by[status] = n
		b.Rows += n
		if t := lo.ptr(); t != nil && (oldest == nil || t.Before(*oldest)) {
			oldest = t
		}
		if t := hi.ptr(); t != nil && (newest == nil || t.After(*newest)) {
			newest = t
		}
	}
	if err := rows.Err(); err != nil {
		return b, err
	}
	b.More = b.Rows > BuiltinCap
	b.Rows = min(b.Rows, BuiltinCap)
	for _, st := range []string{"open", "accepted", "declined"} {
		b.Parts = append(b.Parts, Part{Name: st, Rows: by[st]})
	}
	b.Groups = []BuiltinGroup{{Group: GroupOpen, Label: GroupOpen, Rows: by["open"]},
		{Group: GroupDecided, Label: GroupDecided, Rows: by["accepted"] + by["declined"]}}
	b.Oldest, b.Newest = timeOf(oldest), timeOf(newest)
	ex, err := s.DB.QueryContext(ctx, `SELECT field, value, status, created_at FROM plugin_suggestions WHERE plugin_id = $1
		ORDER BY created_at DESC LIMIT 5`, id)
	if err != nil {
		return b, err
	}
	defer ex.Close()
	for ex.Next() {
		var field, value, status string
		var at nullTime
		if err := ex.Scan(&field, &value, &status, &at); err != nil {
			return b, err
		}
		if len(value) > 120 {
			value = value[:120] + "…"
		}
		b.Examples = append(b.Examples, Example{Title: field + ": " + value, Detail: status, At: timeOf(at.ptr())})
	}
	b.Deletable = b.Rows > 0
	return b, ex.Err()
}

// CountWrites is the plugin's attributed writes by state, and by target.
func CountWrites(ctx context.Context, db *sql.DB, id string) (WriteCounts, []Part, error) {
	var c WriteCounts
	rows, err := db.QueryContext(ctx, `SELECT w.target, `+StateSQL(isSQLite(db))+` AS state, count(*)
		FROM plugin_writes w WHERE w.plugin_id = $1 GROUP BY 1, 2 ORDER BY 1, 2`, id)
	if err != nil {
		return c, nil, err
	}
	defer rows.Close()
	byTarget := map[string]*Part{}
	var order []string
	for rows.Next() {
		var target, state string
		var n int64
		if err := rows.Scan(&target, &state, &n); err != nil {
			return c, nil, err
		}
		p := byTarget[target]
		if p == nil {
			p = &Part{Name: target, Revertible: i64(0), Changed: i64(0), Undone: i64(0)}
			byTarget[target] = p
			order = append(order, target)
		}
		p.Rows += n
		switch state {
		case WriteRevertible:
			c.Revertible += n
			*p.Revertible += n
		case WriteChanged:
			c.Changed += n
			*p.Changed += n
		default:
			c.Undone += n
			*p.Undone += n
		}
	}
	parts := make([]Part, 0, len(order))
	for _, t := range order {
		parts = append(parts, *byTarget[t])
	}
	return c, parts, rows.Err()
}

func (s *Service) writes(ctx context.Context, id string) (Builtin, error) {
	b := Builtin{ID: Writes}
	c, parts, err := CountWrites(ctx, s.DB, id)
	if err != nil {
		return b, err
	}
	b.Writes, b.Parts = &c, parts
	b.Rows = c.Revertible + c.Changed + c.Undone
	var lo, hi nullTime
	if err := s.DB.QueryRowContext(ctx, `SELECT min(at), max(at) FROM plugin_writes WHERE plugin_id = $1`, id).Scan(&lo, &hi); err != nil {
		return b, err
	}
	b.Oldest, b.Newest = timeOf(lo.ptr()), timeOf(hi.ptr())
	b.Groups = []BuiltinGroup{{Group: GroupUndone, Label: GroupUndone, Rows: c.Undone},
		{Group: GroupChanged, Label: GroupChanged, Rows: c.Changed}}
	b.Deletable = c.Undone+c.Changed > 0
	if !b.Deletable && c.Revertible > 0 {
		b.Note = "revertible_only"
	}
	ex, err := s.DB.QueryContext(ctx, `SELECT w.target, w.field, CAST(w.subject_id AS text), w.at, `+StateSQL(s.sqlite())+`
		FROM plugin_writes w WHERE w.plugin_id = $1 ORDER BY w.id DESC LIMIT 5`, id)
	if err != nil {
		return b, err
	}
	defer ex.Close()
	for ex.Next() {
		var target, field, subject, state string
		var at nullTime
		if err := ex.Scan(&target, &field, &subject, &at, &state); err != nil {
			return b, err
		}
		title := target
		if field != "" {
			title += "." + field
		}
		b.Examples = append(b.Examples, Example{Title: title, Detail: state + " " + subject, At: timeOf(at.ptr())})
	}
	return b, ex.Err()
}

// HealthTables are the health and activity tables, in delete order.
var HealthTables = []string{"plugin_invocations", "plugin_compute_usage", "plugin_write_lineage", "plugin_health"}

func (s *Service) health(ctx context.Context, id string) (Builtin, error) {
	b := Builtin{ID: Health}
	last := map[string]string{"plugin_invocations": "created_at", "plugin_compute_usage": "day",
		"plugin_write_lineage": "written_at", "plugin_health": "updated_at"}
	var newest *time.Time
	for _, t := range HealthTables {
		var n int64
		var hi nullTime
		if err := s.DB.QueryRowContext(ctx, `SELECT count(*), max(`+last[t]+`) FROM (SELECT `+last[t]+` FROM `+t+
			` WHERE plugin_id = $1 LIMIT $2) x`, id, BuiltinCap+1).Scan(&n, &hi); err != nil {
			return b, err
		}
		if n > BuiltinCap {
			b.More, n = true, BuiltinCap
		}
		b.Parts = append(b.Parts, Part{Name: t, Rows: n})
		b.Rows += n
		if p := hi.ptr(); p != nil && (newest == nil || p.After(*newest)) {
			newest = p
		}
	}
	b.Newest = timeOf(newest)
	b.Deletable = b.Rows > 0
	return b, nil
}

func (s *Service) settings(ctx context.Context, id string, fp *firstparty.FirstParty) (Builtin, error) {
	b := Builtin{ID: Settings, Settings: []Setting{}}
	for _, sec := range SettingsSections(id, fp) {
		b.Parts = append(b.Parts, Part{Name: sec.Section})
		var raw []byte
		err := s.DB.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = $1`, sec.Key).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return b, err
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil {
			b.Settings = append(b.Settings, Setting{Section: sec.Section, Key: sec.Key, Value: json.RawMessage(raw)})
			b.Parts[len(b.Parts)-1].Rows = 1
			b.Rows++
			continue
		}
		names := make([]string, 0, len(m))
		for k := range m {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			b.Settings = append(b.Settings, Setting{Section: sec.Section, Key: sec.Key, Name: k, Value: m[k]})
		}
		b.Parts[len(b.Parts)-1].Rows = int64(len(names))
		b.Rows += int64(len(names))
	}
	b.Deletable = b.Rows > 0
	return b, nil
}

// Installed reports whether a third-party plugin is installed: its plugin_installs row,
// and its component's want not absent. A removal only sets the want to absent; the
// plugin_installs row stays (the supervisor removes the files), so the row alone is not an
// install.
func Installed(ctx context.Context, q querier, id string) (bool, error) {
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM plugin_installs i WHERE i.plugin_id = $1
		AND COALESCE((SELECT want FROM components WHERE id = 'plugin.' || i.plugin_id), 'installed') <> 'absent'`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Service) grants(ctx context.Context, id string) (Builtin, error) {
	b := Builtin{ID: Grants}
	q := `SELECT array_to_json(capabilities)::text, array_to_json(libraries)::text, all_libraries, granted_at
		FROM plugin_grants WHERE plugin_id = $1`
	if s.sqlite() {
		q = `SELECT capabilities, libraries, all_libraries, granted_at FROM plugin_grants WHERE plugin_id = $1`
	}
	var caps, libs string
	var all bool
	var at nullTime
	err := s.DB.QueryRowContext(ctx, q, id).Scan(&caps, &libs, &all, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	g := GrantView{Capabilities: []string{}, Libraries: []string{}, AllLibraries: all}
	_ = json.Unmarshal([]byte(caps), &g.Capabilities)
	_ = json.Unmarshal([]byte(libs), &g.Libraries)
	if g.Capabilities == nil {
		g.Capabilities = []string{}
	}
	if g.Libraries == nil {
		g.Libraries = []string{}
	}
	b.Grants, b.Rows, b.Newest = &g, 1, timeOf(at.ptr())
	installed, err := Installed(ctx, s.DB, id)
	if err != nil {
		return b, err
	}
	b.Deletable = !installed
	if installed {
		b.Note = "installed"
	}
	return b, nil
}

// kept are the plugin ids that left rows in a built-in category (or files) and have no
// install: every id with data, minus the installed ones and the Maktaba plugins still
// installed.
func (s *Service) kept(ctx context.Context) ([]string, error) {
	seen := map[string]bool{}
	q := `SELECT DISTINCT plugin_id FROM plugin_data
		UNION SELECT DISTINCT plugin_id FROM plugin_suggestions
		UNION SELECT DISTINCT plugin_id FROM plugin_writes
		UNION SELECT DISTINCT plugin_id FROM plugin_health
		UNION SELECT DISTINCT plugin_id FROM plugin_invocations
		UNION SELECT DISTINCT plugin_id FROM plugin_compute_usage
		UNION SELECT DISTINCT plugin_id FROM plugin_write_lineage
		UNION SELECT DISTINCT plugin_id FROM plugin_grants
		UNION SELECT DISTINCT target_id FROM audit_log WHERE target_kind = 'plugin' AND action = 'plugin.action'
		UNION SELECT substr(key, 9) FROM app_settings WHERE key LIKE 'plugins.%'`
	rows, err := s.DB.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id sql.NullString
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		if id.Valid && pluginIDRe.MatchString(id.String) {
			seen[id.String] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if s.ArtifactsDir != "" {
		if ents, err := os.ReadDir(s.ArtifactsDir); err == nil {
			for _, e := range ents {
				if e.IsDir() && pluginIDRe.MatchString(e.Name()) {
					seen[e.Name()] = true
				}
			}
		}
	}
	out := []string{}
	for id := range seen {
		fp := s.plugin(id)
		if fp != nil {
			if s.state(ctx, id, fp) != "absent" {
				continue
			}
		} else if ok, err := Installed(ctx, s.DB, id); err != nil {
			return nil, err
		} else if ok {
			continue
		}
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}
