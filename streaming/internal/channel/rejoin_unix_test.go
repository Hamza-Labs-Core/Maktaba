//go:build unix

package channel

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
)

func init() { execSlowFFmpeg = slowRealFFmpeg }

// slowRealFFmpeg becomes the real ffmpeg; the first block it runs is encoded at
// 0.3x, like an encode on an overloaded host.
func slowRealFFmpeg(args []string) int {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return 2
	}
	if hasArg(args, "pipe:1") && slowBlock(args) {
		// (filters, not -readrate: ffmpeg 4.4 has none)
		slow := strings.NewReplacer("setpts=PTS-STARTPTS,", "setpts=PTS-STARTPTS,realtime=speed=0.3,",
			"aresample=async=1000", "arealtime=speed=0.3,aresample=async=1000")
		args = append([]string(nil), args...)
		for i := range args {
			args[i] = slow.Replace(args[i])
		}
	}
	_ = syscall.Exec(bin, append([]string{"ffmpeg"}, args...), os.Environ())
	return 2
}

// The jump back to the clock in a real HLS playlist: one discontinuity, media sequence
// numbers that go on, dates that follow the clock, and no segment as long as the gap
// (one muxer over the jump listed 1.4 s of picture as 42 s).
func TestStation_RejoinIsOneHLSDiscontinuity(t *testing.T) {
	needFFmpeg(t)
	tmp := t.TempDir()
	clip := filepath.Join(tmp, "slowonce.mp4")
	makeClip(t, clip, true, 60)
	t.Setenv(fakeFFmpegEnv, "realslow")
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	st, err := StartStation(StationConfig{
		FFmpeg: bin, Profile: OutputProfile{Width: 320, Height: 180, FPS: 30, VideoKbps: 300,
			Encoder: EncoderSoftware, SegmentSeconds: 1, HLSListSize: 10,
			// asked of ffmpeg itself: the answer is kept per binary, and this test binary
			// was asked before as a fake ffmpeg (ffmpeg 4.4 has the option's older name)
			HLSSegmentOption: HLSSegmentOptionFor("ffmpeg")},
		Repo: &syncRepo{blocks: []ProgramBlock{{Seq: 1, Kind: KindProgram, VideoID: uuid.New(), Path: clip,
			StartAt: now, EndAt: now.Add(60 * time.Second), SourceDurationMS: 60_000}}},
		Prober: stubProber{}, Resolver: NewYtDlp(""), Logger: testLogger(t),
		rejoin: rejoinLimits{behind: 8 * time.Second, span: 3 * time.Second, every: time.Hour, jump: 5 * time.Second},
	}, uuid.New(), filepath.Join(tmp, "hls"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		st.Stop()
		<-st.Done()
	}()
	playlist := func() string {
		b, _ := os.ReadFile(filepath.Join(st.Dir(), "index.m3u8"))
		return string(b)
	}
	seq := func(pl string) int64 {
		m := regexp.MustCompile(`#EXT-X-MEDIA-SEQUENCE:(\d+)`).FindStringSubmatch(pl)
		if m == nil {
			return 0
		}
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return n
	}
	before := ""
	if !waitForSoft(45*time.Second, func() bool {
		pl := playlist()
		if strings.Count(blocksLog(st), " file src=") < 2 && strings.Contains(pl, "#EXTINF") {
			before = pl
		}
		return strings.Count(blocksLog(st), " file src=") == 2 && strings.Count(pl, "#EXTINF") >= 2 && seq(pl) > seq(before)
	}) {
		t.Fatalf("no playlist after the rejoin:\n%s\n%s", playlist(), blocksLog(st))
	}
	after := playlist()
	if before == "" {
		t.Fatal("no playlist before the rejoin")
	}
	if n := strings.Count(after, "#EXT-X-DISCONTINUITY\n"); n != 1 {
		t.Errorf("%d discontinuities, want 1:\n%s", n, after)
	}
	last := seq(before) + int64(strings.Count(before, "#EXTINF")) - 1
	if seq(after) <= last {
		t.Errorf("media sequence %d after %d", seq(after), last)
	}
	for _, m := range regexp.MustCompile(`#EXTINF:([0-9.]+)`).FindAllStringSubmatch(before+after, -1) {
		if d, _ := strconv.ParseFloat(m[1], 64); d > 2.5 {
			t.Errorf("a segment is listed as %s s long:\n%s", m[1], after)
		}
	}
	// every segment on disk, in order: its first timestamp is later than the one before
	prev := math.Inf(-1)
	for _, name := range listSegments(st.Dir()) {
		if pts, ok := segmentFirstPTS(filepath.Join(st.Dir(), name)); ok {
			at := float64(PTSToWall(pts, time.Now()).UnixMilli()) / 1000
			if at <= prev {
				t.Errorf("%s starts at %.3f, not after %.3f", name, at, prev)
			}
			prev = at
		}
	}
}
