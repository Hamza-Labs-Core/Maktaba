package supervisor

import (
	"context"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/hostinfo"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
	sharedplugins "github.com/Hamza-Labs-Core/Maktaba/shared/plugins"
)

// The supervisor's reconciler (Epic 51 story 51.04): it reads this machine's desired
// state, opens and closes the gates of the processes (Allow) and runs the supervisor's
// own loops of switchable components, requirements first and dependents stopped first,
// and reports what it sees as component_status rows of part "supervisor".
//
// Level based: every pass compares desired state with what runs and acts on the
// difference, so a missed notification is caught up by the next one. A pass runs when
// the desired state changes (components_changed, or the store's 30 s revision poll) and
// every Tick on what the supervisor already holds (no query): a process that came up
// lets its dependents start, a crash is reported.
//
// A component with no desired row runs as today's server.toml built it (Phase 1: the
// seed, story 51.03, writes rows equal to it). [components] reconcile = "off" opens and
// closes nothing: every process runs as built, and the status says reconcile_off.

// EnvComponentsReconcile is the kill switch every child is given when [components]
// reconcile = "off": its own runner reports and acts on nothing (stories 51.05, 51.06).
const EnvComponentsReconcile = "MAKTABA_COMPONENTS_RECONCILE"

// EnvComponentsCapabilitiesGate is `[components] capabilities_gate = "off"` as the
// roles read it (the api's components.EnvCapabilitiesGate, story 51.09).
const EnvComponentsCapabilitiesGate = "MAKTABA_COMPONENTS_CAPABILITIES_GATE"

// StatusPart is the part the supervisor's status rows carry.
const StatusPart = "supervisor"

// CondReconciled is the condition that says why the reconciler does not act on a
// component: reconcile_off, boot_flag or env_override.
const CondReconciled = "Reconciled"

// Reason codes the supervisor reports (the catalog's reasons).
const (
	reasonCrashLoop     = "crash_loop"
	reasonDependencyOff = "dependency_off"
	reasonHeld          = "held"
	reasonLicence       = "licence_missing"
	reasonPlatform      = "platform_unsupported"
	reasonMemory        = "not_enough_memory"
	reasonNotInPayload  = "not_in_payload"
	reasonReconcileOff  = "reconcile_off"
	ReasonBootFlag      = "boot_flag"
	ReasonEnvOverride   = "env_override"
	// ReasonBridgeNetwork: a container on a Docker bridge, where multicast reaches no
	// device (Epic 59 story 59.08)
	ReasonBridgeNetwork  = "bridge_network"
	condTrue, condFalse  = "true", "false"
	condUnknown          = "unknown"
	reconcileTick        = time.Second
	reconcileRetry       = 2 * time.Second
	statusRetry          = 5 * time.Second
	defaultReconcileMach = store.Home
)

// Loop is a loop the supervisor runs for a switchable component
// (supervisor:mdns, supervisor:backups). The reconciler gives it its own context:
// cancelled when the component is turned off.
type Loop struct {
	Name string // "supervisor:<name>", as the catalog lists it
	Run  func(ctx context.Context)
	// ConfigOn: it runs when its component has no desired row (today's server.toml).
	ConfigOn bool
	// Forced, when set (boot_flag, env_override), keeps it as ForcedOn for this boot,
	// whatever the desired state, and is reported.
	Forced       string
	ForcedOn     bool
	ForcedParams map[string]any
	component    string
}

// AssetState answers whether an asset component is installed on this machine.
type AssetState interface {
	Installed(id string) bool
}

// AssetFailures is an AssetState that also says why an asset's last install failed (ok
// false: it did not, or none ran this boot).
type AssetFailures interface {
	Failed(id string) (reason string, params map[string]any, ok bool)
}

// gateTable is what the reconciler reads and drives: *Supervisor (tests give a fake).
type gateTable interface {
	procViews() []procView
	Allow(role Role, instance string, on bool) error
}

// StatusReporter writes a part's status rows (*store.Store is one).
type StatusReporter interface {
	ReportStatus(ctx context.Context, machine, part string, rows []store.Status) error
}

// Reconciler is the supervisor's component loop. Set its fields, Prime it before the
// supervisor's Run, then Run it.
type Reconciler struct {
	Catalog *components.Catalog
	// RunnerComponents answers, per shared runner group, the components its first-party
	// plugins serve (nil: sharedplugins.FirstPartyGroupComponents). A group's runner is held
	// while none of them is on.
	RunnerComponents func() map[string][]string
	// Source is the desired state (nil: none; the gates follow the cache, else today's).
	Source   store.Source
	Listener store.Listener // nil: poll only (or NewListener)
	// NewListener, when set, makes the Listener once the database first answers (a
	// listener made while it is down would wait for it).
	NewListener func(onError func(error)) (store.Listener, error)
	Status      StatusReporter // nil: no status written
	Machine     string         // store.Home or this node's id
	// CachePath is <state>/components.json ("": no cache).
	CachePath string
	Bundle    string
	// Off is [components] reconcile = "off".
	Off bool
	// SafeMode keeps every component but components.SafeModeComponents off for this
	// boot, the always-on ones too (Epic 53 story 53.05), reason boot_flag; the desired
	// state is never written.
	SafeMode bool
	Loops    []*Loop
	Log      io.Writer
	// Tick is how often a pass runs on what the supervisor holds (0: 1 s).
	Tick time.Duration
	// After is the store poll's timer (nil: time.After); Retry how often the first read
	// is tried until the database answers (0: 2 s).
	After func(time.Duration) <-chan time.Time
	Retry time.Duration
	// Platform is this machine's (default GOOS-GOARCH); FreeMB its free memory, asked
	// before a dormant process first starts (nil: not checked).
	Platform string
	FreeMB   func() int64
	Now      func() time.Time
	// Assets says which asset components are on this machine (story 51.16): a pack asset
	// a component requires blocks it until installed (nil: assets are not checked).
	// Models never block.
	Assets AssetState
	// OnDesired gets each desired state read from the database (the asset half acts on
	// it: packs.Runner).
	OnDesired func(desired map[string]store.Desired)
	// RSS reads the resident memory of running pids, in bytes (hostinfo.ProcessRSS; nil:
	// not measured): sampled every rssEvery for the rows' rss_mb (story 51.14).
	RSS func(pids []int) map[int]uint64
	// CPU reads the processor time running pids have used since they started
	// (hostinfo.ProcessCPU; nil: not measured): sampled with RSS for the rows' cpu_pct, the
	// share of one core used since the last sample (story 54.52).
	CPU func(pids []int) map[int]time.Duration
	// Story 54.53. Parents lists the machine's processes by parent (nil: a process is
	// measured without those it started); GPU reads their graphics use (nil: not measured);
	// GroupRSS is the memory processes that share most of theirs hold together.
	Parents  func() map[int]int
	GPU      func(pids []int) hostinfo.GPUUse
	GroupRSS func(pids []int) uint64
	// Models is what the machine's Python processes report loaded, by pid (ReadModels).
	// since answers when a pid's supervised process started, and whether it runs.
	Models func(since func(pid int) (time.Time, bool)) map[int][]LoadedModel
	// PluginGate, when set, is a plugin entry's gate beyond its desired row (Epic 54,
	// story 54.37 §3: incompatible, grants_needed, unreviewed_disallowed …): "" when it
	// passes. An on-demand component (plugins.host) runs its process only while one of
	// the plugins it serves is enabled, not held and passes (nil: every plugin passes).
	PluginGate func(id string) string
	// Overlay, when set, adjusts each status row before it is written (the plugins
	// runner: plugins.host's sandbox_partial and the step of a sandbox_unavailable).
	Overlay func(row *store.Status)

	table gateTable
	// plugins is the catalog with the installed plugins' entries (SetPluginCatalog);
	// nil: Catalog
	plugins atomic.Pointer[components.Catalog]

	mu       sync.Mutex
	desired  map[string]store.Desired
	rev      int64
	fromDB   bool
	cached   bool
	loops    map[string]*loopRun
	written  []store.Status
	nextTry  time.Time
	lastErr  string
	updates  chan desiredUpdate
	passes   int
	loopsCtx context.Context
	health   map[string]*compHealth           // story 51.14: transitions and last errors, by component
	rssAt    time.Time                        // the last RSS sample
	rss      map[string]int64                 // by component, MB, as last written (hysteresis: rssMoved)
	rssParts map[string]map[string]int64      // by component and process, MB (story 54.44: a shared runner group's own number)
	cpu      useShares                        // cpu_pct (story 54.52)
	cpuTree  treeTime                         // processor time with each process's children (story 54.53)
	gpu      useShares                        // gpu_pct
	gpuTree  treeTime                         // graphics time, the same way
	gpuMem   map[string]map[string]int64      // the cards' memory by component and process, MB
	gpuOK    bool                             // the driver answers per process
	shared   sharedRead                       // Postgres's memory, read rarely
	models   map[string]map[string]heldModels // what each component's processes have loaded

	gpuReading bool                      // a graphics read runs (readGPU)
	inline     bool                      // tests: read the graphics driver in the pass itself
	phases     map[string]ComponentPhase // the last pass's phase of each component (Phases)
}

// Phases is each component's phase and reason as the last pass found them (Epic 53 story
// 53.03: /status.json reads off from here, without Postgres).
func (r *Reconciler) Phases() map[string]ComponentPhase {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]ComponentPhase, len(r.phases))
	for k, v := range r.phases {
		out[k] = v
	}
	return out
}

// compHealth is what the status rows' detail carries of one component beyond its phase
// (story 51.14): the time from the generation acted on to the phase it reached, and the
// last failure seen (kept after it recovers, until the supervisor restarts).
type compHealth struct {
	gen        int64
	actedAt    time.Time
	pending    bool
	phase      string
	transition map[string]any // {to, seconds}
	lastError  map[string]any // {code, at}
}

// settledPhase is a phase a change ends in (not one it passes through).
func settledPhase(p string) bool {
	switch p {
	case components.PhaseStarting, components.PhaseDraining, components.PhaseInstalling, components.PhaseRemoving, "":
		return false
	}
	return true
}

// healthDetail updates the component's transition and last error from the phase this
// pass shows, and returns them as detail fields.
func (r *Reconciler) healthDetail(id string, gen int64, phase, reason string) map[string]any {
	now := time.Now()
	if r.Now != nil {
		now = r.Now()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.health == nil {
		r.health = map[string]*compHealth{}
	}
	h := r.health[id]
	if h == nil {
		h = &compHealth{gen: -1}
		r.health[id] = h
	}
	if h.gen != gen {
		h.gen, h.actedAt, h.pending = gen, now, true
	}
	if h.pending && settledPhase(phase) {
		h.pending = false
		secs := now.Sub(h.actedAt).Seconds()
		h.transition = map[string]any{"to": phase, "seconds": float64(int64(secs*1000)) / 1000}
	}
	if phase == components.PhaseFailed && h.phase != components.PhaseFailed {
		code := reason
		if code == "" {
			code = components.PhaseFailed
		}
		h.lastError = map[string]any{"code": code, "at": now.UTC().Format(time.RFC3339Nano)}
	}
	h.phase = phase
	out := map[string]any{}
	if h.transition != nil {
		out["last_transition"] = h.transition
	}
	if h.lastError != nil {
		out["last_error"] = h.lastError
	}
	return out
}

type desiredUpdate struct {
	desired map[string]store.Desired
	rev     int64
}

type loopRun struct {
	cancel    context.CancelFunc
	done      chan struct{}
	stopping  bool
	stoppedAt time.Time
	ended     bool // returned on its own while on: not started again until turned off and on
	warned    bool
}

// NewReconciler is a reconciler for sup's processes.
func NewReconciler(sup *Supervisor) *Reconciler {
	return &Reconciler{table: sup, Catalog: sup.catalog, Machine: defaultReconcileMach, Bundle: "full"}
}

// cat is the catalog a pass reads: the plugins' merged one once set, else Catalog.
func (r *Reconciler) cat() *components.Catalog {
	if c := r.plugins.Load(); c != nil {
		return c
	}
	if r.Catalog == nil {
		return components.Default()
	}
	return r.Catalog
}

// SetPluginCatalog swaps in the catalog with the installed plugins' entries (story 54.37
// §2): a pass reads it whole. nil goes back to Catalog.
func (r *Reconciler) SetPluginCatalog(c *components.Catalog) { r.plugins.Store(c) }

func (r *Reconciler) defaults() {
	if r.Catalog == nil {
		r.Catalog = components.Default()
	}
	if r.Log == nil {
		r.Log = os.Stderr
	}
	if r.Now == nil {
		r.Now = time.Now
	}
	if r.Tick <= 0 {
		r.Tick = reconcileTick
	}
	if r.Retry <= 0 {
		r.Retry = reconcileRetry
	}
	if r.Platform == "" {
		r.Platform = runtime.GOOS + "-" + runtime.GOARCH
	}
	if r.Machine == "" {
		r.Machine = defaultReconcileMach
	}
	if r.loops == nil {
		r.loops = map[string]*loopRun{}
	}
	for _, l := range r.Loops {
		if l.component == "" {
			host, name := splitLoop(l.Name)
			if comp, ok := r.Catalog.ByLoop(host, name); ok {
				l.component = comp.ID
			}
		}
	}
}

func splitLoop(n string) (string, string) {
	for i := range len(n) {
		if n[i] == ':' {
			return n[:i], n[i+1:]
		}
	}
	return n, ""
}

func (r *Reconciler) logf(format string, args ...any) {
	fmt.Fprintf(r.Log, "[components] "+format+"\n", args...)
}

// Prime sets the gates before the supervisor starts anything: from the cache of the last
// desired state the reconciler saw (a held component never starts during the boot), or
// as server.toml built the processes when there is none.
func (r *Reconciler) Prime() {
	r.defaults()
	if r.Off {
		r.logf("reconcile = \"off\" in server.toml: the processes run as server.toml builds them; status only")
		return
	}
	if r.CachePath != "" {
		d, rev, ok, err := readCompCache(r.CachePath, r.Machine)
		if err != nil {
			r.logf("level=warn the desired state's cache cannot be read (the gates follow server.toml until the database answers): %v", err)
		}
		if ok {
			r.mu.Lock()
			r.desired, r.rev, r.cached = d, rev, true
			r.mu.Unlock()
			r.logf("the gates follow the cached desired state (revision %d) until the database answers", rev)
		}
	}
	r.applyGates(r.table.procViews(), nil)
}

// Run reconciles until ctx ends. Prime first.
func (r *Reconciler) Run(ctx context.Context) {
	r.defaults()
	r.mu.Lock()
	r.updates = make(chan desiredUpdate, 1)
	r.loopsCtx = ctx
	r.mu.Unlock()
	if r.Source != nil {
		go r.watch(ctx)
	}
	t := time.NewTicker(r.Tick)
	defer t.Stop()
	r.pass(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case u := <-r.updates:
			r.mu.Lock()
			changed := !r.fromDB || r.rev != u.rev || !reflect.DeepEqual(r.desired, u.desired)
			first := !r.fromDB
			if r.cached && r.rev > u.rev && first {
				r.logf("the cache's revision %d is newer than the database's %d (a restored database): the database wins",
					r.rev, u.rev)
			}
			r.desired, r.rev, r.fromDB = u.desired, u.rev, true
			r.mu.Unlock()
			n := r.pass(ctx)
			if r.OnDesired != nil {
				r.OnDesired(u.desired)
			}
			if changed {
				if r.CachePath != "" && !r.Off {
					if err := writeCompCache(r.CachePath, r.Machine, r.Bundle, u.desired, u.rev, r.Now()); err != nil {
						r.logf("level=warn the desired state's cache cannot be written: %v", err)
					}
				}
				r.logf("components_reconciled changed=%d revision=%d", n, u.rev)
			}
		case <-t.C:
			r.pass(ctx)
		}
	}
}

// watch reads the desired state: tried every Retry until the database answers (it may
// start after the supervisor), then the store's Watcher.
func (r *Reconciler) watch(ctx context.Context) {
	var first map[string]store.Desired
	var rev int64
	for {
		d, v, err := r.Source.Desired(ctx, r.Machine)
		if err == nil {
			first, rev = d, v
			break
		}
		r.readFailed(ctx, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.Retry):
		}
	}
	r.readOK()
	if r.Listener == nil && r.NewListener != nil {
		l, err := r.NewListener(func(err error) { r.readFailed(ctx, fmt.Errorf("listener: %w", err)) })
		if err != nil {
			r.logf("level=warn no components_changed listener (the desired state is polled every %s): %v",
				store.DefaultPoll, err)
		} else {
			r.Listener = l
			defer func() { _ = l.Close() }()
		}
	}
	w := &store.Watcher{Source: &primedSource{Source: r.Source, d: first, rev: rev}, Machine: r.Machine,
		Listener: r.Listener, After: r.After,
		OnError: func(err error) { r.readFailed(ctx, err) }}
	_ = w.Run(ctx, func(d map[string]store.Desired, v int64) {
		r.readOK()
		select {
		case r.updates <- desiredUpdate{d, v}:
		case <-ctx.Done():
		}
	})
}

// readFailed logs a failed read of the desired state once until it changes.
func (r *Reconciler) readFailed(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	r.mu.Lock()
	same := r.lastErr == err.Error()
	r.lastErr = err.Error()
	r.mu.Unlock()
	if !same {
		r.logf("level=warn the desired state cannot be read (the gates stay as they are; tried again): %v", err)
	}
}

func (r *Reconciler) readOK() {
	r.mu.Lock()
	was := r.lastErr
	r.lastErr = ""
	r.mu.Unlock()
	if was != "" {
		r.logf("the desired state is read again")
	}
}

// primedSource answers its first Desired with the read already made (the Watcher loads at
// its start: no second query).
type primedSource struct {
	store.Source
	once sync.Once
	d    map[string]store.Desired
	rev  int64
}

func (p *primedSource) Desired(ctx context.Context, machine string) (map[string]store.Desired, int64, error) {
	used := true
	p.once.Do(func() { used = false })
	if !used {
		return p.d, p.rev, nil
	}
	return p.Source.Desired(ctx, machine)
}

// decision is a component's gate and why.
type decision struct {
	open     bool
	phase    string // the phase while closed
	conds    []store.Condition
	gen      int64
	evalReqs bool
	// idle: an on-demand component that may run but serves nothing on now (story 54.37
	// §4): its process is kept stopped, and it reads running with detail idle
	idle bool
}

func cond(typ, status, reason string, params map[string]any) store.Condition {
	return store.Condition{Type: typ, Status: status, Reason: reason, Params: params}
}

// decide is one component's gate from the desired state and what runs (views of every
// process, by component), with open the gate as it is now (for the start-only checks).
func (r *Reconciler) decide(comp *components.Component, procs map[string][]procView, loop *Loop,
	desired map[string]store.Desired, wasOpen bool) decision {
	id := comp.ID
	own := procs[id]
	byDefault := loop != nil && loop.ConfigOn
	for _, p := range own {
		if !p.Dormant {
			byDefault = true
		}
	}
	d, has := desired[id]
	dec := decision{gen: d.Generation}
	switch {
	case r.SafeMode && !components.SafeModeAllows(id):
		dec.phase = components.PhaseOff
		dec.conds = append(dec.conds, cond(CondReconciled, condFalse, ReasonBootFlag,
			map[string]any{"flag": components.SafeModeFlag}))
		return dec
	case !comp.Switchable:
		dec.open = true
		return dec
	case r.Off:
		dec.open = byDefault
		if loop != nil && loop.Forced != "" {
			dec.open = loop.ForcedOn
		}
		dec.phase = components.PhaseOff
		dec.conds = append(dec.conds, cond(CondReconciled, condFalse, reasonReconcileOff, nil))
		return dec
	case loop != nil && loop.Forced != "":
		dec.open = loop.ForcedOn
		dec.phase = components.PhaseOff
		dec.conds = append(dec.conds, cond(CondReconciled, condFalse, loop.Forced, loop.ForcedParams))
		return dec
	case !has && !comp.OnDemand:
		dec.open = byDefault
		dec.phase = components.PhaseOff
		return dec
	case !has:
		// an on-demand process with no row follows its catalog default (on): whether it
		// runs is the plugins' to say
	case d.Want == components.WantAbsent:
		dec.phase = components.PhaseNotInstalled
		return dec
	case d.Want != components.WantEnabled:
		dec.phase = components.PhaseOff
		return dec
	case d.Hold != nil:
		dec.phase = components.PhaseStopped
		dec.conds = append(dec.conds, cond(components.CondReady, condFalse, reasonHeld,
			map[string]any{"by": d.Hold.By}))
		return dec
	case comp.Licence != "" && !d.LicensedAt(r.Now()):
		// the licence does not grant it (story 51.19): it waits, the want kept
		dec.phase = components.PhaseWaiting
		dec.conds = append(dec.conds, cond(components.CondLicensed, condFalse, reasonLicence,
			map[string]any{"feature": comp.Licence}))
		return dec
	}
	dec.phase = components.PhaseWaiting
	if len(comp.Platforms) > 0 && !slices.Contains(comp.Platforms, r.Platform) {
		dec.conds = append(dec.conds, cond(components.CondSupported, condFalse, reasonPlatform,
			map[string]any{"platform": r.Platform}))
		return dec
	}
	dec.evalReqs = true
	met, unknown, off := r.requirements(id, procs, desired)
	switch {
	case !met && off != "":
		dec.conds = append(dec.conds, cond(components.CondRequirementsMet, condFalse, reasonDependencyOff,
			map[string]any{"component": off}))
		return dec
	case !met:
		dec.conds = append(dec.conds, cond(components.CondRequirementsMet, condUnknown, "",
			map[string]any{"component": unknown}))
		return dec
	}
	dec.conds = append(dec.conds, cond(components.CondRequirementsMet, condTrue, "", nil))
	// its program is not on this machine (a dormant ollama before its pack is installed):
	// it waits, the want kept, and starts once the program is there
	if !wasOpen && len(own) > 0 && allMissing(own) {
		dec.conds = append(dec.conds, cond(components.CondInstalled, condFalse, reasonNotInPayload, nil))
		return dec
	}
	// a process today's server.toml leaves out is checked for memory before it first
	// starts, never to stop one that runs
	if !wasOpen && r.FreeMB != nil && comp.Resources.RAMMB > 0 && len(own) > 0 && allDormant(own) {
		if free := r.FreeMB(); free > 0 && free < int64(comp.Resources.RAMMB) {
			dec.conds = append(dec.conds, cond(components.CondSupported, condFalse, reasonMemory,
				map[string]any{"free_mb": free, "ram_mb": comp.Resources.RAMMB}))
			return dec
		}
	}
	if comp.OnDemand && !r.needed(comp.ID, desired) {
		dec.idle, dec.phase = true, components.PhaseRunning
		return dec
	}
	dec.open = true
	return dec
}

// needed reports whether an on-demand component serves a component that is on now: a
// plugin entry that requires it, enabled, not held and passing its gates (PluginGate).
func (r *Reconciler) needed(id string, desired map[string]store.Desired) bool {
	if id == PluginRunnersComponent {
		return r.firstPartyNeeded(desired)
	}
	for _, dep := range r.cat().Dependents(id) {
		c, ok := r.cat().Get(dep)
		if !ok || c.Kind != components.KindPlugin {
			continue
		}
		d, has := desired[dep]
		if !has || d.Want != components.WantEnabled || d.Hold != nil {
			continue
		}
		if r.PluginGate != nil && r.PluginGate(dep) != "" {
			continue
		}
		return true
	}
	return false
}

func allMissing(ps []procView) bool {
	for _, p := range ps {
		if !p.Missing || p.Running {
			return false
		}
	}
	return true
}

func allDormant(ps []procView) bool {
	for _, p := range ps {
		if !p.Dormant {
			return false
		}
	}
	return true
}

// requirements reports whether every requirement of id is met on this machine. When one
// is not: unknown names a requirement that is on but not running yet, off one that is
// turned off (dependency_off). A requirement the supervisor runs here must be Running;
// one another runner runs (a stage group, a loop) must be enabled and not held; a pack
// asset with a desired row must be installed (Assets, story 51.16: waiting until it is);
// a model, or any asset when Assets is nil, is not checked.
func (r *Reconciler) requirements(id string, procs map[string][]procView, desired map[string]store.Desired) (met bool, unknown, off string) {
	met = true
	for _, req := range r.cat().Requires(id) {
		groupMet, groupUnknown, groupOff := false, "", ""
		for _, alt := range req.AnyOf {
			comp, ok := r.cat().Get(alt)
			d, has := desired[alt]
			if ok && comp.Kind == components.KindAsset && r.Assets != nil && has &&
				strings.HasPrefix(comp.SourceFor(r.Platform), "pack:") && !r.Assets.Installed(alt) {
				// a pack asset not on this machine yet: waiting for its install
				if groupUnknown == "" {
					groupUnknown = alt
				}
				continue
			}
			if !ok || comp.Kind == components.KindAsset {
				groupMet = true
				break
			}
			on := !has || (d.Want == components.WantEnabled && d.Hold == nil &&
				(comp.Licence == "" || d.LicensedAt(r.Now())))
			if own := procs[alt]; len(own) > 0 {
				if on && phaseOfProcs(own) == components.PhaseRunning && gateOpen(own) {
					groupMet = true
					break
				}
				if on && groupUnknown == "" {
					groupUnknown = alt
				}
			} else if on {
				groupMet = true
				break
			}
			if !on && groupOff == "" {
				groupOff = alt
			}
		}
		if groupMet {
			continue
		}
		met = false
		if groupUnknown != "" {
			if unknown == "" {
				unknown = groupUnknown
			}
		} else if off == "" {
			off = groupOff
		}
	}
	if off != "" {
		unknown = ""
	}
	return met, unknown, off
}

// modelWait is the condition of a component that needs a model this machine does not
// have (Assets): RequirementsMet unknown naming the model while it is not there, false
// with the install's reason when that failed. ok is false when every model group it
// requires has one installed (or Assets is nil). A model does not close the gate (the
// pipeline may fetch one itself): only the status says what it waits on.
func (r *Reconciler) modelWait(id string) (store.Condition, bool) {
	if r.Assets == nil {
		return store.Condition{}, false
	}
	for _, req := range r.cat().Requires(id) {
		var models []string
		have := false
		for _, alt := range req.AnyOf {
			comp, ok := r.cat().Get(alt)
			if !ok || comp.Kind != components.KindAsset || !components.IsModelSource(comp.SourceFor(r.Platform)) {
				continue
			}
			models = append(models, alt)
			if r.Assets.Installed(alt) {
				have = true
				break
			}
		}
		if have || len(models) == 0 {
			continue
		}
		if f, ok := r.Assets.(AssetFailures); ok {
			for _, m := range models {
				if why, params, failed := f.Failed(m); failed {
					p := map[string]any{"component": m}
					for k, v := range params {
						p[k] = v
					}
					return cond(components.CondRequirementsMet, condFalse, why, p), true
				}
			}
		}
		return cond(components.CondRequirementsMet, condUnknown, "", map[string]any{"component": models[0]}), true
	}
	return store.Condition{}, false
}

// replaceCond is cs with c in place of the condition of its type (appended when none).
func replaceCond(cs []store.Condition, c store.Condition) []store.Condition {
	out := make([]store.Condition, 0, len(cs)+1)
	for _, x := range cs {
		if x.Type != c.Type {
			out = append(out, x)
		}
	}
	return append(out, c)
}

func gateOpen(ps []procView) bool {
	for _, p := range ps {
		if p.Allowed {
			return true
		}
	}
	return false
}

// phaseOfProcs is the worst phase of a component's processes (store's rollup rank); "off"
// when none counts.
func phaseOfProcs(ps []procView) string {
	rows := []store.Status{}
	for _, p := range ps {
		if ph, _, ok := procPhase(p); ok {
			rows = append(rows, store.Status{Phase: ph})
		}
	}
	if len(rows) == 0 {
		return components.PhaseOff
	}
	return store.Rollup(rows).Phase
}

// reconciled is the components the supervisor has something of here, in Order().
func (r *Reconciler) reconciled(procs map[string][]procView) []*components.Component {
	var out []*components.Component
	for _, id := range r.cat().Order() {
		comp, _ := r.cat().Get(id)
		if len(procs[id]) > 0 || r.loopOf(id) != nil {
			out = append(out, comp)
		}
	}
	return out
}

func (r *Reconciler) loopOf(id string) *Loop {
	for _, l := range r.Loops {
		if l.component == id {
			return l
		}
	}
	return nil
}

func byComponent(views []procView) map[string][]procView {
	m := map[string][]procView{}
	for _, v := range views {
		if v.Component != "" {
			m[v.Component] = append(m[v.Component], v)
		}
	}
	return m
}

// applyGates decides every component and opens and closes the process gates: closes in
// reverse order first (dependents stop first), then opens in order (requirements first).
// It returns the decisions and how many gates moved. loops, when not nil, gets each
// loop's component decision.
func (r *Reconciler) applyGates(views []procView, loops map[string]decision) (map[string]decision, int) {
	r.mu.Lock()
	desired := r.desired
	r.mu.Unlock()
	procs := byComponent(views)
	comps := r.reconciled(procs)
	decs := make(map[string]decision, len(comps))
	for _, comp := range comps {
		decs[comp.ID] = r.decide(comp, procs, r.loopOf(comp.ID), desired, gateOpen(procs[comp.ID]) || r.loopOn(comp.ID))
		if loops != nil {
			loops[comp.ID] = decs[comp.ID]
		}
	}
	if r.Off {
		return decs, 0
	}
	moved := 0
	// Epic 54: a shared runner group's own gate, within core.plugin_runners (open, not
	// switchable): held while none of the components its plugins serve is on
	runnerOpen := func(p procView) bool {
		return decs[PluginRunnersComponent].open && r.runnerGroupOn(p.Instance, decs, procs, desired)
	}
	for _, p := range procs[PluginRunnersComponent] {
		open := runnerOpen(p)
		switch {
		case !open && (p.Allowed || (p.Running && !p.Draining)):
			if err := r.table.Allow(p.Role, p.Instance, false); err != nil {
				r.logf("level=warn %s/%s: %v", p.Role, p.Instance, err)
			}
			moved++
		case open && !p.Allowed:
			if err := r.table.Allow(p.Role, p.Instance, true); err != nil {
				r.logf("level=warn %s/%s: %v", p.Role, p.Instance, err)
			}
			moved++
		}
	}
	for i := len(comps) - 1; i >= 0; i-- {
		id := comps[i].ID
		if id == PluginRunnersComponent || decs[id].open || (!comps[i].Switchable && !r.SafeMode) {
			continue
		}
		for _, p := range procs[id] {
			if p.Allowed || (p.Running && !p.Draining) {
				if err := r.table.Allow(p.Role, p.Instance, false); err != nil {
					r.logf("level=warn %s/%s: %v", p.Role, p.Instance, err)
				}
				moved++
			}
		}
	}
	for _, comp := range comps {
		if !decs[comp.ID].open || comp.ID == PluginRunnersComponent {
			continue
		}
		for _, p := range procs[comp.ID] {
			if !p.Allowed {
				if err := r.table.Allow(p.Role, p.Instance, true); err != nil {
					r.logf("level=warn %s/%s: %v", p.Role, p.Instance, err)
				}
				moved++
			}
		}
	}
	return decs, moved
}

// runnerGroupOn reports whether a shared runner group serves a component that is on: its
// decision opens it (enabled, or on by default, and passing its gates). A stages-only
// component has no process to reconcile, so it is decided here the same way.
func (r *Reconciler) runnerGroupOn(group string, decs map[string]decision,
	procs map[string][]procView, desired map[string]store.Desired) bool {
	of := r.RunnerComponents
	if of == nil {
		of = sharedplugins.FirstPartyGroupComponents
	}
	for _, id := range of()[group] {
		d, ok := decs[id]
		if !ok {
			comp, known := r.cat().Get(id)
			if !known {
				continue
			}
			d = r.decide(comp, procs, r.loopOf(id), desired, false)
		}
		if d.open {
			return true
		}
	}
	return false
}

func (r *Reconciler) loopOn(id string) bool {
	l := r.loopOf(id)
	if l == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	run := r.loops[l.Name]
	return run != nil && !run.stopping
}

// RestartLoops restarts the supervisor's loops of component id (an admin's restart,
// story 51.08, #636): a running one is stopped as a switch-off stops it, and the next
// pass (every Tick) starts it again once it returned, its gate still open; one that
// ended on its own starts again at the next pass. It answers how many: 0 when id has
// no loop here or it is off.
func (r *Reconciler) RestartLoops(id string) int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, l := range r.Loops {
		if l.component != id {
			continue
		}
		run := r.loops[l.Name]
		switch {
		case run == nil || run.stopping:
		case run.ended:
			r.loops[l.Name] = nil
			n++
		default:
			run.stopping, run.stoppedAt = true, r.Now()
			run.cancel()
			n++
			r.logf("%s: restarted (component %s): its loop is stopped and starts again", l.Name, id)
		}
	}
	return n
}

// pass is one reconcile: gates, loops, status. It returns how many things it changed.
func (r *Reconciler) pass(ctx context.Context) int {
	decs, moved := r.applyGates(r.table.procViews(), nil)
	moved += r.applyLoops(ctx, decs)
	r.mu.Lock()
	r.passes++
	r.mu.Unlock()
	r.report(ctx, decs)
	return moved
}

// applyLoops starts and stops the supervisor's loops as their components' gates say.
func (r *Reconciler) applyLoops(ctx context.Context, decs map[string]decision) int {
	moved := 0
	for _, l := range r.Loops {
		dec, ok := decs[l.component]
		open := ok && dec.open
		if l.component == "" {
			open = l.ConfigOn
		}
		r.mu.Lock()
		run := r.loops[l.Name]
		if run != nil {
			select {
			case <-run.done:
				if run.stopping {
					r.loops[l.Name], run = nil, nil
				} else {
					run.ended = true
				}
			default:
			}
		}
		switch {
		case open && run == nil && ctx.Err() == nil:
			lctx, cancel := context.WithCancel(ctx)
			run = &loopRun{cancel: cancel, done: make(chan struct{})}
			r.loops[l.Name] = run
			go r.runLoop(lctx, l, run.done)
			moved++
		case !open && run != nil && run.ended:
			r.loops[l.Name] = nil // turned off after it ended on its own: may start again
		case !open && run != nil && !run.stopping:
			run.stopping, run.stoppedAt = true, r.Now()
			run.cancel()
			r.logf("%s: its component %s is off: its loop is stopped", l.Name, l.component)
			moved++
		case run != nil && run.stopping && !run.warned:
			comp, _ := r.cat().Get(l.component)
			grace := time.Duration(components.DefaultStopGraceS) * time.Second
			if comp != nil && comp.StopGraceS > 0 {
				grace = time.Duration(comp.StopGraceS) * time.Second
			}
			if r.Now().Sub(run.stoppedAt) > grace {
				run.warned = true
				r.logf("level=warn %s has not returned %s after it was stopped (a backup dump ends first)", l.Name, grace)
			}
		}
		r.mu.Unlock()
	}
	return moved
}

func (r *Reconciler) runLoop(ctx context.Context, l *Loop, done chan struct{}) {
	defer close(done)
	defer func() {
		if p := recover(); p != nil {
			r.logf("level=error %s panicked: %v\n%s", l.Name, p, debug.Stack())
		}
	}()
	l.Run(ctx)
}

// rows is the status of every component the supervisor has something of here.
func (r *Reconciler) rows(decs map[string]decision) []store.Status {
	views := r.table.procViews()
	r.sampleRSS(views)
	procs := byComponent(views)
	var out []store.Status
	for _, comp := range r.reconciled(procs) {
		dec := decs[comp.ID]
		row := store.Status{ID: comp.ID, ObservedGeneration: dec.gen}
		own := procs[comp.ID]
		phase, reason := "", ""
		restarts := 0
		rows := []store.Status{}
		for _, p := range own {
			restarts += p.Restarts
			if ph, why, ok := procPhase(p); ok {
				rows = append(rows, store.Status{Phase: ph, Conditions: []store.Condition{{Reason: why}}})
			}
		}
		if l := r.loopOf(comp.ID); l != nil {
			rows = append(rows, store.Status{Phase: r.loopPhase(l)})
		}
		if len(rows) > 0 {
			worst := store.Rollup(rows)
			phase = worst.Phase
			if len(worst.Conditions) > 0 {
				reason = worst.Conditions[0].Reason
			}
		} else {
			phase = components.PhaseOff
		}
		if !dec.open && phase != components.PhaseDraining && (comp.Switchable || r.SafeMode) && !r.Off {
			phase = dec.phase
		}
		// an on-demand process that serves nothing on now: it would run (story 54.37 §4),
		// and reads running, idle; a failed one (a sandbox that cannot start) says so
		if dec.idle && phase == components.PhaseRunning {
			for _, p := range own {
				if p.FailReason != "" {
					phase, reason = components.PhaseFailed, p.FailReason
				}
			}
		}
		// open and running, but a model it needs is not on this machine (or its install
		// failed): it can do nothing yet, and says what it waits on
		if dec.open && (phase == components.PhaseRunning || phase == components.PhaseDegraded ||
			phase == components.PhaseStarting) && comp.Switchable && !r.Off {
			if c, ok := r.modelWait(comp.ID); ok {
				phase, reason = components.PhaseWaiting, c.Reason
				dec.conds = replaceCond(dec.conds, c)
			}
		}
		row.Phase = phase
		row.Conditions = append(row.Conditions, dec.conds...)
		ready := cond(components.CondReady, condFalse, reason, nil)
		if phase == components.PhaseRunning || phase == components.PhaseDegraded {
			ready.Status = condTrue
		}
		if !hasCond(row.Conditions, components.CondReady) {
			row.Conditions = append(row.Conditions, ready)
		}
		detail := r.healthDetail(comp.ID, dec.gen, phase, reason)
		if restarts > 0 {
			detail["restarts"] = restarts
		}
		if n := restarts24(own); n > 0 {
			detail["restarts_24h"] = n
		}
		if mb, ok := r.rssOf(comp.ID, own); ok {
			detail["rss_mb"] = mb
			if parts, ok := r.rssPartsOf(comp.ID); ok {
				detail["rss_parts"] = parts
			}
		}
		if pct, parts, ok := r.cpuOf(comp.ID, own); ok {
			detail["cpu_pct"] = pct
			if parts != nil {
				detail["cpu_parts"] = parts
			}
		}
		r.gpuDetail(comp.ID, own, detail)
		if ms := r.modelsOf(comp.ID, own); ms != nil {
			detail["models"] = ms
		}
		if dec.idle && phase == components.PhaseRunning {
			detail["idle"] = true
		}
		// the component's plugin runners that failed (core.plugin_runners' groups,
		// transcription's ml-N, search's index): System health names the stages that run in
		// the worker meanwhile
		if f := failedRunners(own); len(f) > 0 {
			detail["failed_runners"] = f
		}
		if len(detail) > 0 {
			row.Detail = detail
		}
		if r.Overlay != nil {
			r.Overlay(&row)
		}
		out = append(out, row)
	}
	return out
}

func hasCond(cs []store.Condition, typ string) bool {
	for _, c := range cs {
		if c.Type == typ {
			return true
		}
	}
	return false
}

func (r *Reconciler) loopPhase(l *Loop) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	run := r.loops[l.Name]
	switch {
	case run == nil:
		return components.PhaseOff
	case run.stopping:
		return components.PhaseDraining
	case run.ended:
		return components.PhaseOff
	}
	return components.PhaseRunning
}

// report writes the status rows when they changed since the last write (an idle machine
// writes nothing: N12). A failed write is tried again after statusRetry.
func (r *Reconciler) report(ctx context.Context, decs map[string]decision) {
	rows := r.rows(decs)
	r.mu.Lock()
	r.phases = make(map[string]ComponentPhase, len(rows))
	for _, row := range rows {
		ph := ComponentPhase{Phase: row.Phase}
		for _, c := range row.Conditions {
			if c.Reason != "" {
				ph.Reason = c.Reason
				break
			}
		}
		r.phases[row.ID] = ph
	}
	r.mu.Unlock()
	if r.Status == nil {
		return
	}
	now := r.Now()
	r.mu.Lock()
	prev := r.written
	// a condition keeps the time it last changed
	for i := range rows {
		for j := range rows[i].Conditions {
			c := &rows[i].Conditions[j]
			c.Generation = rows[i].ObservedGeneration
			c.ChangedAt = now
			for _, p := range prev {
				if p.ID != rows[i].ID {
					continue
				}
				for _, pc := range p.Conditions {
					if pc.Type == c.Type && pc.Status == c.Status {
						c.ChangedAt = pc.ChangedAt
					}
				}
			}
		}
	}
	same := prev != nil && reflect.DeepEqual(prev, rows)
	wait := now.Before(r.nextTry)
	r.mu.Unlock()
	if same || wait {
		return
	}
	if err := r.Status.ReportStatus(ctx, r.Machine, StatusPart, rows); err != nil {
		r.mu.Lock()
		r.nextTry = now.Add(statusRetry)
		r.mu.Unlock()
		if ctx.Err() == nil {
			r.readFailed(ctx, fmt.Errorf("status: %w", err))
		}
		return
	}
	r.mu.Lock()
	r.written = rows
	r.nextTry = time.Time{}
	r.mu.Unlock()
}

// firstPartyNeeded: the plugin runners run while a component whose stages a first-party
// plugin implements is on (story 54.23 §1): a core one always, another while enabled and
// not held.
func (r *Reconciler) firstPartyNeeded(desired map[string]store.Desired) bool {
	for _, c := range r.cat().Components() {
		if c.Plugin == "" {
			continue
		}
		if !c.Switchable {
			return true
		}
		if d, ok := desired[c.ID]; ok && d.Want == components.WantEnabled && d.Hold == nil {
			return true
		}
	}
	return false
}

// failedRunners is the instances of the plugin runners among procs that failed and are
// not held, sorted (none: nil).
func failedRunners(procs []procView) []string {
	var out []string
	for _, p := range procs {
		if p.Role == RolePluginRunner && p.State == StateFailed && p.Instance != "" && p.Allowed {
			out = append(out, p.Instance)
		}
	}
	slices.Sort(out)
	return out
}
