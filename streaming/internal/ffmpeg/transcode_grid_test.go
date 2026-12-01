package ffmpeg

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/mediatest"
)

// gridScript is a stand-in ffmpeg for grid runs: it logs each run's
// -start_number and -t, writes the segments the run covers (to the grid's end,
// $TOTAL, or as many as its -t holds) into every rung's folder, at most $LIMIT
// of them, then sleeps when $LIMIT stopped it (a run still encoding) or exits.
const gridScript = `#!/bin/sh
start=0; t=""; pat=""
while [ $# -gt 0 ]; do
  case "$1" in
    -start_number) start=$2; shift;;
    -t) t=$2; shift;;
    -hls_segment_filename) pat=$2; shift;;
  esac
  shift
done
echo "$start ${t:-end}" >> "$LOG"
end=$TOTAL
if [ -n "$t" ]; then end=$(awk "BEGIN{print $start + int($t/6 + 0.999)}"); fi
n=0; i=$start
if [ -n "$STREAM_END" ] && [ $end -gt $STREAM_END ]; then end=$STREAM_END; fi
while [ $i -lt $end ]; do
  if [ -n "$LIMIT" ] && [ $n -ge $LIMIT ]; then exec sleep 60; fi
  r=0
  while [ $r -lt $RUNGS ]; do
    f=$(echo "$pat" | sed "s/%v/$r/; s/%d/$i/")
    mkdir -p "$(dirname "$f")"; echo seg > "$f"
    r=$((r+1))
  done
  i=$((i+1)); n=$((n+1))
done
exit 0
`

// gridRunner is an execRunner on gridScript, the grid TOTAL segments long
// (60 s of video at 6 s), each run writing at most limit segments (0: all).
func gridRunner(t *testing.T, total, limit int) (*execRunner, string, func() []string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(script, []byte(gridScript), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "runs.log")
	t.Setenv("LOG", log)
	t.Setenv("TOTAL", strconv.Itoa(total))
	t.Setenv("RUNGS", "2")
	t.Setenv("STREAM_END", "")
	if limit > 0 {
		t.Setenv("LIMIT", strconv.Itoa(limit))
	} else {
		t.Setenv("LIMIT", "")
	}
	runs := func() []string {
		b, _ := os.ReadFile(log)
		return strings.Fields(strings.ReplaceAll(strings.TrimSpace(string(b)), " ", "/"))
	}
	return &execRunner{Bin: Binary{FFmpeg: script}}, filepath.Join(dir, "out"), runs
}

func gridJob(out string, total, start int) Job {
	return Job{SessionID: "s", InputPath: "/m/x.mkv", OutputDir: out, Format: "hls",
		Ladder: DefaultLadder(0)[:2], DurationSec: float64(total * segmentSeconds), StartSec: start}
}

// A transcode opened 30 s into a 60 s video writes from segment 5 to the end,
// then goes on with the segments before it, and is over (finished) only once
// every segment is written.
func TestGridTranscode_FillsEverySegment(t *testing.T) {
	e, out, runs := gridRunner(t, 10, 0)
	h, err := e.Start(context.Background(), gridJob(out, 10, 31))
	if err != nil {
		t.Fatal(err)
	}
	if !h.Grid() {
		t.Fatal("a transcode with a length has no grid")
	}
	if !waitUntil(10*time.Second, h.Ended) || !h.Finished() {
		t.Fatalf("ended %v finished %v, runs %v", h.Ended(), h.Finished(), runs())
	}
	if got := strings.Join(runs(), " "); got != "5/end 0/29.999500" {
		t.Fatalf("runs %q, want from 5 to the end, then 0 to 4", got)
	}
	for i := 0; i < 10; i++ {
		if !h.grid.writtenAll(i) {
			t.Fatalf("segment %d missing", i)
		}
	}
}

// A segment the run writes soon is waited for, with no restart; one far from
// it starts the transcode again there, in the same handle, which stays active
// (no end: the session keeps its slot), and the request gets it.
func TestGridTranscode_WaitsNearRestartsFar(t *testing.T) {
	e, out, runs := gridRunner(t, 20, 2)
	h, err := e.Start(context.Background(), gridJob(out, 20, 0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Stop(context.Background()) })
	ctx := context.Background()
	if !h.AwaitSegment(ctx, 1, 1, 5*time.Second) {
		t.Fatalf("segment 1 of the first run never came: %v", runs())
	}
	// segment 3: two past what is written, so waited for (this run writes no more)
	if h.AwaitSegment(ctx, 0, 3, 300*time.Millisecond) {
		t.Fatal("segment 3 was written by a run that writes two")
	}
	if got := strings.Join(runs(), " "); got != "0/end" {
		t.Fatalf("a near segment restarted the transcode: runs %q", got)
	}
	if !h.Reaches(3, 10) || h.Reaches(12, 2) {
		t.Fatal("Reaches: 3 is near what is written, 12 is far from it")
	}
	// segment 12: far, so the transcode starts again there
	if !h.AwaitSegment(ctx, 1, 12, 5*time.Second) {
		t.Fatalf("segment 12 never came: runs %v", runs())
	}
	if got := strings.Join(runs(), " "); got != "0/end 12/end" {
		t.Fatalf("runs %q, want the first and one from 12", got)
	}
	if h.Ended() || !h.Active() {
		t.Fatalf("a restart ended the transcode: ended %v active %v", h.Ended(), h.Active())
	}
	// back to 1: written by the first run, served as it is
	if !h.AwaitSegment(ctx, 0, 1, time.Second) || len(runs()) != 2 {
		t.Fatalf("segment 1, written, was not served as it is: runs %v", runs())
	}
	// segment 4: before the run now, never written, so a run from 4 up to 12 (written)
	if !h.AwaitSegment(ctx, 0, 4, 5*time.Second) {
		t.Fatalf("segment 4 never came: runs %v", runs())
	}
	if got := runs(); len(got) != 3 || got[2] != "4/47.999500" {
		t.Fatalf("runs %v, want a third from 4 stopping before 12", got)
	}
	// outside the grid, or once stopped: nothing
	if h.AwaitSegment(ctx, 0, 20, time.Second) || h.AwaitSegment(ctx, 5, 4, time.Second) {
		t.Fatal("a segment outside the grid was awaited")
	}
	_ = h.Stop(ctx)
	if h.AwaitSegment(ctx, 0, 15, time.Second) || h.Reaches(15, 10) {
		t.Fatal("a stopped transcode started again")
	}
	if !waitUntil(5*time.Second, h.Ended) || h.Finished() {
		t.Fatalf("stopped: ended %v finished %v", h.Ended(), h.Finished())
	}
}

// A catalogue length past the stream's last frame (the last two segments are
// never written): the run from the first of them writes nothing and exits 0,
// and the transcode is over there, not run again and again.
func TestGridTranscode_StreamShorterThanItsLength(t *testing.T) {
	e, out, runs := gridRunner(t, 10, 0)
	t.Setenv("STREAM_END", "8")
	h, err := e.Start(context.Background(), gridJob(out, 10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !waitUntil(10*time.Second, h.Ended) || !h.Finished() {
		t.Fatalf("ended %v finished %v, runs %v", h.Ended(), h.Finished(), runs())
	}
	if got := strings.Join(runs(), " "); got != "0/end 8/end" {
		t.Fatalf("runs %q, want one to the end and one that found nothing", got)
	}
	if h.AwaitSegment(context.Background(), 0, 9, 5*time.Second) {
		t.Fatal("a segment past the stream's end was awaited")
	}
}

// Without a length there is no grid: one run, the growing playlist as before.
func TestGridTranscode_NoLengthNoGrid(t *testing.T) {
	e, out, runs := gridRunner(t, 3, 0)
	job := gridJob(out, 3, 0)
	job.DurationSec = 0
	h, err := e.Start(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if h.Grid() || h.AwaitSegment(context.Background(), 0, 0, time.Second) || !h.Reaches(99, 0) {
		t.Fatal("a transcode with no length acts as a grid one")
	}
	waitUntil(5*time.Second, h.Ended)
	if got := strings.Join(runs(), " "); got != "0/end" {
		t.Fatalf("runs %q", got)
	}
}

// Against the real ffmpeg: a 23.976 fps clip (40.04 s, 7 segments) transcoded
// from the start, and again opened at 20 s (from segment 3, then the segments
// before it), writes the same segments: the playlist's durations are ffmpeg's
// own, and each segment's first frame has the same timestamp whichever run
// wrote it, so the runs join without a jump.
func TestGridTranscode_RealFFmpeg(t *testing.T) {
	if testing.Short() {
		t.Skip("real-ffmpeg test skipped in -short mode")
	}
	mediatest.NeedFFmpeg(t, "ffmpeg", "ffprobe")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	src := filepath.Join(t.TempDir(), "src.mkv")
	if out, err := exec.CommandContext(ctx, "ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=640x360:rate=24000/1001:duration=40",
		"-f", "lavfi", "-i", "sine=duration=40", "-c:v", "libx264", "-g", "250", "-c:a", "aac", src).CombinedOutput(); err != nil {
		t.Fatalf("source: %v %s", err, out)
	}
	ntsc := 24000.0 / 1001
	ladder := []Rendition{{Name: "v0", Height: 360, Width: 640, BitrateKbps: 800, Codec: "h264"}}
	transcode := func(start int) string {
		dir := t.TempDir()
		h, err := DefaultOrchestrator(DefaultBinary(), nil, nil).Start(ctx, Job{SessionID: uuid.NewString(),
			InputPath: src, OutputDir: dir, Ladder: ladder, Format: "hls", SourceCodec: "h264",
			StartSec: start, DurationSec: 40.04, FPS: ntsc})
		if err != nil {
			t.Fatal(err)
		}
		if !waitUntil(2*time.Minute, h.Ended) || !h.Finished() {
			t.Fatalf("from %d s: finished %v (ffmpeg: %s)", start, h.Finished(), lastLines(h.Stderr()))
		}
		return dir
	}
	full, opened := transcode(0), transcode(20)
	pl, err := os.ReadFile(filepath.Join(full, "v0", "index.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	want := GridDurations(40.04, ntsc)
	got := regexp.MustCompile(`#EXTINF:([0-9.]+)`).FindAllStringSubmatch(string(pl), -1)
	if len(got) != len(want) {
		t.Fatalf("ffmpeg wrote %d segments, the grid lists %d:\n%s", len(got), len(want), pl)
	}
	for i, m := range got {
		if d, _ := strconv.ParseFloat(m[1], 64); math.Abs(d-want[i]) > 0.002 {
			t.Errorf("segment %d: ffmpeg's %.6f, the grid's %.6f", i, d, want[i])
		}
	}
	firstPTS := func(path string) float64 {
		out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0", "-read_intervals", "%+#1",
			"-show_entries", "packet=pts_time", "-of", "csv=p=0", path).Output()
		if err != nil {
			t.Fatalf("ffprobe %s: %v", path, err)
		}
		pts, _ := strconv.ParseFloat(strings.Trim(strings.TrimSpace(strings.Split(string(out), "\n")[0]), ","), 64)
		return pts
	}
	for i := range want {
		seg := "seg-" + strconv.Itoa(i) + ".ts"
		a, b := firstPTS(filepath.Join(full, "v0", seg)), firstPTS(filepath.Join(opened, "v0", seg))
		// the video's time, after the muxer's 1.4 s and the grid's shift
		if math.Abs(a-b) > 0.002 || math.Abs(a-(GridBoundary(i, ntsc)+1.4+GridTSShift)) > 0.1 {
			t.Errorf("%s starts at %.6f from the start, %.6f from 20 s (boundary %.3f)", seg, a, b, GridBoundary(i, ntsc))
		}
	}
}
