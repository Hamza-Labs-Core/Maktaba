package pipeline

import (
	"context"
	"strings"
	"testing"
)

func TestRealClient_Translate(t *testing.T) {
	c := newFakePipelineClient(t, map[string]func(map[string]any) map[string]any{
		"Translate": func(req map[string]any) map[string]any {
			if req["q"] != "patience" || req["source"] != "en" || req["target"] != "ar" || req["model"] != "m1" {
				t.Errorf("req=%v", req)
			}
			return map[string]any{"text": "الصبر", "model": "m1"}
		},
	})
	got, err := c.Translate(context.Background(), "patience", "en", "ar", "m1")
	if err != nil || got != "الصبر" {
		t.Fatalf("Translate = %q, %v", got, err)
	}
}

func TestRealClient_Translate_Errors(t *testing.T) {
	c := newFakePipelineClient(t, map[string]func(map[string]any) map[string]any{
		"Translate": func(req map[string]any) map[string]any {
			if req["q"] == "bad" {
				return map[string]any{"error": "translation backend not configured"}
			}
			return map[string]any{"nothing": true}
		},
	})
	var tr Translator = c
	if _, err := tr.Translate(context.Background(), "bad", "en", "ar", "m"); err == nil ||
		!strings.Contains(err.Error(), "not configured") {
		t.Fatalf("in-band error must surface: %v", err)
	}
	if _, err := tr.Translate(context.Background(), "x", "en", "ar", "m"); err == nil {
		t.Fatal("a response without text must be an error")
	}
	unconnected := NewRealClient(DefaultConfig()).(Translator)
	if _, err := unconnected.Translate(context.Background(), "x", "en", "ar", "m"); err == nil {
		t.Fatal("an unconnected client must fail, not hang")
	}
}
