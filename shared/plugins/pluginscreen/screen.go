// Package pluginscreen reads a trusted plugin's screens (Epic 62, story 62.01 §2):
// ui/screens/*.json, screen@1 (shared/plugins/screen.schema.json). A screen is data, never
// code: a layout, named sources and blocks from a fixed set, each app drawing them natively.
// It is the only reader of screens the API uses. The checks are the manifest validators'
// (pluginmanifest.CheckScreen, the same in Rust, Python and TypeScript), so a screen this
// package reads is one its plugin's manifest was loaded with.
package pluginscreen

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginmanifest"
)

// CodeBadScreen is the refusal of a screen that fails its checks.
const CodeBadScreen = pluginmanifest.CodeBadScreen

// Block types (screen@1).
const (
	Header         = "header"
	Filters        = "filters"
	Queue          = "queue"
	Table          = "table"
	Lines          = "lines"
	ClipPlayer     = "clip_player"
	TranscriptLine = "transcript_line"
	WordPicker     = "word_picker"
	Actions        = "actions"
	Form           = "form"
	Progress       = "progress"
	KV             = "kv"
	Badges         = "badges"
	Text           = "text"
	Notice         = "notice"
)

// Limits (Epic 62 README §5.2).
const (
	MaxBytes  = pluginmanifest.MaxScreenBytes
	MaxText   = pluginmanifest.MaxScreenText
	MaxBlocks = 20
)

// Context is what a screen may name outside itself: its plugin's actions and screens, and
// its own path's parameters.
type Context = pluginmanifest.ScreenContext

// Error says why a screen was refused.
type Error struct {
	Code   string
	Errors pluginmanifest.Errors
}

func (e *Error) Error() string { return e.Code + ": " + e.Errors.Error() }

// Screen is one parsed screen@1 document.
type Screen struct {
	Screen  int               `json:"screen"`
	Title   string            `json:"title"`
	Layout  string            `json:"layout"`
	Sources map[string]Source `json:"sources,omitempty"`
	Blocks  []Block           `json:"blocks"`
	// Keys are the i18n keys the screen names, sorted: the API sends their words with it.
	Keys []string `json:"-"`
}

// Source is a named read: an action of the plugin with its arguments, paged by cursor or
// not.
type Source struct {
	Action string         `json:"action"`
	Args   map[string]any `json:"args,omitempty"`
	Page   string         `json:"page,omitempty"`
}

// Call is an action with its arguments (a clip's).
type Call struct {
	Action string         `json:"action"`
	Args   map[string]any `json:"args,omitempty"`
}

// Fix is the built-in Fix everywhere dialog of a button: the transcript_line whose change
// it fixes, and the library.
type Fix struct {
	Line    string `json:"line"`
	Library string `json:"library"`
}

// Button runs an action, opens the fix dialog or goes to another screen.
type Button struct {
	Label    string         `json:"label"`
	Action   string         `json:"action,omitempty"`
	Args     map[string]any `json:"args,omitempty"`
	Key      string         `json:"key,omitempty"`
	Then     string         `json:"then,omitempty"`
	Tone     string         `json:"tone,omitempty"`
	Confirm  string         `json:"confirm,omitempty"`
	Navigate string         `json:"navigate,omitempty"`
	Fix      *Fix           `json:"fix,omitempty"`
}

// Input is one field of a filters or form block.
type Input struct {
	Key      string      `json:"key"`
	Kind     string      `json:"kind"`
	Label    string      `json:"label"`
	Options  [][2]string `json:"options,omitempty"`
	Required bool        `json:"required,omitempty"`
	Value    string      `json:"value,omitempty"`
}

// Column is one column of a table block.
type Column struct {
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Value string `json:"value,omitempty"`
	Clip  *Call  `json:"clip,omitempty"`
}

// Block is one block: Type says which of its fields are set. Names are the source fields
// of a header, kv or progress block; Inputs the fields of a filters or form block.
type Block struct {
	Type       string    `json:"type"`
	ID         string    `json:"id"`
	Source     string    `json:"source,omitempty"`
	Names      []string  `json:"-"`
	Inputs     []Input   `json:"-"`
	Field      string    `json:"field,omitempty"`
	Primary    string    `json:"primary,omitempty"`
	Secondary  string    `json:"secondary,omitempty"`
	Dir        string    `json:"dir,omitempty"`
	Badge      string    `json:"badge,omitempty"`
	Columns    []Column  `json:"columns,omitempty"`
	Select     bool      `json:"select,omitempty"`
	Buttons    []Button  `json:"buttons,omitempty"`
	Text       string    `json:"text,omitempty"`
	Title      string    `json:"title,omitempty"`
	Clip       *Call     `json:"clip,omitempty"`
	Rates      []float64 `json:"rates,omitempty"`
	Loop       bool      `json:"loop,omitempty"`
	NudgeMS    int       `json:"nudge_ms,omitempty"`
	Autoplay   bool      `json:"autoplay,omitempty"`
	Flags      string    `json:"flags,omitempty"`
	Editable   bool      `json:"editable,omitempty"`
	For        string    `json:"for,omitempty"`
	Candidates string    `json:"candidates,omitempty"`
	Submit     *Button   `json:"submit,omitempty"`
	Tone       string    `json:"tone,omitempty"`
}

// UnmarshalJSON reads fields by the block's type: names (header, kv, progress) or inputs
// (filters, form).
func (b *Block) UnmarshalJSON(raw []byte) error {
	type plain Block
	var p struct {
		plain
		Fields json.RawMessage `json:"fields"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	*b = Block(p.plain)
	if len(p.Fields) == 0 {
		return nil
	}
	if b.Type == Filters || b.Type == Form {
		return json.Unmarshal(p.Fields, &b.Inputs)
	}
	return json.Unmarshal(p.Fields, &b.Names)
}

// Parse reads and checks one screen against its plugin.
func Parse(raw []byte, ctx Context) (*Screen, error) {
	keys, errs := pluginmanifest.CheckScreen(raw, ctx)
	if len(errs) > 0 {
		return nil, &Error{Code: CodeBadScreen, Errors: errs}
	}
	var s Screen
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("pluginscreen: %w", err)
	}
	s.Keys = keys
	return &s, nil
}

// Actions answers every action the screen calls (sources, clips, buttons), sorted, once
// each: what the API checks the user's role and the database against (story 62.02).
func (s *Screen) Actions() []string {
	seen := map[string]bool{}
	for _, src := range s.Sources {
		seen[src.Action] = true
	}
	button := func(b *Button) {
		if b != nil && b.Action != "" {
			seen[b.Action] = true
		}
	}
	for i := range s.Blocks {
		b := &s.Blocks[i]
		if b.Clip != nil {
			seen[b.Clip.Action] = true
		}
		for _, c := range b.Columns {
			if c.Clip != nil {
				seen[c.Clip.Action] = true
			}
		}
		for j := range b.Buttons {
			button(&b.Buttons[j])
		}
		button(b.Submit)
	}
	out := make([]string, 0, len(seen))
	for a := range seen {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}
