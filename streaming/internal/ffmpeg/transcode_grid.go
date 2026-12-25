package ffmpeg

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// A grid transcode's runs (grid.go). The session's playlist lists the whole
// video from the first load, so a player asks for any segment: one the run
// writes soon is waited for, one far from it starts the transcode again there
// (the run before it stopped; the session, its slot and its folder kept). A
// run that reaches the video's end, or the next segment already written, goes
// on with the first segment still missing, so the transcode is over only once
// every segment is written, as a single run from the start would be.

// nearSegments is how far past what the run has written a segment may be for
// a player's request to wait for it rather than start the run again there:
// the run gets there in about as long as a restart takes to write its first
// segment.
const nearSegments = 3

// segmentPoll is how often a request waiting for a segment looks for it.
const segmentPoll = 100 * time.Millisecond

// restartExitWait bounds the wait for a stopped run's encoder to exit (and
// give back its hardware sessions) before the next run starts.
const restartExitWait = 15 * time.Second

// handleGrid is a grid transcode's state: its fields under Handle.mu, its runs
// started one at a time (restartMu).
type handleGrid struct {
	segments int // the grid's segment count
	// limit: the segments there are to write (segments, less those past the
	// stream's real end: the catalogue's length can run past the video's last
	// frame, and a run from there exits 0 having written nothing)
	limit int
	fps   float64 // the video's frame rate (0: unknown)
	dir   string  // the session's folder (each rung's in v<rung>)
	ext   string  // the segments' extension ("ts", "m4s")
	rungs int

	restartMu sync.Mutex
	run       GridRun       // the run now
	job       Job           // its job
	hw        string        // its encoder verdict
	gen       int           // bumped by each restart: a run's exit after one is not the transcode's
	done      chan struct{} // closes once the run's encoder exited and gave its sessions back
	rerun     func(job Job, hw string) error
	log       *slog.Logger

	headMu sync.Mutex
	heads  map[int]gridHead // per rung: how far the run's segments are written
}

// gridHead is how far a run (from its first segment) has written a rung.
type gridHead struct{ from, head int }

// gridStarted records a run of job just started for hw (its encoder's exit
// closes done), and returns the restart count it belongs to (0: no grid).
func (h *Handle) gridStarted(job Job, hw string, done chan struct{}) int {
	if h.grid == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.grid.job, h.grid.hw, h.grid.done = job, hw, done
	return h.grid.gen
}

// superseded reports whether a restart replaced the run started at gen.
func (h *Handle) superseded(gen int) bool {
	if h.grid == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.grid.gen != gen
}

// written reports whether segment seg of rung is on disk, whole (a run writes
// each one under another name until it is done: temp_file).
func (g *handleGrid) written(rung, seg int) bool {
	_, err := os.Stat(filepath.Join(g.dir, "v"+strconv.Itoa(rung), "seg-"+strconv.Itoa(seg)+"."+g.ext))
	return err == nil
}

// writtenAll reports whether segment seg of every rung is on disk.
func (g *handleGrid) writtenAll(seg int) bool {
	for r := 0; r < g.rungs; r++ {
		if !g.written(r, seg) {
			return false
		}
	}
	return true
}

// nextWritten is the first segment after seg every rung has (the grid's end
// when none): a run from seg stops there.
func (g *handleGrid) nextWritten(seg int) int {
	for i := seg + 1; i < g.segments; i++ {
		if g.writtenAll(i) {
			return i
		}
	}
	return g.segments
}

// firstMissing is the first segment some rung lacks, looking from seg on and
// then from the start; false when every segment is written.
func (g *handleGrid) firstMissing(seg, limit int) (int, bool) {
	if limit <= 0 {
		return 0, false
	}
	for k := 0; k < limit; k++ {
		if i := (seg + k) % limit; !g.writtenAll(i) {
			return i, true
		}
	}
	return 0, false
}

// head is the last segment of rung the run from `from` has written in a row
// (from-1: none yet), up to `to`.
func (g *handleGrid) head(rung, from, to int) int {
	g.headMu.Lock()
	defer g.headMu.Unlock()
	i := from
	if c, ok := g.heads[rung]; ok && c.from == from && c.head >= from {
		i = c.head + 1
	}
	for i < to && g.written(rung, i) {
		i++
	}
	g.heads[rung] = gridHead{from: from, head: i - 1}
	return i - 1
}

// coming reports whether segment seg of rung is the running run's to write
// soon (within nearSegments of what it has written).
func (h *Handle) coming(rung, seg int) bool {
	g := h.grid
	h.mu.Lock()
	run, over := g.run, h.ended || h.stopped
	h.mu.Unlock()
	if over || seg < run.From || seg >= run.To {
		return false
	}
	return seg <= g.head(rung, run.From, run.To)+nearSegments
}

// Grid reports whether the transcode runs on the video's segment grid.
func (h *Handle) Grid() bool { return h != nil && h.grid != nil }

// Reaches reports whether a viewer at segment seg is served by the transcode
// without a restart: the segment is written, or the run writes it within
// slack segments of what it has written. Always true without a grid.
func (h *Handle) Reaches(seg, slack int) bool {
	if h == nil || h.grid == nil {
		return true
	}
	g := h.grid
	if seg < 0 || seg >= g.segments {
		return false
	}
	if g.written(0, seg) {
		return true
	}
	h.mu.Lock()
	run, over := g.run, h.ended || h.stopped
	h.mu.Unlock()
	return !over && seg >= run.From && seg < run.To && seg <= g.head(0, run.From, run.To)+slack
}

// AwaitSegment has segment seg of rung (v<rung>) written, waiting up to wait
// for it: true once it is on disk. A segment the run writes soon is waited
// for; one far from it (a seek) starts the transcode again at it, once. False
// at once without a grid, for a segment outside it, or once the transcode is
// over (stopped or failed: the playlist's reload answers 410).
func (h *Handle) AwaitSegment(ctx context.Context, rung, seg int, wait time.Duration) bool {
	if h == nil || h.grid == nil {
		return false
	}
	g := h.grid
	h.mu.Lock()
	limit := g.limit
	h.mu.Unlock()
	if seg < 0 || seg >= limit || rung < 0 || rung >= g.rungs {
		return false
	}
	deadline := time.Now().Add(wait)
	asked := false
	for {
		if g.written(rung, seg) {
			return true
		}
		if h.Ended() || h.isStopped() {
			return false
		}
		if !asked && !h.coming(rung, seg) {
			asked = true
			if err := h.restartAt(seg, rung); err != nil {
				return false
			}
		}
		if !time.Now().Before(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(segmentPoll):
		}
	}
}

// errNoRestart: the transcode is over (or has no grid); no run starts again.
var errNoRestart = errors.New("ffmpeg: the transcode is over")

// restartAt stops the run and starts one at segment seg (asked for by rung),
// up to the next segment already written. Nothing happens when, by the time
// the restarts before it are done, the running run writes seg soon.
func (h *Handle) restartAt(seg, rung int) error {
	g := h.grid
	g.restartMu.Lock()
	defer g.restartMu.Unlock()
	if g.written(rung, seg) || h.coming(rung, seg) {
		return nil
	}
	h.mu.Lock()
	if h.stopped || h.ended {
		h.mu.Unlock()
		return errNoRestart
	}
	g.gen++
	h.restarting = true // still active: the session keeps its transcode
	cancel, done, job, hw, was := h.procCancel, g.done, g.job, g.hw, g.run
	h.mu.Unlock()
	if cancel != nil {
		cancel() // SIGKILL (the run's context): its segment in progress is never renamed into place
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(restartExitWait):
		}
	}
	run := GridRun{From: seg, To: g.nextWritten(seg), Segments: g.segments, FPS: g.fps}
	h.mu.Lock()
	g.run = run
	h.mu.Unlock()
	g.log.Info("vod transcode started again at a segment asked for", "session_id", job.SessionID,
		"segment", seg, "to_segment", run.To, "from_segment", was.From, "event", "vod_transcode_restarted")
	job.grid = &run
	if err := g.rerun(job, hw); err != nil {
		h.mu.Lock()
		h.restarting = false
		h.mu.Unlock()
		g.log.Error("vod transcode did not start again", "session_id", job.SessionID, "segment", seg,
			"err", err.Error(), "event", "vod_transcode_restart_failed")
		h.exited(err)
		return err
	}
	return nil
}

// nextGridRun starts the run for the first segment still missing after job's
// run (which finished its part): false when every segment is written (the
// transcode is done). Called with the grid's restartMu held.
func (e *execRunner) nextGridRun(h *Handle, job Job, hw string) bool {
	g := h.grid
	h.mu.Lock()
	if !g.writtenAll(job.grid.From) && job.grid.From < g.limit {
		// a clean exit with its first segment unwritten: the stream ends before
		// it (the catalogue's length runs past the last frame)
		g.limit = job.grid.From
		e.logger().Info("vod transcode: the stream ends before the length it was listed with",
			"session_id", job.SessionID, "segments", g.segments, "written_to", g.limit, "event", "vod_transcode_short_stream")
	}
	limit := g.limit
	h.mu.Unlock()
	seg, ok := g.firstMissing(job.grid.To%max(limit, 1), limit)
	if !ok {
		return false
	}
	run := GridRun{From: seg, To: g.nextWritten(seg), Segments: g.segments, FPS: g.fps}
	h.mu.Lock()
	if h.stopped {
		h.mu.Unlock()
		return false
	}
	g.run = run
	h.restarting = true
	h.mu.Unlock()
	e.logger().Info("vod transcode goes on with a segment still missing", "session_id", job.SessionID,
		"segment", seg, "to_segment", run.To, "event", "vod_transcode_fills")
	next := job
	next.grid = &run
	if err := e.run(context.Background(), h, next, hw); err != nil {
		h.mu.Lock()
		h.restarting = false
		h.mu.Unlock()
		e.logger().Error("vod transcode did not go on", "session_id", job.SessionID,
			"err", err.Error(), "event", "vod_transcode_fill_failed")
		h.exited(err)
	}
	return true
}
