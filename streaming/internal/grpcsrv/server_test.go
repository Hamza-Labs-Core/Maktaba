package grpcsrv

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/capability"
	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/probe"
	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/session"
	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/slots"
)

func setupServer(t *testing.T) (*Server, *probe.FakeBackend, *probe.Row) {
	t.Helper()
	fb := probe.NewFakeBackend()
	row := &probe.Row{
		VideoID: uuid.New(), LibraryID: uuid.New(), ContentHash: "h1",
		Path: "/v/x.mp4", Container: "mp4", VideoCodec: "h264", AudioCodec: "aac",
		Height: 1080, BitrateKbps: 6000, Probed: true,
	}
	fb.Set(row)
	pc := probe.NewCache(fb, 16)
	store := session.NewMemoryStore(time.Second)
	alloc := slots.NewAllocator(slots.AllocatorConfig{MaxTranscode: 2, QueueDepth: 2})
	srv := New(pc, store, alloc, capability.NewRegistry())
	return srv, fb, row
}

func TestOpenSession_Direct(t *testing.T) {
	srv, _, row := setupServer(t)
	resp, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: uuid.New().String(),
		ClientProfile: "ios-native",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if resp.Mode != "direct" {
		t.Fatalf("mode=%s want direct", resp.Mode)
	}
	if resp.ManifestPath != "/stream/direct/"+row.VideoID.String() {
		t.Fatalf("manifest=%s", resp.ManifestPath)
	}
	if resp.ExpiresAt.Before(time.Now()) {
		t.Fatal("expires_at in past")
	}
}

func TestOpenSession_Transcode(t *testing.T) {
	srv, _, row := setupServer(t)
	resp, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: uuid.New().String(),
		ClientProfile: "generic", // forces transcode at 1080p
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if resp.Mode != "transcode" {
		t.Fatalf("mode=%s want transcode (1080p > generic 720p)", resp.Mode)
	}
	if resp.ManifestPath == "" || resp.ManifestPath[:8] != "/stream/" {
		t.Fatalf("manifest path=%s", resp.ManifestPath)
	}
}

// Nothing serves a remux, so a container the profile does not play goes to an HLS
// transcode, whose playlist ffmpeg writes.
func TestOpenSession_RemuxPlaysAsTranscode(t *testing.T) {
	srv, fb, _ := setupServer(t)
	row := &probe.Row{
		VideoID: uuid.New(), LibraryID: uuid.New(), ContentHash: "h2",
		Path: "/v/x.mkv", Container: "matroska,webm", VideoCodec: "h264", AudioCodec: "aac",
		Height: 720, BitrateKbps: 2000, Probed: true,
	}
	fb.Set(row)
	resp, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: uuid.New().String(),
		ClientProfile: "ios-native", // plays mp4 and mov, not mkv
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if resp.Mode != "transcode" {
		t.Fatalf("mode=%s want transcode", resp.Mode)
	}
}

func TestOpenSession_DASHFormat(t *testing.T) {
	srv, _, row := setupServer(t)
	resp, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: uuid.New().String(),
		ClientProfile: "browser-chrome", Format: "dash", ForceTranscode: true,
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if resp.ManifestPath[len(resp.ManifestPath)-3:] != "mpd" {
		t.Fatalf("manifest=%s want .mpd", resp.ManifestPath)
	}
}

func TestOpenSession_NotProbed(t *testing.T) {
	srv, fb, _ := setupServer(t)
	row := &probe.Row{VideoID: uuid.New(), LibraryID: uuid.New(), Probed: false}
	fb.Set(row)
	_, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: uuid.New().String(),
	})
	if !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("err=%v want ErrFailedPrecondition", err)
	}
}

func TestOpenSession_DedupesByUserVideo(t *testing.T) {
	srv, _, row := setupServer(t)
	user := uuid.New().String()
	r1, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: user, ClientProfile: "ios-native",
	})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: user, ClientProfile: "ios-native",
	})
	if err != nil {
		t.Fatal(err)
	}
	if r1.SessionID != r2.SessionID {
		t.Fatalf("expected dedupe; got %s vs %s", r1.SessionID, r2.SessionID)
	}
}

// Every transcode slot taken: busy, whatever the video's height and also when the player said the
// file did not play as it is. A file of 720p or more was once opened as it is instead, in a mode the
// database refuses, so the player got an error in place of "another video is being converted".
func TestOpenSession_SlotExhausted(t *testing.T) {
	for _, c := range []struct {
		name   string
		height int
		codec  string
		force  bool
	}{
		{"480p", 480, "av1", false},
		{"720p", 720, "av1", false},
		{"4K", 2160, "av1", false},
		{"a forced transcode of a file that plays as it is", 1080, "h264", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, _, _ := setupServer(t)
			for i := 0; i < 2; i++ {
				_, _ = srv.Allocator.Decide(slots.Request{})
			}
			fb := probe.NewFakeBackend()
			row := &probe.Row{
				VideoID: uuid.New(), LibraryID: uuid.New(),
				Path: "/v/y.mp4", Container: "mp4", VideoCodec: c.codec, AudioCodec: "aac",
				Height: c.height, BitrateKbps: 3000, Probed: true,
			}
			fb.Set(row)
			srv.Probe = probe.NewCache(fb, 16)
			user := uuid.New()
			_, err := srv.OpenSession(context.Background(), OpenSessionRequest{
				VideoID: row.VideoID.String(), UserID: user.String(),
				ClientProfile: "generic", ForceTranscode: c.force,
			})
			if !errors.Is(err, ErrResourceExhausted) {
				t.Fatalf("err=%v want ErrResourceExhausted", err)
			}
			if open, _ := srv.Sessions.OpenByUserVideo(context.Background(), user, row.VideoID); len(open) != 0 {
				t.Fatalf("a refused open left %d sessions", len(open))
			}
		})
	}
}

func TestCloseSession(t *testing.T) {
	srv, _, row := setupServer(t)
	resp, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: uuid.New().String(), ClientProfile: "ios-native",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.CloseSession(context.Background(), resp.SessionID); err != nil {
		t.Fatalf("close: %v", err)
	}
	// idempotent
	if err := srv.CloseSession(context.Background(), resp.SessionID); err != nil {
		t.Fatalf("re-close: %v", err)
	}
}

func TestCloseSession_NotFound(t *testing.T) {
	srv, _, _ := setupServer(t)
	err := srv.CloseSession(context.Background(), uuid.New().String())
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err=%v want ErrNotFound", err)
	}
}

func TestEvictHashCache(t *testing.T) {
	srv, fb, row := setupServer(t)
	row2 := &probe.Row{VideoID: uuid.New(), LibraryID: row.LibraryID, ContentHash: "h1", Probed: true, Path: "/v/y.mp4"}
	fb.Set(row2)
	_, _ = srv.Probe.Lookup(context.Background(), row.VideoID)
	_, _ = srv.Probe.Lookup(context.Background(), row2.VideoID)
	n, err := srv.EvictHashCache(context.Background(), "h1")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("evicted=%d want 2", n)
	}
}

func TestGetCapabilities(t *testing.T) {
	srv, _, _ := setupServer(t)
	srv.HWAccel = "videotoolbox"
	caps, err := srv.GetCapabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if caps.HWAccel != "videotoolbox" {
		t.Fatalf("hwaccel=%s", caps.HWAccel)
	}
	if caps.TranscodeCapacity < 1 {
		t.Fatalf("capacity=%d", caps.TranscodeCapacity)
	}
}

func TestHealthCheck(t *testing.T) {
	srv, _, _ := setupServer(t)
	st, err := srv.HealthCheck(context.Background())
	if err != nil || !st.Healthy {
		t.Fatalf("status=%+v err=%v", st, err)
	}
}

// A file that did not play as it is is opened again with force_transcode: the
// user's direct-play session of the same video (another app's, with no report)
// is never handed back for it.
func TestOpenSession_ForcedTranscodeIsNotADirectSessionReused(t *testing.T) {
	srv, _, row := setupServer(t)
	user := uuid.New().String()
	direct, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: user, ClientProfile: "ios-native",
	})
	if err != nil || direct.Mode != "direct" {
		t.Fatalf("first open: %v %s", err, direct.Mode)
	}
	forced, err := srv.OpenSession(context.Background(), OpenSessionRequest{
		VideoID: row.VideoID.String(), UserID: user, ClientProfile: "android-native", ForceTranscode: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if forced.SessionID == direct.SessionID || forced.Mode != "transcode" {
		t.Fatalf("forced open got %s (%s), the direct one is %s", forced.SessionID, forced.Mode, direct.SessionID)
	}
}

// Story 13.18: the capabilities name the client profiles this home knows, so the desktop
// Player asks for desktop-mpv only where the home has it.
func TestGetCapabilities_ListsTheClientProfiles(t *testing.T) {
	srv, _, _ := setupServer(t)
	c, err := srv.GetCapabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(c.ClientProfiles, "desktop-mpv") || !slices.Contains(c.ClientProfiles, "desktop-player") ||
		!slices.IsSorted(c.ClientProfiles) {
		t.Fatalf("client profiles %v", c.ClientProfiles)
	}
	m, err := srv.handleGetCapabilities(context.Background(), nil)
	if err != nil || !slices.Contains(m["client_profiles"].([]string), "desktop-mpv") {
		t.Fatalf("the answer's client_profiles: %v %v", m["client_profiles"], err)
	}
}
