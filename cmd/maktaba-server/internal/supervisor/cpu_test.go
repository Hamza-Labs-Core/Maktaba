package supervisor

import (
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// Story 54.52: a process component's row carries its processor use (cpu_pct, the share of
// one core since the last sample, read with its memory every 5 min) and each process's
// (cpu_parts); a point or two either way rewrites nothing, so an idle machine writes no row.
func TestReconcileRowsCarryProcessorUse(t *testing.T) {
	cat := testCatalog(t, procComp("a", "fake/a*", "", ""))
	tab := &fakeTable{}
	tab.add("a", "a1", false)
	tab.add("a", "a2", false)
	tab.procs[0].PID, tab.procs[1].PID = 101, 102
	st := &fakeStore{}
	r, _ := newTestReconciler(cat, tab, st)
	now := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	r.Now = func() time.Time { return now }
	used := map[int]time.Duration{101: time.Minute, 102: 10 * time.Second}
	reads := 0
	r.CPU = func(pids []int) map[int]time.Duration {
		reads++
		out := map[int]time.Duration{}
		for _, p := range pids {
			if d, ok := used[p]; ok {
				out[p] = d
			}
		}
		return out
	}
	d := map[string]store.Desired{"a": want("a", "enabled", 1)}
	passWith(r, d)
	// one sample: no share yet
	if row, _ := st.row("a"); row.Detail["cpu_pct"] != nil {
		t.Fatalf("a share from one sample: %v", row.Detail)
	}
	// five minutes: a1 used 150 s (half a core), a2 30 s (a tenth)
	used[101] += 150 * time.Second
	used[102] += 30 * time.Second
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	row, _ := st.row("a")
	if row.Detail["cpu_pct"] != int64(60) {
		t.Fatalf("cpu_pct %v, want 60: %v", row.Detail["cpu_pct"], row.Detail)
	}
	parts, _ := row.Detail["cpu_parts"].(map[string]any)
	role := string(tab.procs[0].Role)
	if len(parts) != 2 || parts[role+"/a1"] != int64(50) || parts[role+"/a2"] != int64(10) {
		t.Fatalf("cpu_parts %v", row.Detail["cpu_parts"])
	}
	// a minute later: not read; five minutes later about the same use: no new write
	reports := st.reports
	now = now.Add(time.Minute)
	passWith(r, d)
	used[101] += 156 * time.Second // 52%
	used[102] += 30 * time.Second
	now = now.Add(4 * time.Minute)
	passWith(r, d)
	if reads != 3 || st.reports != reports {
		t.Fatalf("%d reads, %d writes after the same use, want 3 reads and none", reads, st.reports-reports)
	}
	// idle: both drop to nothing, which is written once, then never again
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if row, _ := st.row("a"); row.Detail["cpu_pct"] != int64(0) {
		t.Fatalf("idle cpu_pct %v", row.Detail["cpu_pct"])
	}
	reports = st.reports
	for range 3 {
		now = now.Add(5 * time.Minute)
		passWith(r, d)
	}
	if st.reports != reports {
		t.Fatalf("an idle machine rewrote its row %d times", st.reports-reports)
	}
	// a pid used again by a new process (its time went back): no share for it this sample,
	// so the component keeps the numbers it last had rather than a sum of the other one
	used[101] = time.Second
	used[102] += 3 * time.Minute // 60% of a core, which alone would be written
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if row := mustRow(t, st, "a"); row.Detail["cpu_pct"] != int64(0) {
		t.Fatalf("a partial sample was written as the component's: %v", row.Detail)
	}
	// the next sample is whole again
	used[101] += 30 * time.Second
	used[102] += 30 * time.Second
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if row := mustRow(t, st, "a"); row.Detail["cpu_pct"] != int64(20) {
		t.Fatalf("the next whole sample: %v", row.Detail)
	}
}

// Review of #1443: a restart that got its pid back, or another process on the same pid, is a
// new baseline even when its time is above the old one's; meanwhile the component keeps the
// numbers it last had (a peer's share alone is not the component's).
func TestProcessorUseAfterARestart(t *testing.T) {
	cat := testCatalog(t, procComp("a", "fake/a*", "", ""))
	tab := &fakeTable{}
	tab.add("a", "a1", false)
	tab.add("a", "a2", false)
	tab.procs[0].PID, tab.procs[1].PID = 101, 102
	st := &fakeStore{}
	r, _ := newTestReconciler(cat, tab, st)
	now := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	r.Now = func() time.Time { return now }
	used := map[int]time.Duration{101: 10 * time.Second, 102: 0}
	r.CPU = func([]int) map[int]time.Duration {
		out := map[int]time.Duration{}
		for k, v := range used {
			out[k] = v
		}
		return out
	}
	d := map[string]store.Desired{"a": want("a", "enabled", 1)}
	passWith(r, d)
	used[101] += 150 * time.Second // 50%
	used[102] += 30 * time.Second  // 10%
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if v := mustRow(t, st, "a").Detail["cpu_pct"]; v != int64(60) {
		t.Fatalf("before the restart: %v", v)
	}
	// a1 restarts and gets pid 101 back; the new process has more time than the old had
	tab.procs[0].Restarts++
	used[101] = 20 * time.Minute
	used[102] += 30 * time.Second
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	row := mustRow(t, st, "a")
	parts, _ := row.Detail["cpu_parts"].(map[string]any)
	role := string(tab.procs[0].Role)
	if row.Detail["cpu_pct"] != int64(60) || parts[role+"/a1"] != int64(50) || parts[role+"/a2"] != int64(10) {
		t.Fatalf("the restart's sample mixed two processes or wrote a partial sum: %v", row.Detail)
	}
	// the sample after: the new process's own share
	used[101] += 3 * time.Minute // 60%
	used[102] += 30 * time.Second
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if v := mustRow(t, st, "a").Detail["cpu_pct"]; v != int64(70) {
		t.Fatalf("after the restart: %v", v)
	}
	// another supervised process now holds pid 102 (a2 gone, a3 started on it)
	tab.procs[1].Instance = "a3"
	used[102] += time.Hour
	used[101] += 3 * time.Minute
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if v := mustRow(t, st, "a").Detail["cpu_pct"]; v != int64(70) {
		t.Fatalf("a pid another process took: %v", v)
	}
}

func mustRow(t *testing.T, st *fakeStore, id string) store.Status {
	t.Helper()
	row, ok := st.row(id)
	if !ok {
		t.Fatalf("no row %s", id)
	}
	return row
}

// A process gone stops its component's number; a component not running has none.
func TestProcessorUseOnlyWhileRunning(t *testing.T) {
	cat := testCatalog(t, procComp("a", "fake/a*", "", ""))
	tab := &fakeTable{}
	tab.add("a", "a1", false)
	tab.procs[0].PID = 101
	st := &fakeStore{}
	r, _ := newTestReconciler(cat, tab, st)
	now := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	r.Now = func() time.Time { return now }
	used := time.Minute
	r.CPU = func([]int) map[int]time.Duration { return map[int]time.Duration{101: used} }
	d := map[string]store.Desired{"a": want("a", "enabled", 1)}
	passWith(r, d)
	used += 3 * time.Minute
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	row := mustRow(t, st, "a")
	if row.Detail["cpu_pct"] != int64(60) || len(row.Detail["cpu_parts"].(map[string]any)) != 1 {
		t.Fatalf("one process of a component that can have several is named: %v", row.Detail)
	}
	tab.procs[0].Running = false
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if v := mustRow(t, st, "a").Detail["cpu_pct"]; v != nil {
		t.Fatalf("a stopped component's cpu_pct %v", v)
	}
}

func TestCPUMoved(t *testing.T) {
	for _, c := range []struct {
		prev, now int64
		moved     bool
	}{{0, 4, false}, {0, 5, true}, {3, 0, true}, {0, 0, false}, {10, 0, true}, {100, 108, false}, {100, 110, true}, {400, 430, false}} {
		if got := cpuMoved(c.prev, c.now); got != c.moved {
			t.Errorf("%d -> %d: %v", c.prev, c.now, got)
		}
	}
}

// Second review of #1443: a restart asked for (Supervisor.Restart) counts no crash, so
// Restarts stays; its new start time still starts a new baseline, even with more time.
func TestProcessorUseAfterARequestedRestart(t *testing.T) {
	cat := testCatalog(t, procComp("a", "fake/a*", "", ""))
	tab := &fakeTable{}
	tab.add("a", "a1", false)
	tab.procs[0].PID = 101
	now := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	tab.procs[0].StartedAt = now.Add(-time.Hour)
	st := &fakeStore{}
	r, _ := newTestReconciler(cat, tab, st)
	r.Now = func() time.Time { return now }
	used := 100 * time.Second
	r.CPU = func([]int) map[int]time.Duration { return map[int]time.Duration{101: used} }
	d := map[string]store.Desired{"a": want("a", "enabled", 1)}
	passWith(r, d)
	used += 150 * time.Second // 50%
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if v := mustRow(t, st, "a").Detail["cpu_pct"]; v != int64(50) {
		t.Fatalf("before: %v", v)
	}
	// restarted on request, the same pid, Restarts unchanged; the new process used 300 s
	tab.procs[0].StartedAt = now.Add(time.Minute)
	used = 300 * time.Second
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if v := mustRow(t, st, "a").Detail["cpu_pct"]; v != int64(50) {
		t.Fatalf("a requested restart's sample mixed two processes: %v, want the last 50", v)
	}
	used += 300 * time.Second // a whole core
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if v := mustRow(t, st, "a").Detail["cpu_pct"]; v != int64(100) {
		t.Fatalf("after: %v", v)
	}
}

// Third review of #1443: a low reading goes back to 0 when the process goes idle, once, and
// the component's cpu_pct is always the sum of its written cpu_parts.
func TestProcessorUseGoesIdleAndAddsUp(t *testing.T) {
	cat := testCatalog(t, procComp("a", "fake/a*", "", ""))
	tab := &fakeTable{}
	tab.add("a", "a1", false)
	tab.add("a", "a2", false)
	tab.procs[0].PID, tab.procs[1].PID = 101, 102
	st := &fakeStore{}
	r, _ := newTestReconciler(cat, tab, st)
	now := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	r.Now = func() time.Time { return now }
	used := map[int]time.Duration{101: 0, 102: 0}
	r.CPU = func([]int) map[int]time.Duration {
		out := map[int]time.Duration{}
		for k, v := range used {
			out[k] = v
		}
		return out
	}
	d := map[string]store.Desired{"a": want("a", "enabled", 1)}
	step := func(a, b time.Duration) map[string]any {
		used[101] += a
		used[102] += b
		now = now.Add(5 * time.Minute)
		passWith(r, d)
		row := mustRow(t, st, "a")
		parts, _ := row.Detail["cpu_parts"].(map[string]any)
		var sum int64
		for _, v := range parts {
			sum += v.(int64)
		}
		if parts != nil && row.Detail["cpu_pct"] != sum {
			t.Fatalf("cpu_pct %v, its parts %v", row.Detail["cpu_pct"], parts)
		}
		return row.Detail
	}
	passWith(r, d)
	// 100% and 10%, then 110% and 10%: the first part moves, the total follows it
	step(300*time.Second, 30*time.Second)
	if got := step(330*time.Second, 30*time.Second); got["cpu_pct"] != int64(120) {
		t.Fatalf("after 110+10: %v", got)
	}
	// 4% each, then idle: back to 0 once, then nothing rewritten
	step(12*time.Second, 12*time.Second)
	if got := step(0, 0); got["cpu_pct"] != int64(0) {
		t.Fatalf("idle after a low reading: %v", got)
	}
	writes := st.reports
	for range 3 {
		step(0, 0)
	}
	if st.reports != writes {
		t.Fatalf("an idle machine rewrote its row %d times", st.reports-writes)
	}
}
