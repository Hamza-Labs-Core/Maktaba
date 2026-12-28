package main

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/supervisor"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/version"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// Story 51.04: where the home reads its desired state, and the mDNS loop's flags.
func TestComponentsTarget(t *testing.T) {
	cfg := config.Defaults()
	cfg.Database.URL = "postgres://maktaba@127.0.0.1:54329/maktaba"
	if m, dsn, ok := componentsTarget(cfg); !ok || m != store.Home || dsn != cfg.Database.URL {
		t.Fatalf("%q %q %v", m, dsn, ok)
	}
	cfg.Database.URL = "sqlite:///tmp/maktaba.db"
	if _, _, ok := componentsTarget(cfg); ok {
		t.Fatal("a SQLite install reconciles")
	}
}

func TestMDNSLoopFlags(t *testing.T) {
	old := onBridge
	t.Cleanup(func() { onBridge = old })
	onBridge = func() bool { return false } // the machine running the test may be a container
	cfg := config.Defaults()
	noop := func(context.Context) {}
	if l := mdnsLoop(cfg, false, noop); !l.ConfigOn || l.Forced != "" {
		t.Fatalf("%+v", l)
	}
	if l := mdnsLoop(cfg, true, noop); l.Forced != supervisor.ReasonBootFlag || l.ForcedOn {
		t.Fatalf("--no-mdns: %+v", l)
	}
	t.Setenv("MAKTABA_DISCOVERY_MDNS", "0")
	if l := mdnsLoop(cfg, false, noop); l.Forced != supervisor.ReasonEnvOverride || l.ForcedOn {
		t.Fatalf("env: %+v", l)
	}
	cfg.Server.MDNS = "off"
	t.Setenv("MAKTABA_DISCOVERY_MDNS", "")
	if l := mdnsLoop(cfg, false, noop); l.ConfigOn {
		t.Fatalf("[server] mdns = off: %+v", l)
	}
}

// With no reconciler (a single role, SQLite) the loops run as before: on unless off.
func TestStartComponentsWithoutReconciler(t *testing.T) {
	cfg := config.Defaults()
	ran := make(chan string, 2)
	loops := []*supervisor.Loop{
		{Name: "supervisor:backups", ConfigOn: true, Run: func(context.Context) { ran <- "backups" }},
		{Name: "supervisor:mdns", ConfigOn: true, Forced: supervisor.ReasonBootFlag,
			Run: func(context.Context) { ran <- "mdns" }},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startComponents(ctx, cfg, nil, false, loops, "", nil, nil)
	select {
	case got := <-ran:
		if got != "backups" {
			t.Fatalf("%s ran", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("backups did not run")
	}
	select {
	case got := <-ran:
		t.Fatalf("%s ran", got)
	case <-time.After(50 * time.Millisecond):
	}
}

// The reconciler the server starts reads its processes' memory and processor time (stories
// 51.14, 54.52): both samplers are the machine's own and read this test's process.
func TestTheReconcilerMeasuresMemoryAndProcessor(t *testing.T) {
	rec := &supervisor.Reconciler{}
	dir := t.TempDir()
	measureProcesses(rec, dir)
	if rec.RSS == nil || rec.CPU == nil {
		t.Fatal("a sampler is missing")
	}
	pid := os.Getpid()
	if rec.RSS([]int{pid})[pid] == 0 {
		t.Fatal("no memory read for this process")
	}
	if _, ok := rec.CPU([]int{pid})[pid]; !ok {
		t.Fatal("no processor time read for this process")
	}
	// story 54.53: whose child it is, and what the processes say they have loaded
	if rec.Parents()[pid] != os.Getppid() || rec.GPU == nil || rec.GroupRSS == nil {
		t.Fatal("this process has no parent, or a sampler is missing")
	}
	if err := os.WriteFile(filepath.Join(dir, "models-7.json"),
		[]byte(`{"models":[{"name":"m","response":"background","loaded":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := rec.Models(func(int) (time.Time, bool) { return time.Time{}, true })[7]; len(got) != 1 || !got[0].Loaded {
		t.Fatalf("models %v", got)
	}
}

// Story 54.45 §3: the plugins runner of a tagged server checks a Maktaba plugin's store
// package against its own version without the tag's v, its components' switches, and the
// pipeline installed for the interpreter its pipeline really runs with.
func TestStartPluginsChecksAStorePackageAgainstThisServer(t *testing.T) {
	old := version.Version
	t.Cleanup(func() { version.Version = old })
	version.Version = "v0.9.0"

	venv := t.TempDir()
	py := filepath.Join(venv, "bin", "python")
	info := filepath.Join(venv, "lib", "python3.12", "site-packages", "maktaba_pipeline-0.9.0.dist-info")
	for _, d := range []string{filepath.Dir(py), info} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(py, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(info, "RECORD")
	if err := os.WriteFile(record, []byte("maktaba_pipeline/subtitles.py,sha256=abc,12\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAKTABA_PYTHON", py)
	t.Setenv("MAKTABA_PLUGIND_BIN", py) // any file that is there: nothing here runs it

	cfg := config.Defaults()
	cfg.Server.DataDir = t.TempDir()
	po := pluginsOpts(cfg, supervisor.Options{Config: cfg}, &supervisor.PluginsHealth{})
	if po == nil || po.python != py {
		t.Fatalf("the plugins' options: %+v, want the pipeline's interpreter %s", po, py)
	}
	db, err := sql.Open("postgres", "postgres://invalid/none") // never reached
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	runner, routes := startPlugins(cfg, po, &supervisor.Reconciler{}, nil, db, "", store.Home, io.Discard)
	trust := runner.Files.Maktaba
	if trust == nil || routes.Files.Maktaba != trust {
		t.Fatal("the runner and its routes take no Maktaba store package")
	}
	if trust.Version != "0.9.0" {
		t.Errorf("checked against version %q", trust.Version)
	}
	for id, want := range map[string]bool{"subtitles": true, "core.pipeline": false, "no.such.component": false} {
		if got := trust.Switchable(id); got != want {
			t.Errorf("%s switchable: %v", id, got)
		}
	}
	if got, err := trust.Record(); err != nil || len(got) != 1 || got["maktaba_pipeline/subtitles.py"] != "sha256=abc" {
		t.Errorf("the installed pipeline's record: %v %v", got, err)
	}

	// another release's pipeline is not this server's, and no pipeline is refused, not empty
	version.Version = "v0.9.1"
	if _, err := maktabaTrust(py).Record(); err == nil || !strings.Contains(err.Error(), "0.9.0") {
		t.Errorf("the pipeline of 0.9.0 on 0.9.1: %v", err)
	}
	if got, err := maktabaTrust(filepath.Join(venv, "bin", "gone")).Record(); err == nil {
		t.Errorf("no interpreter: %v", got)
	}
}
