//go:build linux

package hostinfo

import (
	"os"
	"strconv"
	"strings"
)

// ProcessParents is every running process's parent, by pid (story 54.53).
func ProcessParents() map[int]int {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	out := map[int]int{}
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(b)
		// after the command name's last ')': state, then the parent
		if f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:]); len(f) > 1 {
			if pp, err := strconv.Atoi(f[1]); err == nil {
				out[pid] = pp
			}
		}
	}
	return out
}

// ProcessMemory is the memory each running pid holds, in bytes.
func ProcessMemory(pids []int) map[int]uint64 { return ProcessRSS(pids) }

// GroupMemory is the memory processes that share most of theirs (Postgres's) hold together,
// in bytes: their proportional sizes (smaps_rollup's Pss), which count a shared page once.
// 0 when none can be read.
func GroupMemory(pids []int) uint64 {
	var sum uint64
	for _, p := range pids {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(p) + "/smaps_rollup")
		if err != nil {
			continue
		}
		sum += parsePss(string(b))
	}
	return sum
}

// ProcessGPU is what each pid uses of the NVIDIA cards.
func ProcessGPU(pids []int) GPUUse { return nvidiaUse(pids) }
