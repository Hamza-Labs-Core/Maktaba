package channel

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

// slowProber answers like a file on a busy network share: late.
type slowProber struct {
	Prober
	d time.Duration
}

func (p slowProber) Probe(ctx context.Context, src string) (MediaInfo, error) {
	sleepCtx(ctx, p.d)
	return p.Prober.Probe(ctx, src)
}

// TV change #143 (2026-12-29): the probe channel of every staging run stayed 2.0-2.2 s
// behind the wall clock from its first segment to its last. Its first block begins at
// now, -re counts from when ffmpeg has opened the file, and nothing made up the time in
// between, so channel.position (2 s) failed on two samples in a row. Blocks started
// ahead of their boundary were within 0.1 s.
func TestStation_LateFirstBlockReturnsToTheWallClock(t *testing.T) {
	needFFmpeg(t)
	if !ReadAheadFor("ffmpeg") {
		t.Skip("this ffmpeg has no -readrate_initial_burst")
	}
	tmp := t.TempDir()
	clip := filepath.Join(tmp, "a.mp4")
	makeClip(t, clip, true, 40)
	now := time.Now()
	st, err := StartStation(StationConfig{
		FFmpeg: "ffmpeg", Profile: OutputProfile{Width: 320, Height: 180, FPS: 30, VideoKbps: 300,
			Encoder: EncoderSoftware, SegmentSeconds: 2, HLSListSize: 10},
		Repo: &syncRepo{blocks: []ProgramBlock{{Seq: 1, Kind: KindProgram, VideoID: uuid.New(), Path: clip,
			StartAt: now.Add(-5 * time.Second), EndAt: now.Add(35 * time.Second), SourceDurationMS: 40_000}}},
		Prober: slowProber{NewFFprobe("ffprobe"), 2200 * time.Millisecond}, Resolver: NewYtDlp(""),
		Logger: testLogger(t),
	}, uuid.New(), filepath.Join(tmp, "hls"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		st.Stop()
		<-st.Done()
	}()
	// in time several samples in a row, some time before its program ends: a busy runner
	// may stall one, and a block that never catches up is behind in all of them
	good, last := 0, 0.0
	for end := now.Add(25 * time.Second); good < 4 && time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		at := st.Stats().Reached
		if at.IsZero() || time.Since(now) < 5*time.Second {
			continue
		}
		if last = time.Since(at).Seconds(); last > 1 || last < -0.5 {
			good = 0
			continue
		}
		good++
	}
	if good < 4 {
		t.Errorf("the output never returned to the wall clock after a start 2.2 s late: last %.2f s behind", last)
	}
}

// Reading ahead ends a block's ffmpeg before real time does. That must not hide a source
// that is shorter than its slot: the output's own length decides.
func TestPlayback_ReadAheadStillSeesAShortSource(t *testing.T) {
	for name, c := range map[string]struct {
		secs int
		want bool
	}{"whole": {10, true}, "short": {5, false}} {
		s := &Station{cfg: StationConfig{Profile: DefaultProfile(), Now: time.Now}, epoch: time.Now().Add(-time.Minute),
			ctx: context.Background(), stopping: make(chan struct{})}
		pb := &stationPlayback{s: s, q: newByteQueue(), result: make(chan playResult, 1)}
		for i := 0; i <= c.secs*30; i++ {
			pb.q.push(pesPacket(int64(i) * 3000))
		}
		pb.q.close()
		pb.result <- playResult{complete: true, minSpan: 10 - earlyEnd.Seconds()}
		if got, _ := pb.Wait(); got != c.want {
			t.Errorf("%s source: complete = %v, want %v", name, got, c.want)
		}
	}
}
