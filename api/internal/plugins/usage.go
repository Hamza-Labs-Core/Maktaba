package plugins

import (
	"context"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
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
	out := &Usage{Processes: d.programs(), Plugins: []UsagePlugin{}}
	var shown int64 // the database's work of the plugins listed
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
			shown += ms
		}
		on := v.Want == components.WantEnabled && v.HeldBy == ""
		for _, u := range v.Resources.Processes {
			for _, name := range out.runsIn(&v, u, on) {
				if !slices.Contains(p.Processes, name) {
					p.Processes = append(p.Processes, name)
				}
			}
		}
		if on && asksLLM(&v) {
			for i := range out.Processes {
				if out.Processes[i].Component == "llm" {
					out.Processes[i].Plugins = append(out.Processes[i].Plugins, v.ID)
				}
			}
		}
		out.Plugins = append(out.Plugins, p)
	}
	if db.OK && db.BusyMS > 0 {
		// the rest is Maktaba's: its own statements, those of what is not listed (the plugins
		// that must always run, a plugin just removed), and what no executor counted
		out.Database = &UsageDatabase{WindowS: int64(db.Window.Seconds()), BusyMS: db.BusyMS, MaktabaPct: share(db.BusyMS-shown, db.BusyMS)}
	}
	return out
}

// runsIn puts plugin v on the lines of the process pattern u: every process of it that runs
// on that machine (ml-0, ml-1 …), or one line saying that none does. It answers their keys.
func (o *Usage) runsIn(v *View, u ProcessUse, on bool) []string {
	var found []string
	for i := range o.Processes {
		q := &o.Processes[i]
		if q.Machine != u.Machine || q.Component != u.Component ||
			(q.Scope != "component" && q.Process != u.Process && !strings.HasPrefix(q.Process, u.Process+"-")) {
			continue
		}
		found = append(found, q.Process)
		q.Core = q.Core || u.SharedCore
		if q.Group == ownGroup {
			q.Group = u.Group
		}
		if on && !slices.Contains(q.Plugins, v.ID) {
			q.Plugins = append(q.Plugins, v.ID)
			if v.Response == components.ResponseInteractive {
				q.Response = components.ResponseInteractive
			}
		}
	}
	if len(found) > 0 {
		return found
	}
	q := UsageProcess{ProcessUse: ProcessUse{Process: u.Process, Group: u.Group, Component: u.Component, Machine: u.Machine,
		Phase: u.Phase, Stages: []string{}, SharedWith: []string{}}, Response: components.ResponseBackground,
		Plugins: []string{}, Core: u.SharedCore}
	o.Processes = append(o.Processes, q)
	if on {
		last := &o.Processes[len(o.Processes)-1]
		last.Plugins = append(last.Plugins, v.ID)
		if v.Response == components.ResponseInteractive {
			last.Response = components.ResponseInteractive
		}
	}
	return []string{u.Process}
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

// ownGroup is the group of a process no plugin has named yet.
const ownGroup = "own"

// programs is every measured process, on every machine that reports it, one line each. A
// machine whose supervisor does not name each process yet has one line for the component.
func (d *pageData) programs() []UsageProcess {
	out := []UsageProcess{}
	for _, c := range components.Default().Components() {
		if !c.HasPart(components.KindProcess) && len(c.Processes) == 0 {
			continue
		}
		single := len(c.Processes) == 1 && !strings.Contains(c.Processes[0], "*")
		for _, r := range d.status[c.ID] {
			line := func(name, scope string) *UsageProcess {
				out = append(out, UsageProcess{ProcessUse: ProcessUse{Process: name, Group: ownGroup, Component: c.ID, Machine: r.Machine,
					Phase: r.Phase, Scope: scope, Stages: []string{}, SharedWith: []string{}}, Response: c.Response, Running: true, Plugins: []string{}})
				return &out[len(out)-1]
			}
			// memory is read of what runs now; the processor's parts can still name a process
			// that has just gone, so they only stand in where memory was not read
			names := map[string]bool{}
			for _, key := range []string{"rss_parts", "cpu_parts", "gpu_parts", "gpu_mb_parts"} {
				parts, _ := r.Detail[key].(map[string]any)
				for name := range parts {
					names[name] = true
				}
				if len(names) > 0 {
					break
				}
			}
			if len(names) == 0 || single {
				_, mem := num(r.Detail["rss_mb"])
				_, cpu := num(r.Detail["cpu_pct"])
				idle, _ := r.Detail["idle"].(bool)
				up := single && !idle && (r.Phase == components.PhaseRunning || r.Phase == components.PhaseDegraded)
				if !mem && !cpu && !up {
					continue // nothing of it runs here (one that runs unmeasured is listed)
				}
				scope := "component"
				if single {
					scope = "process"
				}
				u := line(strings.TrimSuffix(c.Processes[0], "*"), scope)
				u.RSSMB, u.CPUPct = whole(r.Detail, "rss_mb"), whole(r.Detail, "cpu_pct")
				u.GPUPct, u.GPUMB = whole(r.Detail, "gpu_pct"), whole(r.Detail, "gpu_mb")
				u.Models = modelsIn(r.Detail, u.Process)
				u.Core = ownWork(u.Process)
				continue
			}
			sorted := slices.Sorted(maps.Keys(names))
			for _, name := range sorted {
				u := line(name, "process")
				part := func(key string) *int64 {
					parts, _ := r.Detail[key].(map[string]any)
					return whole(parts, name)
				}
				u.RSSMB, u.CPUPct, u.GPUPct, u.GPUMB = part("rss_parts"), part("cpu_parts"), part("gpu_parts"), part("gpu_mb_parts")
				if ms, ok := r.Detail["models"].(map[string]any); ok && ms[name] != nil {
					u.Models = modelsIn(map[string]any{"models": map[string]any{name: ms[name]}}, name)
				}
				u.Core = ownWork(u.Process)
			}
		}
	}
	return out
}

// ownWork: Maktaba itself runs in the process, whatever plugins do: all but the runners and
// the plugin host.
func ownWork(process string) bool {
	return !strings.HasPrefix(process, "plugin-runner/") && process != "plugins/"
}

// whole is a number of detail, nil when it has none.
func whole(detail map[string]any, key string) *int64 {
	if n, ok := num(detail[key]); ok {
		return &n
	}
	return nil
}
