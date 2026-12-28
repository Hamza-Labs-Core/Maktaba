package supervisor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// Story 54.53: a process's row says which models it holds. A report is a sandboxed runner's
// word: one too big, not a file, or naming no known response is not believed.
func TestTheRowSaysWhatEachProcessHasLoaded(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("models-201.json", `{"pid":201,"models":[{"name":"whisper","response":"background","loaded":true},`+
		`{"name":"e5","response":"background","loaded":false},{"name":"x","response":"fast","loaded":true}]}`)
	write("models-102.json", `{"models":[{"name":"`+strings.Repeat("a", maxModelsFile)+`"}]}`)
	write("models-999.json", `{"models":[]}`)
	write("models-x.json", `{}`)
	tab := &fakeTable{}
	tab.add("a", "a1", false)
	tab.add("a", "a2", false)
	tab.procs[0].PID, tab.procs[1].PID = 101, 102
	st := &fakeStore{}
	r, _ := newTestReconciler(testCatalog(t, procComp("a", "fake/a*", "", "")), tab, st)
	r.Now = func() time.Time { return time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC) }
	r.Parents = func() map[int]int { return map[int]int{101: 1, 102: 1, 201: 101} }
	r.RSS = func([]int) map[int]uint64 { return nil }
	r.Models = func(since func(int) (time.Time, bool)) map[int][]LoadedModel { return ReadModels(dir, since) }
	passWith(r, map[string]store.Desired{"a": want("a", "enabled", 1)})
	row, _ := st.row("a")
	want := map[string]any{string(tab.procs[0].Role) + "/a1": []LoadedModel{
		{Name: "e5", Response: "background"}, {Name: "whisper", Response: "background", Loaded: true}}}
	if !reflect.DeepEqual(row.Detail["models"], want) {
		t.Fatalf("models %v, want %v", row.Detail["models"], want)
	}
	if _, err := os.Stat(filepath.Join(dir, "models-999.json")); !os.IsNotExist(err) {
		t.Fatal("the report of a process that is gone stayed")
	}
}

// Another process's report on the same pid is not this one's, and a restarted process holds
// nothing until it says so.
func TestAnOldReportIsNotBelieved(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "models-7.json")
	if err := os.WriteFile(f, []byte(`{"models":[{"name":"m","response":"background","loaded":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	if got := ReadModels(dir, func(int) (time.Time, bool) { return at.Add(-time.Hour), true }); len(got[7]) != 1 {
		t.Fatalf("%v", got)
	}
	if got := ReadModels(dir, func(int) (time.Time, bool) { return at.Add(time.Hour), true }); len(got) != 0 {
		t.Fatalf("a report from before the process started: %v", got)
	}
	r := &Reconciler{models: map[string]map[string]heldModels{"a": {"fake/a1": {pid: 7, models: []LoadedModel{{Name: "m"}}}}}}
	own := []procView{{Role: "fake", Instance: "a1", PID: 7, Running: true}}
	if r.modelsOf("a", own) == nil {
		t.Fatal("its models")
	}
	own[0].PID = 8
	if got := r.modelsOf("a", own); got != nil {
		t.Fatalf("the process before it had these: %v", got)
	}
}

// However a runner names its models, the row's other numbers keep their room.
func TestModelNamesNeverCrowdOutTheRow(t *testing.T) {
	r := &Reconciler{Models: func(func(int) (time.Time, bool)) map[int][]LoadedModel {
		var ms []LoadedModel
		for range maxModels {
			ms = append(ms, LoadedModel{Name: strings.Repeat("<", maxModelName), Response: "background"})
		}
		return map[int][]LoadedModel{7: ms}
	}}
	own := []procView{{Role: "fake", Instance: "a1", Component: "a", PID: 7, Running: true}}
	r.sampleModels(own, trees{owner: map[int]int{7: 7}, pids: []int{7}})
	b, err := json.Marshal(r.modelsOf("a", own))
	if err != nil || len(b) > maxRowBytes+100 {
		t.Fatalf("%d bytes, %v", len(b), err)
	}
}
