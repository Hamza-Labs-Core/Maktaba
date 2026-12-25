package handlers

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/ffmpeg"
	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/session"
)

// A grid session's rendition playlist (session.Row.Grid): the whole video as
// a VOD playlist from the first load, every segment of the grid listed with
// the duration ffmpeg writes for it, so a player shows the video's length and
// seeks anywhere at once (a growing EVENT playlist reads as live: its length
// only what is transcoded so far). The playlist is the same whatever the
// transcode has written, from its first segment to its end; a segment not
// written yet is waited for, or written there (ServeSegment, AwaitSegment).

// gridPlaylist is the rendition playlist of a video durationSec long at fps
// frames a second (0: unknown), in segments ("fmp4": seg-N.m4s after
// init.mp4; else seg-N.ts).
func gridPlaylist(durationSec, fps float64, segments string) []byte {
	durations := ffmpeg.GridDurations(durationSec, fps)
	target := 1
	for _, d := range durations {
		target = max(target, int(math.Round(d)))
	}
	version, ext := 6, "ts"
	if segments == ffmpeg.SegmentsFMP4 {
		version, ext = 7, "m4s"
	}
	out := fmt.Appendf(nil, "#EXTM3U\n#EXT-X-VERSION:%d\n#EXT-X-TARGETDURATION:%d\n"+
		"#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n", version, target)
	if ext == "m4s" {
		out = append(out, "#EXT-X-MAP:URI=\"init.mp4\"\n"...)
	}
	for i, d := range durations {
		out = fmt.Appendf(out, "#EXTINF:%.6f,\nseg-%d.%s\n", d, i, ext)
	}
	return append(out, "#EXT-X-ENDLIST\n"...)
}

// gridSegmentName is a grid session's segment file name: its rung's folder
// (v<rung>) and the segment's number.
var (
	gridRendition   = regexp.MustCompile(`^v(\d{1,3})$`)
	gridSegmentName = regexp.MustCompile(`^seg-(\d{1,9})\.(?:ts|m4s)$`)
)

// gridSegment is the rung and segment number a grid session's segment request
// names; false for anything else (init.mp4, a DASH chunk).
func gridSegment(rendition, segment string) (rung, seg int, ok bool) {
	r := gridRendition.FindStringSubmatch(rendition)
	m := gridSegmentName.FindStringSubmatch(segment)
	if r == nil || m == nil {
		return 0, 0, false
	}
	rung, err1 := strconv.Atoi(r[1])
	seg, err2 := strconv.Atoi(m[1])
	return rung, seg, err1 == nil && err2 == nil
}

// SegmentAwaiter is a grid transcode (ffmpeg.Handle): it has a segment
// written, waiting for it or starting its transcode again there.
type SegmentAwaiter interface {
	AwaitSegment(ctx context.Context, rung, seg int, wait time.Duration) bool
}

// defaultSegmentWait is ManifestHandler.SegmentWait's default.
const defaultSegmentWait = 30 * time.Second

// awaitGridSegment waits (SegmentWait at most) for a grid session's segment
// that is not on disk: true once it is.
func (h *ManifestHandler) awaitGridSegment(ctx context.Context, row *session.Row, rendition, segment string) bool {
	if row == nil || !row.Grid() {
		return false
	}
	a, ok := row.Transcoder.(SegmentAwaiter)
	if !ok {
		return false
	}
	rung, seg, ok := gridSegment(rendition, segment)
	if !ok {
		return false
	}
	wait := h.SegmentWait
	if wait <= 0 {
		wait = defaultSegmentWait
	}
	return a.AwaitSegment(ctx, rung, seg, wait)
}
