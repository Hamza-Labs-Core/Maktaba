// Package systemstatus answers "is everything OK, and if not, what is wrong
// and what do I do" for the System health page (/admin/health):
//
//	GET /api/admin/system/status   (admin) every part of Maktaba, each ok /
//	                               degraded / down with a plain reason, when
//	                               it was checked and its help entry, and
//	                               the overall state
//
// The public liveness contract (GET /api/system/health, Story 21.4) is not
// touched: it stays the unauthenticated probe the orchestrator polls. This
// endpoint is the admin's view and reads far more: the database, the
// streaming service and its machines, the pipeline, the worker registry,
// Epic 40's dependency checks and queue health, Plex Live TV, the TV
// changes and slots, and the supervised processes when maktaba-server runs
// them.
//
// Every check runs at the same time under its own deadline (rules
// system_health.check_timeout_ms); a check that does not answer in time is
// reported as not answering, never waited for. The whole answer is reused
// for system_health.cache_seconds, so many open pages cost one round.
package systemstatus

import "time"

// Status values of an Item and of the Report.
const (
	StatusOK       = "ok"
	StatusDegraded = "degraded"
	StatusDown     = "down"
)

// Groups the page shows the items in, in this order.
const (
	GroupServices     = "services"
	GroupWorkers      = "workers"
	GroupDependencies = "dependencies"
	GroupIntegrations = "integrations"
	GroupQueuesTV     = "queues_tv"
)

// Kinds of item. Each is a help entry: /help/system-health#item-<kind>
// ("_" becomes "-"); help_coverage_test.go keeps them in step.
const (
	KindAPI           = "api"
	KindPostgres      = "postgres"
	KindStreaming     = "streaming"
	KindPipeline      = "pipeline"
	KindProcess       = "process"
	KindWorkers       = "workers"
	KindWorker        = "worker"
	KindStreamingHost = "streaming_host"
	KindDependency    = "dependency"
	KindPlexLiveTV    = "plex_livetv"
	KindQueues        = "queues"
	KindTVChannels    = "tv_channels"
	KindTVChange      = "tv_change"
	KindTVSlot        = "tv_slot"
	KindTVTuner       = "tv_tuner"
	// KindHostAccess: can the server read the library folders (macOS's
	// Full Disk Access, a share that is not mounted).
	KindHostAccess = "host_access"
	// KindComponents: the components that failed or stay degraded (Epic 51).
	KindComponents = "components"
	// KindPluginRunners: Maktaba's own plugin runners that failed, and the stages set to
	// run as plugins that run in the worker meanwhile (Epic 54).
	KindPluginRunners = "plugin_runners"
	// KindHostLoad: the load of the machine this server runs on (hostload.go).
	KindHostLoad = "host_load"
	// KindUpdateCheck: whether the home can read GitHub's list of releases (update_check.go).
	KindUpdateCheck = "update_check"
	// KindStorageCheck: whether each machine reads its libraries through its path map
	// (its pipeline's storage check: a dropped mount, an empty mount point; storagecheck.go).
	KindStorageCheck = "storage_check"
	// KindDiskSpace: the free space of the data disk and the startup disk (diskspace.go).
	KindDiskSpace = "disk_space"
	// KindMachinePath: whether each joined machine reaches the home straight, or through
	// another device (cluster.ClassifyPath; help topic machine-network).
	KindMachinePath = "machine_path"
	// KindFileCheck: the video files that changed though their date did not (filecheck.go).
	KindFileCheck = "file_check"
)

// Kinds lists every kind (the help coverage test).
var Kinds = []string{
	KindAPI, KindPostgres, KindStreaming, KindPipeline, KindProcess, KindWorkers, KindWorker,
	KindStreamingHost, KindDependency, KindPlexLiveTV, KindQueues, KindTVChannels, KindTVChange,
	KindTVSlot, KindTVTuner, KindHostAccess, KindComponents, KindPluginRunners, KindHostLoad, KindUpdateCheck,
	KindStorageCheck, KindDiskSpace, KindMachinePath, KindFileCheck,
}

// Item is one part of Maktaba on the page.
type Item struct {
	// ID is stable across answers: "api", "worker:<id>", "dependency:<name>".
	ID    string `json:"id"`
	Group string `json:"group"`
	Kind  string `json:"kind"`
	// Name is what the page shows as the item's title (a machine, a share).
	Name   string `json:"name"`
	Status string `json:"status"`
	// Code names the reason for the web catalog (health.reason.<code>), with
	// Params; Reason is the same in English, for a client without the code.
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
	Reason string         `json:"reason"`
	// Critical: this item down makes the whole page Down.
	Critical bool `json:"critical,omitempty"`
	// History: a stale record kept for reference (a worker replaced by a
	// newer one on the same machine); never a failure.
	History bool `json:"history,omitempty"`
	// Attention: ok, but something waits for the admin (a TV change to
	// approve, items that need you).
	Attention   bool      `json:"attention,omitempty"`
	LastChecked time.Time `json:"last_checked"`
	// Help is the help entry key (the kind); the web app turns it into
	// /help/system-health#item-<kind>.
	Help string `json:"help"`
	// Link is the app page that shows more, when there is one.
	Link    string         `json:"link,omitempty"`
	Details map[string]any `json:"details,omitempty"`
}

// Report is the GET /api/admin/system/status body.
type Report struct {
	Status string `json:"status"`
	// Code / Params / Reason say why, the same way an item does.
	Code      string         `json:"code"`
	Params    map[string]any `json:"params,omitempty"`
	Reason    string         `json:"reason"`
	CheckedAt time.Time      `json:"checked_at"`
	Items     []Item         `json:"items"`
	Rules     Rules          `json:"rules"`
	// Processes says whether maktaba-server supervises the processes
	// (the page keeps its Processes card either way).
	Processes bool `json:"processes_supervised"`
}
