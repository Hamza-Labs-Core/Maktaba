package pluginmanifest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	plugins "github.com/Hamza-Labs-Core/Maktaba/shared/plugins"
)

// Screens (Epic 62 story 62.01 §2): a trusted plugin's ui/screens/*.json, screen@1
// (shared/plugins/screen.schema.json). The structure is read with the manifest's keyword
// subset: the root, each source against x-source, each block against x-blocks[its type].
// The checks across fields follow, the same in the Rust, Python and TypeScript validators:
//
//	S1 at most 64 KiB; JSON
//	S2 the structure (root, sources, blocks); block ids unique
//	S3 every string at most 200 characters, no control character
//	S4 sources, blocks, actions and screens named exist; word_picker.for and fix.line name
//	   a transcript_line; options only on (and always on) a select; a clip column has a
//	   clip and no other column does; a button runs an action, a fix or a navigation
//	S5 binding paths
//	S6 button keys: none twice, none a block's own key (x-keys)
//
// The API reads screens only through shared/plugins/pluginscreen, which runs CheckScreen.

// MaxScreenBytes is the size limit of one screen document.
const MaxScreenBytes = 64 << 10

// MaxScreenText is the longest string a screen may hold, in characters.
const MaxScreenText = 200

// ScreenContext is what a screen may name outside itself: its plugin's actions and screens,
// and the parameters of its own path (/review/studio/:videoId has videoId).
type ScreenContext struct {
	Actions map[string]bool
	Screens map[string]bool
	Params  map[string]bool
}

var (
	screenRoot   *node
	screenSource *node
	screenBlocks map[string]*node
	screenKeys   map[string][]string
	screenRoutes map[string]screenRoute
	hostOps      map[string]bool
	coreRoutes   []string

	sourceNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	fieldNameRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	bindingRe    = regexp.MustCompile(`^\$[a-z]`)
)

type screenRoute struct {
	Prefixes     []string `json:"prefixes"`
	ReplacesCore []string `json:"replaces_core"`
}

func loadScreens() error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(plugins.ScreenSchema, &raw); err != nil {
		return fmt.Errorf("screen.schema.json: %w", err)
	}
	var blocks map[string]json.RawMessage
	if err := json.Unmarshal(raw["x-blocks"], &blocks); err != nil {
		return fmt.Errorf("screen.schema.json x-blocks: %w", err)
	}
	if err := json.Unmarshal(raw["x-keys"], &screenKeys); err != nil {
		return fmt.Errorf("screen.schema.json x-keys: %w", err)
	}
	src := raw["x-source"]
	for _, k := range []string{"x-blocks", "x-keys", "x-source"} {
		delete(raw, k)
	}
	rootRaw, _ := json.Marshal(raw)
	var err error
	if screenRoot, err = parseSchema(rootRaw); err != nil {
		return fmt.Errorf("screen.schema.json: %w", err)
	}
	if screenSource, err = parseSchema(src); err != nil {
		return fmt.Errorf("screen.schema.json x-source: %w", err)
	}
	screenBlocks = map[string]*node{}
	for name, b := range blocks {
		if screenBlocks[name], err = parseSchema(b); err != nil {
			return fmt.Errorf("screen.schema.json x-blocks %s: %w", name, err)
		}
	}
	if err := json.Unmarshal(plugins.ScreenRoutes, &screenRoutes); err != nil {
		return fmt.Errorf("screen-routes.json: %w", err)
	}
	var ops struct {
		Ops []struct {
			Name string `json:"name"`
		} `json:"ops"`
	}
	if err := json.Unmarshal(plugins.HostOps, &ops); err != nil {
		return fmt.Errorf("hostops.json: %w", err)
	}
	hostOps = map[string]bool{}
	for _, o := range ops.Ops {
		hostOps[o.Name] = true
	}
	var core struct {
		Routes []string `json:"routes"`
	}
	if err := json.Unmarshal(plugins.CoreRoutes, &core); err != nil {
		return fmt.Errorf("core-routes.json: %w", err)
	}
	coreRoutes = core.Routes
	return nil
}

// HostOpKnown reports whether hostops.json lists the op.
func HostOpKnown(op string) bool {
	if err := load(); err != nil {
		panic(err)
	}
	return hostOps[op]
}

// CheckScreen checks one screen@1 document against its plugin. It answers the i18n keys
// the document names (sorted, once each) and every refusal: code manifest_bad_screen, the
// path inside the document and a detail.
func CheckScreen(raw []byte, ctx ScreenContext) ([]string, Errors) {
	if err := load(); err != nil {
		panic(err)
	}
	bad := func(path, detail string) Error { return Error{Code: CodeBadScreen, Path: path, Detail: detail} }
	if len(raw) > MaxScreenBytes {
		return nil, Errors{bad("", "size")}
	}
	v, err := decodeJSONValue(raw)
	if err != nil {
		return nil, Errors{bad("", "not JSON")}
	}
	// S2: the structure
	var errs []Error
	screenRoot.check(v, "", CodeBadScreen, true, &errs)
	if len(errs) > 0 {
		return nil, asScreenErrors(errs)
	}
	doc := v.(map[string]any)
	sources, _ := doc["sources"].(map[string]any)
	for _, name := range sortedKeys(sources) {
		if !sourceNameRe.MatchString(name) {
			errs = append(errs, bad(join("sources", name), "name"))
			continue
		}
		screenSource.check(sources[name], join("sources", name), CodeBadScreen, true, &errs)
	}
	blocks := doc["blocks"].([]any)
	kinds := map[string]string{}
	for i, b := range blocks {
		bm := b.(map[string]any)
		path := "blocks/" + strconv.Itoa(i)
		screenBlocks[bm["type"].(string)].check(bm, path, CodeBadScreen, true, &errs)
		id := bm["id"].(string)
		if _, dup := kinds[id]; dup {
			errs = append(errs, bad(path+"/id", "duplicate "+id))
		}
		kinds[id] = bm["type"].(string)
	}
	if len(errs) > 0 {
		return nil, asScreenErrors(errs)
	}
	// S3: every string
	walkStrings(doc, "", func(path, s string) {
		if utf8.RuneCountInString(s) > MaxScreenText {
			errs = append(errs, bad(path, "length"))
		} else if hasControl(s) {
			errs = append(errs, bad(path, "control character"))
		}
	})
	// S4: what it names
	keys := map[string]bool{}
	filters := map[string]bool{}
	action := func(path string, v any) {
		if a, ok := v.(string); ok && !ctx.Actions[a] {
			errs = append(errs, bad(path, "action "+a))
		}
	}
	for _, name := range sortedKeys(sources) {
		action(join("sources", name)+"/action", sources[name].(map[string]any)["action"])
	}
	reserved := map[string]bool{}
	for _, k := range screenKeys["*"] {
		reserved[k] = true
	}
	type button struct {
		path string
		b    map[string]any
	}
	var buttons []button
	options := func(path string, field map[string]any) {
		if lab, ok := field["label"].(string); ok {
			keys[lab] = true
		}
		opts, has := field["options"].([]any)
		if (field["kind"] == "select") != has {
			errs = append(errs, bad(path, "options only on a select"))
		}
		for _, o := range opts {
			keys[o.([]any)[1].(string)] = true
		}
	}
	for i, b := range blocks {
		bm := b.(map[string]any)
		path := "blocks/" + strconv.Itoa(i)
		typ := bm["type"].(string)
		for _, k := range screenKeys[typ] {
			reserved[k] = true
		}
		if s, ok := bm["source"].(string); ok {
			if _, found := sources[s]; !found {
				errs = append(errs, bad(path+"/source", "source "+s))
			}
		}
		if c, ok := bm["clip"].(map[string]any); ok {
			action(path+"/clip/action", c["action"])
		}
		switch typ {
		case "filters":
			for j, f := range bm["fields"].([]any) {
				fm := f.(map[string]any)
				filters[fm["key"].(string)] = true
				options(path+"/fields/"+strconv.Itoa(j), fm)
			}
		case "form":
			for j, f := range bm["fields"].([]any) {
				options(path+"/fields/"+strconv.Itoa(j), f.(map[string]any))
			}
			buttons = append(buttons, button{path + "/submit", bm["submit"].(map[string]any)})
		case "table":
			for j, c := range bm["columns"].([]any) {
				cm := c.(map[string]any)
				cpath := path + "/columns/" + strconv.Itoa(j)
				keys[cm["label"].(string)] = true
				_, hasClip := cm["clip"].(map[string]any)
				_, hasValue := cm["value"]
				if (cm["kind"] == "clip") != hasClip || cm["kind"] != "clip" && !hasValue {
					errs = append(errs, bad(cpath, "a clip column has a clip, any other a value"))
				}
				if hasClip {
					action(cpath+"/clip/action", cm["clip"].(map[string]any)["action"])
				}
			}
			bs, _ := bm["buttons"].([]any)
			for j, x := range bs {
				buttons = append(buttons, button{path + "/buttons/" + strconv.Itoa(j), x.(map[string]any)})
			}
		case "actions":
			for j, x := range bm["buttons"].([]any) {
				buttons = append(buttons, button{path + "/buttons/" + strconv.Itoa(j), x.(map[string]any)})
			}
		case "word_picker":
			if f := bm["for"].(string); kinds[f] != "transcript_line" {
				errs = append(errs, bad(path+"/for", "not a transcript_line: "+f))
			}
		case "notice":
			keys[bm["text"].(string)] = true
		}
	}
	keys[doc["title"].(string)] = true
	// S6 with S4's buttons
	taken := map[string]bool{}
	for _, b := range buttons {
		keys[b.b["label"].(string)] = true
		if c, ok := b.b["confirm"].(string); ok {
			keys[c] = true
		}
		n := 0
		for _, k := range []string{"action", "fix", "navigate"} {
			if _, ok := b.b[k]; ok {
				n++
			}
		}
		_, hasAction := b.b["action"]
		_, hasThen := b.b["then"]
		_, hasArgs := b.b["args"]
		if n != 1 || !hasAction && (hasThen || hasArgs) {
			errs = append(errs, bad(b.path, "one of action, fix or navigate"))
		}
		action(b.path+"/action", b.b["action"])
		if f, ok := b.b["fix"].(map[string]any); ok && kinds[f["line"].(string)] != "transcript_line" {
			errs = append(errs, bad(b.path+"/fix/line", "not a transcript_line: "+f["line"].(string)))
		}
		if s, ok := b.b["navigate"].(string); ok && !ctx.Screens[s] {
			errs = append(errs, bad(b.path+"/navigate", "screen "+s))
		}
		if t, ok := b.b["then"].(string); ok {
			if s, isNav := strings.CutPrefix(t, "navigate:"); isNav && !ctx.Screens[s] {
				errs = append(errs, bad(b.path+"/then", "screen "+s))
			}
		}
		if k, ok := b.b["key"].(string); ok {
			if reserved[k] || taken[k] {
				errs = append(errs, bad(b.path+"/key", "key clash "+k))
			}
			taken[k] = true
		}
	}
	// S5: binding paths
	walkStrings(doc, "", func(path, s string) {
		if bindingRe.MatchString(s) && !validBinding(s, kinds, filters, ctx.Params) {
			errs = append(errs, bad(path, "binding "+s))
		}
	})
	if len(errs) > 0 {
		return nil, errs
	}
	out := make([]string, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}

func asScreenErrors(errs []Error) Errors {
	out := make(Errors, len(errs))
	for i, e := range errs {
		d := e.Detail
		if e.Code != CodeBadScreen {
			d = strings.TrimSpace(e.Code + " " + d)
		}
		out[i] = Error{Code: CodeBadScreen, Path: e.Path, Detail: d}
	}
	return out
}

// validBinding reads one binding path (screen.schema.json's description).
func validBinding(s string, kinds map[string]string, filters, params map[string]bool) bool {
	parts := strings.Split(s[1:], ".")
	field := func(ps []string) bool {
		if len(ps) < 1 || len(ps) > 3 {
			return false
		}
		for _, p := range ps {
			if !fieldNameRe.MatchString(p) {
				return false
			}
		}
		return true
	}
	switch parts[0] {
	case "param":
		return len(parts) == 2 && params[parts[1]]
	case "filter":
		return len(parts) == 2 && filters[parts[1]]
	case "sel":
		if len(parts) < 3 {
			return false
		}
		k := kinds[parts[1]]
		if len(parts) == 3 && parts[2] == "changed" {
			return k == "transcript_line"
		}
		return (k == "queue" || k == "table" || k == "lines") && field(parts[2:])
	case "checked":
		k := kinds[parts[len(parts)-1]]
		return len(parts) == 2 && (k == "table" || k == "lines")
	case "value":
		k := kinds[parts[len(parts)-1]]
		return len(parts) == 2 && (k == "transcript_line" || k == "form")
	case "row", "result":
		return field(parts[1:])
	}
	return false
}

func walkStrings(v any, path string, fn func(path, s string)) {
	switch t := v.(type) {
	case string:
		fn(path, t)
	case map[string]any:
		for _, k := range sortedKeys(t) {
			walkStrings(t[k], join(path, k), fn)
		}
	case []any:
		for i, x := range t {
			walkStrings(x, join(path, strconv.Itoa(i)), fn)
		}
	}
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
