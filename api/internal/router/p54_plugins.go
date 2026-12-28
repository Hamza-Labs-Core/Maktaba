// Epic 54 wiring (plugins), Phase 1.
//
//	/api/plugins/*                 the admin routes (54.07, 54.08 §3; the store link of
//	                               54.15 §5): admin-only; and a first-party plugin's screens,
//	                               actions, uploads and downloads (62.02), by role; its
//	                               declared data and their deletions (62.05), admin-only
//	/api/plugin-screens            the screens a person may open (62.02)
//	/internal/plugins/invocations…  TCP, this machine's own processes only (54.04 §2)
//	/internal/plugins/breaker      TCP, this machine's pipeline only (54.09 §2)
//	/plugin-api/v1/*               the unix socket only, never TCP (54.04 §1): served when
//	                               MAKTABA_PLUGIN_API_SOCKET names the socket (the
//	                               supervisor sets it where plugins.host runs)
//	/internal/cluster/plugin…      the home's routes for its joined machines (54.42)
//
// A joined machine mounts MountP54Node instead: its own invocation and outcome routes and
// its plugin API, which forwards every write to the home.
package router

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/authz"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/users"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	pluginsh "github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/actions"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/catalog"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/inventory"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/storelink"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/system"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/runner"
)

// P54Deps bundles the Epic 54 routes.
type P54Deps struct {
	DB     *sql.DB
	Logger *slog.Logger
	// DataDir is <data>: plugin artifacts go to <data>/plugins/artifacts.
	DataDir string
	// Socket is the plugin API's unix socket ("": MAKTABA_PLUGIN_API_SOCKET; none: not served).
	Socket string
	// Ctx ends the socket's server and the catalog's watch (nil: never).
	Ctx context.Context
	// Components is the components service (MountP51's): the lifecycle switches plugins
	// through it, and is its PluginHooks. nil: no admin routes.
	Components *components.Service
	// DSN is the catalog watch's listener ("": polled).
	DSN string
	// Version is this server's (a plugin's maktaba range is checked against it).
	Version string
	// Sup puts packages on disk (nil: the supervisor this API runs under).
	Sup plugins.Supervisor
	// Secrets is the home's sealed store: the home store key of a store link (54.15 §5).
	// nil: no store link.
	Secrets storelink.Secrets
	// Loops is the API's Epic 51 loop runner: api:plugins_catalog runs on it while
	// plugins.host is on (story 54.17 §1). nil: the loop runs as a plain goroutine.
	Loops *runner.Runner
	// Service is the home's service door for the first-party plugins' trusted/service
	// (story 54.35); nil: none.
	Service plugins.ServiceDoor
	// Capabilities says whether llm and search.semantic are on (nil: both are taken as on).
	Capabilities *components.Capabilities
	// Embedder is the pipeline worker holding the embedder (54.21; nil: compute.embed is
	// unavailable). The search pipeline client, when it implements EmbedTexts.
	Embedder any
}

// MountP54 mounts the invocation routes on r and, when a socket is named, serves the
// plugin API on it. It answers the plugin API server (nil DB: nothing).
func MountP54(r chi.Router, d P54Deps) *plugins.Server {
	if d.DB == nil {
		return nil
	}
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	tokens := plugins.NewTokens(d.DB)
	inv := &pluginsh.Invocations{Tokens: tokens}
	// story 54.09 §4: the plugins' job numbers on the home's /metrics
	plugins.RegisterHealthMetrics(d.DB)
	var lc *plugins.Lifecycle
	if d.Components != nil {
		sup := d.Sup
		if sup == nil {
			if s := plugins.SupervisorFromEnv(); s != nil {
				sup = s
			}
		}
		l := &plugins.Lifecycle{DB: d.DB, Components: d.Components, Sup: sup, Version: d.Version, Logger: logger}
		// a plugin's problems count is the failures list's own rule (story 54.44)
		l.Problems = func(ctx context.Context, stages []string) (map[string]int, error) {
			return queues.OpenCounts(ctx, d.DB, stages)
		}
		if d.DataDir != "" {
			l.ArtifactsDir = filepath.Join(d.DataDir, "plugins", "artifacts")
		}
		d.Components.Plugins = l
		lc = l
		// story 54.20: the panels of installed plugins, for everyone who can see the subject
		(&plugins.Panels{L: l}).Mount(r)
		inv.Trip = func(r *http.Request, id, reason string) (bool, error) { return l.Trip(r.Context(), id, reason) }
		accounts := users.New(d.DB)
		var link *storelink.Link
		if d.Secrets != nil {
			host, _ := os.Hostname()
			link = &storelink.Link{DB: d.DB, Secrets: d.Secrets, StoreURL: os.Getenv("MAKTABA_PLUGIN_STORE_URL"),
				Version: d.Version, Platform: runtime.GOOS + "-" + runtime.GOARCH, Name: host}
		}
		// story 54.19 §6: a linked home's entitlements, fetched with its signature and checked
		// offline by this machine's supervisor
		var ents *plugins.Entitlements
		if sup := plugins.SupervisorFromEnv(); link != nil && sup != nil {
			ents = &plugins.Entitlements{DB: d.DB, Link: link, Verifier: sup, Logger: logger}
			ectx := d.Ctx
			if ectx == nil {
				ectx = context.Background()
			}
			go ents.Run(ectx)
		}
		stateDir := os.Getenv("MAKTABA_STATE_DIR")
		if stateDir == "" && d.DataDir != "" {
			stateDir = filepath.Join(d.DataDir, "state")
		}
		cdn := os.Getenv("MAKTABA_PLUGIN_CDN_URL")
		if cdn == "" {
			cdn = catalog.DefaultCDN
		}
		comps := d.Components
		cat := &catalog.Service{DB: d.DB, StateDir: stateDir, Logger: logger, Store: &catalog.HTTPStore{Base: cdn, Version: d.Version},
			Hold: func(ctx context.Context, id string, held bool, by string) error {
				_, err := comps.Apply(ctx, components.Request{Changes: []components.Change{{ID: "plugin." + id, Hold: &held}}},
					components.Actor{By: by, Source: "system"})
				return err
			}}
		platform := catalog.Platform(runtime.GOOS + "-" + runtime.GOARCH)
		if link != nil {
			// 54.19 §6: a paid plugin's package, by a URL the store signs against this home's
			// entitlement
			cat.Paid = func(ctx context.Context, id, sha string) ([]byte, error) {
				b, err := link.PaidPackage(ctx, cdn, id, sha, 60<<20)
				var e *storelink.Error
				if errors.As(err, &e) {
					return nil, &catalog.Problem{Status: e.Status, Code: e.Code, Msg: e.Msg}
				}
				return b, err
			}
		}
		if link != nil {
			// 54.15 §10: only a linked home, and only with telemetry on
			cat.Seen = func(ctx context.Context, list []catalog.SeenPlugin) error {
				if !TelemetryEnabled() {
					return nil
				}
				st, err := link.LoadState(ctx)
				if err != nil || st == nil {
					return err
				}
				body, _ := json.Marshal(map[string]any{"server_version": d.Version, "platform": string(platform), "plugins": list})
				resp, _, err := link.Signed(ctx, http.MethodPost, "/v1/homes/"+st.HomeID+"/seen", body)
				if err != nil {
					return err
				}
				if resp.StatusCode != http.StatusOK {
					return fmt.Errorf("the store answered %d", resp.StatusCode)
				}
				return nil
			}
		}
		cat.Published = l
		cat.SetAuto(&catalog.Auto{L: l, Server: d.Version, Platform: platform})
		l.Revoked = func(id, version, key string) (string, bool) {
			if r := cat.Revoked(id, version, key); r != nil {
				return r.ReasonCode, true
			}
			return "", false
		}
		// story 54.17 §1: the store's lists, on the API's loop runner while plugins.host is on
		ctxLoop := d.Ctx
		if ctxLoop == nil {
			ctxLoop = context.Background()
		}
		d.Loops.Declare("plugins_catalog", runner.Bound(ctxLoop, runner.Func(cat.Run)))
		(&pluginsh.Admin{L: l, Logger: logger, Store: link, Entitlements: ents, Catalog: cat, Server: d.Version, Platform: platform,
			VerifyPassword: func(ctx context.Context, id, pw string) error {
				u, err := accounts.GetByID(ctx, id)
				if err != nil {
					return err
				}
				return u.VerifyPassword(pw)
			}}).Mount(r)
		ctx := d.Ctx
		if ctx == nil {
			ctx = context.Background()
		}
		// story 54.37 §2: the live catalog has the installed plugins' entries
		go plugins.WatchCatalog(ctx, d.DB, d.DSN, logger)
	}
	inv.Mount(r)
	s := &plugins.Server{DB: d.DB, Tokens: tokens, Logger: logger, Media: &plugins.Media{FFmpeg: os.Getenv("MAKTABA_FFMPEG")}}
	// the first-party plugins' statements on a pool of their own: they never take the API's
	// connections (2026-11-15: their kept connections and idle transactions held all of
	// them, and every login waited); without a DSN, at most statements.MaxConns of the API's
	if d.DSN != "" {
		if ex, err := statements.Open(d.DSN, statements.Config{}); err != nil {
			logger.Error("plugin_relay_pool_failed", "err", err)
		} else {
			s.Statements = ex
		}
	}
	if s.Statements == nil {
		s.Statements = statements.New(d.DB)
	}
	ex := s.Statements
	ex.Publish()
	s.Spent = ex.Spent
	if lc != nil {
		lc.DBUse = ex.Use
	}
	system.SetPluginRelay(func() any { return ex.Stats() })
	if d.DataDir != "" {
		s.ArtifactsDir = filepath.Join(d.DataDir, "plugins", "artifacts")
	}
	s.Compute = computeOf(d)
	if lc != nil {
		// Epic 62 story 62.02: the first-party plugins' screens and actions, their uploads and
		// downloads, for the people their roles name
		pluginDoor(d.DB, s.Statements, d.Capabilities, d.DataDir, logger).Mount(r)
		// story 62.05: a plugin's declared data, estimated, counted on request and deleted in
		// pages by the core stage plugin_data_delete (admins only; on, off or removed)
		// story 62.06: and the built-in categories every plugin has, third-party ones too,
		// installed or removed (its files are under the artifacts folder)
		invSvc := &inventory.Service{DB: d.DB, Caps: d.Capabilities, Logger: logger,
			Label: func(_ context.Context, id, lang string) string {
				n := lc.Names("plugin." + id)["name"]
				if n[lang] != "" {
					return n[lang]
				}
				return n["en"]
			}}
		if d.DataDir != "" {
			invSvc.ArtifactsDir = filepath.Join(d.DataDir, "plugins", "artifacts")
		}
		invSvc.Mount(r)
	}
	if d.Service != nil {
		s.Service = d.Service
	}
	if lc != nil {
		// the joined machines' tokens, forwarded writes, outcomes and package files
		(&pluginsh.Cluster{L: lc, Tokens: tokens, Server: s}).Mount(r)
	}
	serveSocket(d.Ctx, d.Socket, s, logger)
	return s
}

// pluginDoor is the first-party plugins' screens and actions door. A reviewer is an admin or
// holds the review right (user_rights, Epic 62 story 62.03), in the libraries where their
// library_acl role is write or admin: authz.CanReview, read from db.
func pluginDoor(db *sql.DB, stmts actions.Statements, caps *components.Capabilities, dataDir string, logger *slog.Logger) *actions.Door {
	return &actions.Door{DB: db, Stmts: stmts, Caps: caps, DataDir: dataDir, Logger: logger,
		HasRight: (&authz.RightsStore{DB: db}).HasRight}
}

// P54NodeDeps are a joined machine's (story 54.42).
type P54NodeDeps struct {
	// DB is the home's database through the machine's role: reads only.
	DB     *sql.DB
	Logger *slog.Logger
	// Remote is the home over the machine's signed link.
	Remote plugins.Remote
	// ToLocal maps a stored media path to this machine's mount.
	ToLocal func(string) string
	Socket  string
	Ctx     context.Context
}

// MountP54Node mounts a joined machine's plugin routes: the invocation routes its
// pipeline mints through (the home mints), the outcome route its breaker reports to, and
// its plugin API on the socket, which serves reads and media here and sends every write
// to the home.
func MountP54Node(r chi.Router, d P54NodeDeps) *plugins.Server {
	if d.DB == nil || d.Remote == nil {
		return nil
	}
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	tokens := plugins.NewTokens(d.DB)
	tokens.Remote = d.Remote
	(&pluginsh.Invocations{Tokens: tokens}).Mount(r)
	r.Post("/internal/plugins/outcome", pluginsh.Outcome(d.Remote))
	s := &plugins.Server{DB: d.DB, Tokens: tokens, Logger: logger, ToLocal: d.ToLocal,
		Media: &plugins.Media{FFmpeg: os.Getenv("MAKTABA_FFMPEG")}}
	serveSocket(d.Ctx, d.Socket, s, logger)
	return s
}

func serveSocket(ctx context.Context, sock string, s *plugins.Server, logger *slog.Logger) {
	if sock == "" {
		sock = os.Getenv("MAKTABA_PLUGIN_API_SOCKET")
	}
	if sock != "" {
		if ctx == nil {
			ctx = context.Background()
		}
		go func() {
			if err := plugins.ListenUnix(ctx, sock, s); err != nil {
				logger.Error("plugin_api_listen_failed", "socket", sock, "err", err)
			}
		}()
		logger.Info("plugin_api_listening", "socket", sock)
	}
}

// computeOf is the plugin API's local compute (story 54.21): the pipeline's embedder, and
// the language model while the llm component is on.
func computeOf(d P54Deps) *plugins.Compute {
	k := &plugins.Compute{}
	if e, ok := d.Embedder.(plugins.Embedder); ok {
		k.Embedder = gatedEmbedder{e: e, caps: d.Capabilities}
	}
	if caps := d.Capabilities; caps != nil {
		k.LLMOn = func(context.Context) bool {
			_, off := caps.Snapshot().ComponentOff("llm")
			return !off
		}
	}
	return k
}

// gatedEmbedder answers ErrComputeOff while search.semantic is off, without asking.
type gatedEmbedder struct {
	e    plugins.Embedder
	caps *components.Capabilities
}

func (g gatedEmbedder) EmbedTexts(ctx context.Context, texts []string) (string, [][]float32, error) {
	if g.caps != nil {
		if _, off := g.caps.Snapshot().ComponentOff("search.semantic"); off {
			return "", nil, plugins.ErrComputeOff
		}
	}
	return g.e.EmbedTexts(ctx, texts)
}
