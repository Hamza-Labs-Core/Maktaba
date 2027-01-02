package main

// /config/ on the supervisor's loopback admin (Epic 45, story 45.3): the
// settings the web's Storage & discovery page changes in server.toml, and a
// restart to take them. The API proxies it for its admins; the per-boot local
// token is required on every route.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/layout"
)

// configAdmin serves /config/settings, /config/restart and /config/storage
// (serve_storage.go).
type configAdmin struct {
	// path is the server.toml serve reads.
	path string
	// running is what this serve started with.
	running config.Editable
	token   string
	// restart asks the launcher to start serve again (nil: no launcher).
	restart func() error
	checks  config.Checks
	// reload asks serve to stop every process and start again in-process, with
	// server.toml read anew (a storage move; a restart where no launcher runs it)
	reload func()
	// runningBackups is [backups] as serve started with it (nil: as saved)
	runningBackups *config.BackupSettings
	// logs: the keeper and the log index's restart, for /config/logs (nil: no keeper)
	logs *logsAdmin
	// singleRole: this serve runs one role (--role), so no relay agent runs beside it
	singleRole bool

	mu sync.Mutex // one write at a time
}

// newConfigAdmin: restarts go through the launcher's restart request when serve
// runs under it (the file watchLauncher takes).
func newConfigAdmin(cfg config.Config, token, releaseDir string) *configAdmin {
	c := &configAdmin{path: config.Path(), running: config.EditableOf(cfg), token: token,
		reload: func() { time.AfterFunc(answerFirst, requestReload) }}
	bk := cfg.Backups.Settings()
	c.runningBackups = &bk
	if os.Getenv(layout.EnvLauncher) == "1" && releaseDir != "" {
		c.restart = restartLayout(releaseDir).RequestRestart
	}
	return c
}

// settingsDoc is GET /config/settings' answer.
type settingsDoc struct {
	File          string          `json:"file"`
	Saved         config.Editable `json:"saved"`
	Running       config.Editable `json:"running"`
	RestartNeeded bool            `json:"restart_needed"`
	CanRestart    bool            `json:"can_restart"`
	// Pinned are the addresses whose port a variable of the container's environment sets
	// (Epic 59 story 59.08): field (listen, web_listen, stream_addr) -> the variable. The page
	// shows them as set there; a change here is refused (pinnedErrors).
	Pinned map[string]string `json:"pinned,omitempty"`
}

// pinnedFields are the settings document's address fields a port variable can set.
var pinnedFields = []string{config.PinAPI, config.PinWeb, config.PinStream}

// pinnedOf is settingsDoc.Pinned for cfg.
func pinnedOf(cfg config.Config) map[string]string {
	var out map[string]string
	for _, k := range pinnedFields {
		if env := cfg.PinnedBy(k); env != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[k] = env
		}
	}
	return out
}

// pinnedErrors refuses a change to an address whose port the environment sets: it would be
// written to server.toml and never used.
func pinnedErrors(cfg config.Config, changed []string) []config.FieldError {
	var errs []config.FieldError
	for _, f := range changed {
		k := strings.TrimPrefix(f, "server.")
		if env := cfg.PinnedBy(k); env != "" && slices.Contains(pinnedFields, k) {
			errs = append(errs, config.FieldError{Field: f,
				Message: fmt.Sprintf("%s in the container's settings sets this port: change it there", env)})
		}
	}
	return errs
}

// adminHandler adds /config/ to base.
func (c *configAdmin) adminHandler(base http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", base)
	mux.HandleFunc("/config/", func(w http.ResponseWriter, r *http.Request) {
		if !c.authorized(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if c.storageRoutes(w, r) || c.backupsRoutes(w, r) || c.logsRoutes(w, r) || c.machineRoutes(w, r) || c.speechRoutes(w, r) || c.cloudRoutes(w, r) {
			return
		}
		switch {
		case r.URL.Path == "/config/settings" && r.Method == http.MethodGet:
			c.get(w)
		case r.URL.Path == "/config/settings" && r.Method == http.MethodPut:
			c.put(w, r)
		case r.URL.Path == "/config/restart" && r.Method == http.MethodPost:
			c.postRestart(w)
		case r.URL.Path == "/config/settings" || r.URL.Path == "/config/restart":
			http.Error(w, "method", http.StatusMethodNotAllowed)
		default:
			http.NotFound(w, r)
		}
	})
	return mux
}

func (c *configAdmin) doc() (settingsDoc, error) {
	cfg, _, err := config.LoadFrom(c.path)
	if err != nil {
		return settingsDoc{}, err
	}
	saved := config.EditableOf(cfg)
	return settingsDoc{
		File:          c.path,
		Saved:         saved,
		Running:       c.running,
		RestartNeeded: !reflect.DeepEqual(saved, c.running),
		CanRestart:    c.restart != nil || c.reload != nil,
		Pinned:        pinnedOf(cfg),
	}, nil
}

func (c *configAdmin) get(w http.ResponseWriter) {
	d, err := c.doc()
	if err != nil {
		writeConfigJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeConfigJSON(w, http.StatusOK, d)
}

func (c *configAdmin) put(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	var patch config.SettingsPatch
	if err := json.Unmarshal(body, &patch); err != nil {
		writeConfigJSON(w, http.StatusBadRequest, map[string]string{"error": "the settings: " + err.Error()})
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// load, change, save: every other key of the file stays as it is
	cfg, _, err := config.LoadFrom(c.path)
	if err != nil {
		writeConfigJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	saved := config.EditableOf(cfg)
	next := saved
	next.Media.PathMap = append([]config.PathPair{}, saved.Media.PathMap...)
	next.Media.Roots = append([]string{}, saved.Media.Roots...)
	changed := patch.Apply(&next)
	if errs := pinnedErrors(cfg, changed); len(errs) > 0 {
		writeConfigJSON(w, http.StatusUnprocessableEntity, map[string]any{"errors": errs})
		return
	}
	if errs := config.OnlyChanged(c.checks.Validate(next, saved, c.running), changed); len(errs) > 0 {
		writeConfigJSON(w, http.StatusUnprocessableEntity, map[string]any{"errors": errs})
		return
	}
	if len(changed) > 0 {
		next.Into(&cfg)
		if err := cfg.SaveTo(c.path); err != nil {
			writeConfigJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		fmt.Fprintf(os.Stderr, "[serve] server.toml changed from the web: %v\n", changed)
	}
	c.get(w)
}

func (c *configAdmin) postRestart(w http.ResponseWriter) {
	if c.restart == nil && c.reload != nil {
		// no launcher: serve starts again in-process, every process stopped first
		c.reload()
		writeConfigJSON(w, http.StatusAccepted, map[string]bool{"restarting": true})
		return
	}
	if c.restart == nil {
		writeConfigJSON(w, http.StatusConflict, map[string]string{
			"error": "this server does not run under maktaba-launcher: restart the server yourself"})
		return
	}
	if err := c.restart(); err != nil {
		writeConfigJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeConfigJSON(w, http.StatusAccepted, map[string]bool{"restarting": true})
}

func writeConfigJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
