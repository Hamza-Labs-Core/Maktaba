//go:build darwin

package hostinfo

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// ProcessParents is every running process's parent, by pid (story 54.53).
func ProcessParents() map[int]int {
	b, err := exec.Command("/bin/ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		return nil
	}
	return parsePairs(string(b))
}

// proc_info(2)'s call for a process's resource use (proc_pid_rusage), and the flavour that
// has the physical footprint.
const (
	sysProcInfo      = 336
	procInfoPIDUsage = 9
	rusageInfoV2     = 2
)

// rusageInfo is struct rusage_info_v2, in the order of sys/resource.h.
type rusageInfo struct {
	uuid          [16]byte
	userTime      uint64
	systemTime    uint64
	pkgIdleWkups  uint64
	interrupts    uint64
	pageins       uint64
	wiredSize     uint64
	residentSize  uint64
	physFootprint uint64
	_             [10]uint64
}

// ProcessMemory is the memory each running pid costs the machine, in bytes: its physical
// footprint, the number Activity Monitor shows. Unlike the resident size it counts what the
// system compressed and what the process holds for the GPU, and it counts a shared page
// once, for the process that made it. A pid that is gone, or is another user's, falls back
// to its resident size, or has no entry (story 54.53).
func ProcessMemory(pids []int) map[int]uint64 {
	out := map[int]uint64{}
	var rest []int
	for _, p := range pids {
		if p <= 0 || p > pidMax {
			continue
		}
		var u rusageInfo
		_, _, e := syscall.Syscall6(sysProcInfo, procInfoPIDUsage, uintptr(p), rusageInfoV2, 0, //nolint:staticcheck // no cgo here
			uintptr(unsafe.Pointer(&u)), 0)
		if e != 0 || u.physFootprint == 0 {
			rest = append(rest, p)
			continue
		}
		out[p] = u.physFootprint
	}
	for p, b := range ProcessRSS(rest) {
		out[p] = b
	}
	return out
}

// GroupMemory is the memory processes that share most of theirs (Postgres's) cost the
// machine together, in bytes, each shared page counted once (0: not read). It walks every
// page of theirs: seconds of processor time for a large database, so it is read rarely.
func GroupMemory(pids []int) uint64 {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	args := []string{"-f", "bytes"}
	for _, p := range pids {
		if p > 0 && p <= pidMax {
			args = append(args, strconv.Itoa(p))
		}
	}
	if len(args) == 2 {
		return 0
	}
	// it exits non-zero when one of the processes ended meanwhile, and still answers
	b, _ := exec.CommandContext(ctx, "/usr/bin/footprint", args...).Output()
	return parseFootprint(string(b))
}

var (
	footprintSummary = regexp.MustCompile(`(?m)^Summary Footprint: (\d+) B`)
	footprintOne     = regexp.MustCompile(`(?m)^.*\[\d+\]:.*Footprint: (\d+) B`)
)

// parseFootprint reads footprint's total: its summary, or the one process's own line.
func parseFootprint(s string) uint64 {
	m := footprintSummary.FindStringSubmatch(s)
	if m == nil {
		if all := footprintOne.FindAllStringSubmatch(s, 2); len(all) == 1 {
			m = all[0]
		}
	}
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseUint(m[1], 10, 64)
	return n
}

// ProcessGPU reads the graphics processor time each pid has used from the driver's list of
// its clients (what Activity Monitor's GPU history adds up). Memory is the machine's own on
// Apple Silicon, already in ProcessMemory. OK is false on a Mac whose driver lists none.
func ProcessGPU(pids []int) GPUUse {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-r", "-c", "AGXDeviceUserClient", "-w0", "-d1").Output()
	if err != nil {
		return GPUUse{}
	}
	return parseIORegGPU(string(b), pids)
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
