package plugins

import (
	"context"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// Story 54.53: what every plugin costs the machine, in one answer: each process with its
// processor, graphics and memory use, what it keeps loaded and who runs in it; each plugin
// with its jobs, whether a person waits on it, and its part of the database's work.

// A plugin's work now.
const (
	WorkOff     = "off"     // turned off
	WorkWorking = "working" // a job runs
	WorkWaiting = "waiting" // jobs wait, none runs
	WorkIdle    = "idle"    // nothing to do
	WorkNone    = "none"    // it has no queue: it answers when asked
)

// UsageProcess is one process on one machine.
type UsageProcess struct {
	ProcessUse
	// Response is interactive when a person waits on something it runs, else background.
	Response string `json:"response"`
	// Running: it runs now (a runner is started by its first job and ends when idle).
	Running bool `json:"running"`
	// Plugins are the plugins that run in it or, for the model server, ask it.
	Plugins []string `json:"plugins"`
	// Core: Maktaba itself runs in it too.
	Core bool `json:"core"`
}

// UsagePlugin is one plugin's line.
type UsagePlugin struct {
	ID       string `json:"id"`
	Names    Names  `json:"names"`
	Response string `json:"response"`
	Work     string `json:"work"`
	Running  int    `json:"running"`
	Pending  int    `json:"pending"`
	// Processes are the keys ("<role>/<instance>") of the processes it runs in.
	Processes []string `json:"processes"`
	// DBPct is its part of the database's work over the window (100 is all of it), with one
	// decimal; absent when the database does not say. Work of a plugin that runs inside the
	// pipeline worker is counted as Maktaba's own.
	DBPct *float64 `json:"db_pct,omitempty"`
	DBMS  *int64   `json:"db_ms,omitempty"`
}

// UsageDatabase is the database's work over the last WindowS seconds.
type UsageDatabase struct {
	WindowS int64 `json:"window_s"`
	BusyMS  int64 `json:"busy_ms"`
	// MaktabaPct is what no plugin's statements account for.
	MaktabaPct float64 `json:"maktaba_pct"`
}

// Usage is GET /api/plugins/usage.
type Usage struct {
	Processes []UsageProcess `json:"processes"`
	Plugins   []UsagePlugin  `json:"plugins"`
	// Database is absent until it has been measured, and where it cannot be.
	Database *UsageDatabase `json:"database,omitempty"`
}

// responseOf is a component's response in the catalog.
func responseOf(component string) string {
	if c, ok := components.Default().Get(component); ok {
		return c.Response
	}
	return components.ResponseBackground
}

// Usage answers what every plugin and every process uses now.
func (l *Lifecycle) Usage(ctx context.Context) (*Usage, error) {
	views, d, err := l.listAll(ctx, true)
	if err != nil {
		return nil, err
	}
	var db statements.DBUse
	if l.DBUse != nil {
		db = l.DBUse()
	}
	return usageOf(views, d, db), nil
}

func usageOf(views []View, d *pageData, db statements.DBUse) *Usage {
	out := &Usage{Processes: []UsageProcess{}, Plugins: []UsagePlugin{}}
	at := map[string]int{} // machine and process -> its place
	covered := map[string]bool{}
	var askLLM []string
	for _, v := range views {
		if v.Want == components.WantAbsent {
			continue
		}
		p := UsagePlugin{ID: v.ID, Names: v.Names, Response: v.Response, Work: workOf(&v),
			Running: v.Activity.Running, Pending: v.Activity.Pending, Processes: []string{}}
		if db.OK && db.BusyMS > 0 {
			ms := db.ByPlugin[v.ID]
			pct := share(ms, db.BusyMS)
			p.DBMS, p.DBPct = &ms, &pct
		}
		on := v.Want == components.WantEnabled && v.HeldBy == ""
		if on && asksLLM(&v) {
			askLLM = append(askLLM, v.ID)
		}
		for _, u := range v.Resources.Processes {
			covered[u.Component] = true
			if !slices.Contains(p.Processes, u.Process) {
				p.Processes = append(p.Processes, u.Process)
			}
			key := u.Machine + "|" + u.Process
			i, ok := at[key]
			if !ok {
				i = len(out.Processes)
				at[key] = i
				q := UsageProcess{ProcessUse: u, Response: components.ResponseBackground, Running: u.RSSMB != nil && u.Scope == "process",
					Plugins: []string{}, Core: u.SharedCore}
				q.Stages, q.SharedWith = []string{}, []string{}
				out.Processes = append(out.Processes, q)
			}
			if !on {
				continue // it runs nothing there now
			}
			q := &out.Processes[i]
			q.Plugins = append(q.Plugins, v.ID)
			if v.Response == components.ResponseInteractive {
				q.Response = components.ResponseInteractive
			}
		}
		out.Plugins = append(out.Plugins, p)
	}
	// what no plugin runs in: the database, the model server, Maktaba's own processes
	for _, c := range components.Default().Components() {
		if covered[c.ID] || !c.HasPart(components.KindProcess) {
			continue
		}
		for _, q := range d.ownProcesses(c) {
			if c.ID == "llm" {
				q.Plugins = append(q.Plugins, askLLM...)
			}
			out.Processes = append(out.Processes, q)
		}
	}
	if db.OK && db.BusyMS > 0 {
		var plugins int64
		for _, ms := range db.ByPlugin {
			plugins += ms
		}
		out.Database = &UsageDatabase{WindowS: int64(db.Window.Seconds()), BusyMS: db.BusyMS, MaktabaPct: share(db.BusyMS-plugins, db.BusyMS)}
	}
	return out
}

// share is part's percentage of whole, with one decimal.
func share(part, whole int64) float64 {
	return math.Round(float64(max(0, part))*1000/float64(whole)) / 10
}

func workOf(v *View) string {
	switch {
	case v.Want != components.WantEnabled || v.HeldBy != "":
		return WorkOff
	case v.Activity.Running > 0:
		return WorkWorking
	case v.Activity.Pending > 0:
		return WorkWaiting
	case len(v.Queues) == 0:
		return WorkNone
	}
	return WorkIdle
}

// asksLLM: the plugin asks the language model server: its manifest or its component names
// it, or a third-party plugin declares it.
func asksLLM(v *View) bool {
	if fp := Published(v.ID); fp != nil && len(fp.ModelRules) > 0 {
		return true
	}
	if c, ok := components.Default().Get(v.Component); ok {
		return slices.Contains(c.Requires, "llm") || slices.Contains(c.Wants, "llm")
	}
	return slices.Contains(v.Required, "compute.llm") || slices.Contains(v.Optional, "compute.llm")
}

// ownProcesses are a component's measured processes, on every machine that reports them.
func (d *pageData) ownProcesses(c *components.Component) []UsageProcess {
	var out []UsageProcess
	for _, r := range d.status[c.ID] {
		names := []string{}
		if parts, _ := r.Detail["rss_parts"].(map[string]any); len(parts) > 0 {
			for name := range parts {
				names = append(names, name)
			}
			sort.Strings(names)
		} else if len(c.Processes) > 0 {
			names = append(names, strings.TrimSuffix(c.Processes[0], "*"))
		}
		one := *d
		one.status = map[string][]store.Status{c.ID: {r}}
		for _, name := range names {
			role, instance, _ := strings.Cut(name, "/")
			for _, u := range one.processesOf(c.ID, role, instance, "own") {
				if u.RSSMB == nil && u.CPUPct == nil {
					continue // it does not run here
				}
				out = append(out, UsageProcess{ProcessUse: u, Response: c.Response, Running: true, Plugins: []string{}, Core: true})
			}
		}
	}
	return out
}
