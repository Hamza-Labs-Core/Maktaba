package handlers

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/cache"
	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/ffmpeg"
	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/session"
)

// A grid session's playlist is the whole video as VOD: ffmpeg's durations,
// every segment to the end, ENDLIST; fMP4 with its init segment.
func TestGridPlaylist(t *testing.T) {
	ts := string(gridPlaylist(40.04, 24000.0/1001, ""))
	want := "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:6\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n" +
		"#EXT-X-INDEPENDENT-SEGMENTS\n#EXTINF:6.006000,\nseg-0.ts\n"
	if !strings.HasPrefix(ts, want) || !strings.HasSuffix(ts, "#EXTINF:4.004000,\nseg-6.ts\n#EXT-X-ENDLIST\n") ||
		strings.Count(ts, "#EXTINF:") != 7 {
		t.Fatalf("TS playlist:\n%s", ts)
	}
	mp4 := string(gridPlaylist(12.5, 0, ffmpeg.SegmentsFMP4))
	if !strings.Contains(mp4, "#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:7\n") ||
		!strings.Contains(mp4, "#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:6.000000,\nseg-0.m4s\n#EXTINF:6.500000,\nseg-1.m4s\n#EXT-X-ENDLIST\n") {
		t.Fatalf("fMP4 playlist:\n%s", mp4)
	}
	for _, c := range []struct {
		rendition, segment string
		rung, seg          int
		ok                 bool
	}{
		{"v0", "seg-12.ts", 0, 12, true}, {"v2", "seg-0.m4s", 2, 0, true},
		{"v0", "init.mp4", 0, 0, false}, {"subs-en", "seg-1.ts", 0, 0, false}, {"v0", "seg-1.ts.tmp", 0, 0, false},
	} {
		rung, seg, ok := gridSegment(c.rendition, c.segment)
		if ok != c.ok || (ok && (rung != c.rung || seg != c.seg)) {
			t.Errorf("gridSegment(%q, %q) = %d, %d, %v", c.rendition, c.segment, rung, seg, ok)
		}
	}
}

// awaitTranscode is a grid session's transcode: AwaitSegment writes the
// segment (write) or not, and records what it was asked.
type awaitTranscode struct {
	fakeTranscode
	dir   string
	write bool
	asked []string
}

func (a *awaitTranscode) AwaitSegment(_ context.Context, rung, seg int, _ time.Duration) bool {
	name := filepath.Join(a.dir, "v"+string(rune('0'+rung)), "seg-"+string(rune('0'+seg))+".ts")
	a.asked = append(a.asked, filepath.Base(filepath.Dir(name))+"/"+filepath.Base(name))
	if !a.write {
		return false
	}
	return os.WriteFile(name, []byte("late"), 0o644) == nil
}

func gridSession(t *testing.T, tr session.Transcoder, startSec int) (*ManifestHandler, *chi.Mux, uuid.UUID, string) {
	t.Helper()
	layout := cache.New(t.TempDir())
	_ = layout.EnsureTiers()
	id := uuid.New()
	dir := layout.HLSDir(id.String())
	_ = os.MkdirAll(filepath.Join(dir, "v0"), 0o755)
	if a, ok := tr.(*awaitTranscode); ok {
		a.dir = dir
	}
	h := &ManifestHandler{Sessions: &fakeSessionStore{rows: map[uuid.UUID]*session.Row{id: {
		ID: id, Format: session.FormatHLS, Mode: session.ModeTranscode, Transcoder: tr,
		StartSec: startSec, DurationSec: 40.04, FPS: 24000.0 / 1001,
	}}}, Layout: layout}
	r := chi.NewRouter()
	r.With(injectSubject(id.String())).Get("/stream/{session_id}/{rendition}/index.m3u8", h.ServeRenditionIndex)
	r.With(injectSubject(id.String())).Get("/stream/{session_id}/{rendition}/{segment}", h.ServeSegment)
	return h, r, id, dir
}

// A grid session's rendition playlist is the grid's, signed, from the moment
// ffmpeg's first segment is there: no gaps and no EXT-X-START for a session
// opened at a position, the same before and after the transcode finishes.
func TestManifestHandler_GridRenditionIndex(t *testing.T) {
	tr := &awaitTranscode{fakeTranscode: fakeTranscode{active: true}}
	_, r, id, dir := gridSession(t, tr, 20)
	// ffmpeg's own playlist of a run from segment 3: one segment so far
	own := "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:6\n#EXT-X-MEDIA-SEQUENCE:3\n#EXT-X-PLAYLIST-TYPE:EVENT\n" +
		"#EXTINF:6.006000,\nseg-3.ts\n"
	if err := os.WriteFile(filepath.Join(dir, "v0", "index.m3u8"), []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	get := func() string {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/stream/"+id.String()+"/v0/index.m3u8?sig=tok", nil))
		if rec.Code != 200 {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	running := get()
	if !strings.Contains(running, "#EXT-X-PLAYLIST-TYPE:VOD\n") || !strings.Contains(running, "seg-0.ts?sig=tok\n") ||
		!strings.Contains(running, "seg-6.ts?sig=tok\n#EXT-X-ENDLIST\n") ||
		strings.Contains(running, "GAP") || strings.Contains(running, "EXT-X-START") {
		t.Fatalf("while it transcodes:\n%s", running)
	}
	tr.fakeTranscode = fakeTranscode{ended: true, finished: true}
	if done := get(); done != running {
		t.Fatalf("the playlist changed once the transcode finished:\n%s\nwas\n%s", done, running)
	}
}

// A grid session's segment not on disk is awaited (written there): served
// once it is; never coming from a transcode over short of the end, a 410 (the
// player opens the video again); a session with no grid, a 404 as before.
func TestManifestHandler_GridSegment(t *testing.T) {
	tr := &awaitTranscode{fakeTranscode: fakeTranscode{active: true}, write: true}
	_, r, id, _ := gridSession(t, tr, 0)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/stream/"+id.String()+"/v0/seg-5.ts", nil))
	if rec.Code != 200 || rec.Body.String() != "late" || strings.Join(tr.asked, ",") != "v0/seg-5.ts" {
		t.Fatalf("status %d body %q asked %v", rec.Code, rec.Body.String(), tr.asked)
	}
	// written: served without asking
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/stream/"+id.String()+"/v0/seg-5.ts", nil))
	if rec.Code != 200 || len(tr.asked) != 1 {
		t.Fatalf("a written segment: status %d asked %v", rec.Code, tr.asked)
	}

	cut := &awaitTranscode{fakeTranscode: fakeTranscode{ended: true}}
	_, r, id, _ = gridSession(t, cut, 0)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/stream/"+id.String()+"/v0/seg-2.ts", nil))
	if rec.Code != 410 {
		t.Fatalf("a cut transcode's missing segment: status %d", rec.Code)
	}
	waiting := &awaitTranscode{fakeTranscode: fakeTranscode{active: true}}
	_, r, id, _ = gridSession(t, waiting, 0)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/stream/"+id.String()+"/v0/seg-2.ts", nil))
	if rec.Code != 404 || len(waiting.asked) != 1 {
		t.Fatalf("a segment still not written after the wait: status %d asked %v", rec.Code, waiting.asked)
	}
}

// A grid session's subtitle renditions name its timestamp base (shifted by
// the grid's), in TS and in fMP4; the sidecar route maps the cues to it.
func TestGridSubtitleTimestamps(t *testing.T) {
	for _, c := range []struct {
		fmp4, grid bool
		hls        string
		base       int
	}{
		{false, false, "1", 126000}, {true, false, hlsFMP4, 0},
		{false, true, hlsGrid, 216000}, {true, true, hlsGridFMP4, 90000},
	} {
		if got := subtitleHLS(c.fmp4, c.grid); got != c.hls || hlsBase(got) != c.base {
			t.Errorf("fmp4 %v grid %v: hls=%q base %d, want %q %d", c.fmp4, c.grid, got, hlsBase(got), c.hls, c.base)
		}
	}
	h := &SubtitleHandler{SidecarReader: func(context.Context, string) ([]byte, error) {
		return []byte("WEBVTT\n\n1\n00:00:01.000 --> 00:00:02.000\nHi\n"), nil
	}}
	r := chi.NewRouter()
	r.Get("/subs/sidecar/{lang}.vtt", h.ServeSidecar)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/subs/sidecar/en.vtt?hls=grid", nil))
	if !strings.Contains(rec.Body.String(), "X-TIMESTAMP-MAP=MPEGTS:216000,LOCAL:00:00:00.000") {
		t.Fatalf("grid sidecar: %q", rec.Body.String())
	}
}
