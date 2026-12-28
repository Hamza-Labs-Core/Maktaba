package supervisor

import (
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/hostinfo"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// Story 54.53: a process's memory, processor and graphics use count the processes it
// started (the model server's model, ffmpeg), and only its own.
func TestAProcessCountsTheOnesItStarted(t *testing.T) {
	cat := testCatalog(t, procComp("a", "fake/a*", "", ""))
	tab := &fakeTable{}
	tab.add("a", "a1", false)
	tab.add("a", "a2", false)
	tab.procs[0].PID, tab.procs[1].PID = 101, 102
	st := &fakeStore{}
	r, _ := newTestReconciler(cat, tab, st)
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	r.Now = func() time.Time { return now }
	// 200 and its child 201 are a1's; 300 is nobody's
	parents := map[int]int{101: 1, 102: 1, 200: 101, 201: 200, 300: 1}
	r.Parents = func() map[int]int { return parents }
	mem := map[int]uint64{101: 50 << 20, 102: 60 << 20, 200: 1000 << 20, 201: 10000 << 20, 300: 7 << 30}
	r.RSS = func(pids []int) map[int]uint64 { return pick(mem, pids) }
	cpu := map[int]time.Duration{101: time.Second, 102: time.Second, 200: time.Hour, 201: time.Minute, 300: time.Hour}
	r.CPU = func(pids []int) map[int]time.Duration { return pick(cpu, pids) }
	gpu := map[int]time.Duration{201: time.Hour, 300: time.Hour}
	r.GPU = func(pids []int) hostinfo.GPUUse { return hostinfo.GPUUse{OK: true, Time: pick(gpu, pids)} }
	d := map[string]store.Desired{"a": want("a", "enabled", 1)}
	passWith(r, d)
	role := string(tab.procs[0].Role)
	row, _ := st.row("a")
	if p, _ := row.Detail["rss_parts"].(map[string]any); p[role+"/a1"] != int64(11050) || p[role+"/a2"] != int64(60) {
		t.Fatalf("rss_parts %v", row.Detail["rss_parts"])
	}
	if row.Detail["gpu_pct"] != nil {
		t.Fatalf("a share from one sample: %v", row.Detail)
	}
	// 300 s later: the model's child used 90 s of the processor and 240 s of the graphics
	// processor; an ffmpeg started since used 60 s and holds on; 200 ended
	now = now.Add(5 * time.Minute)
	cpu[201] += 90 * time.Second
	gpu[201] += 240 * time.Second
	delete(parents, 200)
	delete(cpu, 200)
	delete(mem, 200)
	parents[201], parents[202] = 101, 101
	cpu[202] = 60 * time.Second
	passWith(r, d)
	row, _ = st.row("a")
	if p, _ := row.Detail["cpu_parts"].(map[string]any); p[role+"/a1"] != int64(50) || p[role+"/a2"] != int64(0) {
		t.Fatalf("cpu_parts %v", row.Detail["cpu_parts"])
	}
	if row.Detail["gpu_pct"] != int64(80) {
		t.Fatalf("gpu_pct %v", row.Detail)
	}
	if p, _ := row.Detail["gpu_parts"].(map[string]any); p[role+"/a1"] != int64(80) || p[role+"/a2"] != int64(0) {
		t.Fatalf("gpu_parts %v", row.Detail["gpu_parts"])
	}
	// the model let go: its child ends, and both shares fall to 0 (never below, never lost)
	now = now.Add(5 * time.Minute)
	for _, p := range []int{201, 202} {
		delete(parents, p)
		delete(cpu, p)
		delete(gpu, p)
		delete(mem, p)
	}
	passWith(r, d)
	row, _ = st.row("a")
	if row.Detail["cpu_pct"] != int64(0) || row.Detail["gpu_pct"] != int64(0) || row.Detail["rss_mb"] != int64(110) {
		t.Fatalf("after the children ended: %v", row.Detail)
	}
	// a driver that no longer answers: no number, never a 0 that reads as idle
	r.GPU = func([]int) hostinfo.GPUUse { return hostinfo.GPUUse{} }
	now = now.Add(5 * time.Minute)
	passWith(r, d)
	if row, _ = st.row("a"); row.Detail["gpu_pct"] != nil {
		t.Fatalf("not measured, and says %v", row.Detail["gpu_pct"])
	}
}

// An NVIDIA driver answers a share and the card's memory at once.
func TestTheCardsShareAndMemory(t *testing.T) {
	cat := testCatalog(t, procComp("a", "fake/a*", "", ""))
	tab := &fakeTable{}
	tab.add("a", "a1", false)
	tab.procs[0].PID = 101
	st := &fakeStore{}
	r, _ := newTestReconciler(cat, tab, st)
	r.Parents = func() map[int]int { return map[int]int{101: 1, 200: 101} }
	r.GPU = func([]int) hostinfo.GPUUse {
		return hostinfo.GPUUse{OK: true, Pct: map[int]int64{200: 71}, Memory: map[int]uint64{101: 100 << 20, 200: 3000 << 20}}
	}
	passWith(r, map[string]store.Desired{"a": want("a", "enabled", 1)})
	if row, _ := st.row("a"); row.Detail["gpu_pct"] != int64(71) || row.Detail["gpu_mb"] != int64(3100) {
		t.Fatalf("%v", row.Detail)
	}
}

// Postgres's processes share its cache: their sizes are never added up. Until they are read
// together it has no number.
func TestPostgresMemoryCountsItsCacheOnce(t *testing.T) {
	r := &Reconciler{}
	reads := make(chan int, 4)
	r.GroupRSS = func(pids []int) uint64 { reads <- len(pids); return 11 << 30 }
	views := []procView{{Role: RolePostgres, Running: true, PID: 10, Component: "core.postgres"}}
	tr := trees{pids: []int{10, 11, 12}, owner: map[int]int{10: 10, 11: 10, 12: 10}}
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	got := map[int]uint64{10: 82 << 30}
	r.sharedMemory(views, tr, got, now)
	if _, ok := got[10]; ok {
		t.Fatalf("a sum of shared memory: %v", got)
	}
	if n := <-reads; n != 3 {
		t.Fatalf("read %d processes", n)
	}
	for deadline := time.Now().Add(time.Second); ; time.Sleep(time.Millisecond) {
		got = map[int]uint64{10: 82 << 30}
		r.sharedMemory(views, tr, got, now.Add(5*time.Minute))
		if got[10] == 11<<30 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %v", got)
		}
	}
	if len(reads) != 0 {
		t.Fatal("read again within the half hour")
	}
	r.sharedMemory(views, tr, got, now.Add(sharedEvery))
	<-reads
}

func pick[V any](from map[int]V, pids []int) map[int]V {
	out := map[int]V{}
	for _, p := range pids {
		if v, ok := from[p]; ok {
			out[p] = v
		}
	}
	return out
}

// Story 54.53: a child whose time could not be read once is not counted a second time.
func TestAChildMissedOnceIsNotCountedTwice(t *testing.T) {
	c := &treeTime{}
	tr := trees{pids: []int{1, 2}, owner: map[int]int{1: 1, 2: 1}}
	c.sum(tr, map[int]time.Duration{1: time.Second, 2: time.Hour}, false)
	was := c.sum(tr, map[int]time.Duration{1: time.Second}, false)[1]
	if got := c.sum(tr, map[int]time.Duration{1: time.Second, 2: time.Hour + time.Second}, false)[1]; got != was+time.Second {
		t.Fatalf("%v after %v", got, was)
	}
}
