//go:build windows

package hostinfo

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProcessParents is every running process's parent, by pid (story 54.53).
func ProcessParents() map[int]int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	out := map[int]int{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out[int(e.ProcessID)] = int(e.ParentProcessID)
	}
	return out
}

// ProcessMemory is the memory each running pid holds, in bytes.
func ProcessMemory(pids []int) map[int]uint64 { return ProcessRSS(pids) }

// GroupMemory is the memory processes that share most of theirs (Postgres's) hold together,
// in bytes: the largest working set, which has the shared part, and the others' private
// memory. 0 when none can be read.
func GroupMemory(pids []int) uint64 {
	var sum, most, mostPrivate uint64
	for _, p := range pids {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(p))
		if err != nil {
			continue
		}
		c := processMemoryCounters{cb: uint32(unsafe.Sizeof(processMemoryCounters{}))}
		if r, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.cb)); r != 0 {
			sum += uint64(c.pagefileUsage)
			if ws := uint64(c.workingSetSize); ws > most {
				most, mostPrivate = ws, uint64(c.pagefileUsage)
			}
		}
		_ = windows.CloseHandle(h)
	}
	return most + sum - mostPrivate
}

// ProcessGPU is what each pid uses of the NVIDIA cards.
func ProcessGPU(pids []int) GPUUse { return nvidiaUse(pids) }
