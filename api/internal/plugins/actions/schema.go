package actions

// An action's input schema (actions/*.json, story 62.01 T6): a JSON Schema the door checks
// the action's arguments against (story 62.02 §4, 422 plugin_action_invalid). The door reads
// the keywords below; a schema using any other validation keyword is refused as a whole
// (the action answers 500 until its plugin is fixed), so a keyword the door would skip
// can never pass an argument it was meant to refuse. Annotations ($schema, $id, title,
// description, default, examples, $comment and every x- key) are ignored.
//
// x-args names, in order, the properties a statement action binds to $1, $2, …: the
// statement's libraries argument is bound by the host whatever is named in its place.

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

type schema struct {
	Types       []string
	Properties  map[string]*schema
	Required    []string
	AddlOK      *bool
	Addl        *schema
	Enum        []any
	Const       any
	HasConst    bool
	Pattern     *regexp.Regexp
	MinLength   *int
	MaxLength   *int
	Minimum     *float64
	Maximum     *float64
	Items       *schema
	MinItems    *int
	MaxItems    *int
	UniqueItems bool
	Format      string
	// Args is x-args: the properties bound to a statement's $1, $2, ….
	Args []string
}

var annotations = map[string]bool{"$schema": true, "$id": true, "title": true, "description": true,
	"default": true, "examples": true, "$comment": true}

// parseSchema reads an input schema; an unknown validation keyword is an error.
func parseSchema(raw []byte) (*schema, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, fmt.Errorf("input schema: %w", err)
	}
	s := &schema{}
	for k, v := range keys {
		var err error
		switch k {
		case "type":
			var one string
			if json.Unmarshal(v, &one) == nil {
				s.Types = []string{one}
			} else {
				err = json.Unmarshal(v, &s.Types)
			}
		case "properties":
			var props map[string]json.RawMessage
			if err = json.Unmarshal(v, &props); err == nil {
				s.Properties = map[string]*schema{}
				for name, p := range props {
					if s.Properties[name], err = parseSchema(p); err != nil {
						return nil, fmt.Errorf("%s: %w", name, err)
					}
				}
			}
		case "required":
			err = json.Unmarshal(v, &s.Required)
		case "additionalProperties":
			var b bool
			if json.Unmarshal(v, &b) == nil {
				s.AddlOK = &b
			} else {
				s.Addl, err = parseSchema(v)
			}
		case "enum":
			err = json.Unmarshal(v, &s.Enum)
		case "const":
			s.HasConst = true
			err = json.Unmarshal(v, &s.Const)
		case "pattern":
			var p string
			if err = json.Unmarshal(v, &p); err == nil {
				s.Pattern, err = regexp.Compile(p)
			}
		case "minLength":
			err = json.Unmarshal(v, &s.MinLength)
		case "maxLength":
			err = json.Unmarshal(v, &s.MaxLength)
		case "minimum":
			err = json.Unmarshal(v, &s.Minimum)
		case "maximum":
			err = json.Unmarshal(v, &s.Maximum)
		case "items":
			s.Items, err = parseSchema(v)
		case "minItems":
			err = json.Unmarshal(v, &s.MinItems)
		case "maxItems":
			err = json.Unmarshal(v, &s.MaxItems)
		case "uniqueItems":
			err = json.Unmarshal(v, &s.UniqueItems)
		case "format":
			if err = json.Unmarshal(v, &s.Format); err == nil && s.Format != "uuid" {
				err = fmt.Errorf("format %q is not one the door checks (uuid)", s.Format)
			}
		case "x-args":
			err = json.Unmarshal(v, &s.Args)
		default:
			if !annotations[k] && !strings.HasPrefix(k, "x-") {
				err = fmt.Errorf("keyword %q is not one the door checks", k)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("input schema %s: %w", k, err)
		}
	}
	return s, nil
}

func jsonType(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case float64:
		if t == math.Trunc(t) && !math.IsInf(t, 0) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

func typeOK(want []string, v any) bool {
	if len(want) == 0 {
		return true
	}
	got := jsonType(v)
	for _, w := range want {
		if w == got || w == "number" && got == "integer" {
			return true
		}
	}
	return false
}

// check answers the first way v fails the schema ("" when it passes), naming the path.
func (s *schema) check(v any, path string) string {
	if path == "" {
		path = "/"
	}
	if !typeOK(s.Types, v) {
		return path + ": not " + strings.Join(s.Types, " or ")
	}
	if s.HasConst && !equal(v, s.Const) {
		return path + ": not the constant"
	}
	if len(s.Enum) > 0 {
		found := false
		for _, e := range s.Enum {
			if equal(v, e) {
				found = true
				break
			}
		}
		if !found {
			return path + ": not one of the allowed values"
		}
	}
	switch t := v.(type) {
	case string:
		n := utf8.RuneCountInString(t)
		if s.MinLength != nil && n < *s.MinLength || s.MaxLength != nil && n > *s.MaxLength {
			return path + ": length"
		}
		if s.Pattern != nil && !s.Pattern.MatchString(t) {
			return path + ": does not match the pattern"
		}
		if s.Format == "uuid" {
			if _, err := uuid.Parse(t); err != nil || len(t) != 36 {
				return path + ": not a uuid"
			}
		}
	case float64:
		if s.Minimum != nil && t < *s.Minimum || s.Maximum != nil && t > *s.Maximum {
			return path + ": out of range"
		}
	case []any:
		if s.MinItems != nil && len(t) < *s.MinItems || s.MaxItems != nil && len(t) > *s.MaxItems {
			return path + ": item count"
		}
		if s.UniqueItems {
			for i := range t {
				for j := i + 1; j < len(t); j++ {
					if equal(t[i], t[j]) {
						return path + ": items repeat"
					}
				}
			}
		}
		if s.Items != nil {
			for i, x := range t {
				if msg := s.Items.check(x, join(path, fmt.Sprint(i))); msg != "" {
					return msg
				}
			}
		}
	case map[string]any:
		for _, r := range s.Required {
			if _, ok := t[r]; !ok {
				return join(path, r) + ": required"
			}
		}
		for k, x := range t {
			if p, ok := s.Properties[k]; ok {
				if msg := p.check(x, join(path, k)); msg != "" {
					return msg
				}
				continue
			}
			if s.AddlOK != nil && !*s.AddlOK {
				return join(path, k) + ": not allowed"
			}
			if s.Addl != nil {
				if msg := s.Addl.check(x, join(path, k)); msg != "" {
					return msg
				}
			}
		}
	}
	return ""
}

func join(path, k string) string {
	if path == "/" {
		return "/" + k
	}
	return path + "/" + k
}

func equal(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
