//! Epic 62 story 62.01: a trusted manifest's screens, actions, data categories, owned
//! tables, host ops and catch-up statements, and the screen@1 documents its screens name.
//! Go's `pluginmanifest` screen.go and trusted.go, check for check (S1-S6, T1-T10), so the
//! four validators agree on the shared corpus.

use std::collections::{BTreeMap, BTreeSet};
use std::sync::OnceLock;

use regex::Regex;
use serde_json::{Map, Value};

use super::{
    arr, check, join, loaded, s, Files, ManifestError, CODE_BAD_ACTION, CODE_BAD_DATA, CODE_BAD_SCREEN, CODE_INVALID,
    CODE_MISSING_FILE, CODE_MISSING_STRING, CORE_ROUTES, HOST_OPS, SCREEN_ROUTES, SCREEN_SCHEMA,
};

/// The size limit of one screen document.
pub const MAX_SCREEN_BYTES: usize = 64 << 10;
/// The longest string a screen may hold, in characters.
pub const MAX_SCREEN_TEXT: usize = 200;
/// The size limit of an action's input schema.
pub const MAX_ACTION_INPUT: usize = 16 << 10;

/// What a screen may name outside itself: its plugin's actions and screens, and its own
/// path's parameters (`/review/studio/:videoId` has `videoId`).
#[derive(Debug, Clone, Default)]
pub struct ScreenContext {
    pub actions: BTreeSet<String>,
    pub screens: BTreeSet<String>,
    pub params: BTreeSet<String>,
}

pub(crate) struct ScreenData {
    root: Value,
    source: Value,
    blocks: BTreeMap<String, Value>,
    keys: BTreeMap<String, Vec<String>>,
    routes: Map<String, Value>,
    host_ops: BTreeSet<String>,
    core_routes: Vec<String>,
}

impl ScreenData {
    pub(crate) fn load() -> Self {
        let doc: Value = serde_json::from_str(SCREEN_SCHEMA).expect("screen.schema.json");
        let mut root = doc.as_object().expect("screen schema").clone();
        root.retain(|k, _| !k.starts_with("x-"));
        let blocks =
            doc["x-blocks"].as_object().expect("x-blocks").iter().map(|(k, v)| (k.clone(), v.clone())).collect();
        let keys = doc["x-keys"]
            .as_object()
            .expect("x-keys")
            .iter()
            .map(|(k, v)| {
                (k.clone(), v.as_array().expect("keys").iter().map(|x| x.as_str().unwrap_or("").to_string()).collect())
            })
            .collect();
        let routes: Value = serde_json::from_str(SCREEN_ROUTES).expect("screen-routes.json");
        let ops: Value = serde_json::from_str(HOST_OPS).expect("hostops.json");
        let core: Value = serde_json::from_str(CORE_ROUTES).expect("core-routes.json");
        Self {
            root: Value::Object(root),
            source: doc["x-source"].clone(),
            blocks,
            keys,
            routes: routes.as_object().expect("routes").clone(),
            host_ops: arr(&ops, "ops").iter().map(|o| s(o, "name").to_string()).collect(),
            core_routes: arr(&core, "routes").iter().filter_map(Value::as_str).map(str::to_string).collect(),
        }
    }

    /// Every schema node, for the keyword and pattern check at load.
    pub(crate) fn nodes(&self) -> Vec<&Value> {
        let mut out = vec![&self.root, &self.source];
        out.extend(self.blocks.values());
        out
    }
}

fn data() -> &'static ScreenData {
    &loaded().screen
}

/// Whether hostops.json lists the op.
pub fn host_op_known(op: &str) -> bool {
    data().host_ops.contains(op)
}

fn re(p: &str) -> &'static Regex {
    static CACHE: OnceLock<std::sync::Mutex<BTreeMap<String, &'static Regex>>> = OnceLock::new();
    let m = CACHE.get_or_init(Default::default);
    let mut g = m.lock().expect("regex cache");
    g.entry(p.to_string()).or_insert_with(|| Box::leak(Box::new(Regex::new(p).expect("pattern"))))
}

const SOURCE_NAME: &str = r"^[a-z][a-z0-9_]{0,31}$";
const FIELD_NAME: &str = r"^[A-Za-z_][A-Za-z0-9_]{0,63}$";
const STATEMENT_NAME: &str = r"^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$";
const LIBRARIES_SCOPE: &str = r"^libraries \$[1-9][0-9]*$";
// the range form of a paged delete (README §6.1; story 62.05: the IN (SELECT … LIMIT $1)
// form plans a hash semi join over a scan of the whole table on Postgres 17)
const DELETE: &str = r"^DELETE FROM ([a-z][a-z0-9_]*) WHERE ([a-z][a-z0-9_]*) > \$2 AND ([a-z][a-z0-9_]*) <= \( ?SELECT ([a-z][a-z0-9_]*) FROM \( ?SELECT ([a-z][a-z0-9_]*) FROM ([a-z][a-z0-9_]*) WHERE ([a-z][a-z0-9_]*) > \$2 ORDER BY ([a-z][a-z0-9_]*) LIMIT \$1 ?\) (?:AS )?[a-z][a-z0-9_]* ORDER BY ([a-z][a-z0-9_]*) DESC LIMIT 1 ?\) RETURNING ([a-z][a-z0-9_]*)$";
const DELETE_GROUPED: &str = r"^DELETE FROM ([a-z][a-z0-9_]*) WHERE ([a-z][a-z0-9_]*) = \$3 AND ([a-z][a-z0-9_]*) > \$2 AND ([a-z][a-z0-9_]*) <= \( ?SELECT ([a-z][a-z0-9_]*) FROM \( ?SELECT ([a-z][a-z0-9_]*) FROM ([a-z][a-z0-9_]*) WHERE ([a-z][a-z0-9_]*) = \$3 AND ([a-z][a-z0-9_]*) > \$2 ORDER BY ([a-z][a-z0-9_]*) LIMIT \$1 ?\) (?:AS )?[a-z][a-z0-9_]* ORDER BY ([a-z][a-z0-9_]*) DESC LIMIT 1 ?\) RETURNING ([a-z][a-z0-9_]*)$";

fn walk_strings(v: &Value, path: &str, f: &mut dyn FnMut(&str, &str)) {
    match v {
        Value::String(x) => f(path, x),
        Value::Object(o) => {
            let mut keys: Vec<&String> = o.keys().collect();
            keys.sort();
            for k in keys {
                walk_strings(&o[k.as_str()], &join(path, k), f);
            }
        }
        Value::Array(a) => {
            for (i, x) in a.iter().enumerate() {
                walk_strings(x, &join(path, &i.to_string()), f);
            }
        }
        _ => {}
    }
}

fn valid_binding(
    b: &str,
    kinds: &BTreeMap<String, String>,
    filters: &BTreeSet<String>,
    params: &BTreeSet<String>,
) -> bool {
    let parts: Vec<&str> = b[1..].split('.').collect();
    let field = |ps: &[&str]| (1..=3).contains(&ps.len()) && ps.iter().all(|p| re(FIELD_NAME).is_match(p));
    let kind = |id: &str| kinds.get(id).map(String::as_str).unwrap_or("");
    match parts[0] {
        "param" => parts.len() == 2 && params.contains(parts[1]),
        "filter" => parts.len() == 2 && filters.contains(parts[1]),
        "sel" => {
            if parts.len() < 3 {
                return false;
            }
            let k = kind(parts[1]);
            if parts.len() == 3 && parts[2] == "changed" {
                return k == "transcript_line";
            }
            matches!(k, "queue" | "table" | "lines") && field(&parts[2..])
        }
        "checked" => parts.len() == 2 && matches!(kind(parts[1]), "table" | "lines"),
        "value" => parts.len() == 2 && matches!(kind(parts[1]), "transcript_line" | "form"),
        "row" | "result" => field(&parts[1..]),
        _ => false,
    }
}

fn as_screen_errors(errs: Vec<ManifestError>) -> Vec<ManifestError> {
    errs.into_iter()
        .map(|e| {
            let d = if e.code == CODE_BAD_SCREEN {
                e.detail
            } else {
                format!("{} {}", e.code, e.detail).trim().to_string()
            };
            ManifestError::new(CODE_BAD_SCREEN, &e.path, &d)
        })
        .collect()
}

/// Check one screen@1 document against its plugin (Go's CheckScreen): the i18n keys it
/// names (sorted, once each) and every refusal, each `manifest_bad_screen` with the path
/// inside the document and a detail.
pub fn check_screen(raw: &[u8], ctx: &ScreenContext) -> (Vec<String>, Vec<ManifestError>) {
    let d = data();
    let bad = |path: &str, detail: &str| ManifestError::new(CODE_BAD_SCREEN, path, detail);
    if raw.len() > MAX_SCREEN_BYTES {
        return (vec![], vec![bad("", "size")]);
    }
    let Ok(doc) = serde_json::from_slice::<Value>(raw) else {
        return (vec![], vec![bad("", "not JSON")]);
    };
    // S2: the structure
    let mut errs = Vec::new();
    check(&d.root, &doc, "", CODE_BAD_SCREEN, true, &mut errs);
    if !errs.is_empty() {
        return (vec![], as_screen_errors(errs));
    }
    let empty = Map::new();
    let sources = doc.get("sources").and_then(Value::as_object).unwrap_or(&empty);
    for (name, src) in sources {
        let path = join("sources", name);
        if !re(SOURCE_NAME).is_match(name) {
            errs.push(bad(&path, "name"));
            continue;
        }
        check(&d.source, src, &path, CODE_BAD_SCREEN, true, &mut errs);
    }
    let blocks = arr(&doc, "blocks");
    let mut kinds: BTreeMap<String, String> = BTreeMap::new();
    for (i, b) in blocks.iter().enumerate() {
        let path = format!("blocks/{i}");
        check(&d.blocks[s(b, "type")], b, &path, CODE_BAD_SCREEN, true, &mut errs);
        if kinds.insert(s(b, "id").to_string(), s(b, "type").to_string()).is_some() {
            errs.push(bad(&format!("{path}/id"), &format!("duplicate {}", s(b, "id"))));
        }
    }
    if !errs.is_empty() {
        return (vec![], as_screen_errors(errs));
    }
    // S3: every string
    walk_strings(&doc, "", &mut |path, x| {
        if x.chars().count() > MAX_SCREEN_TEXT {
            errs.push(bad(path, "length"));
        } else if x.chars().any(|c| c < '\u{20}' || c == '\u{7f}') {
            errs.push(bad(path, "control character"));
        }
    });
    // S4: what it names
    let mut keys: BTreeSet<String> = BTreeSet::new();
    let mut filters: BTreeSet<String> = BTreeSet::new();
    let action = |errs: &mut Vec<ManifestError>, path: &str, v: Option<&Value>| {
        if let Some(a) = v.and_then(Value::as_str) {
            if !ctx.actions.contains(a) {
                errs.push(bad(path, &format!("action {a}")));
            }
        }
    };
    for (name, src) in sources {
        action(&mut errs, &format!("{}/action", join("sources", name)), src.get("action"));
    }
    let mut reserved: BTreeSet<String> = d.keys.get("*").cloned().unwrap_or_default().into_iter().collect();
    let mut buttons: Vec<(String, &Value)> = Vec::new();
    let options = |errs: &mut Vec<ManifestError>, keys: &mut BTreeSet<String>, path: &str, f: &Value| {
        if let Some(l) = f.get("label").and_then(Value::as_str) {
            keys.insert(l.to_string());
        }
        let opts = f.get("options").and_then(Value::as_array);
        if (s(f, "kind") == "select") != opts.is_some() {
            errs.push(bad(path, "options only on a select"));
        }
        for o in opts.map(Vec::as_slice).unwrap_or(&[]) {
            keys.insert(o[1].as_str().unwrap_or("").to_string());
        }
    };
    for (i, b) in blocks.iter().enumerate() {
        let path = format!("blocks/{i}");
        let typ = s(b, "type");
        reserved.extend(d.keys.get(typ).cloned().unwrap_or_default());
        if let Some(src) = b.get("source").and_then(Value::as_str) {
            if !sources.contains_key(src) {
                errs.push(bad(&format!("{path}/source"), &format!("source {src}")));
            }
        }
        if let Some(c @ Value::Object(_)) = b.get("clip") {
            action(&mut errs, &format!("{path}/clip/action"), c.get("action"));
        }
        match typ {
            "filters" => {
                for (j, f) in arr(b, "fields").iter().enumerate() {
                    filters.insert(s(f, "key").to_string());
                    options(&mut errs, &mut keys, &format!("{path}/fields/{j}"), f);
                }
            }
            "form" => {
                for (j, f) in arr(b, "fields").iter().enumerate() {
                    options(&mut errs, &mut keys, &format!("{path}/fields/{j}"), f);
                }
                buttons.push((format!("{path}/submit"), &b["submit"]));
            }
            "table" => {
                for (j, c) in arr(b, "columns").iter().enumerate() {
                    let cpath = format!("{path}/columns/{j}");
                    keys.insert(s(c, "label").to_string());
                    let clip = c.get("clip").filter(|x| x.is_object());
                    if (s(c, "kind") == "clip") != clip.is_some()
                        || (s(c, "kind") != "clip" && c.get("value").is_none())
                    {
                        errs.push(bad(&cpath, "a clip column has a clip, any other a value"));
                    }
                    if let Some(cl) = clip {
                        action(&mut errs, &format!("{cpath}/clip/action"), cl.get("action"));
                    }
                }
                for (j, x) in arr(b, "buttons").iter().enumerate() {
                    buttons.push((format!("{path}/buttons/{j}"), x));
                }
            }
            "actions" => {
                for (j, x) in arr(b, "buttons").iter().enumerate() {
                    buttons.push((format!("{path}/buttons/{j}"), x));
                }
            }
            "word_picker" => {
                let f = s(b, "for");
                if kinds.get(f).map(String::as_str) != Some("transcript_line") {
                    errs.push(bad(&format!("{path}/for"), &format!("not a transcript_line: {f}")));
                }
            }
            "notice" => {
                keys.insert(s(b, "text").to_string());
            }
            _ => {}
        }
    }
    keys.insert(s(&doc, "title").to_string());
    // S6 with S4's buttons
    let mut taken: BTreeSet<String> = BTreeSet::new();
    for (path, btn) in &buttons {
        keys.insert(s(btn, "label").to_string());
        if let Some(c) = btn.get("confirm").and_then(Value::as_str) {
            keys.insert(c.to_string());
        }
        let n = ["action", "fix", "navigate"].iter().filter(|k| btn.get(**k).is_some()).count();
        let has_action = btn.get("action").is_some();
        if n != 1 || (!has_action && (btn.get("then").is_some() || btn.get("args").is_some())) {
            errs.push(bad(path, "one of action, fix or navigate"));
        }
        action(&mut errs, &format!("{path}/action"), btn.get("action"));
        if let Some(f @ Value::Object(_)) = btn.get("fix") {
            let line = s(f, "line");
            if kinds.get(line).map(String::as_str) != Some("transcript_line") {
                errs.push(bad(&format!("{path}/fix/line"), &format!("not a transcript_line: {line}")));
            }
        }
        if let Some(nav) = btn.get("navigate").and_then(Value::as_str) {
            if !ctx.screens.contains(nav) {
                errs.push(bad(&format!("{path}/navigate"), &format!("screen {nav}")));
            }
        }
        if let Some(target) = btn.get("then").and_then(Value::as_str).and_then(|t| t.strip_prefix("navigate:")) {
            if !ctx.screens.contains(target) {
                errs.push(bad(&format!("{path}/then"), &format!("screen {target}")));
            }
        }
        if let Some(k) = btn.get("key").and_then(Value::as_str) {
            if reserved.contains(k) || taken.contains(k) {
                errs.push(bad(&format!("{path}/key"), &format!("key clash {k}")));
            }
            taken.insert(k.to_string());
        }
    }
    // S5: binding paths
    walk_strings(&doc, "", &mut |path, x| {
        let b = x.as_bytes();
        if b.len() > 1 && b[0] == b'$' && b[1].is_ascii_lowercase() && !valid_binding(x, &kinds, &filters, &ctx.params)
        {
            errs.push(bad(path, &format!("binding {x}")));
        }
    });
    if !errs.is_empty() {
        return (vec![], errs);
    }
    (keys.into_iter().collect(), vec![])
}

/// A route with its parameters unnamed (`/review/studio/:videoId` is `/review/studio/:`).
fn route_key(p: &str) -> String {
    p.split('/').map(|x| if x.starts_with(':') { ":" } else { x }).collect::<Vec<_>>().join("/")
}

fn core_route_of(path: &str) -> Option<String> {
    let key = route_key(path);
    for r in &data().core_routes {
        if let Some(base) = r.strip_suffix("/*") {
            let b = route_key(base);
            if key == b || key.starts_with(&format!("{b}/")) {
                return Some(r.clone());
            }
            continue;
        }
        if route_key(r) == key {
            return Some(r.clone());
        }
    }
    None
}

fn strs(v: Option<&Value>) -> Vec<String> {
    v.and_then(Value::as_array)
        .map(|a| a.iter().filter_map(Value::as_str).map(str::to_string).collect())
        .unwrap_or_default()
}

/// T1-T5 (Go's trustedRules).
pub(crate) fn trusted_rules(m: &Value, subjects: &BTreeMap<String, String>) -> Vec<ManifestError> {
    let Some(t) = m.get("trusted").filter(|t| t.is_object()) else { return vec![] };
    let d = data();
    let mut errs = Vec::new();
    let mut add = |code: &str, path: String, detail: &str| errs.push(ManifestError::new(code, &path, detail));
    let declared = strs(t.get("host_ops"));
    for (i, op) in declared.iter().enumerate() {
        if !d.host_ops.contains(op) {
            add(CODE_BAD_ACTION, format!("trusted/host_ops/{i}"), op);
        }
    }
    let mut actions: BTreeSet<String> = BTreeSet::new();
    for (i, a) in arr(t, "action").iter().enumerate() {
        let base = format!("trusted/action/{i}");
        let name = s(a, "name");
        if !actions.insert(name.to_string()) {
            add(CODE_BAD_ACTION, format!("{base}/name"), name);
        }
        let (has_st, has_op) = (a.get("statement").is_some(), a.get("op").is_some());
        match s(a, "kind") {
            "statement" if !has_st || has_op => add(CODE_BAD_ACTION, format!("{base}/statement"), "kind statement"),
            "host" if !has_op || has_st => add(CODE_BAD_ACTION, format!("{base}/op"), "kind host"),
            "host" if !declared.iter().any(|x| x == s(a, "op")) => {
                add(CODE_BAD_ACTION, format!("{base}/op"), s(a, "op"))
            }
            _ => {}
        }
    }
    for (i, a) in arr(t, "action").iter().enumerate() {
        if let Some(u) = a.get("undo").and_then(Value::as_str) {
            if !actions.contains(u) || u == s(a, "name") {
                add(CODE_BAD_ACTION, format!("trusted/action/{i}/undo"), u);
            }
        }
    }
    let route = d.routes.get(s(m, "id"));
    let prefixes = strs(route.and_then(|r| r.get("prefixes")));
    let replaces: BTreeSet<String> =
        strs(route.and_then(|r| r.get("replaces_core"))).iter().map(|r| route_key(r)).collect();
    let (mut ids, mut paths) = (BTreeSet::new(), BTreeSet::new());
    for (i, sc) in arr(t, "screen").iter().enumerate() {
        let base = format!("trusted/screen/{i}");
        let (id, path) = (s(sc, "id"), s(sc, "path"));
        if !ids.insert(id.to_string()) {
            add(CODE_BAD_SCREEN, format!("{base}/id"), id);
        }
        if !paths.insert(route_key(path)) {
            add(CODE_BAD_SCREEN, format!("{base}/path"), path);
        }
        let under = prefixes.iter().any(|p| path == p || path.starts_with(&format!("{p}/")));
        if route.is_none() || !under {
            add(CODE_BAD_SCREEN, format!("{base}/path"), path);
            continue;
        }
        if let Some(core) = core_route_of(path) {
            if !replaces.contains(&route_key(path)) {
                add(CODE_BAD_SCREEN, format!("{base}/path"), &core);
            }
        }
    }
    if let Some(Value::Object(c)) = t.get("catchup") {
        for (stage, v) in c {
            let path = format!("trusted/catchup/{stage}");
            if !subjects.contains_key(stage) {
                add(CODE_INVALID, path, stage);
                continue;
            }
            match v.as_str() {
                Some(x) if x.chars().count() <= 128 && re(STATEMENT_NAME).is_match(x) => {}
                _ => add(CODE_INVALID, path, "statement"),
            }
        }
    }
    let writes: BTreeSet<String> = strs(t.get("db").and_then(|db| db.get("write"))).into_iter().collect();
    let owns = strs(t.get("owns"));
    for (i, o) in owns.iter().enumerate() {
        if !writes.contains(o) {
            add(CODE_BAD_DATA, format!("trusted/owns/{i}"), o);
        }
    }
    let mut count: BTreeMap<String, usize> = BTreeMap::new();
    let mut cats = BTreeSet::new();
    for (i, dc) in arr(t, "data").iter().enumerate() {
        let base = format!("trusted/data/{i}");
        if !cats.insert(s(dc, "id").to_string()) {
            add(CODE_BAD_DATA, format!("{base}/id"), s(dc, "id"));
        }
        let tables = strs(dc.get("tables"));
        for (j, tb) in tables.iter().enumerate() {
            if !owns.contains(tb) {
                add(CODE_BAD_DATA, format!("{base}/tables/{j}"), tb);
            }
            *count.entry(tb.clone()).or_default() += 1;
        }
        for (j, e) in strs(dc.get("estimate")).iter().enumerate() {
            if !tables.contains(e) {
                add(CODE_BAD_DATA, format!("{base}/estimate/{j}"), e);
            }
        }
        match (dc.get("groups").is_some(), dc.get("group_key").and_then(Value::as_str)) {
            (true, None) | (false, Some(_)) => add(CODE_BAD_DATA, format!("{base}/group_key"), "groups and group_key"),
            (true, Some(gk)) if !tables.iter().any(|t| t == gk.split('.').next().unwrap_or("")) => {
                add(CODE_BAD_DATA, format!("{base}/group_key"), gk)
            }
            _ => {}
        }
    }
    for (i, o) in owns.iter().enumerate() {
        if count.get(o).copied().unwrap_or(0) != 1 {
            add(CODE_BAD_DATA, format!("trusted/owns/{i}"), o);
        }
    }
    errs
}

/// One `queries/<name>.sql` as the package rules read it: its header, and its text with
/// every run of white space one space.
struct StatementFile {
    mode: String,
    scope: String,
    tables: Vec<String>,
    text: String,
}

impl StatementFile {
    fn has_scope(&self, pattern: Option<&str>, exact: &str) -> bool {
        self.scope
            .split(',')
            .map(str::trim)
            .any(|x| pattern.is_some_and(|p| re(p).is_match(x)) || (!exact.is_empty() && x == exact))
    }
}

fn read_statement(files: &dyn Files, name: &str) -> Option<StatementFile> {
    let raw = files.get(&format!("queries/{name}.sql"))?;
    let text = String::from_utf8_lossy(&raw).into_owned();
    let lines: Vec<&str> = text.split('\n').collect();
    let mut st = StatementFile { mode: String::new(), scope: String::new(), tables: vec![], text: String::new() };
    let mut i = 0;
    while i < lines.len() {
        let Some(rest) = lines[i].trim().strip_prefix("--") else { break };
        i += 1;
        let Some((k, v)) = rest.split_once(':') else { continue };
        let v = v.trim();
        match k.trim() {
            "mode" => st.mode = v.to_string(),
            "scope" => st.scope = v.to_string(),
            "tables" => {
                st.tables =
                    v.split(',').map(|x| x.trim().trim_end_matches('*').to_string()).filter(|x| !x.is_empty()).collect()
            }
            _ => {}
        }
    }
    let body = lines[i..].join("\n");
    let joined = body.split_whitespace().collect::<Vec<_>>().join(" ");
    st.text = joined.strip_suffix(';').unwrap_or(&joined).to_string();
    Some(st)
}

/// The table a delete statement pages through, "" when it is not the template (its range
/// form, Go's pagedDelete).
fn paged_delete(text: &str, grouped: bool) -> String {
    let Some(g) = re(if grouped { DELETE_GROUPED } else { DELETE }).captures(text) else { return String::new() };
    let c = |i: usize| g.get(i).map(|m| m.as_str()).unwrap_or("");
    let (tables, group, keys): ((usize, usize), (usize, usize), &[usize]) = if grouped {
        ((1, 7), (2, 8), &[3, 4, 5, 6, 9, 10, 11, 12])
    } else {
        ((1, 6), (0, 0), &[2, 3, 4, 5, 7, 8, 9, 10])
    };
    if c(tables.0) != c(tables.1) || c(group.0) != c(group.1) || keys.iter().any(|i| c(*i) != c(keys[0])) {
        return String::new();
    }
    c(1).to_string()
}

/// T6-T10 (Go's trustedPackageRules).
pub(crate) fn trusted_package_rules(m: &Value, files: &dyn Files) -> Vec<ManifestError> {
    let Some(t) = m.get("trusted").filter(|t| t.is_object()) else { return vec![] };
    let mut errs: Vec<ManifestError> = Vec::new();
    let mut words: BTreeMap<&str, Map<String, Value>> = BTreeMap::new();
    for lang in ["en", "ar"] {
        if let Some(raw) = files.get(&format!("i18n/{lang}.json")) {
            if let Ok(Value::Object(w)) = serde_json::from_slice::<Value>(&raw) {
                words.insert(lang, w);
            }
        }
    }
    let need = |errs: &mut Vec<ManifestError>, key: &str, path: &str| {
        for lang in ["en", "ar"] {
            match words.get(lang).and_then(|w| w.get(key)).and_then(Value::as_str) {
                Some(w) if !w.trim().is_empty() => {}
                _ => errs.push(ManifestError::new(CODE_MISSING_STRING, path, lang)),
            }
        }
    };
    let mut actions: BTreeSet<String> = BTreeSet::new();
    for (i, a) in arr(t, "action").iter().enumerate() {
        let base = format!("trusted/action/{i}");
        actions.insert(s(a, "name").to_string());
        let input = s(a, "input");
        match files.get(input) {
            None => errs.push(ManifestError::new(CODE_MISSING_FILE, &format!("{base}/input"), input)),
            Some(raw) if raw.len() > MAX_ACTION_INPUT => {
                errs.push(ManifestError::new(CODE_BAD_ACTION, &format!("{base}/input"), "size"))
            }
            Some(raw) => {
                if !matches!(serde_json::from_slice::<Value>(&raw), Ok(Value::Object(_))) {
                    errs.push(ManifestError::new(CODE_BAD_ACTION, &format!("{base}/input"), input));
                }
            }
        }
        if let Some(c) = a.get("confirm").and_then(Value::as_str) {
            need(&mut errs, c, &format!("{base}/confirm"));
        }
        let Some(name) = a.get("statement").and_then(Value::as_str) else { continue };
        match read_statement(files, name) {
            Some(st) if st.mode == "read" || st.mode == "write" => {
                if s(a, "role") == "reviewer" && st.mode == "read" && !st.has_scope(Some(LIBRARIES_SCOPE), "") {
                    errs.push(ManifestError::new(CODE_BAD_ACTION, &format!("{base}/statement"), name));
                }
            }
            _ => errs.push(ManifestError::new(CODE_BAD_ACTION, &format!("{base}/statement"), name)),
        }
    }
    let screens: BTreeSet<String> = arr(t, "screen").iter().map(|x| s(x, "id").to_string()).collect();
    for (i, sc) in arr(t, "screen").iter().enumerate() {
        let base = format!("trusted/screen/{i}");
        if let Some(nav) = sc.get("nav") {
            need(&mut errs, s(nav, "label"), &format!("{base}/nav/label"));
        }
        let file = s(sc, "file");
        let Some(raw) = files.get(file) else {
            errs.push(ManifestError::new(CODE_MISSING_FILE, &format!("{base}/file"), file));
            continue;
        };
        let params = s(sc, "path").split('/').filter_map(|x| x.strip_prefix(':')).map(str::to_string).collect();
        let ctx = ScreenContext { actions: actions.clone(), screens: screens.clone(), params };
        let (keys, serrs) = check_screen(&raw, &ctx);
        for e in serrs {
            errs.push(ManifestError::new(
                CODE_BAD_SCREEN,
                &format!("{base}/file"),
                format!("{} {}", e.path, e.detail).trim(),
            ));
        }
        for k in keys {
            need(&mut errs, &k, &format!("{base}/file"));
        }
    }
    for (i, dc) in arr(t, "data").iter().enumerate() {
        let base = format!("trusted/data/{i}");
        for k in ["label", "what", "on_delete"] {
            need(&mut errs, s(dc, k), &format!("{base}/{k}"));
        }
        for k in ["count", "examples", "groups"] {
            let Some(name) = dc.get(k).and_then(Value::as_str) else { continue };
            if !read_statement(files, name).is_some_and(|st| st.mode == "read") {
                errs.push(ManifestError::new(CODE_BAD_DATA, &format!("{base}/{k}"), name));
            }
        }
        let tables = strs(dc.get("tables"));
        let grouped = dc.get("groups").is_some();
        let mut covered = BTreeSet::new();
        for (j, name) in strs(dc.get("delete")).iter().enumerate() {
            let path = format!("{base}/delete/{j}");
            let mut names = vec![name.clone()];
            if grouped {
                names.push(format!("{name}_group"));
            }
            for (n, sn) in names.iter().enumerate() {
                let ok = read_statement(files, sn).filter(|st| {
                    st.mode == "write"
                        && st.has_scope(None, "inventory")
                        && st.tables.len() == 1
                        && tables.contains(&st.tables[0])
                        && paged_delete(&st.text, n == 1) == st.tables[0]
                });
                match ok {
                    Some(st) => {
                        covered.insert(st.tables[0].clone());
                    }
                    None => errs.push(ManifestError::new(CODE_BAD_DATA, &path, sn)),
                }
            }
        }
        for tb in &tables {
            if !covered.contains(tb) {
                errs.push(ManifestError::new(CODE_BAD_DATA, &format!("{base}/tables"), tb));
            }
        }
    }
    if let Some(Value::Object(c)) = t.get("catchup") {
        for (stage, v) in c {
            let name = v.as_str().unwrap_or("");
            if !read_statement(files, name).is_some_and(|st| st.mode == "read") {
                errs.push(ManifestError::new(CODE_INVALID, &format!("trusted/catchup/{stage}"), name));
            }
        }
    }
    errs
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::{Path, PathBuf};

    fn corpus() -> PathBuf {
        Path::new(env!("CARGO_MANIFEST_DIR")).join("../../../shared/plugins/testdata/manifests")
    }

    fn files() -> impl Fn(&str) -> Option<Vec<u8>> {
        let root = corpus().join("package");
        move |p: &str| std::fs::read(root.join(p)).ok()
    }

    fn valid() -> String {
        std::fs::read_to_string(corpus().join("valid/trusted_screens.toml")).unwrap()
    }

    /// The range form only (story 62.05): the IN form plans a full scan on Postgres 17.
    #[test]
    fn paged_delete_takes_the_range_form() {
        let page = |cond: &str, inner: &str, ret: &str| {
            format!(
                "DELETE FROM a WHERE {cond} AND id <= ( SELECT id FROM (SELECT id FROM {inner} ORDER BY id LIMIT $1 ) page ORDER BY id DESC LIMIT 1) RETURNING {ret}"
            )
        };
        assert_eq!(paged_delete(&page("id > $2", "a WHERE id > $2", "id"), false), "a");
        assert_eq!(paged_delete(&page("id > $2", "a WHERE id > $2", "id").replace(") page", ") AS pg"), false), "a");
        for bad in [
            page("id > $2", "b WHERE id > $2", "id"),
            page("pk > $2", "a WHERE id > $2", "id"),
            page("id > $2", "a WHERE id > $2", "pk"),
            page("id > $2", "a WHERE $2 IS NULL OR id > $2", "id"),
            page("id > $2", "a", "id"),
            "DELETE FROM a WHERE id IN (SELECT id FROM a WHERE id > $2 ORDER BY id LIMIT $1) RETURNING id".to_string(),
        ] {
            assert_eq!(paged_delete(&bad, false), "", "{bad}");
        }
        let grouped = page("set_id = $3 AND id > $2", "a WHERE set_id = $3 AND id > $2", "id");
        assert_eq!(paged_delete(&grouped, true), "a");
        assert_eq!(paged_delete(&grouped, false), "");
        assert_eq!(paged_delete(&page("set_id = $3 AND id > $2", "a WHERE kind = $3 AND id > $2", "id"), true), "");
    }

    /// Story 62.01 AC: a third party's trusted keys are refused naming trusted.screen.
    #[test]
    fn the_trusted_keys_are_refused_by_name() {
        let src = std::fs::read(corpus().join("invalid/trusted_screen_untrusted.toml")).unwrap();
        let errs = crate::validate(&src, Some(&files())).unwrap_err();
        assert_eq!(errs, vec![ManifestError::new(crate::CODE_TRUSTED_FIELD, "trusted/screen", "")]);
    }

    #[test]
    fn the_trusted_keys_normalise_with_their_defaults() {
        let m = crate::validate_trusted(valid().as_bytes(), Some(&files())).unwrap();
        let t = &m["trusted"];
        assert_eq!(t["screen"][0]["db"], "any");
        assert_eq!(t["screen"][1]["db"], "postgres");
        assert_eq!(t["data"][0]["batch"], 5000);
        assert_eq!(t["data"][1]["batch"], 2000);
    }

    #[test]
    fn trusted_refusals() {
        let src = valid();
        for (old, new, code) in [
            ("undo = \"flags.reopen\"", "undo = \"flags.nothing\"", CODE_BAD_ACTION),
            ("statement = \"review.flags_skip\"", "statement = \"review.flags_nothing\"", CODE_BAD_ACTION),
            ("confirm = \"confirm.resolve\"", "confirm = \"confirm.nothing\"", CODE_MISSING_STRING),
            ("id = \"studio\"", "id = \"queue\"", CODE_BAD_SCREEN),
            ("path = \"/review/studio/:videoId\"", "path = \"/review/studio\"", CODE_BAD_SCREEN),
            ("catchup = { word_check", "catchup = { other", CODE_INVALID),
            ("\"review.fix_catchup_libraries\"", "\"review.flags_skip\"", CODE_INVALID),
            ("tables = [\"word_flags\"]", "tables = [\"word_flags\", \"eval_runs\"]", CODE_BAD_DATA),
            ("group_key = \"eval_sets.id\"", "", CODE_BAD_DATA),
            ("delete = [\"review.data_word_flags_delete\"]", "delete = [\"review.flags_skip\"]", CODE_BAD_DATA),
            ("\"review.data_eval_runs_delete\", ", "", CODE_BAD_DATA),
            ("what = \"data.eval_sets.what\"", "what = \"data.nothing\"", CODE_MISSING_STRING),
        ] {
            let changed = src.replacen(old, new, 1);
            assert_ne!(changed, src, "{old}");
            let errs = crate::validate_trusted(changed.as_bytes(), Some(&files())).unwrap_err();
            assert!(errs.iter().any(|e| e.code == code), "{old}: want {code}, got {errs:?}");
        }
    }

    fn ctx() -> ScreenContext {
        ScreenContext {
            actions: ["a.list", "a.run", "a.clip"].iter().map(|x| x.to_string()).collect(),
            screens: ["home".to_string()].into_iter().collect(),
            params: ["videoId".to_string()].into_iter().collect(),
        }
    }

    fn doc(blocks: &[&str]) -> Vec<u8> {
        format!(
            r#"{{"screen":1,"title":"t.title","layout":"list","sources":{{"s":{{"action":"a.list"}}}},"blocks":[{}]}}"#,
            blocks.join(",")
        )
        .into_bytes()
    }

    const QUEUE: &str = r#"{"type":"queue","id":"q","source":"s","primary":"$row.text"}"#;
    const LINE: &str = r#"{"type":"transcript_line","id":"line","text":"$sel.q.text"}"#;

    fn run(arg: &str, key: &str) -> String {
        let k = if key.is_empty() { String::new() } else { format!(r#","key":"{key}""#) };
        format!(
            r#"{{"type":"actions","id":"act","buttons":[{{"label":"b","action":"a.run","args":{{"x":"{arg}"}}{k}}}]}}"#
        )
    }

    #[test]
    fn changed_spans_only_of_a_transcript_line() {
        let (keys, errs) = check_screen(&doc(&[QUEUE, LINE, &run("$sel.line.changed", "")]), &ctx());
        assert!(errs.is_empty(), "{errs:?}");
        assert!(keys.contains(&"t.title".to_string()));
        let (_, errs) = check_screen(&doc(&[QUEUE, &run("$sel.q.changed", "")]), &ctx());
        assert_eq!(errs.len(), 1);
        assert_eq!(errs[0].code, CODE_BAD_SCREEN);
    }

    #[test]
    fn screen_refusals() {
        let long = "a".repeat(201);
        let huge = "a".repeat(70000);
        for raw in [
            doc(&[&run("$param.setId", "")]),
            doc(&[&run("$filter.status", "")]),
            doc(&[QUEUE, &run("$checked.q", "")]),
            doc(&[QUEUE, &run("$value.q", "")]),
            doc(&[&run("$row.a.b.c.d", "")]),
            doc(&[QUEUE, &run("$row.a", "KeyJ")]),
            doc(&[&run("$row.a", "KeyU")]),
            doc(&[&run(&long, "")]),
            doc(&[&run("a\\u0007b", "")]),
            doc(&[&run(&huge, "")]),
            doc(&[r#"{"type":"notice","id":"n","text":"n","html":"x"}"#]),
            doc(&[r#"{"type":"word_picker","id":"wp","for":"q","candidates":"$sel.q.c"}"#, QUEUE]),
            br#"{"screen":1,"#.to_vec(),
        ] {
            let (_, errs) = check_screen(&raw, &ctx());
            assert!(
                !errs.is_empty() && errs.iter().all(|e| e.code == CODE_BAD_SCREEN),
                "{}: {errs:?}",
                String::from_utf8_lossy(&raw)
            );
        }
        let fine = doc(&[QUEUE, &run("$5 a month", "KeyA")]);
        assert!(check_screen(&fine, &ctx()).1.is_empty());
    }

    #[test]
    fn paged_deletes_refuse_the_in_form() {
        // the README's first template; it plans a full scan on Postgres 17 (story 62.05)
        let t = "DELETE FROM a WHERE id IN ( SELECT id FROM a WHERE id > $2 ORDER BY id LIMIT $1) RETURNING id";
        assert_eq!(paged_delete(t, false), "");
    }
}
