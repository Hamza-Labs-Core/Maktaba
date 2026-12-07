package actions

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInputSchemaKeywords(t *testing.T) {
	s, err := parseSchema([]byte(`{
		"$schema": "https://json-schema.org/draft/2020-12/schema", "title": "t", "description": "d", "x-note": 1,
		"type": "object", "required": ["id"], "additionalProperties": false, "x-args": ["id", "libraries"],
		"properties": {
			"id": {"type": "string", "format": "uuid"},
			"mode": {"enum": ["exact", "folded"], "default": "exact"},
			"n": {"type": "integer", "minimum": 1, "maximum": 50},
			"x": {"type": "number"},
			"word": {"type": "string", "minLength": 1, "maxLength": 3, "pattern": "^[^<>]*$"},
			"ids": {"type": "array", "items": {"type": "string", "format": "uuid"}, "minItems": 1, "maxItems": 2, "uniqueItems": true},
			"meta": {"type": "object", "additionalProperties": {"type": "boolean"}},
			"kind": {"const": "csv"},
			"maybe": {"type": ["string", "null"]}
		}}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.Args, ",") != "id,libraries" {
		t.Fatalf("x-args %v", s.Args)
	}
	u := "0b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0a1"
	ok := `{"id": "` + u + `", "mode": "folded", "n": 3, "x": 1.5, "word": "عسل", "ids": ["` + u + `"], "meta": {"a": true}, "kind": "csv", "maybe": null}`
	for name, c := range map[string]struct {
		body string
		want string
	}{
		"every keyword met": {ok, ""},
		"required":          {`{}`, "/id: required"},
		"not allowed":       {`{"id": "` + u + `", "other": 1}`, "/other: not allowed"},
		"not a uuid":        {`{"id": "` + strings.ToUpper(u) + `x"}`, "/id: not a uuid"},
		"enum":              {`{"id": "` + u + `", "mode": "fuzzy"}`, "/mode: not one of"},
		"integer":           {`{"id": "` + u + `", "n": 1.5}`, "/n: not integer"},
		"maximum":           {`{"id": "` + u + `", "n": 51}`, "/n: out of range"},
		"maxLength":         {`{"id": "` + u + `", "word": "عسلي"}`, "/word: length"},
		"pattern":           {`{"id": "` + u + `", "word": "<b>"}`, "/word: does not match"},
		"items":             {`{"id": "` + u + `", "ids": ["x"]}`, "/ids/0: not a uuid"},
		"maxItems":          {`{"id": "` + u + `", "ids": ["` + u + `", "` + u + `", "` + u + `"]}`, "/ids: item count"},
		"uniqueItems":       {`{"id": "` + u + `", "ids": ["` + u + `", "` + u + `"]}`, "/ids: items repeat"},
		"additional schema": {`{"id": "` + u + `", "meta": {"a": 1}}`, "/meta/a: not boolean"},
		"const":             {`{"id": "` + u + `", "kind": "pdf"}`, "/kind: not the constant"},
		"type list":         {`{"id": "` + u + `", "maybe": 1}`, "/maybe: not string or null"},
	} {
		var v any
		if err := json.Unmarshal([]byte(c.body), &v); err != nil {
			t.Fatal(err)
		}
		got := s.check(v, "")
		if c.want == "" && got != "" || c.want != "" && !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A keyword the door does not check makes the whole schema refused, so it can never pass an
// argument it was meant to refuse.
func TestAnUnknownKeywordIsRefused(t *testing.T) {
	for _, raw := range []string{
		`{"type": "object", "oneOf": [{"required": ["a"]}]}`,
		`{"properties": {"a": {"type": "string", "format": "email"}}}`,
		`{"properties": {"a": {"$ref": "#/x"}}}`,
		`{"items": {"multipleOf": 2}}`,
		`not json`,
	} {
		if _, err := parseSchema([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
