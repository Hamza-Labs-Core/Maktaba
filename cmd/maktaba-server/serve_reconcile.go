package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/componentseed"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/hostinfo"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/packs"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/supervisor"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/version"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store/pqlisten"
)

// Epic 51 story 51.04: the supervisor's reconciler, serve's side. The whole machine's
// supervisor runs it against the home's Postgres (a node with its own login, for its own
// machine id); a single role (containers) and a SQLite install run none, and their
// processes and loops run as server.toml builds them.

// componentsTarget is where this machine reads its desired state: the machine ("home" or
// the node's id) and the database's DSN. ok is false when there is none to read.
func componentsTarget(cfg config.Config) (machine, dsn string, ok bool) {
	n, err := supervisor.NodeOf(cfg)
	if err != nil {
		return "", "", false
	}
	if supervisor.NodeMode(cfg, n) {
		return n.NodeID, supervisor.HomeDSN(n), n.NodeID != ""
	}
	u := strings.TrimSpace(cfg.Database.URL)
	l := strings.ToLower(u)
	if !strings.HasPrefix(l, "postgres://") && !strings.HasPrefix(l, "postgresql://") {
		return "", "", false
	}
	return store.Home, u, true
}

// componentsMachine is this machine's id in the desired state: the node's, else the home.
func componentsMachine(cfg config.Config) string {
	if n, err := supervisor.NodeOf(cfg); err == nil && supervisor.NodeMode(cfg, n) && n.NodeID != "" {
		return n.NodeID
	}
	return store.Home
}

// bootConfig is cfg as the last desired state seen says for what is built (the slots,
// ollama, the relay agent: supervisor.BootConfig), said in the log when it differs from
// server.toml.
func bootConfig(cfg config.Config, log io.Writer) config.Config {
	out, changed := supervisor.BootConfig(cfg, componentsMachine(cfg))
	if len(changed) > 0 {
		fmt.Fprintf(log, "[components] the desired state wins over server.toml for this boot: %s\n",
			strings.Join(changed, ", "))
	}
	return out
}

// measureProcesses gives the reconciler its samplers: the rows' rss_mb (story 51.14), its
// processes' memory, their processor use, cpu_pct (story 54.52), and their graphics use,
// gpu_pct and gpu_mb (story 54.53), each with the processes they started, read together every
// few minutes; and the models each says it has loaded, in runners (supervisor.RunnerDir).
func measureProcesses(rec *supervisor.Reconciler, runners string) {
	rec.RSS = hostinfo.ProcessMemory
	rec.CPU = hostinfo.ProcessCPU
	rec.Parents = hostinfo.ProcessParents
	rec.GPU = hostinfo.ProcessGPU
	rec.GroupRSS = hostinfo.GroupMemory
	rec.Models = func(since func(int) (time.Time, bool)) map[int][]supervisor.LoadedModel {
		return supervisor.ReadModels(runners, since)
	}
}

// freeMB is this machine's memory a new process can have, in MB (0: not known).
func freeMB() int64 { return int64(hostinfo.FreeMemory() >> 20) }

// startComponents builds the reconciler for sup, primes its gates (before sup runs
// anything) and runs it with the loops, and the asset half (story 51.16: packs) beside
// it. With no reconciler the loops run as before. It returns the asset routes (their
// token set by the caller): every route answers 503 when there is no reconciler.
func startComponents(ctx context.Context, cfg config.Config, sup *supervisor.Supervisor, whole bool,
	loops []*supervisor.Loop, releaseDir string, log io.Writer, po *pluginsOptions) *packsAdmin {
	if log == nil {
		log = io.Discard
	}
	machine, dsn, ok := componentsTarget(cfg)
	if !whole || !ok {
		for _, l := range loops {
			if l.ConfigOn && (l.Forced == "" || l.ForcedOn) {
				go l.Run(ctx)
			}
		}
		return &packsAdmin{ctx: ctx, sup: sup}
	}
	rec := supervisor.NewReconciler(sup)
	rec.Machine = machine
	rec.Off = !cfg.Components.ReconcileOn()
	// Epic 53 story 53.05: this start keeps all but the safe set off
	rec.SafeMode = supervisor.SafeModeBoot
	rec.CachePath = supervisor.CompCachePath(cfg.StateDir())
	rec.Loops = loops
	rec.Log = log
	// a dormant process is checked for memory before its first start (not_enough_memory)
	rec.FreeMB = freeMB
	measureProcesses(rec, supervisor.RunnerDir(cfg))
	// the asset half: what a crash left is tidied before anything reads it
	m := newPacksManager(cfg, releaseDir, log)
	for _, did := range m.Layout.Recover(m.Version) {
		fmt.Fprintf(log, "[packs] %s\n", did)
	}
	// story 51.18: a model revision an update staged, or the one a rollback came back to
	for _, did := range m.RecoverModels() {
		fmt.Fprintf(log, "[packs] %s\n", did)
	}
	run := &packs.Runner{M: m, Machine: machine, Off: rec.Off}
	rec.Assets, rec.OnDesired = m, run.Desired
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		fmt.Fprintf(log, "[components] level=warn the desired state cannot be read: %v\n", err)
	} else {
		db.SetMaxOpenConns(3) // the reconciler, the packs runner and the plugins runner
		st := store.New(db)
		st.Version = version.Version
		rec.Source, rec.Status = st, st
		run.Status = st
		rec.NewListener = func(onError func(error)) (store.Listener, error) { return pqlisten.New(dsn, onError) }
		go func() { <-ctx.Done(); _ = db.Close() }()
	}
	// Epic 54: the plugins' files, catalog entries and gates (story 54.38), on a home
	// that runs plugins
	var pr *plugins.Runner
	var routes *plugins.Routes
	if po != nil && db != nil && err == nil {
		pr, routes = startPlugins(cfg, po, rec, sup, db, dsn, machine, log)
		desiredPacks := rec.OnDesired
		rec.OnDesired = func(d map[string]store.Desired) {
			desiredPacks(d)
			pr.Desired(d)
		}
	}
	rec.Prime()
	go run.Run(ctx)
	if pr != nil {
		go pr.Run(ctx)
	}
	go rec.Run(ctx)
	// story 51.17: the Linux maktaba-full package's packs, at the first start of its version
	go importSystemPacks(ctx, m, cfg.StateDir(), rec.Off, log)
	pa := &packsAdmin{ctx: ctx, m: m, r: run, sup: sup, loops: rec, rec: rec, plugins: routes}
	if st, ok := rec.Source.(*store.Store); ok {
		pa.metrics = &supervisor.ComponentMetrics{Source: st, Machine: machine}
	}
	return pa
}

// mdnsLoop is the supervisor's mDNS advertiser as the discovery.mdns component's loop:
// on by default when [server] mdns is, kept off for this boot by --no-mdns (boot_flag)
// or MAKTABA_DISCOVERY_MDNS=0 (env_override), and off on a Docker bridge (bridge_network,
// Epic 59 story 59.08).
func mdnsLoop(cfg config.Config, noMDNS bool, run func(ctx context.Context)) *supervisor.Loop {
	l := &supervisor.Loop{Name: "supervisor:mdns", Run: run, ConfigOn: cfg.Server.MDNSOn()}
	v := strings.TrimSpace(strings.ToLower(os.Getenv("MAKTABA_DISCOVERY_MDNS")))
	switch {
	case onBridge():
		l.Forced = supervisor.ReasonBridgeNetwork
	case noMDNS:
		l.Forced, l.ForcedParams = supervisor.ReasonBootFlag, map[string]any{"flag": "--no-mdns"}
	case v == "0" || v == "false" || v == "off":
		l.Forced, l.ForcedParams = supervisor.ReasonEnvOverride, map[string]any{"variable": "MAKTABA_DISCOVERY_MDNS"}
	}
	return l
}

// pluginsOptions are what serve built for the plugin host (nil: this machine runs no
// plugins).
type pluginsOptions struct {
	host    *supervisor.PluginsHealth
	plugind string
	preload func(dir, id, version string) []string
	// python is the interpreter the pipeline runs with here: a Maktaba plugin's store package
	// is compared with the pipeline installed in its environment (story 54.45 §3)
	python string
	// home is set on a joined machine: its packages come from the home (story 54.42)
	home plugins.HomeFiles
	gpu  bool
	// check is the host's --sandbox-check (Epic 59 story 59.07)
	check func(context.Context) (supervisor.SandboxCheck, error)
}

// pluginsOpts is the plugin host's options, when serve built it (nil otherwise).
func pluginsOpts(cfg config.Config, sopts supervisor.Options, host *supervisor.PluginsHealth) *pluginsOptions {
	if host == nil {
		return nil
	}
	bin, err := supervisor.PlugindBin(sopts)
	if err != nil {
		return nil
	}
	// on Windows the check runs through the AppContainer launcher, as the host does (#710)
	bin, preload := supervisor.PreloadCommand(cfg, bin)
	check := func(ctx context.Context) (supervisor.SandboxCheck, error) {
		return supervisor.CheckPluginsSandbox(ctx, sopts)
	}
	return &pluginsOptions{host: host, plugind: bin, preload: preload, check: check,
		python: supervisor.PipelinePython(sopts)}
}

// startPlugins is the plugins runner beside the packs runner (story 54.38 §4): it gives
// the reconciler the plugins' entries and gates, keeps their files following
// plugin_installs, and restarts the main pipeline worker when the installed set changes.
func startPlugins(cfg config.Config, po *pluginsOptions, rec *supervisor.Reconciler, sup *supervisor.Supervisor,
	db *sql.DB, dsn, machine string, log io.Writer) (*plugins.Runner, *plugins.Routes) {
	paths := supervisor.PluginsPaths(cfg)
	files := &plugins.Files{Layout: packs.Layout{Root: paths.Root},
		Preload: plugins.HostPreload(po.plugind, po.preload)}
	files.Maktaba = maktabaTrust(po.python)
	st := store.New(db)
	st.Version = version.Version
	pr := &plugins.Runner{Files: files, DB: db, DSN: dsn, Machine: machine, Version: version.Version,
		Catalog: rec, Status: st, Host: po.host, RunDir: paths.Run, Off: rec.Off, Log: log, Home: po.home, GPU: po.gpu}
	// Epic 59 story 59.07: the kernel's sandbox facts make this machine's isolation level
	kernel := detectMachine().Kernel
	pr.Kernel = &kernel
	pr.SandboxCheck = po.check
	if sup != nil {
		pr.PipelineStarted = func() time.Time {
			for _, p := range sup.Snapshot().Processes {
				if p.Role == supervisor.RolePipeline && p.Instance == "" && p.StartedAt != nil {
					return *p.StartedAt
				}
			}
			return time.Time{}
		}
		pr.RestartPipeline = func() {
			if err := sup.Restart(supervisor.RolePipeline, ""); err != nil {
				fmt.Fprintf(log, "[plugins] level=warn the pipeline worker is not restarted: %v\n", err)
			}
		}
	}
	rec.PluginGate = pr.Gate
	rec.Overlay = pr.Overlay
	routes := &plugins.Routes{Files: files, Off: !cfg.Plugins.InstallOn(), Keep: pr.Kept}
	return pr, routes
}

// maktabaTrust is what a store package of a Maktaba plugin is checked against here: this
// server's version, its components' switches and the pipeline installed for python.
func maktabaTrust(python string) *plugins.MaktabaTrust {
	v := components.CleanVersion(version.Version)
	return &plugins.MaktabaTrust{Version: v,
		Switchable: func(id string) bool {
			c, ok := components.Default().Get(id)
			return ok && c.Switchable
		},
		Record: func() (map[string]string, error) {
			return plugins.PipelineRecord(componentseed.SitePackages(python), v)
		}}
}

// servesGPU reports whether this machine serves the gpu pool's plugins (story 54.42 §1):
// an Apple silicon Mac (Metal) or a machine with an NVIDIA GPU.
func servesGPU() bool {
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		return true
	}
	_, ok := supervisor.NvidiaGPU()
	return ok
}
