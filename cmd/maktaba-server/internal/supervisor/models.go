package supervisor

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Story 54.53: what each Python process keeps loaded. The worker and the plugin runners write
// models-<pid>.json in the runners' folder when it changes (maktaba_pipeline/idle.py); the
// rows carry it beside the process's memory.

// The bounds of a report: a sandboxed runner wrote it, so nothing in it is trusted, and a
// component's row holds only so much (store.MaxDetailBytes, 4 KB, for all its numbers).
const (
	maxModelsFile = 64 << 10
	maxModels     = 8  // a process
	maxRowModels  = 16 // a component
	maxModelName  = 80
	maxRowBytes   = 1400 // a component, as JSON (a name may escape to six times its length)
)

// LoadedModel is one model a process may hold, and whether it holds it now.
type LoadedModel struct {
	Name     string `json:"name"`
	Response string `json:"response"`
	Loaded   bool   `json:"loaded"`
}

// heldModels is what the process pid had loaded.
type heldModels struct {
	pid    int
	models []LoadedModel
}

// ReadModels is the models each process reported in dir, by pid. A report whose process is
// gone is removed, and so is one written before its process started: another process's, on the
// same pid. (A process whose report is missing writes it again.)
func ReadModels(dir string, since func(pid int) (time.Time, bool)) map[int][]LoadedModel {
	out := map[int][]LoadedModel{}
	files, _ := filepath.Glob(filepath.Join(dir, "models-*.json"))
	for _, f := range files {
		pid, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "models-"), ".json"))
		if err != nil || pid <= 0 {
			continue
		}
		started, running := since(pid)
		if st, err := os.Lstat(f); !running || err != nil || st.ModTime().Before(started.Truncate(time.Second)) {
			_ = os.Remove(f)
			continue
		}
		if ms := readModels(f); len(ms) > 0 {
			out[pid] = ms
		}
	}
	return out
}

func readModels(path string) []LoadedModel {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || st.Size() > maxModelsFile {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxModelsFile))
	if err != nil {
		return nil
	}
	var doc struct {
		Models []LoadedModel `json:"models"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return nil
	}
	out := make([]LoadedModel, 0, len(doc.Models))
	for _, m := range doc.Models {
		if m.Name == "" || len(m.Name) > maxModelName || len(out) == maxModels ||
			(m.Response != "interactive" && m.Response != "background") {
			continue
		}
		out = append(out, m)
	}
	return out
}

// sampleModels keeps what each component's processes hold ("<role>/<instance>"), for its row.
func (r *Reconciler) sampleModels(views []procView, t trees) {
	started := map[int]time.Time{}
	for _, p := range views {
		started[p.PID] = p.StartedAt
	}
	got := r.Models(func(pid int) (time.Time, bool) {
		root, ok := t.owner[pid]
		return started[root], ok
	})
	byRoot := map[int][]LoadedModel{}
	for pid, ms := range got {
		if root, ok := t.owner[pid]; ok {
			byRoot[root] = append(byRoot[root], ms...)
		}
	}
	models := map[string]map[string]heldModels{}
	left, room := map[string]int{}, map[string]int{}
	for _, p := range views {
		ms := byRoot[p.PID]
		if !p.Running || p.PID <= 0 || len(ms) == 0 {
			continue
		}
		sort.Slice(ms, func(i, j int) bool { return ms[i].Name < ms[j].Name })
		if models[p.Component] == nil {
			models[p.Component], left[p.Component], room[p.Component] = map[string]heldModels{}, maxRowModels, maxRowBytes
		}
		var fit []LoadedModel
		for _, m := range ms {
			b, _ := json.Marshal(m)
			if left[p.Component] == 0 || len(b) > room[p.Component] {
				break
			}
			left[p.Component]--
			room[p.Component] -= len(b) + 1
			fit = append(fit, m)
		}
		if len(fit) > 0 {
			models[p.Component][string(p.Role)+"/"+p.Instance] = heldModels{pid: p.PID, models: fit}
		}
	}
	r.mu.Lock()
	r.models = models
	r.mu.Unlock()
}

// modelsOf is component id's loaded models by process as last read, while one of them runs.
func (r *Reconciler) modelsOf(id string, own []procView) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]any{}
	for _, p := range own {
		name := string(p.Role) + "/" + p.Instance
		// another process under the same name since (a restart) has reported nothing yet
		if h, ok := r.models[id][name]; ok && p.Running && h.pid == p.PID {
			out[name] = h.models
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
