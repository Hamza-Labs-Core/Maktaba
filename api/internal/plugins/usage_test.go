package plugins

import (
	"slices"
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
			Queues: []string{"classify"}, Activity: Activity{Pending: 3}, Resources: Resources{}},
		{ID: "tv.maktaba.search", Component: "search.semantic", Want: components.WantEnabled, Response: components.ResponseInteractive,
			Queues: []string{"index"}, Resources: ml("tv.maktaba.transcription")},
		{ID: "tv.maktaba.transcription", Component: "transcription", Want: components.WantEnabled, Response: components.ResponseBackground,
			Queues: []string{"transcribe"}, Activity: Activity{Pending: 2, Running: 1}, Resources: ml("tv.maktaba.search")},
		{ID: "dev.example.off", Want: components.WantInstalled, Queues: []string{"p_x"}, Resources: ml()},
		{ID: "dev.example.gone", Want: components.WantAbsent},
	}
	u := usageOf(views, d, statements.DBUse{OK: true, Window: 15 * time.Minute, BusyMS: 10000,
		ByPlugin: map[string]int64{"tv.maktaba.transcription": 1230, "tv.maktaba.search": 770}})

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
	if u.Database == nil || u.Database.MaktabaPct != 80 || u.Database.WindowS != 900 {
		t.Fatalf("database %+v", u.Database)
	}
	by := map[string]UsageProcess{}
	for _, p := range u.Processes {
		by[p.Process] = p
	}
	if len(u.Processes) != 3 {
		t.Fatalf("processes %+v", u.Processes)
	}
	run := by["plugin-runner/ml"]
	if !run.Running || *run.RSSMB != 6000 || *run.CPUPct != 150 || *run.GPUPct != 60 || run.Response != components.ResponseInteractive ||
		!slices.Equal(run.Plugins, []string{"tv.maktaba.search", "tv.maktaba.transcription"}) ||
		len(run.Models) != 1 || !run.Models[0].Loaded {
		t.Fatalf("the runner: %+v", run)
	}
	if pg := by["postgres/"]; *pg.RSSMB != 11000 || *pg.CPUPct != 40 || !pg.Core || pg.Response != components.ResponseInteractive {
		t.Fatalf("the database: %+v", pg)
	}
	if ol := by["ollama/"]; *ol.GPUPct != 93 || !slices.Contains(ol.Plugins, "tv.maktaba.classify") || slices.Contains(ol.Plugins, "tv.maktaba.transcription") {
		t.Fatalf("the model server: %+v", ol)
	}

	// a database that does not say: no part is made up
	if u = usageOf(views, d, statements.DBUse{}); u.Database != nil || u.Plugins[0].DBPct != nil {
		t.Fatalf("%+v", u)
	}
}
