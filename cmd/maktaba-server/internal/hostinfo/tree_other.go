//go:build !darwin && !linux && !windows

package hostinfo

// ProcessParents reads nothing on this OS.
func ProcessParents() map[int]int { return nil }

// ProcessMemory reads nothing on this OS.
func ProcessMemory([]int) map[int]uint64 { return map[int]uint64{} }

// GroupMemory reads nothing on this OS.
func GroupMemory([]int) uint64 { return 0 }

// ProcessGPU reads nothing on this OS.
func ProcessGPU([]int) GPUUse { return GPUUse{} }
