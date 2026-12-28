package hostinfo

import (
	"os"
	"testing"
	"time"
)

func TestParseIORegGPU(t *testing.T) {
	// a client's two properties come in either order; a process can have several clients
	const s = `+-o AGXDeviceUserClient  <class AGXDeviceUserClient, id 0x1>
    {
      "AppUsage" = ({"API"="Metal","lastSubmittedTime"=9,"accumulatedGPUTime"=3000000000},{"API"="Metal","accumulatedGPUTime"=500000000})
      "IOUserClientCreator" = "pid 36383, llama-server"
    }

+-o AGXDeviceUserClient  <class AGXDeviceUserClient, id 0x2>
    {
      "IOUserClientCreator" = "pid 36383, llama-server"
      "AppUsage" = ({"API"="Metal","accumulatedGPUTime"=1000000000})
    }

+-o AGXDeviceUserClient  <class AGXDeviceUserClient, id 0x3>
    {
      "AppUsage" = ()
      "IOUserClientCreator" = "pid 36294, python3"
    }

+-o AGXDeviceUserClient  <class AGXDeviceUserClient, id 0x4>
    {
      "AppUsage" = ({"API"="Metal","accumulatedGPUTime"=7})
      "IOUserClientCreator" = "pid 5, another"
    }
`
	u := parseIORegGPU(s, []int{36383, 36294, 77})
	if !u.OK || u.Time[36383] != 4500*time.Millisecond || u.Time[36294] != 0 || len(u.Time) != 1 {
		t.Fatalf("%+v", u)
	}
	if u := parseIORegGPU("", []int{1}); u.OK {
		t.Fatal("a driver that lists no client is not read")
	}
}

func TestParseNVIDIAUse(t *testing.T) {
	u := GPUUse{Pct: map[int]int64{}, Memory: map[int]uint64{}}
	none := GPUUse{Pct: map[int]int64{}, Memory: map[int]uint64{}}
	parsePmon("# gpu         pid   type     sm    mem    enc    dec    command\n# Idx           #    C/G      %      %      %      %    name\n"+
		"    0       1234     C     71     20      -      -    python3\n    1       1234     C      9      1      -      -    python3\n"+
		"    0       9999     G      5      1      -      -    Xorg\n    0          -     -      -      -      -      -    -\n",
		[]int{1234, 1300}, &u)
	if u.Pct[1234] != 80 || len(u.Pct) != 1 {
		t.Fatalf("shares %v", u.Pct)
	}
	parsePmon("    0       1234     C     71     20      -      -    python3\n    0       1300     C      -      -      -      -    python3\n", []int{1234, 1300}, &none)
	if none.Pct != nil {
		t.Fatalf("a share the driver does not give is not 0: %v", none.Pct)
	}
	parseComputeApps("1234, 3120\n1300, [N/A]\n", []int{1234, 1300}, &none)
	if none.Memory != nil {
		t.Fatalf("memory the driver does not give is not 0: %v", none.Memory)
	}
	parseComputeApps("1234, 3120\n1234, 100\n9999, 50\n", []int{1234, 1300}, &u)
	if u.Memory[1234] != 3220<<20 || len(u.Memory) != 1 {
		t.Fatalf("memory %v", u.Memory)
	}
}

func TestParsePss(t *testing.T) {
	if n := parsePss("55d0-7ffc ---p 0 00:00 0 [rollup]\nRss:  9000 kB\nPss:  1234 kB\nPss_Dirty: 7 kB\n"); n != 1234<<10 {
		t.Fatal(n)
	}
}

// The real readers on this OS: this process has a parent and holds memory.
func TestTheRealTreeAndMemory(t *testing.T) {
	me := os.Getpid()
	if pp := ProcessParents()[me]; pp != os.Getppid() {
		t.Fatalf("parent %d, want %d", pp, os.Getppid())
	}
	if m := ProcessMemory([]int{me})[me]; m < 1<<20 || m > 1<<36 {
		t.Fatalf("memory %d", m)
	}
	if m := GroupMemory([]int{me}); m < 1<<20 || m > 1<<36 {
		t.Fatalf("group memory %d", m)
	}
	ProcessGPU([]int{me}) // answers, or says it cannot
}
