package ffmpeg

import (
	"math"
	"strconv"
)

// The segment grid of an HLS transcode whose video's length is known.
//
// Every rung has a key frame at the first frame at or after each multiple of
// segmentSeconds (rungArgs), and ffmpeg's HLS muxer cuts there: segment i of
// the video always holds the frames from GridBoundary(i) to GridBoundary(i+1),
// whichever run of ffmpeg wrote it. So the whole playlist is known before a
// frame is encoded (handlers serve it as a VOD playlist from the first load),
// and a transcode can start again at any segment (-ss, -start_number,
// -output_ts_offset) and write the same segments, with the same timestamps,
// as a run from the start would have.

// gridTail is the shortest last segment the grid lists: a shorter remainder of
// the catalogue's length goes into the segment before it (the video stream may
// end a little before the container's length, and ffmpeg then writes no
// segment for it).
const gridTail = 1.0

// GridTSShift is how far (seconds) a grid transcode's timestamps sit after the
// video's own times, beyond the muxer's own start (MPEG-TS 1.4 s): with every
// timestamp positive, no run's are moved (avoid_negative_ts moves a run from
// the start by the encoder's B-frame delay, a run from a later segment not),
// so the runs' segments join without a jump.
const GridTSShift = 1

// GridSegments is how many segments the grid of a video durationSec long has
// (0: no length known).
func GridSegments(durationSec float64) int {
	if durationSec <= 0 || math.IsNaN(durationSec) || math.IsInf(durationSec, 0) {
		return 0
	}
	n := int(math.Floor(durationSec / segmentSeconds))
	if rem := durationSec - float64(n*segmentSeconds); rem >= gridTail || n == 0 {
		n++
	}
	return n
}

// GridBoundary is the video time (seconds) segment i of the grid starts at:
// the first frame at or after i×segmentSeconds of a video at fps frames a
// second (the multiple itself when the rate is not known).
func GridBoundary(i int, fps float64) float64 {
	at := float64(i * segmentSeconds)
	if i <= 0 || fps <= 0 || math.IsNaN(fps) || math.IsInf(fps, 0) {
		return at
	}
	// a hair under the multiple, so a frame exactly on it (25 fps) is that frame
	return math.Ceil(at*fps-1e-6) / fps
}

// GridDurations are the grid's segment durations, as ffmpeg writes them in
// its playlist (the frames from one boundary to the next); the last one runs
// to the video's end.
func GridDurations(durationSec, fps float64) []float64 {
	n := GridSegments(durationSec)
	out := make([]float64, n)
	for i := range out {
		end := durationSec
		if i < n-1 {
			end = GridBoundary(i+1, fps)
		}
		out[i] = math.Max(end-GridBoundary(i, fps), 0.001)
	}
	return out
}

// GridRun is a grid transcode's run: segments From to To-1 (To: the grid's
// end, or the next segment already written), on a video at FPS frames a
// second (0: unknown).
type GridRun struct {
	From, To int
	// Segments is the grid's segment count (GridSegments).
	Segments int
	FPS      float64
}

// offset is where the run's first frame sits in the video (GridBoundary).
func (g GridRun) offset() float64 { return GridBoundary(g.From, g.FPS) }

// keyFrames is the run's -force_key_frames: a key frame at each grid boundary,
// read from the run's own clock (its first frame at 0).
func (g GridRun) keyFrames() string {
	delta := g.offset() - float64(g.From*segmentSeconds)
	if delta <= 0 {
		return "expr:gte(t,n_forced*" + itoa(segmentSeconds) + ")"
	}
	return "expr:gte(t,n_forced*" + itoa(segmentSeconds) + "-" + seconds(delta) + ")"
}

// length is the run's -t: up to, not including, the frame its next segment
// starts with (0: to the video's end).
func (g GridRun) length() float64 {
	if g.To <= 0 || g.To >= g.Segments {
		return 0
	}
	half := 0.0005
	if g.FPS > 0 {
		half = 0.5 / g.FPS
	}
	return GridBoundary(g.To, g.FPS) - g.offset() - half
}

// seconds formats s for ffmpeg's time options (microseconds at most).
func seconds(s float64) string { return strconv.FormatFloat(s, 'f', 6, 64) }
