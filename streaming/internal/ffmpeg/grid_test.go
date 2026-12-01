package ffmpeg

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// The grid lists a segment per 6 s and the remainder, a remainder under a
// second going into the segment before it; no length, no grid.
func TestGridSegments(t *testing.T) {
	for _, c := range []struct {
		dur  float64
		want int
	}{
		{0, 0}, {-3, 0}, {math.NaN(), 0}, {math.Inf(1), 0},
		{0.4, 1}, {6, 1}, {6.5, 1}, {7, 2}, {12, 2}, {40, 7}, {3600.5, 600}, {3601.2, 601},
	} {
		if got := GridSegments(c.dur); got != c.want {
			t.Errorf("GridSegments(%v) = %d, want %d", c.dur, got, c.want)
		}
	}
}

// A boundary is the first frame at or after each multiple of 6 s: ffmpeg's
// forced key frame, so a segment of a 23.976 fps video holds 6.006 s.
func TestGridBoundaryAndDurations(t *testing.T) {
	ntsc := 24000.0 / 1001
	for _, c := range []struct {
		i    int
		fps  float64
		want float64
	}{
		{0, ntsc, 0}, {1, ntsc, 6.006}, {3, ntsc, 18.018}, {1, 25, 6}, {2, 30000.0 / 1001, 12.012}, {4, 0, 24},
	} {
		if got := GridBoundary(c.i, c.fps); math.Abs(got-c.want) > 1e-6 {
			t.Errorf("GridBoundary(%d, %.3f) = %.6f, want %.6f", c.i, c.fps, got, c.want)
		}
	}
	// ffmpeg's own playlist of a 960-frame 23.976 fps clip (40.04 s): 6 × 6.006, 4.004
	d := GridDurations(40.04, ntsc)
	if len(d) != 7 || math.Abs(d[0]-6.006) > 1e-6 || math.Abs(d[5]-6.006) > 1e-6 || math.Abs(d[6]-4.004) > 1e-6 {
		t.Fatalf("GridDurations(40.04, 23.976) = %v", d)
	}
	total := 0.0
	for _, x := range GridDurations(1234.5, 25) {
		total += x
	}
	if math.Abs(total-1234.5) > 1e-6 {
		t.Fatalf("the durations add up to %.6f, want the video's 1234.5", total)
	}
	// a remainder under a second is the last segment's
	if d := GridDurations(12.4, 25); len(d) != 2 || math.Abs(d[1]-6.4) > 1e-9 {
		t.Fatalf("GridDurations(12.4) = %v", d)
	}
}

// A run from a later segment seeks to its multiple, keeps the video's times
// (its first frame's, shifted), numbers its segments from its own, places its
// key frames on the video's boundaries, stops before the next segment written,
// and writes each segment whole (temp_file).
func TestHLSArgs_GridRun(t *testing.T) {
	ntsc := 24000.0 / 1001
	p := SoftwarePlan(1, true)
	run := GridRun{From: 3, To: 5, Segments: 7, FPS: ntsc}
	p.Start, p.Grid = 18, &run
	args := HLSArgs("/m/in.mkv", "/out", "master.m3u8", DefaultLadder(0)[:1], p)
	got := strings.Join(args, " ")
	for _, want := range []string{
		"-ss 18 -i /m/in.mkv",
		"-force_key_frames:v:0 expr:gte(t,n_forced*6-0.018000)",
		"-output_ts_offset 19.018000",
		"-t 11.991146", // 18.018 to 30.030, less half a frame
		"-start_number 3",
		"-hls_flags independent_segments+temp_file",
		"-hls_segment_filename /out/v%v/seg-%d.ts",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("args lack %q:\n%s", want, got)
		}
	}
	// to the end: no -t; from the start: the video's own clock, shifted
	p.Start, p.Grid = 0, &GridRun{From: 0, To: 7, Segments: 7, FPS: ntsc}
	args = HLSArgs("/m/in.mkv", "/out", "master.m3u8", DefaultLadder(0)[:1], p)
	if slices.Contains(args, "-t") || slices.Contains(args, "-ss") {
		t.Errorf("a run from the start to the end has -t or -ss: %v", args)
	}
	got = strings.Join(args, " ")
	if !strings.Contains(got, "-output_ts_offset 1.000000") || !strings.Contains(got, "expr:gte(t,n_forced*6) ") ||
		!strings.Contains(got, "-start_number 0") {
		t.Errorf("a run from the start: %s", got)
	}
	// without a grid, nothing changes
	args = HLSArgs("/m/in.mkv", "/out", "master.m3u8", DefaultLadder(0)[:1], SoftwarePlan(1, true))
	got = strings.Join(args, " ")
	if strings.Contains(got, "temp_file") || strings.Contains(got, "-start_number") || strings.Contains(got, "-output_ts_offset") {
		t.Errorf("no grid, yet: %s", got)
	}
}
