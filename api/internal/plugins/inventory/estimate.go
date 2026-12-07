package inventory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
)

// SQLiteExactUnder is the row count under which SQLite's estimate is an exact count.
const SQLiteExactUnder = 100000

// TableEstimate is one table's estimated rows and size.
type TableEstimate struct {
	Table      string `json:"table"`
	RowsAbout  *int64 `json:"rows_about"`
	BytesAbout *int64 `json:"bytes_about"`
}

// Example is one example row of a category.
type Example struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
	At     any    `json:"at"`
}

// Group is one group of a category (an eval set).
type Group struct {
	Group string `json:"group"`
	Label string `json:"label"`
}

// Category is one [[trusted.data]] as the page shows it.
type Category struct {
	ID               string          `json:"id"`
	Label            string          `json:"label"`
	What             string          `json:"what"`
	OnDelete         string          `json:"on_delete"`
	RowsAbout        *int64          `json:"rows_about"`
	BytesAbout       *int64          `json:"bytes_about"`
	Tables           []TableEstimate `json:"tables"`
	Examples         []Example       `json:"examples"`
	ExamplesComplete bool            `json:"examples_complete"`
	HasGroups        bool            `json:"has_groups"`
	Groups           []Group         `json:"groups"`
	GroupsComplete   bool            `json:"groups_complete"`
	Batch            int             `json:"batch"`
}

// Builtin is a built-in category every plugin has (README §6.4; 62.05: action records).
type Builtin struct {
	ID     string `json:"id"`
	Rows   int64  `json:"rows"`
	Oldest any    `json:"oldest"`
	Newest any    `json:"newest"`
}

// Inventory is GET /api/plugins/{id}/data.
type Inventory struct {
	Plugin     string     `json:"plugin"`
	Label      string     `json:"label"`
	State      string     `json:"state"`
	Categories []Category `json:"categories"`
	Builtin    []Builtin  `json:"builtin"`
}

// DefaultBatch is a category's rows per transaction when its manifest names none.
const DefaultBatch = 5000

var tableRe = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

func (s *Service) inventory(w http.ResponseWriter, r *http.Request) {
	id, fp, ok := s.pluginOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	lang := langOf(r)
	out := Inventory{Plugin: id, Label: id, State: s.state(ctx, fp), Categories: []Category{}, Builtin: []Builtin{}}
	if fp != nil {
		if name, _ := fp.Manifest["name"].(string); name != "" {
			out.Label = word(fp, lang, name)
		}
		if strs, ok := fp.Manifest["strings"].(map[string]any); ok {
			if k, _ := strs["name"].(string); k != "" {
				out.Label = word(fp, lang, k)
			}
		}
		for i := range fp.Trusted.Data {
			c, err := s.categoryOf(ctx, fp, &fp.Trusted.Data[i], lang)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			out.Categories = append(out.Categories, c)
		}
	}
	b, err := s.actionRecords(ctx, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out.Builtin = append(out.Builtin, b)
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) categoryOf(ctx context.Context, fp *firstparty.FirstParty, d *firstparty.DataCategory, lang string) (Category, error) {
	c := Category{ID: d.ID, Label: word(fp, lang, d.Label), What: word(fp, lang, d.What), OnDelete: word(fp, lang, d.OnDelete),
		Tables: []TableEstimate{}, Examples: []Example{}, Groups: []Group{}, HasGroups: d.Groups != "", Batch: d.Batch,
		ExamplesComplete: true, GroupsComplete: true}
	if c.Batch == 0 {
		c.Batch = DefaultBatch
	}
	estimated := map[string]bool{}
	for _, t := range d.Estimate {
		estimated[t] = true
	}
	if len(estimated) == 0 {
		for _, t := range d.Tables {
			estimated[t] = true
		}
	}
	var rows, bytes int64
	var known, knownBytes bool
	for _, t := range d.Tables {
		e, err := s.estimate(ctx, t)
		if err != nil {
			return c, err
		}
		c.Tables = append(c.Tables, e)
		if estimated[t] && e.RowsAbout != nil {
			rows += *e.RowsAbout
			known = true
		}
		if e.BytesAbout != nil {
			bytes += *e.BytesAbout
			knownBytes = true
		}
	}
	if known {
		c.RowsAbout = &rows
	}
	if knownBytes {
		c.BytesAbout = &bytes
	}
	if d.Examples != "" {
		complete := s.read(ctx, fp, d.Examples, 5, func(cols []string, vals []any) {
			ex := Example{}
			for i, col := range cols {
				switch col {
				case "title":
					ex.Title = text(vals[i])
				case "detail":
					ex.Detail = text(vals[i])
				case "at":
					ex.At = timeOrText(vals[i])
				}
			}
			c.Examples = append(c.Examples, ex)
		})
		c.ExamplesComplete = complete
	}
	if d.Groups != "" {
		complete := s.read(ctx, fp, d.Groups, GroupsLimit, func(cols []string, vals []any) {
			g := Group{}
			for i, col := range cols {
				switch col {
				case "group":
					g.Group = text(vals[i])
				case "label":
					g.Label = text(vals[i])
				}
			}
			if g.Group != "" {
				c.Groups = append(c.Groups, g)
			}
		})
		c.GroupsComplete = complete
	}
	return c, nil
}

// estimate is a table's rows and size, never counted on Postgres (the planner's numbers),
// and on SQLite counted only under SQLiteExactUnder rows.
func (s *Service) estimate(ctx context.Context, table string) (TableEstimate, error) {
	e := TableEstimate{Table: table}
	if !tableRe.MatchString(table) {
		return e, nil
	}
	if !s.sqlite() {
		var rows sql.NullFloat64
		var size sql.NullInt64
		err := s.DB.QueryRowContext(ctx, `SELECT c.reltuples::float8, pg_total_relation_size(c.oid)
			FROM pg_class c WHERE c.oid = to_regclass($1)`, "public."+table).Scan(&rows, &size)
		if errors.Is(err, sql.ErrNoRows) {
			return e, nil
		}
		if err != nil {
			return e, err
		}
		if rows.Valid && rows.Float64 >= 0 {
			n := int64(rows.Float64)
			e.RowsAbout = &n
		} else if size.Valid && size.Int64 <= 8192*16 {
			// never analysed (reltuples -1) and small: nothing worth estimating
			var n int64
			if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n); err == nil {
				e.RowsAbout = &n
			}
		}
		if size.Valid {
			b := size.Int64
			e.BytesAbout = &b
		}
		return e, nil
	}
	var exists int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = $1`, table).
		Scan(&exists); err != nil || exists == 0 {
		return e, err
	}
	var n int64
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT 1 FROM `+table+` LIMIT `+
		strconv.Itoa(SQLiteExactUnder+1)+`)`).Scan(&n); err != nil {
		return e, err
	}
	if n <= SQLiteExactUnder {
		e.RowsAbout = &n
	} else {
		var stat sql.NullString
		err := s.DB.QueryRowContext(ctx, `SELECT stat FROM sqlite_stat1 WHERE tbl = $1 ORDER BY idx IS NOT NULL LIMIT 1`, table).Scan(&stat)
		if err == nil && stat.Valid {
			if v, perr := strconv.ParseInt(strings.Fields(stat.String)[0], 10, 64); perr == nil {
				e.RowsAbout = &v
			}
		}
		if e.RowsAbout == nil {
			e.RowsAbout = &n // at least this many
		}
	}
	var size sql.NullInt64
	if err := s.DB.QueryRowContext(ctx, `SELECT sum(pgsize) FROM dbstat WHERE name = $1`, table).Scan(&size); err == nil && size.Valid {
		b := size.Int64
		e.BytesAbout = &b
	}
	return e, nil
}

// read runs one of the plugin's read statements (examples or groups) with no arguments,
// read-only, as the plugin's role on Postgres, for at most ExamplesTimeout; each row to
// add, at most limit rows. It answers false when the read did not complete (the time ran
// out, the role is not usable here, the statement is missing or failed).
func (s *Service) read(ctx context.Context, fp *firstparty.FirstParty, name string, limit int, add func(cols []string, vals []any)) bool {
	var st *statements.Statement
	for i := range fp.Statements {
		if fp.Statements[i].Name == name {
			st = &fp.Statements[i]
		}
	}
	if st == nil || st.Mode != "read" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, ExamplesTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: !s.sqlite()})
	if err != nil {
		return false
	}
	defer func() { _ = tx.Rollback() }()
	if !s.sqlite() {
		role := statements.Role(fp.ID)
		if !s.roleUsable(ctx, role) {
			// never wider rights than the plugin's own
			return false
		}
		if _, err := tx.ExecContext(ctx, `SET LOCAL ROLE `+quoteIdent(role)); err != nil {
			return false
		}
		if _, err := tx.ExecContext(ctx, `SET LOCAL statement_timeout = `+strconv.Itoa(int(ExamplesTimeout/time.Millisecond))); err != nil {
			return false
		}
	}
	rows, err := tx.QueryContext(ctx, st.Text)
	if err != nil {
		s.log().Warn("plugin_data_read_failed", "plugin", fp.ID, "statement", name, "err", err)
		return false
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return false
	}
	n := 0
	for rows.Next() {
		if n == limit {
			return false
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return false
		}
		add(cols, vals)
		n++
	}
	return rows.Err() == nil
}

func (s *Service) roleUsable(ctx context.Context, role string) bool {
	if s.RoleUsable != nil {
		return s.RoleUsable(ctx, role)
	}
	var ok bool
	err := s.DB.QueryRowContext(ctx, `SELECT to_regrole($1::text) IS NOT NULL AND pg_has_role(current_user, $1::text, 'MEMBER')`,
		role).Scan(&ok)
	return err == nil && ok
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	default:
		return fmt.Sprint(x)
	}
}

func timeOrText(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	}
	return text(v)
}

// actionRecords is the plugin's plugin.action audit rows: how many, the oldest and newest
// (the audit_log_target index's range).
func (s *Service) actionRecords(ctx context.Context, plugin string) (Builtin, error) {
	b := Builtin{ID: ActionRecords}
	var oldest, newest nullTime
	err := s.DB.QueryRowContext(ctx, `SELECT count(*), min(occurred_at), max(occurred_at) FROM audit_log
		WHERE target_kind = 'plugin' AND target_id = $1 AND action = 'plugin.action'`, plugin).Scan(&b.Rows, &oldest, &newest)
	if err != nil {
		return b, err
	}
	if t := oldest.ptr(); t != nil {
		b.Oldest = t.Format(time.RFC3339)
	}
	if t := newest.ptr(); t != nil {
		b.Newest = t.Format(time.RFC3339)
	}
	return b, nil
}
