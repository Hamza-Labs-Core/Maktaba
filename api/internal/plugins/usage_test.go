package plugins

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// Story 54.53: one line a process with every plugin that runs in it, the database and the
// model server beside them, and each plugin's part of the database's work.
func TestUsageOfEveryPluginAndProcess(t *testing.T) {
	d := &pageData{status: map[string][]store.Status{
		"transcription": {{ID: "transcription", Machine: "home", Phase: "running", Detail: map[string]any{
			"rss_mb": 6000.0, "rss_parts": map[string]any{"plugin-runner/ml-0": 5000.0, "plugin-runner/ml-1": 1000.0},
			"cpu_pct": 150.0, "cpu_parts": map[string]any{"plugin-runner/ml-0": 100.0, "plugin-runner/ml-1": 50.0},
			"gpu_pct": 60.0, "gpu_parts": map[string]any{"plugin-runner/ml-0": 60.0, "plugin-runner/ml-1": 0.0},
			"models": map[string]any{
				"plugin-runner/ml-0": []any{map[string]any{"name": "whisper", "response": "background", "loaded": true}},
				"plugin-runner/ml-1": []any{map[string]any{"name": "whisper", "response": "background", "loaded": false}}}}}},
		"search.semantic": {{ID: "search.semantic", Machine: "home", Phase: "running", Detail: map[string]any{
			"rss_mb": 400.0, "rss_parts": map[string]any{"pipeline/index": 400.0},
			"models": map[string]any{"pipeline/index": []any{map[string]any{"name": "e5", "response": "interactive", "loaded": true}}}}}},
		"core.plugin_runners": {{ID: "core.plugin_runners", Machine: "home", Phase: "running", Detail: map[string]any{
			"rss_mb": 90.0, "rss_parts": map[string]any{"plugin-runner/light": 90.0},
			// a runner that has just gone keeps its last processor sample for a while
			"cpu_pct": 5.0, "cpu_parts": map[string]any{"plugin-runner/net": 5.0}}}},
		"core.postgres": {{ID: "core.postgres", Machine: "home", Phase: "running", Detail: map[string]any{"rss_mb": 11000.0, "cpu_pct": 40.0}}},
		"llm": {{ID: "llm", Machine: "home", Phase: "running", Detail: map[string]any{"rss_mb": 12000.0, "gpu_pct": 93.0}},
			{ID: "llm", Machine: "other", Phase: "off"}},
	}}
	ml := func(shared ...string) Resources {
		us := d.processesOf("transcription", "plugin-runner", "ml", "ml")
		us[0].SharedWith = shared
		return Resources{Processes: us}
	}
	views := []View{
		{ID: "tv.maktaba.classify", Component: "classify", Want: components.WantEnabled, Response: components.ResponseBackground,
			Queues: []string{"classify"}, Activity: Activity{Pending: 3}, Resources: Resources{Processes: append(
				d.processesOf("core.plugin_runners", "plugin-runner", "light", "light"), d.processesOf("core.plugin_runners", "plugin-runner", "net", "net")...)}},
		{ID: "tv.maktaba.search", Component: "search.semantic", Want: components.WantEnabled, Response: components.ResponseInteractive,
			Queues: []string{"index"}, Resources: ml("tv.maktaba.transcription")},
		{ID: "tv.maktaba.transcription", Component: "transcription", Want: components.WantEnabled, Response: components.ResponseBackground,
			Queues: []string{"transcribe"}, Activity: Activity{Pending: 2, Running: 1}, Resources: ml("tv.maktaba.search")},
		{ID: "dev.example.off", Want: components.WantInstalled, Queues: []string{"p_x"}, Resources: ml()},
		{ID: "dev.example.gone", Want: components.WantAbsent},
	}
	u := usageOf(views, d, statements.DBUse{OK: true, Window: 15 * time.Minute, BusyMS: 10000,
		ByPlugin: map[string]int64{"tv.maktaba.transcription": 1230, "tv.maktaba.search": 770, "tv.maktaba.core-media": 6000}})

	work := map[string]string{}
	for _, p := range u.Plugins {
		work[p.ID] = p.Work
	}
	if len(u.Plugins) != 4 || work["tv.maktaba.classify"] != WorkWaiting || work["tv.maktaba.search"] != WorkIdle ||
		work["tv.maktaba.transcription"] != WorkWorking || work["dev.example.off"] != WorkOff {
		t.Fatalf("work %v", work)
	}
	if p := u.Plugins[2]; p.DBPct == nil || *p.DBPct != 12.3 || *p.DBMS != 1230 {
		t.Fatalf("the database's part: %+v", p)
	}
	// what is not listed (core-media, which always runs) is Maktaba's: the parts make 100
	if u.Database == nil || u.Database.MaktabaPct != 80 || u.Database.WindowS != 900 {
		t.Fatalf("database %+v", u.Database)
	}
	// a plugin's processes are the keys of the lines above
	if got := u.Plugins[2].Processes; !slices.Equal(got, []string{"plugin-runner/ml-0", "plugin-runner/ml-1"}) {
		t.Fatalf("processes %v", got)
	}
	by := map[string]UsageProcess{}
	for _, p := range u.Processes {
		by[p.Process] = p
	}
	if len(u.Processes) != 7 {
		t.Fatalf("processes %+v", u.Processes)
	}
	// each runner is a line, with its own numbers and its own models
	for name, want := range map[string]struct {
		rss    int64
		loaded bool
	}{"plugin-runner/ml-0": {5000, true}, "plugin-runner/ml-1": {1000, false}} {
		run := by[name]
		if !run.Running || run.Group != "ml" || *run.RSSMB != want.rss || run.Response != components.ResponseInteractive || run.Core ||
			!slices.Equal(run.Plugins, []string{"tv.maktaba.search", "tv.maktaba.transcription"}) ||
			len(run.Models) != 1 || run.Models[0].Loaded != want.loaded {
			t.Fatalf("%s: %+v", name, run)
		}
	}
	// the process that answers searches is not hidden by the runner that fills the index
	if q := by["pipeline/index"]; !q.Running || *q.RSSMB != 400 || !q.Core || !q.Models[0].Loaded {
		t.Fatalf("the search's process: %+v", q)
	}
	// a lone runner's memory is its own, and a group that does not run says so with no number
	if q := by["plugin-runner/light"]; !q.Running || *q.RSSMB != 90 || len(q.Plugins) != 1 {
		t.Fatalf("the lone runner: %+v", q)
	}
	if q := by["plugin-runner/net"]; q.Running || q.RSSMB != nil {
		t.Fatalf("a runner that is stopped: %+v", q)
	}
	if pg := by["postgres/"]; *pg.RSSMB != 11000 || *pg.CPUPct != 40 || !pg.Core || pg.Response != components.ResponseInteractive {
		t.Fatalf("the database: %+v", pg)
	}
	if ol := by["ollama/"]; *ol.GPUPct != 93 || !slices.Contains(ol.Plugins, "tv.maktaba.classify") || slices.Contains(ol.Plugins, "tv.maktaba.transcription") {
		t.Fatalf("the model server: %+v", ol)
	}

	// just started, not measured yet: it is listed, with no number
	d.status["core.postgres"][0].Detail = nil
	started := usageOf(views, d, statements.DBUse{}).Processes
	if i := slices.IndexFunc(started, func(p UsageProcess) bool { return p.Process == "postgres/" }); i < 0 || started[i].RSSMB != nil {
		t.Fatalf("an unmeasured database: %+v", started)
	}

	// a database that does not say: no part is made up
	if u = usageOf(views, d, statements.DBUse{}); u.Database != nil || u.Plugins[0].DBPct != nil {
		t.Fatalf("%+v", u)
	}
}

// Story 54.53: only the calls whose time is the database's count.
func TestDatabaseWork(t *testing.T) {
	for call, want := range map[string]bool{"data/get": true, "write/add-tags": true, "write/set-artwork": false,
		"write/add-subtitle": false, "job/grants": false, "job/settings": true, "media/frames": false, "compute/llm": false} {
		iface, fn, _ := strings.Cut(call, "/")
		if databaseWork(iface, fn) != want {
			t.Errorf("%s: want %v", call, want)
		}
	}
}
