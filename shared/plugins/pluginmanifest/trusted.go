package pluginmanifest

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// The trusted keys of Epic 62 (story 62.01 §3): screens, actions, data categories, owned
// tables, host ops and catch-up statements. They exist only in a trusted manifest (the
// [trusted] table is x-trusted-only), and are checked after R10 in every validator:
//
//	T1 host_ops are in hostops.json
//	T2 actions: names once; a statement action has a statement, a host action an op of
//	   host_ops; an undo names another action of the plugin
//	T3 screens: ids and paths once; a path under one of the plugin's prefixes
//	   (screen-routes.json); a core route's path only when listed in replaces_core
//	T4 catchup: a stage of the plugin to a statement name
//	T5 data: owns ⊆ db.write; each owned table in exactly one category; a category's
//	   tables owned, its estimate among its tables; groups with group_key
//
// and, with the package's files, after the package rules:
//
//	T6 every action input a JSON object of at most 16 KiB; a statement action's statement
//	   in queries/ (a reviewer's read statement with the scope libraries $n)
//	T7 every screen passes CheckScreen
//	T8 data statements: count, examples and groups are reads; each delete (and its _group
//	   twin when the category has groups) a write with the inventory scope, of one of the
//	   category's tables, in the paged template; together they cover the tables
//	T9 catchup statements are reads
//	T10 every i18n key a screen, action, nav entry or data category names is in both
//	   i18n files
//
// The database checks of a category (the cascade walk, the indexes, the delete order) are
// tools/plugins/statements_build.py's, against the migrated database (story 62.05).

// MaxActionInput is the size limit of an action's input schema.
const MaxActionInput = 16 << 10

var (
	statementNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$`)
	librariesScope  = regexp.MustCompile(`^libraries \$[1-9][0-9]*$`)
	// the range form of a paged delete (README §6.1; story 62.05: the IN (SELECT … LIMIT $1)
	// form plans a hash semi join over a scan of the whole table on Postgres 17)
	deleteTemplate = regexp.MustCompile(`^DELETE FROM ([a-z][a-z0-9_]*) WHERE ([a-z][a-z0-9_]*) > \$2 AND ([a-z][a-z0-9_]*) <= \( ?SELECT ([a-z][a-z0-9_]*) FROM \( ?SELECT ([a-z][a-z0-9_]*) FROM ([a-z][a-z0-9_]*) WHERE ([a-z][a-z0-9_]*) > \$2 ORDER BY ([a-z][a-z0-9_]*) LIMIT \$1 ?\) (?:AS )?[a-z][a-z0-9_]* ORDER BY ([a-z][a-z0-9_]*) DESC LIMIT 1 ?\) RETURNING ([a-z][a-z0-9_]*)$`)
	deleteGrouped  = regexp.MustCompile(`^DELETE FROM ([a-z][a-z0-9_]*) WHERE ([a-z][a-z0-9_]*) = \$3 AND ([a-z][a-z0-9_]*) > \$2 AND ([a-z][a-z0-9_]*) <= \( ?SELECT ([a-z][a-z0-9_]*) FROM \( ?SELECT ([a-z][a-z0-9_]*) FROM ([a-z][a-z0-9_]*) WHERE ([a-z][a-z0-9_]*) = \$3 AND ([a-z][a-z0-9_]*) > \$2 ORDER BY ([a-z][a-z0-9_]*) LIMIT \$1 ?\) (?:AS )?[a-z][a-z0-9_]* ORDER BY ([a-z][a-z0-9_]*) DESC LIMIT 1 ?\) RETURNING ([a-z][a-z0-9_]*)$`)
)

func objs(v any) []map[string]any {
	l, _ := v.([]any)
	out := make([]map[string]any, 0, len(l))
	for _, x := range l {
		out = append(out, x.(map[string]any))
	}
	return out
}

func strList(v any) []string {
	l, _ := v.([]any)
	out := make([]string, 0, len(l))
	for _, x := range l {
		out = append(out, x.(string))
	}
	return out
}

func setOf(l []string) map[string]bool {
	out := make(map[string]bool, len(l))
	for _, x := range l {
		out[x] = true
	}
	return out
}

// routeKey writes a route with its parameters unnamed (/review/studio/:videoId is
// /review/studio/:), so two spellings of one route compare equal.
func routeKey(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") {
			segs[i] = ":"
		}
	}
	return strings.Join(segs, "/")
}

// coreRouteOf answers the core route a path takes ("" for none): the same route, or a
// path under a route ending in /*.
func coreRouteOf(path string) string {
	key := routeKey(path)
	for _, r := range coreRoutes {
		if base, ok := strings.CutSuffix(r, "/*"); ok {
			b := routeKey(base)
			if key == b || strings.HasPrefix(key, b+"/") {
				return r
			}
			continue
		}
		if routeKey(r) == key {
			return r
		}
	}
	return ""
}

func trustedRules(m map[string]any, subjects map[string]string) Errors {
	t, _ := m["trusted"].(map[string]any)
	if t == nil {
		return nil
	}
	var errs Errors
	add := func(code, path, detail string) { errs = append(errs, Error{Code: code, Path: path, Detail: detail}) }
	// T1
	declared := strList(t["host_ops"])
	for i, op := range declared {
		if !hostOps[op] {
			add(CodeBadAction, "trusted/host_ops/"+strconv.Itoa(i), op)
		}
	}
	ops := setOf(declared)
	// T2
	actions := map[string]bool{}
	for i, a := range objs(t["action"]) {
		base := "trusted/action/" + strconv.Itoa(i)
		name := a["name"].(string)
		if actions[name] {
			add(CodeBadAction, base+"/name", name)
		}
		actions[name] = true
		_, hasStatement := a["statement"]
		op, hasOp := a["op"].(string)
		switch a["kind"] {
		case "statement":
			if !hasStatement || hasOp {
				add(CodeBadAction, base+"/statement", "kind statement")
			}
		case "host":
			switch {
			case !hasOp || hasStatement:
				add(CodeBadAction, base+"/op", "kind host")
			case !ops[op]:
				add(CodeBadAction, base+"/op", op)
			}
		}
	}
	for i, a := range objs(t["action"]) {
		if u, ok := a["undo"].(string); ok && (!actions[u] || u == a["name"]) {
			add(CodeBadAction, "trusted/action/"+strconv.Itoa(i)+"/undo", u)
		}
	}
	// T3
	route, routed := screenRoutes[m["id"].(string)]
	replaces := map[string]bool{}
	for _, r := range route.ReplacesCore {
		replaces[routeKey(r)] = true
	}
	ids, paths := map[string]bool{}, map[string]bool{}
	for i, s := range objs(t["screen"]) {
		base := "trusted/screen/" + strconv.Itoa(i)
		id, path := s["id"].(string), s["path"].(string)
		if ids[id] {
			add(CodeBadScreen, base+"/id", id)
		}
		ids[id] = true
		if paths[routeKey(path)] {
			add(CodeBadScreen, base+"/path", path)
		}
		paths[routeKey(path)] = true
		under := false
		for _, p := range route.Prefixes {
			if path == p || strings.HasPrefix(path, p+"/") {
				under = true
			}
		}
		if !routed || !under {
			add(CodeBadScreen, base+"/path", path)
			continue
		}
		if core := coreRouteOf(path); core != "" && !replaces[routeKey(path)] {
			add(CodeBadScreen, base+"/path", core)
		}
	}
	// T4
	if c, ok := t["catchup"].(map[string]any); ok {
		for _, stage := range sortedKeys(c) {
			path := "trusted/catchup/" + stage
			if _, own := subjects[stage]; !own {
				add(CodeInvalid, path, stage)
				continue
			}
			if s, ok := c[stage].(string); !ok || len(s) > 128 || !statementNameRe.MatchString(s) {
				add(CodeInvalid, path, "statement")
			}
		}
	}
	// T5
	db, _ := t["db"].(map[string]any)
	writes := setOf(strList(db["write"]))
	owns := strList(t["owns"])
	owned := setOf(owns)
	for i, o := range owns {
		if !writes[o] {
			add(CodeBadData, "trusted/owns/"+strconv.Itoa(i), o)
		}
	}
	in := map[string]int{}
	cats := map[string]bool{}
	for i, d := range objs(t["data"]) {
		base := "trusted/data/" + strconv.Itoa(i)
		if id := d["id"].(string); cats[id] {
			add(CodeBadData, base+"/id", id)
		} else {
			cats[id] = true
		}
		tables := strList(d["tables"])
		for j, tb := range tables {
			if !owned[tb] {
				add(CodeBadData, base+"/tables/"+strconv.Itoa(j), tb)
			}
			in[tb]++
		}
		mine := setOf(tables)
		for j, e := range strList(d["estimate"]) {
			if !mine[e] {
				add(CodeBadData, base+"/estimate/"+strconv.Itoa(j), e)
			}
		}
		_, groups := d["groups"]
		gk, keyed := d["group_key"].(string)
		if groups != keyed {
			add(CodeBadData, base+"/group_key", "groups and group_key")
		} else if keyed {
			if tb, _, _ := strings.Cut(gk, "."); !mine[tb] {
				add(CodeBadData, base+"/group_key", gk)
			}
		}
	}
	for i, o := range owns {
		if in[o] != 1 {
			add(CodeBadData, "trusted/owns/"+strconv.Itoa(i), o)
		}
	}
	return errs
}

// statementFile is one queries/<name>.sql as the package rules read it: its header and
// its text with every run of white space one space.
type statementFile struct {
	mode, scope string
	tables      []string
	text        string
}

func readStatement(files Files, name string) *statementFile {
	raw, ok := files("queries/" + name + ".sql")
	if !ok {
		return nil
	}
	st := &statementFile{}
	lines := strings.Split(string(raw), "\n")
	i := 0
	for ; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		rest, ok := strings.CutPrefix(line, "--")
		if !ok {
			break
		}
		k, v, ok := strings.Cut(rest, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "mode":
			st.mode = v
		case "scope":
			st.scope = v
		case "tables":
			for _, tb := range strings.Split(v, ",") {
				if tb = strings.TrimSuffix(strings.TrimSpace(tb), "*"); tb != "" {
					st.tables = append(st.tables, tb)
				}
			}
		}
	}
	st.text = strings.TrimSuffix(strings.Join(strings.Fields(strings.Join(lines[i:], "\n")), " "), ";")
	return st
}

func (st *statementFile) hasScope(re *regexp.Regexp, exact string) bool {
	for _, s := range strings.Split(st.scope, ",") {
		s = strings.TrimSpace(s)
		if re != nil && re.MatchString(s) || exact != "" && s == exact {
			return true
		}
	}
	return false
}

// pagedDelete answers the table a delete statement pages through, "" when its text is not
// the template (README §6.1, in its range form):
//
//	DELETE FROM t WHERE [g = $3 AND] pk > $2 AND pk <= (SELECT pk FROM (SELECT pk FROM t
//	  WHERE [g = $3 AND] pk > $2 ORDER BY pk LIMIT $1) page ORDER BY pk DESC LIMIT 1)
//	RETURNING pk
//
// The parse-tree check (either order of the conditions) is tools/plugins/statements_build.py's.
func pagedDelete(text string, grouped bool) string {
	re, tables, group, keys := deleteTemplate, [2]int{1, 6}, [2]int{}, []int{2, 3, 4, 5, 7, 8, 9, 10}
	if grouped {
		re, tables, group, keys = deleteGrouped, [2]int{1, 7}, [2]int{2, 8}, []int{3, 4, 5, 6, 9, 10, 11, 12}
	}
	g := re.FindStringSubmatch(text)
	if g == nil || g[tables[0]] != g[tables[1]] || g[group[0]] != g[group[1]] {
		return ""
	}
	for _, k := range keys {
		if g[k] != g[keys[0]] {
			return ""
		}
	}
	return g[1]
}

func trustedPackageRules(m map[string]any, files Files) Errors {
	t, _ := m["trusted"].(map[string]any)
	if t == nil {
		return nil
	}
	var errs Errors
	add := func(code, path, detail string) { errs = append(errs, Error{Code: code, Path: path, Detail: detail}) }
	words := map[string]map[string]any{}
	for _, lang := range []string{"en", "ar"} {
		if raw, ok := files("i18n/" + lang + ".json"); ok {
			var w map[string]any
			if json.Unmarshal(raw, &w) == nil {
				words[lang] = w
			}
		}
	}
	need := func(key, path string) {
		for _, lang := range []string{"en", "ar"} {
			if w, ok := words[lang][key].(string); !ok || strings.TrimSpace(w) == "" {
				add(CodeMissingString, path, lang)
			}
		}
	}
	// T6
	actions := map[string]bool{}
	for i, a := range objs(t["action"]) {
		base := "trusted/action/" + strconv.Itoa(i)
		actions[a["name"].(string)] = true
		input := a["input"].(string)
		raw, ok := files(input)
		switch {
		case !ok:
			add(CodeMissingFile, base+"/input", input)
		case len(raw) > MaxActionInput:
			add(CodeBadAction, base+"/input", "size")
		default:
			var doc map[string]any
			if json.Unmarshal(raw, &doc) != nil || doc == nil {
				add(CodeBadAction, base+"/input", input)
			}
		}
		if c, ok := a["confirm"].(string); ok {
			need(c, base+"/confirm")
		}
		name, ok := a["statement"].(string)
		if !ok {
			continue
		}
		st := readStatement(files, name)
		switch {
		case st == nil || st.mode != "read" && st.mode != "write":
			add(CodeBadAction, base+"/statement", name)
		case a["role"] == "reviewer" && st.mode == "read" && !st.hasScope(librariesScope, ""):
			add(CodeBadAction, base+"/statement", name)
		}
	}
	// T7
	screens := map[string]bool{}
	for _, s := range objs(t["screen"]) {
		screens[s["id"].(string)] = true
	}
	for i, s := range objs(t["screen"]) {
		base := "trusted/screen/" + strconv.Itoa(i)
		if nav, ok := s["nav"].(map[string]any); ok {
			need(nav["label"].(string), base+"/nav/label")
		}
		file := s["file"].(string)
		raw, ok := files(file)
		if !ok {
			add(CodeMissingFile, base+"/file", file)
			continue
		}
		params := map[string]bool{}
		for _, seg := range strings.Split(s["path"].(string), "/") {
			if p, ok := strings.CutPrefix(seg, ":"); ok {
				params[p] = true
			}
		}
		keys, serrs := CheckScreen(raw, ScreenContext{Actions: actions, Screens: screens, Params: params})
		for _, e := range serrs {
			add(CodeBadScreen, base+"/file", strings.TrimSpace(e.Path+" "+e.Detail))
		}
		for _, k := range keys {
			need(k, base+"/file")
		}
	}
	// T8
	for i, d := range objs(t["data"]) {
		base := "trusted/data/" + strconv.Itoa(i)
		for _, k := range []string{"label", "what", "on_delete"} {
			need(d[k].(string), base+"/"+k)
		}
		for _, k := range []string{"count", "examples", "groups"} {
			name, ok := d[k].(string)
			if !ok {
				continue
			}
			if st := readStatement(files, name); st == nil || st.mode != "read" {
				add(CodeBadData, base+"/"+k, name)
			}
		}
		_, groups := d["groups"]
		tables := strList(d["tables"])
		mine := setOf(tables)
		covered := map[string]bool{}
		for j, name := range strList(d["delete"]) {
			path := base + "/delete/" + strconv.Itoa(j)
			names := []string{name}
			if groups {
				names = append(names, name+"_group")
			}
			for n, sn := range names {
				st := readStatement(files, sn)
				if st == nil || st.mode != "write" || !st.hasScope(nil, "inventory") || len(st.tables) != 1 || !mine[st.tables[0]] {
					add(CodeBadData, path, sn)
					continue
				}
				if pagedDelete(st.text, n == 1) != st.tables[0] {
					add(CodeBadData, path, sn)
					continue
				}
				covered[st.tables[0]] = true
			}
		}
		for _, tb := range tables {
			if !covered[tb] {
				add(CodeBadData, base+"/tables", tb)
			}
		}
	}
	// T9
	if c, ok := t["catchup"].(map[string]any); ok {
		for _, stage := range sortedKeys(c) {
			name := c[stage].(string)
			if st := readStatement(files, name); st == nil || st.mode != "read" {
				add(CodeInvalid, "trusted/catchup/"+stage, name)
			}
		}
	}
	return errs
}
