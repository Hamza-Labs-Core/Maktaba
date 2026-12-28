package supervisor

import (
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/hostinfo"
)

// Story 54.53: a process's use counts the processes it started. The language model server
// keeps its model in a child, the runners and the worker start ffmpeg, and Postgres starts one
// process a connection: their own numbers alone leave out nearly all of it.

// trees is which supervised process each running pid belongs to: itself, or the nearest
// one above it.
type trees struct {
	pids  []int
	owner map[int]int
}

// treesOf finds every running supervised process's descendants (only themselves when the
// machine's processes cannot be listed).
func (r *Reconciler) treesOf(views []procView) trees {
	t := trees{owner: map[int]int{}}
	for _, p := range views {
		if p.Running && p.PID > 0 {
			t.owner[p.PID] = p.PID
			t.pids = append(t.pids, p.PID)
		}
	}
	if r.Parents == nil || len(t.pids) == 0 {
		return t
	}
	parents := r.Parents()
	for pid := range parents {
		if _, ok := t.owner[pid]; ok {
			continue
		}
		// a pid can be its own ancestor's number again on Windows: the walk is bounded
		for up, n := parents[pid], 0; up > 0 && n < 32; up, n = parents[up], n+1 {
			if root, ok := t.owner[up]; ok && root == up {
				t.owner[pid] = root
				t.pids = append(t.pids, pid)
				break
			}
		}
	}
	return t
}

// memory sums got by supervised process; one whose own memory could not be read has none.
func (t trees) memory(got map[int]uint64) map[int]uint64 {
	out := map[int]uint64{}
	for pid, b := range got {
		root := t.owner[pid]
		if _, ok := got[root]; ok {
			out[root] += b
		}
	}
	return out
}

// treeTime adds up the time a process and those it started have used, as one number that
// only grows while the process lives: a child that ended keeps what was counted of it.
type treeTime struct {
	last map[int]time.Duration // each pid's time at the last sample
	of   map[int]int           // whose it was
	sums map[int]time.Duration // by supervised pid
}

// sum answers each supervised pid's time so far. used is each pid's own; without one a pid
// has no answer, or used nothing with missingIsZero (the graphics driver lists only the
// processes that used it). A child first seen after its parent counts whole: it started
// since the last sample.
func (c *treeTime) sum(t trees, used map[int]time.Duration, missingIsZero bool) map[int]time.Duration {
	last, of, sums := map[int]time.Duration{}, map[int]int{}, map[int]time.Duration{}
	for _, root := range t.pids {
		if t.owner[root] != root {
			continue
		}
		u, ok := used[root]
		if !ok && !missingIsZero {
			continue
		}
		was, seen := c.last[root]
		if !seen || (u < was && !missingIsZero) {
			sums[root] = u // first seen, or another process on its pid: a new count
		} else {
			sums[root] = c.sums[root] + max(0, u-was)
		}
		last[root], of[root] = u, root
	}
	for _, pid := range t.pids {
		root := t.owner[pid]
		if _, ok := sums[root]; !ok || pid == root {
			continue
		}
		u, ok := used[pid]
		was, seenBefore := c.last[pid]
		if c.of[pid] != root {
			was, seenBefore = 0, false
		}
		if !ok && !missingIsZero {
			// not read this time: what it had stands, so that it is not counted again
			if seenBefore {
				last[pid], of[pid] = was, root
			}
			continue
		}
		if u < was {
			was = 0
		}
		if _, seen := c.last[root]; seen {
			sums[root] += u - was
		}
		last[pid], of[pid] = u, root
	}
	c.last, c.of, c.sums = last, of, sums
	return sums
}

// readGPU asks the graphics driver beside the reconciler, which a stalled one must not hold
// up (it may take its whole timeout); the next pass writes the answer. One read at a time.
func (r *Reconciler) readGPU(views []procView, t trees, now time.Time) {
	r.mu.Lock()
	busy := r.gpuReading
	r.gpuReading = true
	r.mu.Unlock()
	if busy {
		return
	}
	read := func() {
		r.sampleGPU(views, t, r.GPU(t.pids), now)
		r.mu.Lock()
		r.gpuReading = false
		r.mu.Unlock()
	}
	if r.inline {
		read()
		return
	}
	go read()
}

// sampleGPU writes each process's share of the graphics processor (gpu_pct, 100 is all of
// one) and the card's memory it holds.
func (r *Reconciler) sampleGPU(views []procView, t trees, u hostinfo.GPUUse, now time.Time) {
	var times map[int]time.Duration
	if u.OK && u.Time != nil {
		times = r.gpuTree.sum(t, u.Time, true)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gpuOK = u.OK
	switch {
	case !u.OK:
		r.gpu, r.gpuMem = useShares{}, nil
		return
	case times != nil:
		r.gpu.sample(views, times, now)
	case u.Pct != nil:
		parts := map[string]map[string]int64{}
		each(views, t, u.Pct, parts)
		r.gpu.keep(views, parts, nil)
	default: // the driver gives no shares: no number, never a 0
		r.gpu = useShares{}
	}
	if u.Memory == nil {
		r.gpuMem = nil
	} else {
		mb := map[int]int64{}
		for pid, b := range u.Memory {
			mb[pid] = int64(b >> 20)
		}
		parts := map[string]map[string]int64{}
		each(views, t, mb, parts)
		r.gpuMem = moveParts(r.gpuMem, parts)
	}
}

// each sums per-pid numbers into parts, by component and process; a running process with
// none has 0.
func each(views []procView, t trees, by map[int]int64, parts map[string]map[string]int64) {
	sums := map[int]int64{}
	for pid, n := range by {
		sums[t.owner[pid]] += n
	}
	for _, p := range views {
		if !p.Running || p.PID <= 0 {
			continue
		}
		if parts[p.Component] == nil {
			parts[p.Component] = map[string]int64{}
		}
		parts[p.Component][string(p.Role)+"/"+p.Instance] += sums[p.PID]
	}
}

// gpuDetail is component id's graphics use for its row: gpu_pct and gpu_mb, and each
// process's when more than one runs. Nothing when the driver does not answer.
func (r *Reconciler) gpuDetail(id string, own []procView, detail map[string]any) {
	running := false
	for _, p := range own {
		running = running || p.Running
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !running || !r.gpuOK {
		return
	}
	if pct, parts, ok := r.gpu.of(id, r.several(id)); ok {
		detail["gpu_pct"] = pct
		if parts != nil {
			detail["gpu_parts"] = parts
		}
	}
	mem, ok := r.gpuMem[id]
	if !ok {
		return
	}
	var total int64
	parts := make(map[string]any, len(mem))
	for name, mb := range mem {
		total += mb
		parts[name] = mb
	}
	detail["gpu_mb"] = total
	if len(parts) > 1 || r.several(id) {
		detail["gpu_mb_parts"] = parts
	}
}

// sharedEvery is how often Postgres's memory is read whole: its processes share most of
// theirs, and counting a shared page once walks every page (about 14 s of processor time for
// a 20 GB cache on macOS).
const sharedEvery = 30 * time.Minute

type sharedRead struct {
	at      time.Time
	pid     int
	bytes   uint64
	reading bool
}

// sharedMemory replaces the bundled Postgres's sum in got, which counts its shared memory
// once for each of its processes, with what they hold together. Until it is read, or when it
// cannot be, Postgres has no number rather than a wrong one. The read takes seconds, so it
// runs beside the reconciler, and the next sample writes it.
func (r *Reconciler) sharedMemory(views []procView, t trees, got map[int]uint64, now time.Time) {
	for _, p := range views {
		if p.Role != RolePostgres || !p.Running || p.PID <= 0 {
			continue
		}
		var pids []int
		for _, pid := range t.pids {
			if t.owner[pid] == p.PID {
				pids = append(pids, pid)
			}
		}
		if len(pids) < 2 {
			continue // only the postmaster is seen: its own number stands
		}
		r.mu.Lock()
		if r.shared.pid != p.PID {
			r.shared = sharedRead{pid: p.PID, reading: r.shared.reading}
		}
		if r.GroupRSS != nil && !r.shared.reading && (r.shared.at.IsZero() || now.Sub(r.shared.at) >= sharedEvery) {
			r.shared.reading, r.shared.at = true, now
			go func(pid int) {
				n := r.GroupRSS(pids)
				r.mu.Lock()
				defer r.mu.Unlock()
				r.shared.reading = false
				if r.shared.pid == pid {
					r.shared.bytes = n
				}
			}(p.PID)
		}
		held := r.shared.bytes
		r.mu.Unlock()
		if held > 0 {
			got[p.PID] = held
		} else {
			delete(got, p.PID)
		}
	}
}
