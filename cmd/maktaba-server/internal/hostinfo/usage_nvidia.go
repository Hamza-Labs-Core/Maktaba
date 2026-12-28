//go:build linux || windows

package hostinfo

import (
	"context"
	"os/exec"
	"time"
)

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
