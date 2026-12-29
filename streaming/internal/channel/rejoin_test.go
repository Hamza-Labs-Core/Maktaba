package channel

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Losing ground is a rate below real time over a full span.
func TestLagWatch(t *testing.T) {
	// run feeds one sample a second, the output running at rate(second); it returns the
	// first second that counted as losing ground (0: never).
	run := func(secs int, rate func(int) float64) int {
		w := lagWatch{limits: rejoinLimits{}.normalised()}
		output := 0.0
		for i := 1; i <= secs; i++ {
			r := rate(i)
			output += r
			if r == 0 {
				continue // no output, no sample
			}
			if _, losing := w.observe(time.Duration(i)*time.Second, time.Duration(output*float64(time.Second))); losing {
				return i
			}
		}
		return 0
	}
	steady := func(r float64) func(int) float64 { return func(int) float64 { return r } }
	for r, want := range map[float64]int{0.6: 11, 0.9: 11, 1: 0, 1.05: 0, 2: 0} { // after one full span
		if at := run(120, steady(r)); at != want {
			t.Errorf("%vx: losing ground at %d s, want %d", r, at, want)
		}
	}
	// a share that stops for 20 s and comes back: the block catches up
	if at := run(90, func(i int) float64 {
		switch {
		case i > 10 && i <= 30:
			return 0
		case i > 30 && i <= 50:
			return 2
		}
		return 1
	}); at != 0 {
		t.Errorf("a pause that is made up: losing ground at %d s", at)
	}
}

// steppedStation airs a healthy encode under the default limits, on a wall clock the
// test sets forward.
func steppedStation(t *testing.T) (*Station, *atomic.Int64) {
	t.Helper()
	realTime(t)
	t.Setenv(fakeFFmpegEnv, "1")
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "a.mp4")
	_ = os.WriteFile(src, []byte("x"), 0o644)
	var step atomic.Int64
	now := time.Now()
	st, err := StartStation(StationConfig{
		FFmpeg: bin, Profile: OutputProfile{Width: 320, Height: 180, FPS: 30, Encoder: EncoderSoftware,
			SegmentSeconds: 1, HLSListSize: 1},
		Repo: &syncRepo{blocks: []ProgramBlock{{Seq: 1, Kind: KindProgram, Path: src, StartAt: now.Add(-time.Minute),
			EndAt: now.Add(10 * time.Minute), SourceDurationMS: 11 * 60_000}}},
		Prober: stubProber{}, Resolver: NewYtDlp(""), Logger: testLogger(t),
		Now:         func() time.Time { return time.Now().Add(time.Duration(step.Load())) },
		SourceStall: 3 * time.Second, // the stall watchdog runs too
	}, uuidFor(t), filepath.Join(t.TempDir(), "hls"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		st.Stop()
		<-st.Done()
	})
	if !waitForSoft(20*time.Second, func() bool { return !st.Stats().Reached.IsZero() }) {
		t.Fatal("no output")
	}
	return st, &step
}

// The clock set 40 s forward under a healthy encode: the schedule follows the wall clock,
// so the block rejoins it once, and it is not taken for a host that is too slow (whose
// one rejoin a minute stays unused).
func TestStation_ClockStepRejoinsOnceAndIsNoOverload(t *testing.T) {
	st, step := steppedStation(t)
	runs := func() int { return strings.Count(blocksLog(st), " file src=") }
	step.Store(int64(40 * time.Second))
	if !waitForSoft(20*time.Second, func() bool { return runs() == 2 }) {
		t.Fatalf("the station stayed behind the schedule:\n%s", blocksLog(st))
	}
	if !waitForSoft(20*time.Second, func() bool {
		return time.Now().Add(40*time.Second).Sub(st.Stats().Reached) < 2*time.Second
	}) {
		t.Errorf("the output is not at the new time: %v", st.Stats().Reached)
	}
	time.Sleep(time.Second)
	if n := runs(); n != 2 || strings.Contains(blocksLog(st), " slate src=") {
		t.Errorf("%d runs of the file, want one rejoin and no slate:\n%s", n, blocksLog(st))
	}
	if !st.rejoins.take(time.Now(), time.Hour) {
		t.Error("the clock step was counted as an overload")
	}
}

// A step short of the limit leaves the block alone, also once a rate has been measured.
func TestStation_SmallClockStepLeavesTheBlock(t *testing.T) {
	st, step := steppedStation(t)
	step.Store(int64(10 * time.Second))
	time.Sleep(2 * time.Second)
	if n := strings.Count(blocksLog(st), " file src="); n != 1 {
		t.Errorf("%d runs of the file after a 10 s step, want 1:\n%s", n, blocksLog(st))
	}
}

// A muxer that dies again and again before its first segment leaves no unfinished files
// and one reaper, however often; the finished segments of the last good one stay listed.
func TestStation_RepeatedMuxerDeathsLeaveNothingBehind(t *testing.T) {
	s := &Station{dir: t.TempDir(), stopping: make(chan struct{})}
	s.cfg.Profile = OutputProfile{SegmentSeconds: 3600, HLSListSize: 1}
	defer close(s.stopping)
	put := func(n string) {
		if err := os.WriteFile(filepath.Join(s.dir, n), []byte{0x47}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("seg-1.ts")
	put("seg-2.ts")
	before, ended := runtime.NumGoroutine(), time.Now()
	for i := 0; i < 50; i++ {
		put(fmt.Sprintf("seg-%d.ts.tmp", 100+i))
		s.leaveStale(ended)
	}
	if got := listSegments(s.dir); len(got) != 2 {
		t.Errorf("on disk: %v, want the two finished segments", got)
	}
	if n := runtime.NumGoroutine() - before; n > 5 { // one reaper (and the runtime's own)
		t.Errorf("%d goroutines more after 50 dead muxers", n)
	}
	// the next good muxer fills its window: both go, and the reaper ends
	for i := 0; i < 1+hlsDeleteThreshold; i++ {
		put(fmt.Sprintf("seg-%d.ts", 200+i))
	}
	// a playlist last polled before the first death may still list them
	if s.reapOnce(ended.Add(StitchIdle)); len(s.stale) != 2 {
		t.Errorf("within the stitcher's lifetime %v are left, want both", s.stale)
	}
	if !s.reapOnce(ended.Add(StitchIdle+time.Second)) || s.reaping {
		t.Errorf("stale segments stay: %v", s.stale)
	}
	if got := listSegments(s.dir); len(got) != 1+hlsDeleteThreshold {
		t.Errorf("on disk: %v, want the new muxer's", got)
	}
}

// A muxer that dies every 2 s, each after one finished segment: the segments of the
// stitcher's lifetime and one window stay on disk, no more, and none goes early.
func TestStation_CrashLoopKeepsABoundedDisk(t *testing.T) {
	const window, every = 4, 2 * time.Second
	s := &Station{dir: t.TempDir(), stopping: make(chan struct{})}
	s.cfg.Profile = OutputProfile{SegmentSeconds: 3600, HLSListSize: window}
	defer close(s.stopping)
	t0 := time.Now()
	limit := int(StitchIdle/every) + window + hlsDeleteThreshold + 1
	for i := 0; i < 200; i++ {
		now := t0.Add(time.Duration(i) * every)
		if err := os.WriteFile(filepath.Join(s.dir, fmt.Sprintf("seg-%d.ts", i)), []byte{0x47}, 0o644); err != nil {
			t.Fatal(err)
		}
		s.leaveStale(now)
		s.reapOnce(now)
		got := listSegments(s.dir)
		if len(got) > limit {
			t.Fatalf("%d segments after %d dead muxers, want at most %d", len(got), i+1, limit)
		}
		if want := min(i+1, int(StitchIdle/every)); len(got) < want {
			t.Fatalf("%d segments after %d dead muxers: some went within the stitcher's lifetime", len(got), i+1)
		}
	}
	// no muxer finishes anything more: one window is what remains
	s.reapOnce(t0.Add(time.Hour))
	if got := listSegments(s.dir); len(got) != window+hlsDeleteThreshold {
		t.Errorf("%d segments left, want one window", len(got))
	}
}

// A muxer changed while the station runs at half speed: when the nominal window has
// passed, the new muxer has made half of it, and the front door's playlist still lists the
// old one's last segments. They stay until enough newer ones exist.
func TestOutrun_KeepsTheStitchedWindow(t *testing.T) {
	const window = 10
	var stale, disk []string
	for i := 1; i <= 13; i++ {
		stale = append(stale, fmt.Sprintf("seg-%d.ts", i))
	}
	for made := 0; made <= window+hlsDeleteThreshold; made++ {
		disk = append([]string(nil), stale...)
		for i := 0; i < made; i++ {
			disk = append(disk, fmt.Sprintf("seg-%d.ts", 100+i))
		}
		old, kept := outrun(disk, append([]string(nil), stale...), window+hlsDeleteThreshold)
		if want := made; len(old) != want {
			t.Errorf("%d new segments: %d old ones go, want %d", made, len(old), want)
		}
		if len(old)+len(kept) != len(stale) {
			t.Fatalf("%d + %d segments of %d", len(old), len(kept), len(stale))
		}
		for _, n := range old {
			if segmentNumber(n) > int64(made) { // the 13 newest: 13-made old, made new
				t.Errorf("%d new segments: %s goes, though it is among the newest %d", made, n, window+hlsDeleteThreshold)
			}
		}
	}
	if old, kept := outrun(disk, append([]string(nil), stale...), window+hlsDeleteThreshold); len(kept) != 0 || len(old) != 13 {
		t.Errorf("a full window of new segments: %v stay", kept)
	}
}

// A block that fell behind goes on from now: the same file at its place on the clock,
// no slate, no stand-in, nothing reported.
func TestFeeder_FellBehindRejoinsAtNow(t *testing.T) {
	t0 := tm("2026-12-27T19:05:00Z")
	repo := &fillerRepo{growingRepo: growingRepo{blocks: []ProgramBlock{
		blk(1, KindProgram, t0, 30*time.Minute),
		blk(2, KindProgram, t0.Add(30*time.Minute), 10*time.Minute),
	}}, fillers: []ProgramBlock{blk(90, KindFiller, t0.Add(time.Hour), 40*time.Minute)}}
	runs := 0
	// a minute in (unreadableRun's failAfter) the first run falls behind
	segs, reported := unreadableRun(t, repo, newClock(t0), 3, FillFiller, func(s Segment) bool {
		if s.Block.Seq == 1 {
			runs++
		}
		return runs == 1
	}, ErrFellBehind)
	if s := segs[1]; s.Kind != KindProgram || s.Synthetic || s.Block.Seq != 1 || !s.Start.Equal(t0.Add(time.Minute)) ||
		s.SeekMS != 60_000 || !s.End.Equal(t0.Add(30*time.Minute)) {
		t.Fatalf("after falling behind: %+v, want the same programme from now", s)
	}
	if segs[2].Block.Seq != 2 || !segs[2].Start.Equal(t0.Add(30*time.Minute)) {
		t.Errorf("then %+v, want the next programme on time", segs[2])
	}
	if len(reported) != 0 || repo.asked != 0 {
		t.Errorf("a slow host marked the file unreadable: reported %v, fillers asked %d", reported, repo.asked)
	}
}

// The block planned again at now may be read ahead like any block that begins at now
// (its opening time is made up), from the clock's place in the file; its length, and so
// what counts as complete, is what is left of the slot.
func TestBlockInput_RejoinedBlockReadsAhead(t *testing.T) {
	now := time.Now()
	s := &Station{cfg: StationConfig{Profile: DefaultProfile(), Now: time.Now, Prober: stubProber{},
		Repo: &fakeRepo{}}, epoch: now.Add(-10 * time.Minute), stopping: make(chan struct{})}
	s.cfg.Profile.ReadAhead = true
	s.setReached(560) // the output is 40 s behind
	clip := filepath.Join(t.TempDir(), "a.mp4")
	_ = os.WriteFile(clip, []byte("x"), 0o644)
	b := ProgramBlock{Seq: 1, Kind: KindProgram, Path: clip, StartAt: now.Add(-10 * time.Minute),
		EndAt: now.Add(20 * time.Minute), SourceDurationMS: 30 * 60_000}
	in, start, err := s.blockInput(context.Background(), PlanNext([]ProgramBlock{b}, now), Look{})
	if err != nil || in == nil {
		t.Fatalf("input %+v, %v", in, err)
	}
	if in.ReadAheadSec != lateReadAhead.Seconds() {
		t.Errorf("read ahead %.1f s, want %.1f", in.ReadAheadSec, lateReadAhead.Seconds())
	}
	if in.SeekSec < 599.5 || in.SeekSec > 605 || start.Before(now) {
		t.Errorf("seek %.1f s from %v, want the clock's place (600 s), not the output's (560 s)", in.SeekSec, start)
	}
	if want := b.EndAt.Sub(start).Seconds(); in.DurationSec < want-0.01 || in.DurationSec > want+0.01 {
		t.Errorf("duration %.2f s, want what is left of the slot (%.2f)", in.DurationSec, want)
	}
}

// realTime marks a test that airs for seconds: the unit tier (-short) skips it, the
// media-e2e job runs it by name (tools/media-e2e.sh).
func realTime(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("real-time test skipped in -short mode")
	}
}

// At most one rejoin a minute.
func TestRejoinGuard(t *testing.T) {
	g := rejoinGuard{}
	t0 := time.Now()
	if !g.take(t0, time.Minute) || g.take(t0.Add(59*time.Second), time.Minute) || !g.take(t0.Add(time.Minute), time.Minute) {
		t.Error("the guard does not allow exactly one rejoin a minute")
	}
}

// slowStation airs one long programme from the named file, with short rejoin limits.
func slowStation(t *testing.T, file string, limits rejoinLimits) (*Station, *reportRepo) {
	t.Helper()
	realTime(t)
	t.Setenv(fakeFFmpegEnv, "1")
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), file)
	_ = os.WriteFile(src, []byte("x"), 0o644)
	now := time.Now()
	repo := &reportRepo{syncRepo: syncRepo{blocks: []ProgramBlock{{Seq: 1, Kind: KindProgram, Path: src,
		VideoID: uuid.New(), StartAt: now.Add(-time.Minute), EndAt: now.Add(10 * time.Minute), SourceDurationMS: 11 * 60_000}}}}
	st, err := StartStation(StationConfig{
		FFmpeg: bin, Profile: OutputProfile{Width: 320, Height: 180, FPS: 30, Encoder: EncoderSoftware,
			SegmentSeconds: 1, HLSListSize: 1},
		Repo: repo, Prober: stubProber{}, Resolver: NewYtDlp(""), Logger: testLogger(t),
		ReportUnreadable: true, rejoin: limits,
	}, uuidFor(t), filepath.Join(t.TempDir(), "hls"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		st.Stop()
		<-st.Done()
	})
	return st, repo
}

// A station whose encode is too slow is back on the clock once the load has gone, in
// the middle of its programme.
func TestStation_SlowEncodeRejoinsTheClock(t *testing.T) {
	st, repo := slowStation(t, "slowonce.mp4", rejoinLimits{behind: 3 * time.Second, span: 2 * time.Second,
		every: time.Minute, jump: 2 * time.Second})
	lag := func() time.Duration {
		at := st.Stats().Reached
		if at.IsZero() {
			return 0
		}
		return time.Since(at)
	}
	if !waitForSoft(30*time.Second, func() bool { return lag() > 2*time.Second }) {
		t.Fatalf("the slow encode never fell behind (%v)", lag())
	}
	if !waitForSoft(30*time.Second, func() bool { return lag() < time.Second }) {
		t.Fatalf("still %v behind the clock:\n%s", lag(), blocksLog(st))
	}
	l := blocksLog(st)
	if n := strings.Count(l, " file src="); n != 2 || strings.Contains(l, " slate src=") {
		t.Errorf("%d runs of the file, want 2 and no slate:\n%s", n, l)
	}
	if got := repo.reported(); len(got) != 0 {
		t.Errorf("the file was reported unreadable: %v", got)
	}
	if n := st.MuxerRestarts(); n != 0 || !st.Alive() || st.PID() == 0 {
		t.Errorf("alive %v, pid %d, %d muxer failures counted for a planned change", st.Alive(), st.PID(), n)
	}
}

// On a host that stays too slow the station rejoins once in the time allowed, not each
// time it is behind.
func TestStation_ConstantSlownessDoesNotLoop(t *testing.T) {
	st, _ := slowStation(t, "tooslow.mp4", rejoinLimits{behind: 500 * time.Millisecond, span: 2 * time.Second,
		every: time.Hour, jump: 300 * time.Millisecond})
	runs := func() int { return strings.Count(blocksLog(st), " file src=") }
	if !waitForSoft(30*time.Second, func() bool { return runs() == 2 }) {
		t.Fatalf("%d runs of the file, want a rejoin:\n%s", runs(), blocksLog(st))
	}
	time.Sleep(4 * time.Second) // several times what the first rejoin took
	if n := runs(); n != 2 {
		t.Errorf("%d runs of the file: the station restarts in a loop", n)
	}
}
