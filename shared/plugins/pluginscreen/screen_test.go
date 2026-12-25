package pluginscreen

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var ctx = Context{
	Actions: map[string]bool{"a.list": true, "a.get": true, "a.run": true, "a.clip": true},
	Screens: map[string]bool{"home": true, "other": true},
	Params:  map[string]bool{"videoId": true},
}

// doc writes a screen with one source "s" (a.list) and the given blocks.
func doc(blocks ...string) string {
	return `{"screen":1,"title":"t.title","layout":"list","sources":{"s":{"action":"a.list","page":"cursor"}},"blocks":[` +
		strings.Join(blocks, ",") + `]}`
}

const (
	queue = `{"type":"queue","id":"q","source":"s","primary":"$row.text"}`
	line  = `{"type":"transcript_line","id":"line","text":"$sel.q.text","editable":true}`
	table = `{"type":"table","id":"tb","source":"s","columns":[{"label":"c.a","kind":"text","value":"$row.a"}]}`
	lines = `{"type":"lines","id":"ls","source":"s","text":"$row.text"}`
	form  = `{"type":"form","id":"fm","fields":[{"key":"x","kind":"text","label":"f.x"}],"submit":{"label":"b.save","action":"a.run"}}`
)

func actions(buttons ...string) string {
	return `{"type":"actions","id":"act","buttons":[` + strings.Join(buttons, ",") + `]}`
}

// Story 62.01 test plan: every block parses, with what it holds.
func TestEveryBlock(t *testing.T) {
	raw := doc(
		`{"type":"header","id":"h","source":"s","fields":["open","today"]}`,
		`{"type":"filters","id":"f","fields":[{"key":"lib","kind":"library-picker","label":"f.lib"},`+
			`{"key":"st","kind":"select","label":"f.st","options":[["open","o.open"]]},`+
			`{"key":"lang","kind":"language-picker","label":"f.lang"},{"key":"q","kind":"search","label":"f.q"}]}`,
		queue,
		`{"type":"table","id":"tb","source":"s","select":true,"columns":[`+
			`{"label":"c.a","kind":"text","value":"$row.a"},{"label":"c.n","kind":"number","value":"$row.n"},`+
			`{"label":"c.t","kind":"time","value":"$row.t"},{"label":"c.b","kind":"badge","value":"$row.b"},`+
			`{"label":"c.c","kind":"clip","clip":{"action":"a.clip","args":{"id":"$row.id"}}}],`+
			`"buttons":[{"label":"b.row","action":"a.run","args":{"id":"$row.id"},"then":"refresh"}]}`,
		`{"type":"lines","id":"ls","source":"s","text":"$row.text","dir":"$row.dir","title":"$row.title",`+
			`"clip":{"action":"a.clip","args":{"seg":"$row.seg"}},"select":true}`,
		`{"type":"clip_player","id":"cp","clip":{"action":"a.clip","args":{"id":"$sel.q.id"}},"rates":[0.75,1,1.25],"loop":true,"nudge_ms":500,"autoplay":true}`,
		line,
		`{"type":"word_picker","id":"wp","for":"line","candidates":"$sel.q.candidates"}`,
		actions(
			`{"label":"b.accept","action":"a.run","key":"Enter","args":{"text":"$value.line","changed":"$sel.line.changed","rows":"$checked.tb","picked":"$checked.ls","q":"$filter.q","v":"$param.videoId"},"then":"next","tone":"primary"}`,
			`{"label":"b.fix","fix":{"line":"line","library":"$sel.q.library_id"},"key":"KeyF"}`,
			`{"label":"b.go","navigate":"other","key":"Shift+KeyO"}`,
			`{"label":"b.dl","action":"a.run","then":"download","confirm":"b.sure","key":"Mod+KeyD"}`,
			`{"label":"b.nav","action":"a.run","then":"navigate:home","args":{"id":"$result.run.id"}}`,
		),
		`{"type":"form","id":"fm","source":"s","fields":[`+
			`{"key":"a","kind":"text","label":"f.a","required":true,"value":"$sel.tb.a"},{"key":"b","kind":"textarea","label":"f.b"},`+
			`{"key":"c","kind":"number","label":"f.c"},{"key":"d","kind":"select","label":"f.d","options":[["x","o.x"],["y","o.y"]]},`+
			`{"key":"e","kind":"switch","label":"f.e"},{"key":"g","kind":"library-picker","label":"f.g"},`+
			`{"key":"h","kind":"language-picker","label":"f.h"},{"key":"i","kind":"scope-picker","label":"f.i"},`+
			`{"key":"j","kind":"file","label":"f.j"}],"submit":{"label":"b.save","action":"a.run","args":{"form":"$value.fm"}}}`,
		`{"type":"progress","id":"p","source":"s","fields":["done","total"]}`,
		`{"type":"kv","id":"kv","source":"s","fields":["a","b.c"]}`,
		`{"type":"badges","id":"bd","source":"s","field":"flags"}`,
		`{"type":"text","id":"tx","source":"s","field":"note"}`,
		`{"type":"notice","id":"n","text":"n.text","tone":"warning"}`,
	)
	s, err := Parse([]byte(raw), ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Blocks) != 15 || s.Sources["s"].Page != "cursor" {
		t.Fatalf("%+v", s)
	}
	types := map[string]bool{}
	for _, b := range s.Blocks {
		types[b.Type] = true
	}
	for _, want := range []string{Header, Filters, Queue, Table, Lines, ClipPlayer, TranscriptLine, WordPicker,
		Actions, Form, Progress, KV, Badges, Text, Notice} {
		if !types[want] {
			t.Errorf("no %s block", want)
		}
	}
	if got := s.Blocks[0].Names; !reflect.DeepEqual(got, []string{"open", "today"}) {
		t.Errorf("header fields %v", got)
	}
	if f := s.Blocks[1].Inputs; len(f) != 4 || f[1].Options[0] != [2]string{"open", "o.open"} {
		t.Errorf("filters %+v", f)
	}
	if b := s.Blocks[8].Buttons[1]; b.Fix == nil || b.Fix.Line != "line" {
		t.Errorf("fix button %+v", b)
	}
	if got := s.Actions(); !reflect.DeepEqual(got, []string{"a.clip", "a.list", "a.run"}) {
		t.Errorf("actions %v", got)
	}
	for _, k := range []string{"t.title", "f.lib", "o.open", "c.c", "b.row", "b.accept", "b.sure", "o.y", "n.text", "b.save"} {
		if !contains(s.Keys, k) {
			t.Errorf("key %s not named: %v", k, s.Keys)
		}
	}
	if contains(s.Keys, "$row.text") {
		t.Errorf("a binding is not a key: %v", s.Keys)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Story 62.01 test plan: every binding form, allowed and refused.
func TestBindings(t *testing.T) {
	filters := `{"type":"filters","id":"f","fields":[{"key":"q","kind":"search","label":"f.q"}]}`
	run := func(arg string) string { return actions(`{"label":"b","action":"a.run","args":{"x":"` + arg + `"}}`) }
	ok := map[string]string{
		"$param":               doc(run("$param.videoId")),
		"$filter":              doc(filters, run("$filter.q")),
		"$sel on a queue":      doc(queue, run("$sel.q.id")),
		"$sel three names":     doc(queue, run("$sel.q.a.b.c")),
		"$sel on a table":      doc(table, run("$sel.tb.id")),
		"$sel on lines":        doc(lines, run("$sel.ls.id")),
		"$sel.line.changed":    doc(queue, line, run("$sel.line.changed")),
		"$checked on a table":  doc(table, run("$checked.tb")),
		"$checked on lines":    doc(lines, run("$checked.ls")),
		"$value of a line":     doc(queue, line, run("$value.line")),
		"$value of a form":     doc(form, run("$value.fm")),
		"$row":                 doc(run("$row.a.b.c")),
		"$result":              doc(run("$result.url")),
		"a literal dollar":     doc(run("$5 a month")),
		"a literal capital $X": doc(run("$X")),
	}
	for name, raw := range ok {
		if _, err := Parse([]byte(raw), ctx); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"unknown kind":              doc(run("$selection.q.id")),
		"$param not in the path":    doc(run("$param.setId")),
		"$filter not declared":      doc(run("$filter.status")),
		"$sel of no block":          doc(run("$sel.nothing.id")),
		"$sel with no field":        doc(queue, run("$sel.q")),
		"$sel four names":           doc(queue, run("$sel.q.a.b.c.d")),
		"$sel on a line":            doc(queue, line, run("$sel.line.text")),
		"$sel.changed on a queue":   doc(queue, run("$sel.q.changed")),
		"$sel.changed on a table":   doc(table, run("$sel.tb.changed")),
		"$checked on a queue":       doc(queue, run("$checked.q")),
		"$checked with a field":     doc(table, run("$checked.tb.id")),
		"$value of a queue":         doc(queue, run("$value.q")),
		"$row with no field":        doc(run("$row")),
		"$row four names":           doc(run("$row.a.b.c.d")),
		"$result with a bad name":   doc(run("$result.a-b")),
		"a binding in a source arg": `{"screen":1,"title":"t","layout":"list","sources":{"s":{"action":"a.list","args":{"x":"$sel.q.id"}}},"blocks":[` + table + `]}`,
	}
	for name, raw := range bad {
		if _, err := Parse([]byte(raw), ctx); !isBadScreen(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func isBadScreen(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == CodeBadScreen
}

// Story 62.01 test plan: every limit, and the checks across fields.
func TestRefusals(t *testing.T) {
	many := func(n int, s string) string { return strings.TrimSuffix(strings.Repeat(s+",", n), ",") }
	notices := func(n int) string {
		var out []string
		for i := 0; i < n; i++ {
			out = append(out, `{"type":"notice","id":"n`+strings.Repeat("x", i)+`","text":"n.t"}`)
		}
		return strings.Join(out, ",")
	}
	button := `{"label":"b","action":"a.run"}`
	option := `["v","o.v"]`
	bad := map[string]string{
		"not JSON":              `{"screen":1,`,
		"screen 2":              strings.Replace(doc(queue), `"screen":1`, `"screen":2`, 1),
		"unknown root key":      strings.Replace(doc(queue), `"layout"`, `"html":"<b>","layout"`, 1),
		"unknown layout":        strings.Replace(doc(queue), `"list"`, `"grid"`, 1),
		"title is text":         strings.Replace(doc(queue), `"t.title"`, `"Review queue"`, 1),
		"no blocks":             doc(),
		"21 blocks":             doc(notices(21)),
		"unknown block":         doc(`{"type":"html","id":"x"}`),
		"unknown block key":     doc(`{"type":"notice","id":"n","text":"n.t","html":"x"}`),
		"a block key elsewhere": doc(`{"type":"notice","id":"n","text":"n.t","source":"s"}`),
		"missing block key":     doc(`{"type":"queue","id":"q","source":"s"}`),
		"block id twice":        doc(queue, strings.Replace(table, `"tb"`, `"q"`, 1)),
		"bad block id":          doc(`{"type":"notice","id":"Bad","text":"n.t"}`),
		"bad source name":       `{"screen":1,"title":"t","layout":"list","sources":{"Bad":{"action":"a.list"}},"blocks":[` + queue + `]}`,
		"source key":            `{"screen":1,"title":"t","layout":"list","sources":{"s":{"action":"a.list","sql":"x"}},"blocks":[` + queue + `]}`,
		"source page":           `{"screen":1,"title":"t","layout":"list","sources":{"s":{"action":"a.list","page":"offset"}},"blocks":[` + queue + `]}`,
		"unknown source":        doc(strings.Replace(queue, `"source":"s"`, `"source":"t"`, 1)),
		"unknown action":        `{"screen":1,"title":"t","layout":"list","sources":{"s":{"action":"a.nope"}},"blocks":[` + queue + `]}`,
		"unknown clip action":   doc(`{"type":"clip_player","id":"cp","clip":{"action":"a.nope"}}`),
		"unknown button action": doc(actions(`{"label":"b","action":"a.nope"}`)),
		"9 buttons":             doc(actions(many(9, button))),
		"no buttons":            doc(actions()),
		"9 columns":             doc(`{"type":"table","id":"tb","source":"s","columns":[` + many(9, `{"label":"c","kind":"text","value":"$row.a"}`) + `]}`),
		"5 row buttons":         doc(`{"type":"table","id":"tb","source":"s","columns":[{"label":"c","kind":"text","value":"$row.a"}],"buttons":[` + many(5, button) + `]}`),
		"clip column no clip":   doc(`{"type":"table","id":"tb","source":"s","columns":[{"label":"c","kind":"clip"}]}`),
		"text column a clip":    doc(`{"type":"table","id":"tb","source":"s","columns":[{"label":"c","kind":"text","value":"$row.a","clip":{"action":"a.clip"}}]}`),
		"text column no value":  doc(`{"type":"table","id":"tb","source":"s","columns":[{"label":"c","kind":"text"}]}`),
		"51 options":            doc(`{"type":"filters","id":"f","fields":[{"key":"k","kind":"select","label":"l","options":[` + many(51, option) + `]}]}`),
		"select no options":     doc(`{"type":"filters","id":"f","fields":[{"key":"k","kind":"select","label":"l"}]}`),
		"options on a search":   doc(`{"type":"filters","id":"f","fields":[{"key":"k","kind":"search","label":"l","options":[` + option + `]}]}`),
		"21 form fields":        doc(`{"type":"form","id":"fm","fields":[` + many(21, `{"key":"k","kind":"text","label":"l"}`) + `],"submit":` + button + `}`),
		"form no submit":        doc(`{"type":"form","id":"fm","fields":[{"key":"k","kind":"text","label":"l"}]}`),
		"form field kind":       doc(`{"type":"form","id":"fm","fields":[{"key":"k","kind":"password","label":"l"}],"submit":` + button + `}`),
		"rate 5":                doc(`{"type":"clip_player","id":"cp","clip":{"action":"a.clip"},"rates":[5]}`),
		"nudge a float":         doc(`{"type":"clip_player","id":"cp","clip":{"action":"a.clip"},"nudge_ms":0.5}`),
		"picker not for a line": doc(queue, `{"type":"word_picker","id":"wp","for":"q","candidates":"$sel.q.c"}`),
		"fix not on a line":     doc(queue, actions(`{"label":"b","fix":{"line":"q","library":"x"}}`)),
		"action and navigate":   doc(actions(`{"label":"b","action":"a.run","navigate":"home"}`)),
		"no action":             doc(actions(`{"label":"b"}`)),
		"then without action":   doc(actions(`{"label":"b","navigate":"home","then":"next"}`)),
		"navigate unknown":      doc(actions(`{"label":"b","navigate":"nowhere"}`)),
		"then navigate unknown": doc(actions(`{"label":"b","action":"a.run","then":"navigate:nowhere"}`)),
		"then unknown":          doc(actions(`{"label":"b","action":"a.run","then":"close"}`)),
		"key not allowed":       doc(actions(`{"label":"b","action":"a.run","key":"F5"}`)),
		"key a letter":          doc(actions(`{"label":"b","action":"a.run","key":"j"}`)),
		"key clash queue":       doc(queue, actions(`{"label":"b","action":"a.run","key":"KeyJ"}`)),
		"key clash player":      doc(`{"type":"clip_player","id":"cp","clip":{"action":"a.clip"}}`, actions(`{"label":"b","action":"a.run","key":"KeyR"}`)),
		"key clash picker":      doc(queue, line, `{"type":"word_picker","id":"wp","for":"line","candidates":"$sel.q.c"}`, actions(`{"label":"b","action":"a.run","key":"Digit3"}`)),
		"key clash undo":        doc(actions(`{"label":"b","action":"a.run","key":"KeyU"}`)),
		"key clash form":        doc(form, actions(`{"label":"b","action":"a.run","key":"Mod+Enter"}`)),
		"key twice":             doc(actions(`{"label":"b","action":"a.run","key":"KeyA"}`, `{"label":"c","action":"a.get","key":"KeyA"}`)),
		"201 characters":        doc(actions(`{"label":"b","action":"a.run","args":{"x":"` + strings.Repeat("a", 201) + `"}}`)),
		"a control character":   doc(actions(`{"label":"b","action":"a.run","args":{"x":"a\u0007b"}}`)),
		"over 64 KiB":           doc(actions(`{"label":"b","action":"a.run","args":{"x":"` + strings.Repeat("a", 66000) + `"}}`)),
	}
	for name, raw := range bad {
		if _, err := Parse([]byte(raw), ctx); !isBadScreen(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// a 200-character string, a free key on a queue screen and Arabic text are fine
	fine := doc(queue, actions(`{"label":"b","action":"a.run","key":"KeyA","args":{"x":"`+strings.Repeat("ب", 200)+`"}}`))
	if _, err := Parse([]byte(fine), ctx); err != nil {
		t.Fatal(err)
	}
}

// The corpus's screens are screens: the reader agrees with the manifest validators.
func TestTheCorpusScreens(t *testing.T) {
	dir := filepath.Join("..", "testdata", "manifests", "package", "ui", "screens")
	full := Context{
		Actions: map[string]bool{"flags.list": true, "flags.summary": true, "flags.clip": true,
			"flags.resolve": true, "flags.reopen": true, "flags.skip": true, "similar.search": true},
		Screens: map[string]bool{"queue": true, "similar": true, "studio": true},
		Params:  map[string]bool{"videoId": true},
	}
	for name, ok := range map[string]bool{"queue.json": true, "similar.json": true, "studio.json": true,
		"notice.json": true, "clash.json": false, "sel_queue_changed.json": false} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(raw, full); (err == nil) != ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
