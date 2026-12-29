package channel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/pathmap"
	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/procattr"
)

// StationConfig is everything a Station needs from the host.
type StationConfig struct {
	FFmpeg   string // ffmpeg binary
	Profile  OutputProfile
	Repo     Repo
	Prober   Prober
	Resolver LiveResolver
	PathMap  pathmap.Map
	FontFile string // for slate captions; "" → no caption
	// StripDefaults returns the strip settings every channel starts from
	// (rules tv_strip); nil: no strip.
	StripDefaults func(ctx context.Context) StripSettings
	Logger        *slog.Logger
	Now           func() time.Time
	// LiveRetry: how long a failed live block slates before retrying.
	LiveRetry time.Duration
	// LiveLookupReuse: how long a live page's lookup is shared (rules tv
	// live_lookup_reuse_seconds); 0: DefaultLiveLookupReuse.
	LiveLookupReuse time.Duration
	// Gate is the NVENC session semaphore shared by every station (nil:
	// the process-wide DefaultEncoderGate); VTGate the VideoToolbox one
	// (nil: DefaultVTGate, uncapped by default).
	Gate   *EncoderGate
	VTGate *EncoderGate
	// NVENCWait is how long a pre-started block waits for an NVENC slot
	// when the gate is full and this station holds one (its current block,
	// ending at the boundary); 0: defaultNVENCWait.
	NVENCWait time.Duration
	// Assets, when set, resolves the channel's art (logo, watermark, loading
	// picture) to a local file: a cluster node encodes with a cached copy of the
	// home's files (Epic 32.1). Nil: the look's paths through PathMap.
	Assets AssetResolver
	// Discontinuity starts the muxer with an HLS discontinuity: a station that
	// takes over a channel from another host (failover, move) continues the
	// viewers' playlists with EXT-X-DISCONTINUITY (Epic 32.4).
	Discontinuity bool
	// PathMapSource, when set, is read at each station start instead of PathMap
	// (a node's map follows the cluster's, Epic 31).
	PathMapSource func() pathmap.Map
	// AlignSegments starts every muxer (and every restarted one) at a video IDR
	// on a wall-clock multiple of the segment length, so the HLS segments of two
	// stations of the channel (two TV slots, story 33.4 AC4) begin at the same
	// instants. It costs up to one segment length at a cold start.
	AlignSegments bool
	// A programme whose file cannot be read (rules tv_output, dizqueTV
	// parity): UnreadableFill is what airs in its place
	// (FillFiller, the default, or FillSlate); SourceTimeout bounds the check
	// and the probe of a file (0: DefaultSourceTimeout); SourceStall ends a
	// block whose output stopped that long (0: never); ReportUnreadable
	// hands the file to the probe stage, whose failure repair_broken picks up.
	UnreadableFill   string
	SourceTimeout    time.Duration
	SourceStall      time.Duration
	ReportUnreadable bool
	// rejoin: when a file block that fell behind the clock is planned again at now
	// (rejoin.go; tests shorten it).
	rejoin rejoinLimits
	// stitchIdle: StitchIdle (0); tests shorten it.
	stitchIdle time.Duration
}

// Asset kinds an AssetResolver is asked for.
const (
	AssetKindLogo      = "logo"
	AssetKindWatermark = "watermark"
	AssetKindLoading   = "loading"
)

// AssetResolver returns the local file for a channel's art kind whose look path
// on the home is src ("" when there is none).
type AssetResolver interface {
	Asset(ctx context.Context, channelID uuid.UUID, kind, src string) string
}

// defaultNVENCWait covers the feeder's pre-start lead plus margin: the
// station's own ending block frees its slot at the boundary.
const defaultNVENCWait = defaultLead + 2*time.Second

// StationStats is what a station reports for channel_runtime.
type StationStats struct {
	Encoder        string // the current block's encoder
	Restarts       int    // muxer restarts
	NVENCFallbacks int64  // blocks encoded by libx264 instead of the hardware encoder (NVENC or VideoToolbox)
	// OnAir is the segment being forwarded now (nil before the first one);
	// Reached the wall-clock instant the forwarded output has reached.
	OnAir   *Segment
	Reached time.Time
}

// Station is one channel on air: the persistent muxer (HLS window +
// MPEG-TS fan-out) fed block by block by a Feeder. The muxer is
// supervised: if it dies while the station is on, it is restarted (with
// backoff) and the block stream simply continues into the new one.
type Station struct {
	id    uuid.UUID
	cfg   StationConfig
	dir   string
	epoch time.Time
	hub   *Hub
	log   *slog.Logger

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	muxMu    sync.Mutex
	mux      *muxProc
	restarts int
	// rejoining: set while the muxer is changed on purpose (rejoinMuxer); closed
	// once the new one takes input.
	rejoining chan struct{}
	// rejoins spaces the blocks ended for falling behind.
	rejoins rejoinGuard
	// stale: the dead muxers' segments still on disk, and when their muxer ended;
	// reaping: their reaper runs.
	staleMu sync.Mutex
	stale   map[string]time.Time
	reaping bool
	// clockRejoins: the same for blocks ended because the clock moved.
	clockRejoins rejoinGuard
	// gate: a fresh muxer gets only PAT/PMT until the first segment-grid IDR
	// (AlignSegments); gateSince is when the gate closed (zero: open).
	gateSince time.Time

	stopOnce sync.Once
	stopping chan struct{}

	nvencFallbacks atomic.Int64 // blocks that fell back from NVENC to libx264
	encoderNow     atomic.Value // string: the encoder of the block on air
	// reachedBits: float64 bits of the timeline position (s since epoch)
	// the forwarded output has reached.
	reachedBits atomic.Uint64
	// onAir: the segment whose output is being forwarded now (story 33.5:
	// the slot's status reports it so staging can be checked against the
	// schedule and against live).
	onAir       atomic.Pointer[Segment]
	lookMu      sync.Mutex
	look        Look
	lookAt      time.Time
	logMu       sync.Mutex
	blockLog    *os.File
	stripOnce   sync.Once // "strip skipped" logged once
	stripWarned string
}

// muxProc is one muxer process.
type muxProc struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	// pumped closes once the last of its output is in the hub.
	pumped chan struct{}
}

// Muxer supervision backoff.
const (
	muxBackoffMin   = 250 * time.Millisecond
	muxBackoffMax   = 10 * time.Second
	muxHealthyAfter = 30 * time.Second
)

// lookTTL: how often the channel look is re-read (edits apply live).
const lookTTL = time.Minute

// StartStation cleans dir, starts the muxer and the feeder.
func StartStation(cfg StationConfig, channelID uuid.UUID, dir string) (*Station, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.FFmpeg == "" {
		cfg.FFmpeg = "ffmpeg"
	}
	cfg.rejoin = cfg.rejoin.normalised()
	cfg.Profile = cfg.Profile.normalised()
	if cfg.Profile.HLSSegmentOption == "" {
		cfg.Profile.HLSSegmentOption = HLSSegmentOptionFor(cfg.FFmpeg)
	}
	if !cfg.Profile.ReadrateCatchup {
		cfg.Profile.ReadrateCatchup = ReadrateCatchupFor(cfg.FFmpeg)
	}
	if !cfg.Profile.ReadAhead {
		cfg.Profile.ReadAhead = ReadAheadFor(cfg.FFmpeg)
	}
	if err := resetDir(dir); err != nil {
		return nil, err
	}
	if err := writeAtomic(filepath.Join(dir, "master.m3u8"), []byte(MasterPlaylist(cfg.Profile))); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &Station{
		id: channelID, cfg: cfg, dir: dir, hub: NewHub(0),
		log: cfg.Logger.With("channel_id", channelID.String()),
		ctx: ctx, cancel: cancel,
		done: make(chan struct{}), stopping: make(chan struct{}),
	}
	s.blockLog, _ = os.Create(filepath.Join(dir, "blocks.log"))

	m, err := s.startMuxer(cfg.Discontinuity)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("channel: start muxer: %w", err)
	}
	s.mux = m
	s.closeGate()
	s.epoch = cfg.Now()

	feeder := &Feeder{
		Source: cfg.Repo, ChannelID: channelID, Player: s, Now: cfg.Now, LiveRetry: cfg.LiveRetry,
		Prewarm: s.prewarmLive,
		Check:   s.checkSource, OnUnreadable: s.reportUnreadable, UnreadableFill: cfg.UnreadableFill,
		OnSegment: func(seg Segment) {
			s.log.Info("channel: on air", "kind", seg.Kind, "seq", seg.Block.Seq,
				"start", seg.Start.UTC().Format(time.RFC3339), "end", seg.End.UTC().Format(time.RFC3339),
				"synthetic", seg.Synthetic, "event", "channel_segment")
		},
	}
	feederDone := make(chan struct{})
	go func() {
		defer close(feederDone)
		feeder.Run(ctx)
	}()

	go func() {
		s.supervise(m)
		cancel()
		<-feederDone
		s.hub.Close()
		s.logMu.Lock()
		if s.blockLog != nil {
			_ = s.blockLog.Close()
			s.blockLog = nil
		}
		s.logMu.Unlock()
		close(s.done)
	}()
	s.log.Info("channel: station started", "encoder", cfg.Profile.Encoder,
		"profile", fmt.Sprintf("%dx%d@%d", cfg.Profile.Width, cfg.Profile.Height, cfg.Profile.FPS),
		"event", "channel_station_started")
	return s, nil
}

// startMuxer spawns a muxer process and pumps its TS output into the
// hub. restart appends to mux.log and marks an HLS discontinuity.
func (s *Station) startMuxer(restart bool) (*muxProc, error) {
	cmd := exec.Command(s.cfg.FFmpeg, MuxerArgs(s.cfg.Profile, s.dir, restart)...)
	procattr.Tie(cmd) // dies with this process, however it dies (Story 22.9)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if restart {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	if lf, err := os.OpenFile(filepath.Join(s.dir, "mux.log"), flags, 0o644); err == nil {
		if restart {
			fmt.Fprintf(lf, "--- muxer restart %s\n", time.Now().Format(time.RFC3339))
		}
		cmd.Stderr = lf
		defer lf.Close() // the child holds its own handle
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	m := &muxProc{cmd: cmd, in: in, pumped: make(chan struct{})}
	go func() {
		defer close(m.pumped)
		s.hub.pump(out)
	}()
	return m, nil
}

// closeGate holds a fresh muxer's input until the segment grid (AlignSegments;
// muxMu held, or before the station runs).
func (s *Station) closeGate() {
	if s.cfg.AlignSegments {
		s.gateSince = time.Now()
	}
}

// gateMax: a muxer gate that saw no segment-grid IDR for this long opens
// anyway (an encoder ignoring forced keyframes must not keep a channel dark).
func (s *Station) gateMax() time.Duration {
	return time.Duration(3*s.cfg.Profile.SegmentSeconds)*time.Second + 2*time.Second
}

// gated filters the whole TS packets in b while the muxer's gate is closed:
// PAT and PMT pass, everything else is dropped up to the first video IDR on a
// wall-clock multiple of the segment length, which opens the gate (muxMu held).
func (s *Station) gated(b []byte) []byte {
	if s.gateSince.IsZero() {
		return b
	}
	if time.Since(s.gateSince) > s.gateMax() {
		s.log.Warn("channel: no keyframe on the segment grid; the HLS segments are not aligned",
			"event", "channel_grid_gate_timeout")
		s.gateSince = time.Time{}
		return b
	}
	var keep []byte
	for i := 0; i+tsPacket <= len(b); i += tsPacket {
		p := b[i : i+tsPacket]
		pid := uint16(p[1]&0x1f)<<8 | uint16(p[2])
		if pts, ok := tsVideoKeyframe(p); ok && OnGrid(pts, s.cfg.Now(), s.cfg.Profile.SegmentSeconds) {
			s.gateSince = time.Time{}
			return append(keep, b[i:]...)
		}
		if pid == 0 || int(pid) == TSPMTPID {
			keep = append(keep, p...)
		}
	}
	return keep
}

// supervise waits on the muxer and restarts it (with backoff) until the
// station stops; viewers stay attached to the hub throughout.
func (s *Station) supervise(m *muxProc) {
	backoff := muxBackoffMin
	for {
		started := time.Now()
		err := m.cmd.Wait() // closes its output too: the pump ends
		if s.isStopping() {
			return
		}
		<-m.pumped // the hub joins the next muxer's packets after this one's last
		if time.Since(started) > muxHealthyAfter {
			backoff = muxBackoffMin
		}
		rejoin := s.takeRejoin() // changed on purpose: the new one starts at once
		if rejoin == nil {
			s.log.Warn("channel: muxer exited; restarting", "err", errString(err), "backoff", backoff.String(),
				"event", "channel_muxer_restart")
		}
		s.leaveStale(time.Now())
		s.muxMu.Lock()
		s.mux = nil // block output is dropped until the new muxer is up
		s.muxMu.Unlock()
		for try := 0; ; try++ {
			if rejoin == nil || try > 0 {
				select {
				case <-s.stopping:
					return
				case <-time.After(backoff):
				}
				if backoff *= 2; backoff > muxBackoffMax {
					backoff = muxBackoffMax
				}
			}
			nm, err := s.startMuxer(true)
			if err != nil {
				s.log.Warn("channel: muxer restart failed", "err", err.Error(), "event", "channel_muxer_restart_failed")
				continue
			}
			s.muxMu.Lock()
			if s.isStopping() {
				s.muxMu.Unlock()
				_ = nm.in.Close()
				_ = nm.cmd.Process.Kill()
				_ = nm.cmd.Wait()
				return
			}
			s.mux = nm
			s.closeGate()
			if rejoin == nil {
				s.restarts++
			} else {
				close(rejoin)
			}
			s.muxMu.Unlock()
			m = nm
			break
		}
	}
}

func (s *Station) isStopping() bool {
	select {
	case <-s.stopping:
		return true
	default:
		return false
	}
}

// writeMux forwards TS packets to the current muxer. While the muxer is
// down (restarting) data is dropped: the channel clock keeps running and
// the new muxer picks up at the next keyframe.
func (s *Station) writeMux(b []byte) (int, error) {
	// Only one playback forwards at a time, so writes are already
	// serialised; the lock only guards the muxer pointer and is NOT held
	// across the pipe write (a wedged muxer must not block Stop).
	s.muxMu.Lock()
	m := s.mux
	out := b
	if m != nil && s.cfg.AlignSegments {
		out = s.gated(b)
	}
	s.muxMu.Unlock()
	if m == nil {
		if s.isStopping() {
			return 0, errors.New("channel: station stopped")
		}
		return len(b), nil
	}
	if len(out) == 0 {
		return len(b), nil
	}
	if _, err := m.in.Write(out); err != nil {
		if s.isStopping() {
			return 0, err
		}
		return len(b), nil // muxer died; the supervisor restarts it
	}
	return len(b), nil
}

// liveRequest is a live block's lookup: no taller than the channel's
// output, shared for the rules' reuse time.
func (s *Station) liveRequest(sourceURL string) LiveRequest {
	return LiveRequest{SourceURL: sourceURL, MaxHeight: s.cfg.Profile.Height, Reuse: s.cfg.LiveLookupReuse}
}

// prewarmLive resolves (yt-dlp) and probes an upcoming live block so the
// result is cached when the block is queued; failures are left to the
// normal path (which retries and slates).
func (s *Station) prewarmLive(ctx context.Context, b ProgramBlock) {
	if b.SourceURL == "" || s.cfg.Resolver == nil {
		return
	}
	u, err := s.cfg.Resolver.Resolve(ctx, s.liveRequest(b.SourceURL))
	if err != nil {
		s.log.Info("channel: live prewarm failed", "seq", b.Seq, "err", err.Error(), "event", "channel_live_prewarm_failed")
		return
	}
	if s.cfg.Prober != nil {
		_, _ = s.cfg.Prober.Probe(ctx, u)
	}
}

// paceMargin is how far ahead of the wall clock output may be forwarded.
const paceMargin = 50 * time.Millisecond

// paceTo blocks until timeline position pos (s since epoch) is within
// paceMargin of the wall clock.
func (s *Station) paceTo(pos float64) {
	at := s.epoch.Add(time.Duration(pos * float64(time.Second)))
	ahead := at.Sub(s.cfg.Now())
	if ahead <= paceMargin {
		return
	}
	if ahead > maxPaceAhead {
		// Blocks are queued at most Lead ahead; anything further means a
		// bogus timestamp. Don't stall the channel on it.
		return
	}
	sleepCtx(s.ctx, ahead-paceMargin/2)
}

// maxPaceAhead bounds the pacing wait (well above the feeder's Lead).
const maxPaceAhead = 15 * time.Second

func (s *Station) reached() float64 { return math.Float64frombits(s.reachedBits.Load()) }

func (s *Station) setReached(v float64) {
	for {
		old := s.reachedBits.Load()
		if v <= math.Float64frombits(old) || s.reachedBits.CompareAndSwap(old, math.Float64bits(v)) {
			return
		}
	}
}

// ptsTracker follows the PES timestamps of a block's MPEG-TS output.
// PTS is a 33-bit counter that wraps every ~26.5 h; all arithmetic is
// relative to the first PTS seen, modulo 2^33, so a block straddling the
// wrap still measures its true span.
type ptsTracker struct {
	first int64
	min   int64 // lowest PTS seen, relative to first (may be < 0: B-frames, audio)
	max   int64 // highest PTS seen, relative to first
	seen  bool
}

const (
	ptsModulus = int64(1) << 33
	ptsHalf    = ptsModulus / 2
)

// ptsDelta is (a − b) mod 2^33, mapped to (−2^32, 2^32].
func ptsDelta(a, b int64) int64 {
	d := (a - b) % ptsModulus
	if d < 0 {
		d += ptsModulus
	}
	if d > ptsHalf {
		d -= ptsModulus
	}
	return d
}

// scan reads PTS values from whole 188-byte packets; true if any found.
func (t *ptsTracker) scan(b []byte) bool {
	found := false
	for i := 0; i+tsPacket <= len(b); i += tsPacket {
		pts, ok := packetPTS(b[i : i+tsPacket])
		if !ok {
			continue
		}
		if !t.seen {
			t.first, t.seen = pts, true
		}
		rel := ptsDelta(pts, t.first)
		if rel < t.min {
			t.min = rel
		}
		if rel > t.max {
			t.max = rel
		}
		found = true
	}
	return found
}

// span is the output duration covered so far, in seconds.
func (t *ptsTracker) span() float64 {
	if !t.seen || t.max < t.min {
		return 0
	}
	return float64(t.max-t.min) / 90000
}

// packetPTS extracts the PTS of a PES packet starting in this TS packet.
func packetPTS(p []byte) (int64, bool) {
	if len(p) != tsPacket || p[0] != 0x47 || p[1]&0x40 == 0 {
		return 0, false
	}
	afc := (p[3] >> 4) & 3
	idx := 4
	if afc&2 != 0 {
		idx += 1 + int(p[4])
	}
	if afc&1 == 0 || idx+14 > len(p) {
		return 0, false
	}
	h := p[idx:]
	if h[0] != 0 || h[1] != 0 || h[2] != 1 {
		return 0, false
	}
	sid := h[3]
	if (sid < 0xC0 || sid > 0xEF) && sid != 0xBD { // audio, video or AC-3 (private 1)
		return 0, false
	}
	if h[7]&0x80 == 0 {
		return 0, false
	}
	q := h[9:14]
	pts := int64(q[0]>>1&0x07)<<30 | int64(q[1])<<22 | int64(q[2]>>1)<<15 | int64(q[3])<<7 | int64(q[4]>>1)
	return pts, true
}

// leaveStale hands a dead muxer's segments to the station's one reaper. Its unfinished
// files, which no playlist lists, go at once: a muxer that dies again and again before
// its first segment leaves nothing behind.
func (s *Station) leaveStale(now time.Time) {
	var names []string
	for _, n := range listSegments(s.dir) {
		if strings.HasSuffix(n, ".tmp") {
			_ = os.Remove(filepath.Join(s.dir, n))
			continue
		}
		names = append(names, n)
	}
	s.staleMu.Lock()
	defer s.staleMu.Unlock()
	stale := make(map[string]time.Time, len(names))
	for _, n := range names { // all on disk: those an earlier muxer left keep their time
		if stale[n] = now; !s.stale[n].IsZero() {
			stale[n] = s.stale[n]
		}
	}
	s.stale = stale
	if len(names) > 0 && !s.reaping {
		s.reaping = true
		go s.reapStaleSegments()
	}
}

// reapStaleSegments deletes the previous muxers' segments once they have left the HLS
// window, the front door's stitched one too (outrun). The new muxer never deletes files
// it didn't make.
func (s *Station) reapStaleSegments() {
	t := time.NewTicker(time.Duration(s.cfg.Profile.SegmentSeconds) * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.stopping:
			return
		case <-t.C:
		}
		if s.reapOnce(time.Now()) {
			return
		}
	}
}

// reapOnce deletes what may go now; true when nothing is left and the reaper ends. The
// count alone is not enough: a stitched playlist not polled since before a short-lived
// muxer still lists the segments of the one before it, for up to StitchIdle. So at most
// StitchIdle's worth of output, and one window, stays on disk.
func (s *Station) reapOnce(now time.Time) bool {
	idle := s.cfg.stitchIdle
	if idle <= 0 {
		idle = StitchIdle
	}
	s.staleMu.Lock()
	defer s.staleMu.Unlock()
	pl, _ := readShared(filepath.Join(s.dir, "index.m3u8"))
	names := make([]string, 0, len(s.stale))
	for n := range s.stale {
		names = append(names, n)
	}
	old, _ := outrun(listSegments(s.dir), names, s.cfg.Profile.HLSListSize+hlsDeleteThreshold)
	var due []string
	for _, n := range old {
		if now.Sub(s.stale[n]) > idle {
			due = append(due, n)
			delete(s.stale, n)
		}
	}
	for _, n := range removeUnlisted(s.dir, due, string(pl)) {
		s.stale[n] = now.Add(-idle) // still listed: looked at again next time
	}
	s.reaping = len(s.stale) > 0
	return !s.reaping
}

// outrun splits the dead muxers' segments, oldest first, into those with at least keep
// newer segments on disk and the rest. The front door's playlist (the stitcher) lists the
// last window of segments whichever muxer made them, and a station below real time takes
// longer than the window's nominal length to fill it, so the count decides, not the time.
func outrun(onDisk, names []string, keep int) (old, kept []string) {
	mine := map[string]bool{}
	for _, n := range names {
		mine[n] = true
	}
	newer := 0
	for _, n := range onDisk {
		if !mine[n] && strings.HasSuffix(n, ".ts") {
			newer++
		}
	}
	sort.Slice(names, func(i, j int) bool { return segmentNumber(names[i]) < segmentNumber(names[j]) })
	cut := max(0, min(len(names), len(names)+newer-keep))
	return names[:cut:cut], names[cut:]
}

// segmentNumber is N of seg-N.ts.
func segmentNumber(name string) int64 {
	n, _, _ := strings.Cut(strings.TrimPrefix(name, "seg-"), ".")
	v, _ := strconv.ParseInt(n, 10, 64)
	return v
}

// removeUnlisted deletes the named segment files that the playlist no
// longer references and returns those still listed.
func removeUnlisted(dir string, names []string, playlist string) []string {
	listed := map[string]bool{}
	for _, l := range strings.Split(playlist, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			listed[l] = true
		}
	}
	var keep []string
	for _, n := range names {
		if listed[n] {
			keep = append(keep, n)
			continue
		}
		_ = os.Remove(filepath.Join(dir, n))
	}
	return keep
}

// listSegments returns the HLS segment files currently in dir.
func listSegments(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && strings.HasPrefix(n, "seg-") && (strings.HasSuffix(n, ".ts") || strings.HasSuffix(n, ".ts.tmp")) {
			out = append(out, n)
		}
	}
	return out
}

// MuxerRestarts reports how many times the muxer was restarted.
func (s *Station) MuxerRestarts() int {
	s.muxMu.Lock()
	defer s.muxMu.Unlock()
	return s.restarts
}

// Stop tears the station down (non-blocking; Done closes when finished).
func (s *Station) Stop() {
	s.stopOnce.Do(func() {
		close(s.stopping)
		s.cancel()
		s.muxMu.Lock()
		m := s.mux
		s.muxMu.Unlock()
		if m != nil {
			// Kill outright: a blocked block→muxer write then fails at
			// once, and nothing waits on a wedged muxer.
			if m.cmd.Process != nil {
				_ = m.cmd.Process.Kill()
			}
			_ = m.in.Close()
		}
	})
}

// Done closes once the station has fully stopped.
func (s *Station) Done() <-chan struct{} { return s.done }

// Alive reports whether the station is running and not being stopped.
func (s *Station) Alive() bool {
	select {
	case <-s.done:
		return false
	case <-s.stopping:
		return false
	default:
		return true
	}
}

// Subscribe attaches an MPEG-TS client to the fan-out.
func (s *Station) Subscribe() (<-chan []byte, func()) { return s.hub.Subscribe() }

// PID is the muxer's process id.
func (s *Station) PID() int {
	s.muxMu.Lock()
	defer s.muxMu.Unlock()
	if s.mux != nil && s.mux.cmd.Process != nil {
		return s.mux.cmd.Process.Pid
	}
	return 0
}

// Dir is the HLS output directory.
func (s *Station) Dir() string { return s.dir }

// Epoch is the wall-clock time of timeline position 0.
func (s *Station) Epoch() time.Time { return s.epoch }

// WaitReady blocks until the live playlist lists at least one segment.
func (s *Station) WaitReady(ctx context.Context) error {
	idx := filepath.Join(s.dir, "index.m3u8")
	t := time.NewTicker(150 * time.Millisecond)
	defer t.Stop()
	for {
		if b, err := readShared(idx); err == nil && bytes.Contains(b, []byte("#EXTINF")) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.done:
			return errors.New("channel: station stopped before first segment")
		case <-t.C:
		}
	}
}

// Start begins a segment (Player): input preparation and the block
// ffmpeg run in the background, buffering output until Wait forwards it.
func (s *Station) Start(ctx context.Context, seg Segment) Playback {
	pb := &stationPlayback{s: s, seg: seg, q: newByteQueue(), result: make(chan playResult, 1)}
	go pb.produce(ctx)
	return pb
}

type playResult struct {
	complete bool
	err      error
	// minSpan: the output (s) a block read ahead must have to be complete. Its ffmpeg
	// ends before real time does, so how long it ran does not tell (0: not read ahead).
	minSpan float64
}

// stationPlayback is one block: produce() runs ffmpeg into q; Wait()
// drains q into the muxer.
type stationPlayback struct {
	s          *Station
	seg        Segment
	q          *byteQueue
	result     chan playResult
	offsetBits atomic.Uint64 // float64 bits of the block's timeline offset
	forwarding atomic.Bool   // on air: Wait forwards its output
}

func (p *stationPlayback) Wait() (bool, error) {
	seg := p.seg
	p.s.onAir.Store(&seg)
	p.forwarding.Store(true)
	tr := &ptsTracker{}
	pw := &packetWriter{w: writerFunc(func(b []byte) (int, error) {
		if tr.scan(b) {
			// Timeline position this block's output has reached.
			off := math.Float64frombits(p.offsetBits.Load())
			pos := off + tr.span()
			p.s.setReached(pos + 1.0/float64(p.s.cfg.Profile.FPS))
			// Hold queued-ahead output back to the wall clock: a block
			// started early (or a filter flushing its tail) must not push
			// the channel ahead of real time.
			p.s.paceTo(pos)
		}
		return p.s.writeMux(b)
	})}
	for first := true; ; first = false {
		b, ok := p.q.pop()
		if !ok {
			break
		}
		if jump := p.s.cfg.rejoin.normalised().jump.Seconds(); first && p.s.reached() > 0 &&
			math.Float64frombits(p.offsetBits.Load())-p.s.reached() > jump {
			p.s.rejoinMuxer()
		}
		if _, err := pw.Write(b); err != nil {
			p.q.abandon()
			break
		}
	}
	pw.Discard()
	r := <-p.result
	return r.complete && tr.span() >= r.minSpan, r.err
}

func (p *stationPlayback) produce(ctx context.Context) {
	complete, minSpan, err := p.run(ctx)
	p.q.close()
	p.result <- playResult{complete: complete, err: err, minSpan: minSpan}
}

// run produces the block's output; minSpan is playResult's.
func (p *stationPlayback) run(ctx context.Context) (complete bool, minSpan float64, err error) {
	s, seg := p.s, p.seg
	look := s.currentLook(ctx)
	in, start, err := s.blockInput(ctx, seg, look)
	defer s.removeStripFiles(in)
	if err != nil {
		s.log.Warn("channel: block unplayable", "kind", seg.Kind, "seq", seg.Block.Seq,
			"err", err.Error(), "event", "channel_block_unplayable")
		return false, 0, err
	}
	if in == nil {
		return true, 0, nil // nothing left of this segment
	}
	prof := s.cfg.Profile
	release := func(bool) {}
	if hw := prof.Encoder; hw == EncoderNVENC || hw == EncoderVideoToolbox {
		switch rel, ok := s.acquireHW(ctx, hw, in); {
		case in.Kind == "slate":
			// a still picture is never worth a GPU session
			prof.Encoder = EncoderSoftware
			in.HWDecode = false
		case ok:
			release = rel
		default:
			// every hardware session is in use (or the driver just
			// refused one): libx264 for this block; the next asks again.
			s.nvencFallbacks.Add(1)
			s.log.Info("channel: hardware encoder sessions full, block encoded by libx264", "encoder", hw,
				"seq", seg.Block.Seq, "event", "channel_nvenc_full")
			prof.Encoder = EncoderSoftware
			in.HWDecode = false
		}
	}
	s.encoderNow.Store(prof.Encoder)
	res, err := s.runBlock(ctx, prof, *in, start, p)
	if hw := prof.Encoder; err != nil && ctx.Err() == nil && (hw == EncoderNVENC || hw == EncoderVideoToolbox) &&
		res.written == 0 && !errors.Is(err, ErrSourceUnreadable) {
		// The hardware encoder can refuse a session (GeForce session cap,
		// a busy VideoToolbox, a driver hiccup): this block falls back to
		// libx264, and the gate pauses that encoder briefly for everyone.
		// (A source that stalled is no encoder's fault: not retried.)
		release(hwRefused(err))
		s.nvencFallbacks.Add(1)
		s.log.Warn("channel: hardware encoder failed, block falls back to libx264", "encoder", hw,
			"err", err.Error(), "event", "channel_nvenc_fallback")
		prof.Encoder = EncoderSoftware
		s.encoderNow.Store(prof.Encoder)
		in2, start2, err2 := s.blockInput(ctx, seg, look)
		defer s.removeStripFiles(in2)
		if err2 != nil || in2 == nil {
			return in2 == nil && err2 == nil, 0, err2
		}
		in2.HWDecode = false
		in, start = in2, start2
		res, err = s.runBlock(ctx, prof, *in2, start2, p)
	} else {
		release(false)
	}
	if err != nil && ctx.Err() == nil && !rejoins(err) { // that one is logged with its lag
		s.log.Warn("channel: block failed", "kind", seg.Kind, "seq", seg.Block.Seq,
			"err", err.Error(), "event", "channel_block_failed")
		if seg.Kind == KindLive {
			if f, ok := s.cfg.Resolver.(interface{ Forget(string) }); ok {
				f.Forget(seg.Block.SourceURL)
			}
		}
	}
	// A block whose output was cut short of the segment (slice shorter
	// than the slot) is incomplete even when ffmpeg exited cleanly.
	full := in.DurationSec >= seg.End.Sub(start).Seconds()-earlyEnd.Seconds()
	if in.ReadAheadSec > 0 {
		minSpan = in.DurationSec - earlyEnd.Seconds()
	}
	return err == nil && res.complete && full, minSpan, err
}

// hwRefused reports whether a block failed because the hardware encoder
// refused the session (no session left, no capable device), rather than
// for its input.
func hwRefused(err error) bool {
	m := strings.ToLower(errString(err))
	for _, k := range []string{"openencodesession", "nvenc", "incompatible client key", "no capable devices",
		"out of memory", "videotoolbox", "vtcompressionsession"} {
		if strings.Contains(m, k) {
			return true
		}
	}
	return false
}

// acquireHW takes a hardware-encoder slot for a block (none for a slate).
func (s *Station) acquireHW(ctx context.Context, encoder string, in *BlockInput) (func(bool), bool) {
	if in.Kind == "slate" {
		return nil, false
	}
	wait := s.cfg.NVENCWait
	if wait <= 0 {
		wait = defaultNVENCWait
	}
	return s.gate(encoder).Acquire(ctx, s.id, wait)
}

func (s *Station) gate(encoder string) *EncoderGate {
	if encoder == EncoderVideoToolbox {
		if s.cfg.VTGate != nil {
			return s.cfg.VTGate
		}
		return defaultVTGate
	}
	if s.cfg.Gate != nil {
		return s.cfg.Gate
	}
	return defaultGate
}

// Stats reports the station's encoder, muxer restarts and NVENC
// fallbacks.
func (s *Station) Stats() StationStats {
	enc, _ := s.encoderNow.Load().(string)
	if enc == "" {
		enc = s.cfg.Profile.Encoder
	}
	st := StationStats{Encoder: enc, Restarts: s.MuxerRestarts(), NVENCFallbacks: s.nvencFallbacks.Load(),
		OnAir: s.onAir.Load()}
	if r := s.reached(); r > 0 {
		st.Reached = s.epoch.Add(time.Duration(r * float64(time.Second)))
	}
	return st
}

// blockInput builds the ffmpeg input for `seg` starting now (or at the
// segment start if the timeline is slightly ahead of the clock).
func (s *Station) blockInput(ctx context.Context, seg Segment, look Look) (*BlockInput, time.Time, error) {
	now := s.cfg.Now()
	start := seg.Start
	if now.After(start) {
		start = now
	}
	// Never start before the output already reached (a previous block
	// that ran ahead of the clock and then ended short): overlapping
	// timestamps would make the muxer rewrite them. A frame or two of
	// overlap (the last audio frame) is normal and left alone.
	if r := s.epoch.Add(time.Duration(s.reached() * float64(time.Second))); r.Sub(start) > 100*time.Millisecond {
		start = r
	}
	// on the wall-clock frame grid: every slot's frames fall on the same
	// instants (story 33.4)
	start = AlignStart(start, s.cfg.Profile.FPS)
	dur := seg.End.Sub(start)
	if dur < minRemaining {
		return nil, start, nil
	}
	in := &BlockInput{DurationSec: dur.Seconds()}

	switch seg.Kind {
	case KindProgram, KindFiller, KindBumper:
		path, err := LocalInput(s.cfg.PathMap.Apply(seg.Block.Path))
		if err != nil {
			return nil, start, fmt.Errorf("%w: %v", ErrSourceUnreadable, err)
		}
		pctx, cancel := context.WithTimeout(ctx, s.sourceTimeout())
		info, err := s.cfg.Prober.Probe(pctx, path)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return nil, start, ctx.Err()
			}
			return nil, start, fmt.Errorf("%w: probe %s: %v", ErrSourceUnreadable, path, err)
		}
		seekMS := seg.SeekMS + int(start.Sub(seg.Start)/time.Millisecond)
		if b := seg.Block; b.SourceDurationMS > 0 {
			remain := time.Duration(b.SourceOffsetMS+b.SourceDurationMS-seekMS) * time.Millisecond
			if remain+earlyEnd < dur {
				if remain < minRemaining {
					return nil, start, errors.New("source slice exhausted")
				}
				in.DurationSec = remain.Seconds() // rest is slate-filled
			}
		}
		in.Kind = "file"
		in.Source = path
		if s.cfg.Profile.ReadAhead && !now.Before(seg.Start) {
			// begins at now (a station just started, a stall): behind the clock by
			// the time its file takes to open unless it may catch that up
			in.ReadAheadSec = lateReadAhead.Seconds()
		}
		in.SeekSec = float64(seekMS) / 1000
		in.HasVideo, in.HasAudio = info.HasVideo, info.HasAudio
		in.HWDecode = s.cfg.Profile.Encoder == EncoderNVENC || s.cfg.Profile.Encoder == EncoderVideoToolbox
		s.applyLook(ctx, in, look, seg.Kind)
	case KindLive:
		u, err := s.cfg.Resolver.Resolve(ctx, s.liveRequest(seg.Block.SourceURL))
		if err != nil {
			return nil, start, fmt.Errorf("resolve live: %w", err)
		}
		if !IsStreamURL(u) {
			return nil, start, fmt.Errorf("live: refusing source %q", redactURL(u))
		}
		info, err := s.cfg.Prober.Probe(ctx, u)
		if err != nil {
			return nil, start, fmt.Errorf("probe live: %w", err)
		}
		// Resolving/probing took time: recompute the remaining span.
		if t := s.cfg.Now(); t.After(start) {
			start = AlignStart(t, s.cfg.Profile.FPS)
			in.DurationSec = seg.End.Sub(start).Seconds()
			if seg.End.Sub(start) < minRemaining {
				return nil, start, nil
			}
		}
		in.Kind = "live"
		in.Source = u
		in.HasVideo, in.HasAudio = info.HasVideo, info.HasAudio
		s.applyLook(ctx, in, look, seg.Kind)
	default:
		in.Kind = "slate"
		if p := s.localAsset(ctx, AssetKindLoading, look.LoadingPath); p != "" {
			in.SlateImage = p
		} else if p := s.localAsset(ctx, AssetKindLogo, look.LogoPath); p != "" {
			in.SlateLogo = p
		}
		if seg.Message != "" {
			in.SlateText = seg.Message
			in.FontFile = s.cfg.FontFile
		}
	}
	s.attachStrip(ctx, in, seg, look, start)
	return in, start, nil
}

// attachStrip adds the channel strip to a block when the channel shows one
// and this ffmpeg can shape its text.
func (s *Station) attachStrip(ctx context.Context, in *BlockInput, seg Segment, look Look, start time.Time) {
	if s.cfg.StripDefaults == nil || in == nil {
		return
	}
	st, _ := ApplyStripRules(s.cfg.StripDefaults(ctx), look.Strip, true)
	if !st.Enabled {
		return
	}
	font := FindStripFont(st.FontFile)
	if ok, why := TextShaping(ctx, s.cfg.FFmpeg, font); !ok {
		s.stripOnce.Do(func() {
			s.stripWarned = why
			s.log.Warn("channel: strip skipped", "why", why, "event", "channel_strip_unavailable")
		})
		return
	}
	offset := float64(seg.SeekMS)/1000 + start.Sub(seg.Start).Seconds()
	key := fmt.Sprintf("strip-%d-%d", seg.Block.Seq, start.UnixMilli())
	si, files, err := BuildStrip(s.cfg.Profile, st, font, look.Name, seg, start,
		time.Duration(in.DurationSec*float64(time.Second)), offset, filepath.Join(s.dir, "strip"), key)
	if err != nil {
		for _, f := range files {
			_ = os.Remove(f)
		}
		s.log.Warn("channel: strip files", "err", err.Error(), "event", "channel_strip_failed")
		return
	}
	if si != nil {
		in.Strip = si
		in.stripFiles = files
	}
}

// removeStripFiles deletes a finished block's strip files.
func (s *Station) removeStripFiles(in *BlockInput) {
	if in == nil {
		return
	}
	for _, f := range in.stripFiles {
		_ = os.Remove(f)
	}
}

// applyLook sets a block's watermark and loudness. The watermark stays off
// filler and bumper blocks when the look says so (dizqueTV's
// disableFillerOverlay): programmes and live broadcasts always carry it.
func (s *Station) applyLook(ctx context.Context, in *BlockInput, look Look, kind string) {
	skip := look.WatermarkSkipFiller && (kind == KindFiller || kind == KindBumper)
	if wm := look.Watermark; wm != nil && !skip {
		if p := s.localAsset(ctx, AssetKindWatermark, wm.Path); p != "" {
			w := *wm
			w.Path = p
			in.Watermark = &w
		}
	}
	ln := look.Loudnorm
	in.Loudnorm = &ln
}

// localAsset maps a look/logo path and returns it if it exists (URLs are
// passed through for ffmpeg to fetch). With an AssetResolver (a cluster
// node) the file comes from its cache of the home's art.
func (s *Station) localAsset(ctx context.Context, kind, p string) string {
	if p == "" {
		return ""
	}
	if strings.Contains(p, "://") {
		if isHTTP(p) {
			return p
		}
		return "" // no file:, concat:, udp: … from look/logo values
	}
	m := s.cfg.PathMap.Apply(p)
	if s.cfg.Assets != nil {
		m = s.cfg.Assets.Asset(ctx, s.id, kind, p)
		if m == "" {
			return ""
		}
	}
	if fi, err := os.Stat(m); err == nil && !fi.IsDir() {
		if in, err := LocalInput(m); err == nil {
			return in
		}
	}
	return ""
}

func (s *Station) currentLook(ctx context.Context) Look {
	s.lookMu.Lock()
	defer s.lookMu.Unlock()
	if !s.lookAt.IsZero() && time.Since(s.lookAt) < lookTTL {
		return s.look
	}
	lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	l, err := s.cfg.Repo.Look(lctx, s.id)
	if err != nil {
		if s.lookAt.IsZero() {
			s.look = DefaultLook()
		}
		return s.look
	}
	s.look, s.lookAt = l, time.Now()
	return l
}

// blockResult is the outcome of one block ffmpeg run.
type blockResult struct {
	written  int64
	complete bool // ran (about) its whole duration
}

// lookaheadAllowance is how much earlier than real time a block may end
// because filters with look-ahead (loudnorm ≈ 3 s) flush their tail at
// EOF faster than real time (speechnorm has none), or because its input is read
// ahead (ReadAheadSec; its output's length is then checked too, playResult.minSpan).
func lookaheadAllowance(in BlockInput) float64 {
	a := earlyEnd.Seconds() + in.ReadAheadSec
	if in.Loudnorm != nil && in.Loudnorm.Enabled && in.Loudnorm.HasLookahead() && in.HasAudio {
		a += 3.5
	}
	return a
}

func (s *Station) runBlock(ctx context.Context, prof OutputProfile, in BlockInput, start time.Time, pb *stationPlayback) (blockResult, error) {
	// The block's timestamps are its timeline position: a block started
	// ahead of its boundary begins exactly where the previous one ends.
	// (pacing is relative to the station's epoch; the timestamps are the
	// wall clock's, story 33.4)
	rel := start.Sub(s.epoch).Seconds()
	pb.offsetBits.Store(math.Float64bits(rel))
	in.TSOffsetTicks = TSOffsetTicks(start)
	in.TSOffsetSec = float64(in.TSOffsetTicks) / 90000
	in.WallStart = start
	q := pb.q
	args := BlockArgs(prof, in)

	cmd := exec.CommandContext(ctx, s.cfg.FFmpeg, args...)
	procattr.Tie(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return blockResult{}, err
	}
	tail := &tailBuffer{max: 4096}
	cmd.Stderr = io.MultiWriter(tail, logWriter{s})
	s.logf("%s %s src=%q dur=%.3f off=%.3f enc=%s\n",
		time.Now().Format(time.RFC3339), in.Kind, in.Source, in.DurationSec, in.TSOffsetSec, prof.Encoder)
	launched, launchedWall := time.Now(), s.cfg.Now().Round(0)
	if err := cmd.Start(); err != nil {
		return blockResult{}, err
	}
	// A source that stops answering (a share hanging mid-read) would hold the
	// block, and its encoder session, for good: the watchdog ends it.
	var outputs atomic.Int64
	var stalled atomic.Bool
	readDone := make(chan struct{})
	if stall := s.cfg.SourceStall; stall > 0 {
		go stallWatch(stall, &outputs, readDone, func() {
			stalled.Store(true)
			_ = cmd.Process.Kill()
			_ = stdout.Close() // unblocks the read even if the process cannot die yet
		})
	}
	// Buffer the output so ffmpeg's -re clock never stalls on the reader
	// (a block started ahead of its boundary queues up here).
	var written int64
	// How far behind the clock this block's own output is (rejoin.go): only a file can
	// be joined again further on.
	limits := s.cfg.rejoin.normalised()
	watch := lagWatch{limits: limits}
	made := &ptsTracker{}
	scan := &packetWriter{w: writerFunc(func(b []byte) (int, error) { made.scan(b); return len(b), nil })}
	var rejoin error // why the block ends early to go on at now
	buf := make([]byte, 64*1024)
	for {
		n, rerr := stdout.Read(buf)
		if n > 0 {
			outputs.Add(1)
			written += int64(n)
			if !q.push(buf[:n]) {
				_ = cmd.Process.Kill() // abandoned (station stopping)
			}
			if in.Kind == "file" && rejoin == nil {
				_, _ = scan.Write(buf[:n])
				ran, output := time.Since(launched), time.Duration(made.span()*float64(time.Second))
				now := s.cfg.Now().Round(0)
				lag := now.Sub(start) - output
				step := now.Sub(launchedWall) - ran // what the wall clock moved by itself
				rate, losing := watch.observe(ran, output)
				switch {
				case lag <= limits.behind || !pb.forwarding.Load():
				case lag-step <= limits.behind:
					// The clock was set forward, or the machine slept: the encode is
					// healthy, the schedule moved. Go to its place there, once.
					if s.clockRejoins.take(time.Now(), limits.every) {
						rejoin = errClockMoved
						s.log.Info("channel: the clock moved forward; rejoining the schedule at now", "kind", pb.seg.Kind,
							"seq", pb.seg.Block.Seq, "moved_sec", math.Round(step.Seconds()*10)/10,
							"event", "channel_clock_moved")
						_ = cmd.Process.Kill()
					}
				case losing && s.rejoins.take(time.Now(), limits.every):
					rejoin = ErrFellBehind
					s.log.Warn("channel: fell behind the clock; rejoining the schedule at now", "kind", pb.seg.Kind,
						"seq", pb.seg.Block.Seq, "behind_sec", math.Round(lag.Seconds()*10)/10,
						"rate", math.Round(rate*100)/100, "event", "channel_fell_behind")
					_ = cmd.Process.Kill()
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	close(readDone)
	if stalled.Load() {
		// A process stuck in a read of a hung share dies only when the read
		// returns: it is not waited for longer than the stall itself.
		waitWithin(cmd, s.cfg.SourceStall)
		s.logf("  stalled elapsed=%.3f bytes=%d\n", time.Since(launched).Seconds(), written)
		err := fmt.Errorf("no output for %s", s.cfg.SourceStall)
		if in.Kind == "file" {
			err = fmt.Errorf("%w: %s: %v", ErrSourceUnreadable, in.Source, err)
		}
		return blockResult{written: written}, err
	}
	waitErr := cmd.Wait()

	elapsed := time.Since(launched).Seconds()
	s.logf("  done elapsed=%.3f bytes=%d err=%v\n", elapsed, written, waitErr)
	res := blockResult{written: written}
	if rejoin != nil {
		return res, rejoin
	}
	if waitErr == nil && elapsed >= in.DurationSec-lookaheadAllowance(in) {
		res.complete = true
	}
	if waitErr != nil {
		if msg := strings.TrimSpace(tail.String()); msg != "" {
			return res, fmt.Errorf("%w: %s", waitErr, lastLines(msg, 3))
		}
		return res, waitErr
	}
	return res, nil
}

// stallWatch calls stop once outputs (it changes with every output) has stayed the same
// for stall, unless done closes first. It counts its own ticks, not the time between two
// instants: a wall clock set forward or a machine that slept is one late tick, no silence.
func stallWatch(stall time.Duration, outputs *atomic.Int64, done <-chan struct{}, stop func()) {
	const ticks = 4
	t := time.NewTicker(stall / ticks)
	defer t.Stop()
	last, silent := outputs.Load(), 0
	for {
		select {
		case <-done:
			return
		case <-t.C:
			if n := outputs.Load(); n != last {
				last, silent = n, 0
				continue
			}
			if silent++; silent >= ticks {
				stop()
				return
			}
		}
	}
}

// waitWithin reaps cmd in the background and waits for it at most d.
func waitWithin(cmd *exec.Cmd, d time.Duration) {
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}

func (s *Station) logf(format string, a ...any) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	if s.blockLog != nil {
		fmt.Fprintf(s.blockLog, format, a...)
	}
}

type logWriter struct{ s *Station }

func (l logWriter) Write(b []byte) (int, error) {
	l.s.logMu.Lock()
	defer l.s.logMu.Unlock()
	if l.s.blockLog != nil {
		_, _ = l.s.blockLog.Write(b)
	}
	return len(b), nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// byteQueue is an unbounded FIFO of byte chunks between a block's ffmpeg
// reader and the forwarder.
type byteQueue struct {
	mu        sync.Mutex
	cond      *sync.Cond
	chunks    [][]byte
	closed    bool
	abandoned bool
}

func newByteQueue() *byteQueue {
	q := &byteQueue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

// push appends a copy; false once the consumer abandoned the queue.
func (q *byteQueue) push(b []byte) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.abandoned {
		return false
	}
	q.chunks = append(q.chunks, append([]byte(nil), b...))
	q.cond.Signal()
	return true
}

func (q *byteQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
}

func (q *byteQueue) abandon() {
	q.mu.Lock()
	q.abandoned = true
	q.chunks = nil
	q.cond.Broadcast()
	q.mu.Unlock()
}

// pop blocks for the next chunk; ok=false when closed and drained.
func (q *byteQueue) pop() ([]byte, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.chunks) == 0 && !q.closed && !q.abandoned {
		q.cond.Wait()
	}
	if len(q.chunks) == 0 {
		return nil, false
	}
	b := q.chunks[0]
	q.chunks[0] = nil
	q.chunks = q.chunks[1:]
	return b, true
}

// tailBuffer keeps the last `max` bytes written (ffmpeg stderr tail).
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tailBuffer) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(b), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

func lastLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// resetDir empties a station's output dir (stale segments from a past
// run would otherwise be served).
func resetDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".part"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// readShared reads a whole file opened with delete/rename sharing.
func readShared(path string) ([]byte, error) {
	f, err := openShared(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
