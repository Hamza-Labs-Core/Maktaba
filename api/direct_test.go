package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

// Epic 50 story 50.15: direct access is built only on the home that runs the relay agent (the
// supervisor passes MAKTABA_DIRECT_*), and reads rules.direct, off by default and when offline.
func TestDirectServiceNeedsTheAgent(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	t.Setenv("MAKTABA_DIRECT_DIR", "")
	if directService(nil, "127.0.0.1:8765", nil, log) != nil {
		t.Fatal("built without MAKTABA_DIRECT_*")
	}
	t.Setenv("MAKTABA_DIRECT_DIR", t.TempDir())
	t.Setenv("MAKTABA_DIRECT_LISTEN", ":8444")
	t.Setenv("MAKTABA_DIRECT_UPSTREAM", "http://127.0.0.1:8088")
	if directService(nil, "", nil, log) != nil {
		t.Fatal("built without the agent")
	}
	s := directService(nil, "127.0.0.1:8765", nil, log)
	if s == nil || s.Listen != ":8444" || s.Upstream.Host != "127.0.0.1:8088" || s.Agent.Addr != "127.0.0.1:8765" {
		t.Fatalf("service %+v", s)
	}
	st, err := directSettings(context.Background(), nil)
	if err != nil || st.Enabled || !st.MapPort || st.ManualPort != 0 {
		t.Fatalf("defaults: %+v %v", st, err)
	}
	t.Setenv("MAKTABA_OFFLINE", "1")
	if st, _ := directSettings(context.Background(), nil); st.Enabled || st.MapPort {
		t.Fatalf("offline: %+v", st)
	}
}

// Epic 50 story 50.37: the public name is built wherever the supervisor passes its directory
// and the web port, agent or not; rules.public_name is on by default and off offline; with the
// agent, the direct service shares its files.
func TestPublicNameWithoutTheAgent(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	t.Setenv("MAKTABA_DIRECT_DIR", "")
	if publicName(nil, log) != nil {
		t.Fatal("built without a directory")
	}
	t.Setenv("MAKTABA_DIRECT_DIR", t.TempDir())
	t.Setenv("MAKTABA_DIRECT_UPSTREAM", "http://127.0.0.1:8088")
	t.Setenv("MAKTABA_CLOUD_API_URL", "")
	p := publicName(nil, log)
	if p == nil || p.WebPort != 8088 || p.Cloud != "" {
		t.Fatalf("public name %+v", p)
	}
	if !publicNameOn(context.Background(), nil) {
		t.Fatal("rules.public_name is off by default")
	}
	t.Setenv("MAKTABA_DIRECT_LISTEN", ":8444")
	if s := directService(nil, "127.0.0.1:8765", p, log); s == nil || s.Files != p.Files || s.Public != p {
		t.Fatalf("the direct service doesn't share the public name's files: %+v", s)
	}
	t.Setenv("MAKTABA_OFFLINE", "1")
	if publicNameOn(context.Background(), nil) {
		t.Fatal("offline, the public name is on")
	}
}
