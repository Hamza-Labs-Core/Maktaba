package hostops

import (
	"context"
	"encoding/json"
	"testing"
)

// This package registers no op of its own (the review plugin's are in hostops/review, story
// 62.08, registered when a binary imports it), and its export is the file the validators read.
func TestTheReleaseRegistryIsClosedAndExported(t *testing.T) {
	if n := len(Default()); n != 0 {
		t.Fatalf("the registry has %d ops of this package's own", n)
	}
	if string(Default().JSON()) != "{\n  \"schema\": 1,\n  \"ops\": []\n}\n" {
		t.Fatalf("export: %s", Default().JSON())
	}
}

// Register adds an op to the release's registry, once: a name registered twice is a
// programming error, found when the binary starts.
func TestRegisterAddsAnOpOnce(t *testing.T) {
	t.Cleanup(func() { delete(ops, "test.registered") })
	Register("test.registered", Op{Writes: true})
	if op, ok := Default()["test.registered"]; !ok || !op.Writes {
		t.Fatalf("registered: %v %v", op, ok)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a name registered twice did not panic")
		}
	}()
	Register("test.registered", Op{})
}

// A registry exports its ops sorted, each with whether it writes and whether a runner may
// call it.
func TestARegistryExportsItsOpsSorted(t *testing.T) {
	r := Registry{
		"test.write": {Writes: true, Run: func(context.Context, *Caller, any) (any, any, error) { return nil, nil, nil }},
		"test.page":  {Writes: true, Runner: true},
		"test.read":  {},
	}
	var doc struct {
		Schema int `json:"schema"`
		Ops    []struct {
			Name   string `json:"name"`
			Writes bool   `json:"writes"`
			Runner bool   `json:"runner"`
		} `json:"ops"`
	}
	if err := json.Unmarshal(r.JSON(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Schema != 1 || len(doc.Ops) != 3 || doc.Ops[0].Name != "test.page" || !doc.Ops[0].Runner ||
		doc.Ops[1].Name != "test.read" || doc.Ops[1].Writes || doc.Ops[2].Name != "test.write" || !doc.Ops[2].Writes {
		t.Fatalf("export: %s", r.JSON())
	}
}

// An op's audit record gathers ids and counts across notes, and names its run.
func TestACallerRecordsIdsAndCounts(t *testing.T) {
	c := &Caller{}
	c.Note([]string{"a"}, map[string]int{"edits": 2})
	c.Note([]string{"b"}, map[string]int{"edits": 3, "videos": 1})
	c.NoteRun("run-1", "run-0")
	rec := c.Recorded()
	if len(rec.IDs) != 2 || rec.Counts["edits"] != 5 || rec.Counts["videos"] != 1 || rec.RunID != "run-1" || rec.UndoOf != "run-0" {
		t.Fatalf("record: %+v", rec)
	}
	if (&Refusal{Code: "x", Detail: "y"}).Error() != "x: y" {
		t.Fatal("refusal text")
	}
}
