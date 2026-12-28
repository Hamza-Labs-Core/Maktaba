package hostinfo

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// GPUUse is what processes use of the machine's graphics processor (story 54.53). The two
// kinds of driver answer differently: Apple's counts each process's time since it started
// (Time), NVIDIA's says its share now (Pct) and the card's memory it holds (Memory, bytes).
type GPUUse struct {
	// OK: this machine's driver answers per process. A process with no entry then uses none.
	OK     bool
	Time   map[int]time.Duration
	Pct    map[int]int64
	Memory map[int]uint64
}

// parsePairs reads lines of two numbers.
func parsePairs(s string) map[int]int {
	out := map[int]int{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		a, err1 := strconv.Atoi(f[0])
		b, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil {
			out[a] = b
		}
	}
	return out
}

func pidSet(pids []int) map[int]bool {
	out := make(map[int]bool, len(pids))
	for _, p := range pids {
		out[p] = true
	}
	return out
}

var (
	ioregCreator = regexp.MustCompile(`"IOUserClientCreator" = "pid (\d+),`)
	ioregTime    = regexp.MustCompile(`"accumulatedGPUTime"=(\d+)`)
)

// parseIORegGPU sums each pid's clients' accumulatedGPUTime (nanoseconds). The two
// properties of a client come in either order, so it is read client by client.
func parseIORegGPU(s string, pids []int) GPUUse {
	clients := strings.Split(s, "+-o ")
	if len(clients) < 2 {
		return GPUUse{}
	}
	want := pidSet(pids)
	u := GPUUse{OK: true, Time: map[int]time.Duration{}}
	for _, c := range clients[1:] {
		m := ioregCreator.FindStringSubmatch(c)
		if m == nil {
			continue
		}
		pid, _ := strconv.Atoi(m[1])
		if !want[pid] {
			continue
		}
		for _, t := range ioregTime.FindAllStringSubmatch(c, -1) {
			if ns, err := strconv.ParseInt(t[1], 10, 64); err == nil {
				u.Time[pid] += time.Duration(ns)
			}
		}
	}
	return u
}

// parsePmon reads `nvidia-smi pmon -c 1 -s u`: gpu, pid, type, sm%, … ("-" for a number the
// driver does not give). A process on two cards has the sum.
func parsePmon(s string, pids []int, u *GPUUse) {
	want := pidSet(pids)
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || strings.HasPrefix(f[0], "#") {
			continue
		}
		pid, err := strconv.Atoi(f[1])
		if err != nil || !want[pid] {
			continue
		}
		if pct, err := strconv.ParseInt(f[3], 10, 64); err == nil {
			u.Pct[pid] += pct
		}
	}
}

// parseComputeApps reads `nvidia-smi --query-compute-apps=pid,used_gpu_memory
// --format=csv,noheader,nounits` (MiB; "[N/A]" on Windows, where the system keeps it).
func parseComputeApps(s string, pids []int, u *GPUUse) {
	want := pidSet(pids)
	for _, line := range strings.Split(s, "\n") {
		a, b, ok := strings.Cut(line, ",")
		if !ok {
			continue
		}
		pid, err1 := strconv.Atoi(strings.TrimSpace(a))
		mb, err2 := strconv.ParseUint(strings.TrimSpace(b), 10, 32)
		if err1 == nil && err2 == nil && want[pid] {
			u.Memory[pid] += mb << 20
		}
	}
}

// nvidiaUse asks nvidia-smi which processes use the cards. OK is false without one.
func nvidiaUse(pids []int) GPUUse {
	bin := smiPath()
	if bin == "" {
		return GPUUse{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ask := func(args ...string) (string, bool) {
		cmd := exec.CommandContext(ctx, bin, args...)
		hideWindow(cmd)
		b, err := cmd.Output()
		return string(b), err == nil
	}
	u := GPUUse{Pct: map[int]int64{}, Memory: map[int]uint64{}}
	if s, ok := ask("pmon", "-c", "1", "-s", "u"); ok {
		u.OK = true
		parsePmon(s, pids, &u)
	}
	if s, ok := ask("--query-compute-apps=pid,used_gpu_memory", "--format=csv,noheader,nounits"); ok {
		u.OK = true
		parseComputeApps(s, pids, &u)
	}
	return u
}

// parsePss is smaps_rollup's Pss line, in bytes.
func parsePss(s string) uint64 {
	for _, line := range strings.Split(s, "\n") {
		if rest, ok := strings.CutPrefix(line, "Pss:"); ok {
			if f := strings.Fields(rest); len(f) > 0 {
				kb, _ := strconv.ParseUint(f[0], 10, 64)
				return kb << 10
			}
		}
	}
	return 0
}
