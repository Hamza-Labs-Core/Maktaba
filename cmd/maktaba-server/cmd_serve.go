package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/apppayload"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/ffmpeg"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/homemirror"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/hostinfo"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/machineagent"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/mdns"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/pgbundle"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/recovery"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/supervisor"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/updater"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/webui"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/mediaaccess"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/pagetheme"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/ports"
	"github.com/Hamza-Labs-Core/Maktaba/shared/logkeeper/go/logfiles"
)

// allRoles is the default set started by a bare `serve`.
var allRoles = []supervisor.Role{
	supervisor.RoleAPI,
	supervisor.RoleStreaming,
	supervisor.RolePipeline,
}

func newServeCmd() *cobra.Command {
	var (
		role    string
		slot    string
		noMDNS  bool
		noWeb   bool
		offline bool
		// safeMode: --safe-mode, one start in safe mode (the launcher's can't-start page)
		safeMode bool
		binDir   string
		graceS   int
	)
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start all services (or a single role with --role)",
		Long: `serve starts the API (8080), streaming (8081), pipeline, and the
embedded web UI, advertising the server over mDNS for LAN discovery.

In container/orchestrated deployments, start one role per container:

  maktaba-server serve --role api
  maktaba-server serve --role streaming
  maktaba-server serve --role pipeline
  maktaba-server serve --role web`,
		RunE: func(_ *cobra.Command, _ []string) error {
			for {
				cfg, found, err := config.Load()
				if err != nil {
					return err
				}
				// #640: --offline (or MAKTABA_OFFLINE=1) stops every outbound call
				applyOffline(&cfg, offline, os.Stderr)
				// Epic 36 story 36.15: the move the web asked for, and the wait for a
				// data folder whose disk is not connected yet (serve_storage.go)
				if cfg, err = storageGate(cfg, strings.TrimSpace(strings.ToLower(role)), os.Stderr); err != nil {
					return err
				}
				if err := servePorts(&cfg, found, strings.TrimSpace(strings.ToLower(role)), noWeb); err != nil {
					return err
				}
				err = runServe(cfg, serveOptions{
					role:     strings.TrimSpace(strings.ToLower(role)),
					slot:     strings.TrimSpace(strings.ToLower(slot)),
					noMDNS:   noMDNS,
					noWeb:    noWeb,
					safeMode: safeMode,
					binDir:   binDir,
					grace:    time.Duration(graceS) * time.Second,
				})
				if !errors.Is(err, errReload) {
					return err
				}
				// a switch of the home changed this machine's part: start again in it
				fmt.Fprintln(os.Stderr, "[serve] starting again: this machine's part in the cluster changed")
			}
		},
	}
	cmd.Flags().StringVar(&role, "role", "", "run a single role: api|streaming|pipeline|web|tv-slot (default: all)")
	cmd.Flags().StringVar(&slot, "slot", "", "with --role tv-slot: the instance, blue|green|amber")
	cmd.Flags().BoolVar(&noMDNS, "no-mdns", false, "disable mDNS LAN advertisement (as [server] mdns = \"off\")")
	cmd.Flags().BoolVar(&noWeb, "no-web", false, "do not serve the embedded web UI in-process")
	cmd.Flags().BoolVar(&offline, "offline", false, "make no outbound call: no updates, packs, model pulls, telemetry or cloud link (as MAKTABA_OFFLINE=1)")
	cmd.Flags().BoolVar(&safeMode, "safe-mode", false, "start in safe mode, this start only: only the database, the API, updates and the log index run (Epic 53)")
	cmd.Flags().StringVar(&binDir, "bin-dir", "", "directory to find sibling maktaba-api/maktaba-streaming binaries")
	cmd.Flags().IntVar(&graceS, "shutdown-grace", 30, "seconds to let children drain on shutdown")
	return cmd
}

type serveOptions struct {
	safeMode bool
	role     string
	slot     string
	noMDNS   bool
	noWeb    bool
	binDir   string
	grace    time.Duration
}

func runServe(cfg config.Config, opts serveOptions) (err error) {
	// serve's own lines carry their time (stderr_stamp.go): the logs page places them
	stopStamp := stampStderr()
	defer stopStamp()
	// the error that ends serve, stamped and with its level while stderr still is (cobra
	// prints it again after, on the plain stderr, for a terminal); errReload is no failure
	defer func() {
		if err != nil && !errors.Is(err, errReload) {
			fmt.Fprintf(os.Stderr, "[serve] level=error fatal: %v\n", err)
		}
	}()
	// Epic 53 story 53.05: safe mode lasts one start (the flag is removed as it is read)
	if supervisor.TakeSafeMode(cfg.StateDir()) || opts.safeMode {
		supervisor.SafeModeBoot = true
		fmt.Fprintf(os.Stderr, "[serve] level=warn safe mode: only the database, the API, updates and the log index run this start\n")
	}
	// Epic 35 story 35.8: a half-written node.json stops here, once, with its path,
	// rather than as every node role's crash loop; one a write is still under way on is
	// waited for first (nodeConfigSettles).
	if err := nodeConfigSettles(func() error { return supervisor.CheckNodeConfig(cfg) },
		5*time.Second, nodeConfigSettleLimit, os.Stderr); err != nil {
		return err
	}
	// Epic 38 story 38.1: the roaming profile's node config is another PC's (its
	// machine_id), so this PC runs as no home's machine until it joins as its own:
	// said once, at the start.
	if p, owner := config.LocalForeignNodeConfig(); p != "" {
		fmt.Fprintln(os.Stderr, "[serve]", config.ForeignNodeLine(p, owner))
	}
	// Epic 51 story 51.04: what is built follows the desired state the reconciler last saw
	// (the database wins over server.toml); the seed compares with the file's own values
	fileCfg := cfg
	if opts.role == "" || opts.role == "all" {
		cfg = bootConfig(cfg, os.Stderr)
		// Epic 59 story 59.04: the hardware tier, before anything sized by it is built
		mt := resolveTier(&cfg, config.Path(), os.Stderr)
		runningTier.Store(&mt)
		// story 59.03: the roles' fix text names this platform's screens (DSM, TrueNAS, ...)
		_ = os.Setenv(mediaaccess.EnvHostPlatform, mt.Machine.Platform)
		// Epic 59 story 59.02: what this start runs with, for Settings → This machine
		quiet := config.QuietHoursOf(cfg, hostinfo.DefaultsFor(mt.Tier, mt.Machine).QuietHours)
		rot, how := pgbundle.DataRotational(cfg, filepath.Join(cfg.StateDir(), "postgres"))
		runningQuiet.Store(&quiet)
		runningDisk.Store(&rot)
		fmt.Fprintf(os.Stderr, "[serve] quiet hours %q; database disk %s (tuned for spinning disks: %v)\n", quiet, how, rot)
		// Epic 59 story 59.08: on a Docker bridge multicast stays on the bridge, so no app
		// or TV finds the home by itself: mDNS (mdnsLoop, the API's) and SSDP are off
		bridgeOff(mt.Machine.Network, cfg.PublicWebURL(), os.Stderr)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// Under maktaba-launcher (Epic 35, story 35.2): every role starts from the
	// current release's directory, and the launcher's stop file stops us.
	releaseDir, err := launcherRelease()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	restart := watchLauncher(ctx, cancel, releaseDir)
	// a switch of the home asks serve to start again (serve_switchover.go)
	reloaded := new(atomic.Bool)
	go func() {
		select {
		case <-reloadCh:
			reloaded.Store(true)
			cancel()
		case <-ctx.Done():
		}
	}()
	sw := newSwitching(cfg)

	// The `web` role is served in-process; every other role is a
	// supervised subprocess. Decide which we're running.
	roles, serveWeb := resolveRoles(opts)

	// Epic 35 story 35.8: a joined node config makes this machine a full node (the
	// machine agent; the api in node mode; the web port's TV to the home).
	var node *nodeServices
	// Epic 35 (stories 35.4–35.7, 35.12): this machine's part of automatic updates;
	// a node takes the home's update.* commands on the channel (serve_update.go)
	var upd atomic.Pointer[updates]
	// this machine's own log files, for the logs page and the bundle (serve_logfiles.go)
	logDirs := logfiles.Dirs{Logs: config.LogsDir(), Updates: updatesDirOf(cfg, releaseDir)}
	// this machine's metrics, for the home's dashboards (serve_metrics.go): set once the
	// supervisor has built them
	var machMetrics atomic.Pointer[machineMetrics]
	commands := func(ctx context.Context, name string, args json.RawMessage) (bool, bool, any) {
		if name == "logs.files" {
			ok, detail := logFilesCommand(ctx, logDirs, args)
			return true, ok, detail
		}
		if name == "metrics" {
			ok, detail := metricsCommand(ctx, machMetrics.Load())
			return true, ok, detail
		}
		if h, ok, detail := upd.Load().command(ctx, name, args); h {
			return h, ok, detail
		}
		return sw.command(ctx, name, args)
	}
	if containsRole(roles, supervisor.RoleAPI) {
		node, err = startNodeServices(ctx, cfg, commands, func() *updates { return upd.Load() })
		if err != nil {
			return err
		}
		if node != nil {
			// the home re-makes this machine's database access when it cannot log in
			// (serve_homeaccess.go): the node marks itself healing as it follows it
			sw.setHomeDB(node.homeDB)
			// a switch of the home while this machine was off (serve_switchover.go)
			go sw.watchMoved(ctx)
		} else {
			// a home: an emergency that took the home from it while it was away
			// (serve_standby.go)
			go sw.watchTerm(ctx)
		}
		// what this machine kept aside as a home, until the new home has it
		go sw.watchKept(ctx)
	}

	// Start the in-process web server (and mDNS) when web is in scope.
	var webSrv *http.Server
	if serveWeb && !opts.noWeb {
		wt := newWebTLS(webCertDirs(), publicNameDir())
		webSrv, err = startWebServer(cfg, node, wt)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "[serve] web UI on %s, HTTPS and HTTP (embedded=%v)\n", cfg.Server.WebListen, webui.Embedded)
		// story 35.17: the web certificate and its policy read again every 30 s; story
		// 35.16 AC15: the same pages on 8443 while the policy says so
		go serveHTTPS(ctx, webSrv.Handler, wt, httpsAddr, 30*time.Second)
	}

	// Epic 35 story 35.11: the supervisor is the machine's one mDNS advertiser
	// (home or node), re-publishing when what it says changes. Epic 51 story 51.04: the
	// discovery.mdns component's loop, run by the reconciler (startComponents).
	var compLoops []*supervisor.Loop
	if serveWeb || containsRole(roles, supervisor.RoleAPI) {
		mcfg := cfg
		compLoops = append(compLoops, mdnsLoop(cfg, opts.noMDNS, func(ctx context.Context) { advertiseMachine(ctx, mcfg, node) }))
	}

	// Epic 36 story 36.1: the bundled Postgres (Maktaba.app) runs as the first
	// role of the whole machine, and every child gets its URL.
	pg, err := bundledPostgres(ctx, &cfg, opts.role == "" || opts.role == "all")
	if err != nil {
		return err
	}

	// Epic 37: a full node keeps a live copy of its home's database (its address is
	// in the api's and streaming's environment, so it is resolved before them).
	wholeMachine := opts.role == "" || opts.role == "all"
	cp, err := resolveNodeCopy(&cfg, wholeMachine)
	if err != nil {
		return err
	}

	// The language model server (Maktaba.app's bundled Ollama, or [llm] url):
	// its URL goes to every child through cfg.
	// With the reconciler (story 51.04) a server server.toml leaves out is built dormant.
	_, _, reconciled := componentsTarget(cfg)
	reconciled = reconciled && cfg.Components.ReconcileOn()
	llmProc, llmOpt, err := serveLLM(ctx, &cfg, wholeMachine, reconciled)
	if err != nil {
		return err
	}

	// Automatic updates: the whole machine's supervisor takes up the run its last start
	// left (the new release watches and commits, or the previous one records the
	// rollback) before any role starts
	if wholeMachine && containsRole(roles, supervisor.RoleAPI) {
		u := startUpdates(ctx, cfg, releaseDir, node == nil, pg, node, func(code int) {
			if up := upd.Load(); up != nil {
				up.beforeExit(code) // an armed exit 75 hands the TV processes over (story 35.7)
			}
			restart.Store(true)
			cancel()
		})
		upd.Store(u)
		if node != nil && node.agent != nil {
			u.m.OnChange = node.agent.Nudge
			// the desktop app writes its own attempts: the home hears of them
			go u.m.WatchAttempts(ctx, 15*time.Second)
		}
	}

	// Build the supervised processes.
	var procs []supervisor.Process
	var pluginsHost *supervisor.PluginsHealth
	if pg != nil {
		p, err := supervisor.BuildPostgres(*pg)
		if err != nil {
			return err
		}
		procs = append(procs, p)
		// the backups component's loop (story 51.04): turned off, a dump under way ends
		// first (it runs with serve's context)
		bundle := *pg
		compLoops = append(compLoops, &supervisor.Loop{Name: "supervisor:backups", ConfigOn: true,
			Run: func(loop context.Context) { bundle.RunBackupsLoop(loop, ctx, backupCheckInterval, os.Stderr) }})
	}
	if cp != nil {
		p, err := supervisor.BuildCopy(cp.copy)
		if err != nil {
			return err
		}
		procs = append(procs, p)
	}
	if llmProc != nil {
		procs = append(procs, *llmProc)
	}
	// Epic 53 story 53.09: the log index, on every whole machine (logs.index; its catalog
	// component turns it off)
	if wholeMachine {
		if p, err := supervisor.BuildLogs(cfg, LogsRoot(cfg)); err != nil {
			fmt.Fprintf(os.Stderr, "[serve] level=warn the log index does not run: %v\n", err)
		} else {
			procs = append(procs, p)
		}
	}
	sopts := supervisor.Options{Config: cfg, BinDir: opts.binDir, ReleaseDir: releaseDir}
	// Epic 59 story 59.06: speech to text by the tier, and its measure when it needs one
	if wholeMachine && containsRole(roles, supervisor.RolePipeline) {
		sp := supervisor.SpeechOf(cfg, speechHardware())
		runningSpeech = &sp
		fmt.Fprintf(os.Stderr, "[serve] speech to text %s, model %s (tier default %s%s; quiet hours only: %v)\n",
			map[bool]string{true: "on", false: "off"}[sp.On], sp.Model, sp.Default,
			map[bool]string{true: ", " + sp.Reason, false: ""}[sp.Reason != ""], sp.QuietOnly)
		speechMeasurer = newSpeechRunner(sopts, os.Stderr)
		go speechMeasurer.watch(ctx)
	}
	// Epic 54: the plugin host (plugins.host), built dormant on a home that runs plugins;
	// the reconciler starts it while a plugin is on (story 54.37 §4)
	if wholeMachine && supervisor.PluginsHere(cfg) && containsRole(roles, supervisor.RolePipeline) {
		if p, h, err := supervisor.BuildPlugins(sopts); err != nil {
			fmt.Fprintf(os.Stderr, "[serve] level=warn the plugin host does not run: %v\n", err)
		} else {
			procs = append(procs, p)
			pluginsHost = h
		}
	}
	// Epic 54 Phase 4: Maktaba's own plugin runners (core.plugin_runners), built dormant
	// on every machine that runs the pipeline; the reconciler starts them while a
	// component with a first-party plugin is on (story 54.23 §1)
	if containsRole(roles, supervisor.RolePipeline) {
		if ps, err := supervisor.BuildPluginRunners(sopts); err != nil {
			fmt.Fprintf(os.Stderr, "[serve] level=warn the plugin runners do not run: %v\n", err)
		} else {
			procs = append(procs, ps...)
		}
	}
	// the cloud relay agent runs on the home (its credentials moved with it, Epic 37)
	if wholeMachine && supervisor.RelayWanted(cfg) {
		if p, err := supervisor.BuildRelay(sopts); err != nil {
			fmt.Fprintf(os.Stderr, "[serve] the cloud relay agent does not run: %v\n", err)
		} else {
			if pg != nil && pg.Frozen() {
				// a switch under way (or this home fenced): the machine taking over may run
				// it already with the same credentials; it starts when the switch is undone
				p.OnDemand = true
				fmt.Fprintln(os.Stderr, "[serve] this home is frozen for a switch: the cloud relay agent waits")
			}
			procs = append(procs, p)
		}
	} else if wholeMachine && reconciled && (pg == nil || !pg.Frozen()) {
		// with its credentials here and cloud.link off, built dormant: enabling the
		// component starts it without a restart (story 51.04)
		if p, ok := supervisor.BuildHeldRelay(sopts); ok {
			procs = append(procs, p)
		}
	}
	for _, r := range roles {
		if r == supervisor.RoleTVSlot {
			// a single slot instance (--role tv-slot --slot blue)
			p, err := supervisor.BuildSlot(opts.slot, sopts)
			if err != nil {
				return err
			}
			p.OnDemand = false
			procs = append(procs, p)
			continue
		}
		p, err := supervisor.Build(r, sopts)
		if err != nil {
			return err
		}
		procs = append(procs, p)
		if r == supervisor.RolePipeline {
			// [pipeline] instances = N (Epic 35 story 35.8): extra transcription workers
			extra, err := supervisor.BuildPipelineInstances(sopts)
			if err != nil {
				return err
			}
			procs = append(procs, extra...)
			// the search index in a worker of its own, away from the share's stalls
			index, err := supervisor.BuildIndexWorker(sopts)
			if err != nil {
				return err
			}
			procs = append(procs, index...)
			// Epic 43 story 43.5: the search index is in Postgres. A copy of the
			// Chroma vectors not done is finished now (nothing is embedded again), and
			// Chroma's files go only the start after it is done
			supervisor.RetireChroma(cfg, os.Stderr)
			copyChroma, err := supervisor.BuildChromaCopy(sopts)
			if err != nil {
				return err
			}
			procs = append(procs, copyChroma...)
		}
		// Epic 33 story 33.1: the streaming role is the front door; the channel
		// engine runs in the TV slots next to it (live + hot standby; the third
		// on request)
		if r == supervisor.RoleStreaming && supervisor.SlotsEnabled(cfg) {
			slots, err := supervisor.BuildSlots(sopts)
			if err != nil {
				return err
			}
			procs = append(procs, slots...)
		}
	}

	// If only the web role was requested, there are no child processes;
	// block on the web server until signalled.
	if len(procs) == 0 {
		if webSrv == nil {
			return fmt.Errorf("nothing to run: --role web with --no-web leaves no services")
		}
		startComponents(ctx, cfg, nil, false, compLoops, releaseDir, os.Stderr, nil)
		<-ctx.Done()
		return shutdownWeb(webSrv)
	}

	// Epic 38 story 38.12: inside the desktop app every role waits for the
	// database step (an update's dump, then the migrations, the dump put back when
	// they fail; an older release refused) and the pipeline for its venv
	// (serve_appbundle.go).
	bundle := config.AppBundle()
	if bundle != "" {
		procs = appBundleGates(cfg, bundle, pg, procs, os.Stderr)
	} else if releaseDir != "" && wholeMachine && node == nil && containsRole(roles, supervisor.RoleAPI) {
		// Epic 35: a plain server home dumps and migrates at a new release's start too
		if t := homeDatabase(cfg, pg); t != nil {
			ext := t
			if pg != nil {
				ext = nil
			}
			procs = layoutHomeGates(cfg, releaseDir, pg, ext, procs,
				updatesDirOf(cfg, releaseDir), os.Stderr)
		}
	}

	// Epic 51 story 51.03: the components' desired state, seeded once from what this
	// home runs today, before the roles start (serve_components.go)
	if wholeMachine && containsRole(roles, supervisor.RoleAPI) {
		procs = componentsAtBoot(ctx, supervisor.FileKeys(cfg, fileCfg), opts, releaseDir, llmProc, node, procs, os.Stderr)
	}

	// Run children. Each one is restarted on its own when it crashes or
	// hangs ([supervisor] in server.toml, Story 22.9); Run returns on a
	// signal, or on a child exit with restart = "never". Then drain the
	// web server too.
	policy, err := supervisor.PolicyFromConfig(cfg.Supervisor)
	if err != nil {
		return err
	}
	// The addresses in effect (the defaults and server.toml's) must not clash among
	// themselves: refused here, naming both owners, before any child starts into
	// "address already in use" and crash-loops on it.
	if err := supervisor.CheckBinds(procs, serveBinds(cfg, webSrv != nil, policy.AdminAddr)...); err != nil {
		return err
	}
	supOpts := []supervisor.Option{
		supervisor.WithEventSink(supervisor.NewFileSink(filepath.Join(cfg.Server.DataDir, "supervisor", "events.jsonl"), 0)),
		supervisor.WithExitHook(supervisor.SlotExitReporter(cfg.Server.StreamAddr)),
	}
	if llmOpt != nil {
		supOpts = append(supOpts, llmOpt)
	}
	if kept := keptStreaming(cfg); kept != nil {
		// a TV slot bound to the release before (a TV held there, story 35.6) finds its
		// binary in the app's kept payload or the runtime's other directory
		supOpts = append(supOpts, supervisor.WithKeptStreaming(kept))
	}
	if dir := handoverDir(releaseDir); dir != "" {
		// story 35.7: the TV processes' record, and the adoption of those the supervisor
		// before handed over
		supOpts = append(supOpts, supervisor.WithHandover(dir, launcherPID()))
	}
	// the ffmpeg every role runs, checked now and every ten minutes: the System
	// health page shows the verdict (Epic 39: on Linux the distribution's)
	exe, _ := os.Executable()
	supOpts = append(supOpts, supervisor.WithFFmpeg(ffmpeg.Watch(ctx,
		func() ffmpeg.Tools { return ffmpeg.Find(cfg.Media, config.AppPayload(exe), cfg.StateDir()) }, ffmpeg.WatchInterval, os.Stderr)))
	// Epic 53 story 53.02: every role's output on disk, per service, by the log keeper
	var echo io.Writer = os.Stderr
	if supervisor.ChildStderr != nil {
		echo = supervisor.ChildStderr
	}
	keeper, stopKeeper := startLogKeeper(cfg, node, echo)
	defer stopKeeper()
	supOpts = append(supOpts, keeperSpool(keeper))
	sup := supervisor.New(procs, policy, supOpts...)
	// Epic 51 story 51.04: the gates of the processes set before any starts (the last
	// desired state seen, cached), then reconciled while serve runs
	po := pluginsOpts(cfg, sopts, pluginsHost)
	if po != nil && node != nil && node.agent != nil {
		// a joined machine fetches its home's plugin packages (story 54.42 §2) over its
		// cluster link first, signed otherwise, as it fetches releases
		mirror := homeMirrorClient(node.agent)
		mirror.Link = &homemirror.LocalLink{API: "http://" + supervisor.LocalAddr(cfg.Server.Listen, ports.APIPublic.PortString()),
			TokenFile: supervisor.LocalTokenPath(cfg)}
		po.home, po.gpu = mirror, servesGPU()
	}
	packsRoutes := startComponents(ctx, cfg, sup, wholeMachine, compLoops, releaseDir, os.Stderr, po)
	// Epic 53 story 53.03: /status.json on the web port, from the supervisor alone
	startStatusBoard(ctx, cfg, sup, packsRoutes.rec, node)
	// Epic 53 story 53.04: the recovery console, and the tray's one-time link
	recoveryLink := startRecovery(recoveryDeps{cfg: cfg, sup: sup, rec: packsRoutes.rec, keeper: keeper,
		upd: upd.Load, releaseDir: releaseDir})
	if pg != nil {
		// what the cluster's machines may reach of it follows the cluster: it listens
		// beyond this machine only while one may connect (a start again to change that)
		go pg.WatchReach(ctx, pgbundle.ReachEvery, func() error { return sup.Restart(supervisor.RolePostgres, "") }, os.Stderr)
		// and no machine's copy stays kept out of it once its schema is settled
		go pg.WatchCopies(ctx, pgbundle.CopiesEvery, func() bool { return schemaSettled(cfg.StateDir()) }, os.Stderr)
	}
	var stopCopy func()
	if cp != nil {
		stopCopy = runNodeCopy(ctx, cfg, cp, procs, sup)
	}
	token := ""
	if node != nil {
		token = node.token
	} else if containsRole(roles, supervisor.RoleAPI) {
		// the home's API calls the supervisor's switchover endpoints with it
		if t, err := machineagent.WriteToken(supervisor.LocalTokenPath(cfg)); err == nil {
			token = t
		} else {
			fmt.Fprintf(os.Stderr, "[serve] level=error cannot write the local token (the API's switchover calls, "+
				"the logs page's files and the update endpoints are refused): %v\n", err)
		}
	}
	sw.set(pg, cp, stopCopy, token, func(r supervisor.Role, on bool) error { return sup.Want(r, "", on) })
	if u := upd.Load(); u != nil {
		u.setSupervisor(sup)
		u.setAPI(procs)
	}
	admin := recoveryAdmin(sw.adminHandler(node.adminHandler(sup.Handler())), recoveryLink)
	if u := upd.Load(); u != nil {
		admin = u.adminHandler(admin, token)
	}
	// the web's Storage & discovery settings (serve_config.go)
	cadm := newConfigAdmin(cfg, token, releaseDir)
	cadm.singleRole = !wholeMachine
	// Epic 53 story 53.11: the Retention page and detailed logs (serve_logs_config.go)
	cadm.logs = &logsAdmin{keeper: keeper, restart: sup.RestartComponent}
	admin = cadm.adminHandler(admin)
	// Epic 51 story 51.16: install, remove and offline files of asset components (serve_packs.go)
	packsRoutes.token = token
	admin = packsRoutes.adminHandler(admin)
	admin = logFilesAdmin(admin, token, logDirs)
	mm := &machineMetrics{Dir: logDirs.Updates, Comps: packsRoutes.metrics, Host: newHostMetrics(cfg.Server.DataDir)}
	machMetrics.Store(mm)
	admin = metricsAdmin(admin, mm)
	if adminSrv := startSupervisorAdmin(policy.AdminAddr, admin); adminSrv != nil {
		defer func() { _ = shutdownWeb(adminSrv) }()
	}
	startConfirms(ctx, sup, apppayload.DatabasePath(cfg.StateDir()), bundle, releaseDir, func() *updater.Journal {
		if u := upd.Load(); u != nil && u.m != nil {
			return u.m.Status().Journal
		}
		return nil
	})
	if bundle != "" {
		go confirmAppPayload(ctx, sup, cfg.StateDir(), bundle)
		go finishMove(ctx, sup, cfg)
	}
	runErr := sup.Run(ctx, opts.grace)
	if webSrv != nil {
		_ = shutdownWeb(webSrv)
	}
	if restart.Load() {
		stopStamp()
		os.Exit(exitRestart) // drained: the launcher starts current again
	}
	if reloaded.Load() {
		return errReload
	}
	return runErr
}

// startSupervisorAdmin serves the supervisor's state (GET /processes)
// on its loopback admin address; the api proxies it to
// /api/system/processes. A bind failure is logged, not fatal.
func startSupervisorAdmin(addr string, h http.Handler) *http.Server {
	if addr == "" {
		return nil
	}
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "[serve] supervisor admin endpoint on %s failed (continuing): %v\n", addr, err)
		}
	}()
	fmt.Fprintf(os.Stderr, "[serve] supervisor state on http://%s/processes\n", addr)
	return srv
}

// resolveRoles maps the --role flag onto the supervised roles plus a
// flag for whether to serve the web UI in-process.
func resolveRoles(opts serveOptions) (roles []supervisor.Role, serveWeb bool) {
	switch opts.role {
	case "", "all":
		return allRoles, true
	case "web":
		return nil, true
	case string(supervisor.RoleAPI):
		return []supervisor.Role{supervisor.RoleAPI}, false
	case string(supervisor.RoleStreaming):
		return []supervisor.Role{supervisor.RoleStreaming}, false
	case string(supervisor.RolePipeline):
		return []supervisor.Role{supervisor.RolePipeline}, false
	case string(supervisor.RoleTVSlot):
		return []supervisor.Role{supervisor.RoleTVSlot}, false
	default:
		// Unknown role: treat as "all" but the build step will still
		// only launch the known set. Surface a hint.
		fmt.Fprintf(os.Stderr, "[serve] unknown --role %q; starting all roles\n", opts.role)
		return allRoles, true
	}
}

func containsRole(roles []supervisor.Role, want supervisor.Role) bool {
	for _, r := range roles {
		if r == want {
			return true
		}
	}
	return false
}

// startWebServer stands up the in-process SPA server. It serves the
// embedded UI and reverse-proxies /api to the API listen address so the
// whole app is reachable from a single origin (the web port). The port speaks
// TLS with wt's certificate and plain HTTP where story 35.17 allows it
// (serve_web_tls.go).
//
// On a full node (node != nil) live TV, the guide and the lineup go to the home's front
// door, and a VOD session the home serves (the fallback) to the home's streaming port;
// VOD stays on this machine's streaming role (Epic 35 design §11.3).
func startWebServer(cfg config.Config, node *nodeServices, wt *webTLS) (*http.Server, error) {
	srv := &http.Server{
		Addr:              cfg.Server.WebListen,
		Handler:           plainGate(webHandler(cfg, node)),
		ReadHeaderTimeout: 10 * time.Second,
	}
	// Bind before returning: a web port that cannot be bound stops serve with the
	// reason instead of a log line nobody reads.
	ln, err := net.Listen("tcp", cfg.Server.WebListen)
	if err != nil {
		return nil, fmt.Errorf("web UI cannot listen on %s (web_listen in %s): %w", cfg.Server.WebListen, config.Path(), err)
	}
	sl := newSniffListener(ln, wt.config())
	go func() {
		if err := srv.Serve(sl); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "[serve] web server error: %v\n", err)
		}
	}()
	return srv, nil
}

// servePorts checks the binds serve is about to use. Serving every role, a port
// another program holds moves into the fallback range and server.toml is updated
// (config/ports.go); a port another running Maktaba holds stops serve. A single
// role (containers, orchestrators) never moves a port: a taken one stops serve.
func servePorts(cfg *config.Config, found bool, role string, noWeb bool) error {
	var keys []string
	single := true
	switch role {
	case "", "all":
		single = false
		keys = []string{"listen", "stream_addr"}
		if !noWeb {
			keys = append(keys, "web_listen")
		}
	case "web":
		keys = []string{"web_listen"}
	case string(supervisor.RoleAPI):
		keys = []string{"listen"}
	case string(supervisor.RoleStreaming):
		keys = []string{"stream_addr"}
	default:
		return nil
	}
	o := config.PortOptions{Keys: keys, Wait: servePortWait}
	if single {
		probe := *cfg
		moved, err := probe.ReconcilePorts(portProbe(), o)
		if err != nil {
			return err
		}
		if len(moved) > 0 {
			return fmt.Errorf("%s %s is in use by another program: free it or set %s in %s",
				moved[0].Key, moved[0].From, moved[0].Key, config.Path())
		}
		return nil
	}
	moved, err := reconcilePorts(cfg, config.Path(), o, os.Stderr, found)
	// Epic 59 story 59.08: Settings → This machine shows what moved, and who holds the port
	if moves := portMovesOf(moved); len(moves) > 0 {
		runningPortMoves.Store(&moves)
	}
	if err == nil && len(moved) > 0 && !found {
		fmt.Fprintf(os.Stderr, "  port: no server.toml at %s; the new address(es) hold for this run only\n", config.Path())
	}
	return err
}

// webHandler is the web port: the embedded UI, /api/ proxied to the API
// and live TV proxied to the streaming service. Every page it renders
// itself (errors, "restarting") follows the system theme (pagetheme).
func webHandler(cfg config.Config, node *nodeServices) http.Handler {
	mux := http.NewServeMux()

	// Reverse-proxy /api/* to the API service so the SPA can talk to a
	// same-origin backend. Best-effort: if the target is unparseable we
	// simply don't mount the proxy and the SPA points elsewhere.
	api := apiOrigin(cfg.Server.Listen)
	if api != nil {
		proxy := httputil.NewSingleHostReverseProxy(api)
		apiDirector := proxy.Director            //nolint:staticcheck // SA1019: Director, not Rewrite, until its own change: Rewrite drops and sets the X-Forwarded headers differently
		proxy.Director = func(r *http.Request) { //nolint:staticcheck // SA1019, as above
			apiDirector(r)
			keepRelayMark(r)
			keepRelayCap(r)
		}
		// this machine's API is down or restarting: a themed page for a browser
		proxy.ErrorHandler = apiUnreachable
		mux.Handle("/api/", proxy)
	}

	// Live TV through the web port: the channel HLS the player loads
	// (/stream/...) and the XMLTV guide + M3U lineup, proxied to the
	// streaming service so the browser stays on one origin. The guide
	// and lineup are public; /stream/ needs a signed-in session and only
	// the paths the web app loads (stream_gate.go).
	streamProxy := newStreamProxy(cfg.Server.StreamAddr)
	publicProxy, gated := streamProxy, streamProxy
	allow := allowedStreamPath
	if node != nil {
		home := homeStreamProxy(supervisor.HomeStreamURL(node.node))
		publicProxy = home
		// story 35.16 AC14: the VOD fallback on the machine's cluster link when it is up
		gated = nodeStreamRouter(streamProxy, home, node.HomeAway, vodOverLink("http://"+supervisor.LocalAddr(cfg.Server.Listen, ports.APIPublic.PortString()),
			supervisor.LocalTokenPath(cfg), home))
		allow = allowedNodeStreamPath
	}
	for _, p := range publicStreamPaths {
		mux.Handle(p, publicProxy)
	}
	if api != nil {
		gate := newStreamGate(gated, api)
		gate.allow = allow
		// a channel's signed URL opens only the home's streaming service, which
		// verifies it (Epic 57 story 57.10)
		gate.channelSig = node == nil
		mux.Handle("/stream/", gate)
	} else {
		mux.Handle("/stream/", http.HandlerFunc(pagetheme.NotFound))
	}

	// Epic 53 story 53.03: the home's status, answered by the supervisor (never proxied),
	// with the API and Postgres down
	mux.Handle("/status.json", http.HandlerFunc(serveStatusJSON))
	// Epic 53 story 53.04: the recovery console, the supervisor's own page
	mux.Handle("/recovery", http.HandlerFunc(serveRecoveryHTTP))
	mux.Handle("/recovery/", http.HandlerFunc(serveRecoveryHTTP))
	// the metrics are the API admin's (loopback): the web port says where, never the
	// app's page with a 200 a scraper would take for metrics
	mux.Handle("/metrics", metricsElsewhere(cfg.Server.AdminAddr))
	mux.Handle("/", webui.Handler("/api/", "/stream/"))
	return mux
}

// metricsElsewhere answers /metrics on the web port: a 404 that names the address
// Prometheus scrapes, the API's admin listener ([server] admin_addr, 127.0.0.1:9100 by
// default), which carries the API's, its plugins' (maktaba_plugin_relay_*), the
// supervisor's and the joined machines' families. The web port listens on the network, so
// it does not proxy them.
func metricsElsewhere(adminAddr string) http.Handler {
	at := "http://" + supervisor.LocalAddr(adminAddr, ports.APIAdmin.PortString()) + "/metrics"
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "metrics are not served on the web port: scrape "+at+
			" on this machine ([server] admin_addr)\n")
	})
}

// publicStreamPaths are the web-port paths the streaming service serves
// without a session (/stream/ goes through the streamGate).
var publicStreamPaths = []string{"/xmltv.xml", "/lineup.m3u"}

// newStreamProxy reverse-proxies to the streaming service on this host.
// FlushInterval -1 flushes every write: live playlists and MPEG-TS must
// not sit in a buffer.
func newStreamProxy(streamAddr string) http.Handler {
	target := &url.URL{Scheme: "http", Host: supervisor.LocalAddr(streamAddr, ports.StreamingPublic.PortString())}
	proxy := httputil.NewSingleHostReverseProxy(target)
	director := proxy.Director               //nolint:staticcheck // SA1019: Director, not Rewrite, until its own change: Rewrite drops and sets the X-Forwarded headers differently
	proxy.Director = func(r *http.Request) { //nolint:staticcheck // SA1019, as above
		director(r)
		// the web session is for the API only, never the streaming service
		r.Header.Del("Cookie")
		r.Header.Del("Authorization")
		// only the relay agent on loopback marks a request relayed, and only a relayed one
		// carries Maktaba Cloud's bitrate cap (Epic 50 story 50.19)
		keepRelayMark(r)
		keepRelayCap(r)
	}
	proxy.FlushInterval = -1
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		stderrProxyError(streamProxyErrs, "stream proxy", r, err)
		if pagetheme.WantsHTML(r) {
			pagetheme.Write(w, pagetheme.Page{
				Status:       http.StatusBadGateway,
				Title:        "Live TV unavailable · Maktaba",
				Heading:      "Live TV is not reachable",
				Message:      "The streaming service on this server is not answering. It may be starting or restarting.",
				Detail:       err.Error(),
				RetrySeconds: 10,
				Links:        []pagetheme.Link{{Href: "/", Text: "Back to Maktaba"}},
			})
			return
		}
		http.Error(w, "live TV is not reachable: "+err.Error(), http.StatusBadGateway)
	}
	return proxy
}

// apiUnreachable answers a /api/ request the API did not take (it is
// down, starting or restarting): a browser that navigated there (a report
// page, a link) gets a themed page that retries; the web app's fetches
// get a problem+json body they can show. Logged once per window per distinct error, and
// not for a client that went away (logProxyError).
// keepRelayMark keeps X-Maktaba-Via on a request to the API only when it came from
// loopback: the relay agent (maktaba-cloudlink) reaches the home through this port on
// loopback and marks what came from the internet (Epic 32.9: the API then reports
// remote.via_relay and never takes the request for one of this machine's programs).
// From any other peer the header is a client's own claim and is dropped, as the API's
// StripVia does.
func keepRelayMark(r *http.Request) {
	if r.Header.Get("X-Maktaba-Via") == "" {
		return
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		r.Header.Del("X-Maktaba-Via")
	}
}

// keepRelayCap keeps Maktaba Cloud's bitrate cap (X-Maktaba-Relay-Cap-Kbps, story 50.19)
// only on a request the relay agent forwarded: run after keepRelayMark, so a client's own
// relay mark is already gone. On the LAN and over direct access nothing is capped.
func keepRelayCap(r *http.Request) {
	if r.Header.Get("X-Maktaba-Via") != "relay" {
		r.Header.Del("X-Maktaba-Relay-Cap-Kbps")
	}
}

func apiUnreachable(w http.ResponseWriter, r *http.Request, err error) {
	stderrProxyError(apiProxyErrs, "api proxy", r, err)
	if pagetheme.WantsHTML(r) {
		lang := recovery.Lang(r.Header.Get("Accept-Language"))
		links := []pagetheme.Link{{Href: "/", Text: "Back to Maktaba"}}
		// Epic 53 story 53.04: after a minute down, an admin may open the recovery page
		if apiDown.since(time.Now()) >= time.Minute {
			links = append(links, pagetheme.Link{Href: "/recovery", Text: recovery.T(lang, "restarting.openRecovery")})
		}
		detail := err.Error()
		if down := downGroups(lang); down != "" {
			detail = down
		}
		pagetheme.Write(w, pagetheme.Page{
			Status:       http.StatusBadGateway,
			Title:        "Maktaba is restarting",
			Heading:      "Maktaba is starting up",
			Message:      "The Maktaba API on this server is not answering yet. It is usually starting, restarting or updating; this page reloads by itself.",
			Detail:       detail,
			RetrySeconds: 5,
			Links:        links,
		})
		return
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Retry-After", "5")
	w.WriteHeader(http.StatusBadGateway)
	_, _ = fmt.Fprintf(w, `{"type":"about:blank","title":"API unreachable","status":502,"detail":%q}`,
		"the Maktaba API is not answering (starting or restarting)")
}

// apiDown is how long the API has failed the proxy: a failure more than 30 s after the
// last one starts a new streak.
var apiDown downStreak

type downStreak struct {
	mu          sync.Mutex
	first, last time.Time
}

// since records a failure at now and says how long the streak has lasted.
func (d *downStreak) since(now time.Time) time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last.IsZero() || now.Sub(d.last) > 30*time.Second {
		d.first = now
	}
	d.last = now
	return now.Sub(d.first)
}

// downGroups says which parts /status.json has down ("" when none or not known yet), in
// the page's language.
func downGroups(lang string) string {
	b := serveStatus.Load()
	if b == nil {
		return ""
	}
	doc := b.Doc()
	var parts []string
	for _, g := range supervisor.StatusGroups {
		st := doc.Components[g.Name]
		if st == supervisor.StatusOK || st == supervisor.StatusOff || st == "" {
			continue
		}
		parts = append(parts, recovery.T(lang, "status.group."+g.Name)+": "+recovery.T(lang, "status.state."+st))
	}
	return strings.Join(parts, " · ")
}

// apiOrigin turns the API bind spec into a dialable loopback URL for the
// reverse proxy (a 0.0.0.0 bind is reachable via 127.0.0.1 on-host).
func apiOrigin(listen string) *url.URL {
	port := mdns.PortFromListen(listen, ports.APIPublic.Port)
	u, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	if err != nil {
		return nil
	}
	return u
}

func shutdownWeb(srv *http.Server) error {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
