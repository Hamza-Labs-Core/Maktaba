// Phase 6 / Epic 7 handler wiring. The router package is the central
// place that holds the chi mux; each handler package's Mount(r) adds
// its routes. Keeping this in its own file makes the wiring readable
// and the diff for Phase 6 isolated.
//
// MountP6 is opt-in — callers that want only the foundation routes
// (system/health, system/version, JWKS) skip it. Production wires it
// from main.go once a *sql.DB is available.
package router

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/graphql"
	grpcpipeline "github.com/Hamza-Labs-Core/Maktaba/api/internal/grpcclients/pipeline"
	grpcstreaming "github.com/Hamza-Labs-Core/Maktaba/api/internal/grpcclients/streaming"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/browse"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/collections"
	componentsh "github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/contextcard"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/devices"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/enrichment"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/filler"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/jobs"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/libraries"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/ml"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/models"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/playqueue"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/recommendations"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/reports"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/review"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/rules"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/search"
	seriesh "github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/series"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/settings"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/speakers"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/streaming"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/tags"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/transcription"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/videos"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/ws"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/ws/eventbus"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/libpaths"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/parental"
	perfpkg "github.com/Hamza-Labs-Core/Maktaba/api/internal/perf"
	reviewops "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops/review"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/runtimecfg"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/secrets"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/tvchange"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/runner"
)

// P6Deps bundles the dependencies for Phase 6 handlers. DB is the only
// required field; gRPC clients are optional (a nil client is a no-op).
type P6Deps struct {
	DB *sql.DB
	// Loops is the API's component runner (Epic 51): the loops below start and stop
	// with their component. nil: they just run (tests).
	Loops *runner.Runner
	// Settings is the runtime settings reader (PATCH /api/settings drops its
	// cache). Nil ⇒ one of its own; main.go shares one with the auth surface,
	// so a renamed home reads at once in GET /api/auth/me.
	Settings        *runtimecfg.Reader
	PipelineClient  grpcpipeline.Client
	StreamingClient grpcstreaming.Client
	// SearchSemantic is the semantic leg of POST /api/search. Nil →
	// derived from PipelineClient when it implements
	// grpcpipeline.SemanticSearcher (the real client does); still nil →
	// search is FTS-only.
	SearchSemantic search.SemanticClient
	// SearchAI is the language model AI mode asks (story 49.12). Nil: Ollama's API at the
	// tag check's model server.
	SearchAI search.AIModel
	// SearchPipelineClient is the pipeline worker that holds the search index (the
	// supervisor's index worker, MAKTABA_PIPELINE_SEARCH_ADDR): the semantic leg asks
	// it rather than PipelineClient. Nil → PipelineClient.
	SearchPipelineClient grpcpipeline.Client
	// SearchSemanticBudget overrides the per-request deadline of the
	// semantic leg (zero → search.DefaultSemanticBudget).
	SearchSemanticBudget time.Duration
	URLSigner            streaming.URLSigner
	// StreamOffline lets a full node play with the home's database down (PR #145;
	// nil on the home).
	StreamOffline streaming.Offline
	EventHub      *ws.Hub

	// PerfRegistry, when set, receives the named hot-path caches MountP6
	// instantiates (e.g. the search embedding cache, Story 18.2 AC2 /
	// HLB-333) so the admin flush endpoint can drop them by name
	// (Story 18.8 AC4 / HLB-346). Nil → caches still work, just aren't
	// admin-flushable.
	PerfRegistry *perfpkg.Registry

	// BusCtx / BusDSN enable the cross-replica WS event bus (Epic 19
	// Story 19.2). When both are set MountP6 stands up an
	// eventbus.Bus over the slot-0061 `events` table + LISTEN/NOTIFY:
	// a per-replica LISTEN loop fans events out to this replica's hub,
	// the WS handler replays missed events on reconnect, and a pruner
	// enforces 7-day retention. Both zero → single-process hub only
	// (dev/test path; behaviour unchanged). Lifetime is tied to
	// BusCtx so a graceful shutdown stops the loop.
	BusCtx context.Context
	BusDSN string
	// BusResettle settles BusDSN's sslmode again (nil: never), for a listener that
	// cannot connect with it (eventbus.PostgresBackend.Resettle).
	BusResettle func(ctx context.Context) string
	// Secrets is the home's sealed store (slot 0120, story 32.6): the
	// extensions' secret settings live there. nil refuses secret writes.
	Secrets secrets.Store
	// EnrichAutoAcceptCtx, when set, runs the review queue's auto-accept
	// sweep (rules.enrich.auto_accept_threshold, story 26.6) until it
	// ends. Nil: no sweep (tests). The threshold defaults to 0, so the
	// sweep does nothing until an admin sets it.
	EnrichAutoAcceptCtx context.Context
	// OnParental, when set, is called with the restricted accounts' cache (Epic 57
	// story 57.02) so main.go keeps it for the surfaces that filter with it.
	OnParental func(*parental.Cache)
	// OnParentalTime, when set, is called with the time keeper (story 57.14), for
	// the surfaces mounted elsewhere that refuse while an account's time is over.
	OnParentalTime func(*parental.TimeKeeper)
	// ParentalGate, when set, is the router's gate (Deps.Parental, story 57.03): it
	// gets the cache as soon as it exists.
	ParentalGate *parental.Gate
	// OnQueues, when set, is called with the queue/extensions handler
	// before it is mounted (story 32.6 hangs the Cloudflare test on it).
	OnQueues func(*queues.Handler)
	// OnBus, when set, is called with the cross-replica event bus once it is wired
	// (nil when it is not): Epic 51 story 51.09 publishes /ws/home on it.
	OnBus func(*eventbus.Bus)
	// Capabilities is the home's capabilities snapshot (Epic 51 story 51.09): search
	// skips its semantic leg while search.semantic is off. nil: always asked.
	Capabilities *components.Capabilities
}

// modelPipelineClient adapts the gRPC pipeline.Client to the models
// handler's Pipeline interface. A nil client (pipeline address unset)
// yields a nil interface so the handler runs in offline mode rather than
// holding a typed-nil that would slip past its nil check.
func modelPipelineClient(c grpcpipeline.Client) models.Pipeline {
	if c == nil {
		return nil
	}
	return c
}

// searchSemantic is the search handler's semantic leg: the explicit
// SearchSemantic, else the SemanticSearch RPC of SearchPipelineClient (the
// index worker) or, without one, of the pipeline over the same gRPC
// connection, else nil (FTS-only). A nil interface is returned as nil, never
// as a typed nil the handler's nil check would miss.
func searchSemantic(d P6Deps) search.SemanticClient {
	if d.SearchSemantic != nil {
		return d.SearchSemantic
	}
	client := d.PipelineClient
	if d.SearchPipelineClient != nil {
		client = d.SearchPipelineClient
	}
	if ss, ok := client.(grpcpipeline.SemanticSearcher); ok && ss != nil {
		return search.NewGRPCSemantic(ss, d.DB)
	}
	return nil
}

// searchTranslator is the search's query translator (story 5.8): the Translate RPC of the
// process that answers SemanticSearch (SearchPipelineClient, the index worker, else the
// pipeline), where the search models load; nil (keyword search in the query's language
// only) without one. A nil interface is returned as nil, never as a typed nil.
func searchTranslator(d P6Deps) search.QueryTranslator {
	client := d.PipelineClient
	if d.SearchPipelineClient != nil {
		client = d.SearchPipelineClient
	}
	if tr, ok := client.(grpcpipeline.Translator); ok && tr != nil {
		return tr
	}
	return nil
}

// MountP6 attaches every Phase 6 handler onto r. Safe to call with a
// nil DB — handlers gracefully degrade (returning 503 or empty lists
// where appropriate), keeping the dev/test path runnable without a
// database.
func MountP6(r chi.Router, d P6Deps) {
	if d.DB == nil {
		return
	}
	hub := d.EventHub
	if hub == nil {
		hub = ws.NewHub()
	}
	// the runtime settings PATCH /api/settings stores (search weights, TTLs,
	// pause grace, heartbeat): one reader, its cache dropped by the PATCH
	runtimeSettings := d.Settings
	if runtimeSettings == nil {
		runtimeSettings = runtimecfg.New(d.DB)
	}

	// Story 9.6 AC-1: inject the concrete library-scoped scan
	// enqueuer so POST /api/libraries/{id}/scan actually creates a
	// pending SCAN job (slot-0058 contract, mirrors pipeline
	// enqueue_scan) instead of soft-failing with an empty job_id.
	libHandler := &libraries.Handler{
		DB:          d.DB,
		JobEnqueuer: &libraries.PostgresJobEnqueuer{DB: d.DB},
	}
	libHandler.Mount(r)
	// Phase 8 / Story 9.17: surfaced library audit feed.
	libHandler.MountAudit(r)
	// Epic 45 story 45.4: the browsing routes. /api/libraries/summary is a
	// static segment, which chi prefers to /api/libraries/{id}. With the
	// bus's Postgres listener, the per-library rows come from memory, kept
	// in step by slot 0167's browse.library_changed (no bus: read each time).
	browseHandler := &browse.Handler{DB: d.DB}
	if d.BusCtx != nil && d.BusDSN != "" {
		browseHandler.Rows = browse.NewRowCache(d.BusCtx)
		// the same notices tell the open library pages (/ws/library/{id}); every
		// replica hears them itself, so they go to this process's hub only
		browseHandler.Rows.OnChange = ws.NewLibraryChanges(hub).Changed
		d.Loops.Declare("browse_rowcache_listen", runner.Bound(d.BusCtx, runner.Func(func(ctx context.Context) {
			browseHandler.Rows.Listen(ctx, d.BusDSN, d.BusResettle, slog.Default())
		})))
	}
	browseHandler.Mount(r)
	// Epic 57 story 57.02: restricted accounts, guardians and rules.
	parentalCache := MountParental(d.BusCtx, r, d.DB, d.Loops, d.BusDSN, d.BusResettle)
	if d.ParentalGate != nil {
		d.ParentalGate.SetCache(parentalCache)
		// story 57.03: every live connection (the /ws feeds, the GraphQL
		// subscriptions) is filtered by its own account's limit, read per event
		gate := d.ParentalGate
		hub.Guard = func(p *principal.Principal, channel string) ws.Guard {
			lg := gate.LiveGuard(p, channel)
			return func(ctx context.Context, e ws.Event) (bool, bool) { return lg.Event(ctx, e.Type, e.Payload) }
		}
	}
	if d.OnParental != nil {
		d.OnParental(parentalCache)
	}
	// Story 57.14: time limits. From here on d.URLSigner marks every stream URL
	// with whether its account's time is kept.
	var timeKeeper *parental.TimeKeeper
	timeKeeper, d.URLSigner = MountParentalTime(r, parentalCache, d.StreamingClient, d.URLSigner)
	if d.OnParentalTime != nil {
		d.OnParentalTime(timeKeeper)
	}

	// Video patch, delete, process and reprocess write audit rows; process and
	// reprocess queue real pipeline jobs (PostgresJobs: processing_jobs_enqueue).
	videoHandler := &videos.Handler{DB: d.DB, Audit: videos.DBAudit{DB: d.DB}, JobQ: videos.PostgresJobs{DB: d.DB}}
	// Story 27.11: a display title set by hand reaches the channels' future
	// blocks through the library's display_title stage.
	videoHandler.DisplayTitleRefresh = func(ctx context.Context, libraryID string) error {
		_, err := queues.Enqueue(ctx, d.DB, queues.EnqueueParams{
			SubjectKind: "library", SubjectID: libraryID, Stage: "display_title", Force: true,
			Reason: map[string]any{"why": "display_title_edited", "by": "user"},
		})
		return err
	}
	// Epic 49 story 49.6: a new title reaches the video's keyword search document
	videoHandler.KeywordIndexRefresh = func(ctx context.Context, ids []string) error {
		return enqueueKeywordIndex(ctx, d.DB, ids, "title_edited")
	}
	videoHandler.Mount(r)
	// Epic 56 story 56.09: smart playlists are GET /api/videos run as their owner
	browseHandler.ListVideos = videoHandler.List

	// Story 18.2 AC2/AC4 (HLB-333): the search handler gets an
	// in-process embedding-result cache (reusing the orphaned generic
	// perf.Cache — HLB-346, no second cache impl) and the default hard
	// per-request semantic deadline. The cache is registered so
	// POST /admin/cache/search_embed/flush actually drops it (Story
	// 18.8 AC4) instead of 404-ing on an empty registry.
	embedCache := perfpkg.NewCache[[]search.Hit]("search_embed", 10000, 10*time.Minute)
	if d.PerfRegistry != nil {
		d.PerfRegistry.Register(embedCache)
	}
	// story 5.8: the query translations of this process (search_translations behind it)
	translateCache := perfpkg.NewCache[string]("search_translate", 5000, time.Hour)
	if d.PerfRegistry != nil {
		d.PerfRegistry.Register(translateCache)
	}
	// one yt-dlp runner (its timeout cap and concurrency) for the Search page and
	// for resolving a YouTube source the Queues page adds (Epic 47)
	ytdlp := search.NewYtDlpSearcher(os.Getenv("MAKTABA_YTDLP"))
	searchHandler := &search.Handler{
		DB:             d.DB,
		Semantic:       searchSemantic(d),
		EmbedCache:     embedCache,
		SemanticBudget: d.SearchSemanticBudget,
		Settings:       runtimeSettings,
		Translator:     searchTranslator(d),
		TranslateCache: translateCache,
		// Story 26.8: "From YouTube" runs yt-dlp's own search (no API key),
		// the binary the TV live slots use. Without yt-dlp the Search page
		// hides the section.
		YouTube: ytdlp,
	}
	if caps := d.Capabilities; caps != nil {
		searchHandler.SemanticOn = func() bool {
			_, off := caps.Snapshot().ComponentOff("search.semantic")
			return !off
		}
	}
	// story 49.12: AI mode answers 409 while the language model is switched off
	searchHandler.LLMOn = searchLLMOn(d.Capabilities)
	searchHandler.AI = d.SearchAI
	searchHandler.Mount(r)

	streamSvc := streamingServiceAdapter{client: d.StreamingClient}
	streamHandler := &streaming.Handler{
		DB:       d.DB,
		IPSalt:   analyticsSalt(d),
		Service:  streamSvc,
		Signer:   d.URLSigner,
		Settings: runtimeSettings,
		Offline:  d.StreamOffline,
		Time:     timeKeeper,
	}
	streamHandler.Mount(r)

	jobsHandler := &jobs.Handler{DB: d.DB, Settings: runtimeSettings}
	jobsHandler.Mount(r)

	colHandler := &collections.Handler{DB: d.DB, ListVideos: videoHandler.List}
	colHandler.Mount(r)
	if d.ParentalGate != nil {
		// Epic 57 story 57.03: a smart collection that lists nothing a restricted
		// account may see is hidden from it; the gate asks this handler
		d.ParentalGate.SetSmartCollections(colHandler.SmartShows)
	}
	// Phase 8 / Story 9.14: smart-collection ?freeze convert endpoint.
	colHandler.MountSmart(r)

	tagsHandler := &tags.Handler{DB: d.DB}
	tagsHandler.Mount(r)

	// Story 27.10 — filler & bumper pools/items (Epic 27 receiver batch).
	fillerHandler := &filler.Handler{DB: d.DB, Drafts: tvchange.NewDrafts(d.DB)} // Epic 33: drafts while staging is on
	fillerHandler.Mount(r)

	speakerHandler := &speakers.Handler{DB: d.DB, KeywordIndexRefresh: func(ctx context.Context, ids []string) error {
		// Epic 49 story 49.6: a speaker's new name reaches its videos' search documents
		return enqueueKeywordIndex(ctx, d.DB, ids, "speaker_renamed")
	}}
	speakerHandler.Mount(r)

	settingsHandler := &settings.Handler{
		DB:         d.DB,
		Pipeline:   pipelineSettingsAdapter{client: d.PipelineClient},
		FileEnvCfg: map[string]any{},
		Settings:   runtimeSettings,
	}
	settingsHandler.Mount(r)

	// Admin-editable pipeline rules (planner / grouping / detection),
	// stored as per-section overrides in app_settings (rules.<section>).
	rulesHandler := &rules.Handler{DB: d.DB}
	if d.DB != nil {
		// Epic 33: with TV staging on, rules.tv / rules.tv_output saves go into a TV change draft
		rulesHandler.Staging = tvchange.NewDrafts(d.DB)
	}
	rulesHandler.Mount(r)

	// Model Management surface for the Settings page (catalog + async
	// download/activate/test). Proxies to the pipeline's model service;
	// a nil client degrades to the static fallback catalog + "pipeline
	// offline" on mutations.
	modelsHandler := models.New(modelPipelineClient(d.PipelineClient))
	modelsHandler.Mount(r)

	recHandler := &recommendations.Handler{DB: d.DB, Settings: runtimeSettings}
	recHandler.Mount(r)

	// Epic 26 — Content Intelligence (batch 2). Enrichment review
	// (26.6), the web context card (26.9), and the cross-library series
	// browser (26.10). All degrade gracefully with a nil DB.
	enrichHandler := &enrichment.Handler{DB: d.DB}
	if d.DB != nil {
		// Find metadata / Re-enrich run as the engine's enrich stage (stub
		// audit #4), so they show in the control centre.
		enrichHandler.Enqueue = func(ctx context.Context, videoID string, reason map[string]any) error {
			now := 50 // as Process now: somebody asked for this video, and waits for it
			_, err := queues.Enqueue(ctx, d.DB, queues.EnqueueParams{
				SubjectKind: "video", SubjectID: videoID, Stage: "enrich", Force: true, Priority: &now,
				Reason: queues.ReasonFor(ctx, "find_metadata", reason),
			})
			return err
		}
	}
	enrichHandler.Mount(r)
	if d.EnrichAutoAcceptCtx != nil && d.DB != nil {
		d.Loops.Declare("enrichment_auto_accept", runner.Bound(d.EnrichAutoAcceptCtx, runner.Func(func(ctx context.Context) {
			enrichHandler.RunAutoAccept(ctx, enrichment.DefaultAutoAcceptInterval, nil)
		})))
	}

	contextHandler := &contextcard.Handler{DB: d.DB}
	contextHandler.Mount(r)

	seriesHandler := &seriesh.Handler{DB: d.DB}
	seriesHandler.Mount(r)
	// Epic 56 story 56.01: the play queue reads its sources through their list
	// routes, in process and as the caller, so its order and its access are theirs
	pqHandler := &playqueue.Handler{DB: d.DB, Sources: playqueue.Sources{
		Videos: videoHandler.List, Video: videoHandler.Detail, SeriesEpisodes: seriesHandler.Episodes,
		CollectionItems: colHandler.GetItems, AutoCollection: browseHandler.AutoCollection, Playlist: browseHandler.GetPlaylist,
	}}
	pqHandler.Mount(r)

	devHandler := &devices.Handler{DB: d.DB}
	devHandler.Mount(r)
	// Story 12.11 downloaded-flag sync routes (slot 0063).
	devHandler.MountDownloads(r)

	wsHandler := &ws.Handler{Hub: hub, Settings: runtimeSettings}
	// Per-subscriber visibility: /ws/jobs and /ws/queues frames are kept to
	// the caller's libraries, /ws/playback/{video_id} needs the video's.
	wsHandler.Filter = queues.FilterEvent
	wsHandler.VideoLibrary = func(ctx context.Context, id string) (string, error) {
		var lib string
		err := d.DB.QueryRowContext(ctx, `SELECT library_id FROM videos WHERE id = $1`, id).Scan(&lib)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return lib, err
	}
	// Cross-replica WS event bus (Epic 19 Story 19.2 / HLB-353).
	// When a DSN + ctx are supplied, every replica appends events to
	// the durable slot-0061 `events` table; the slot-0061 trigger
	// fires pg_notify('ws.events',…); this replica's LISTEN loop fans
	// them out to `hub`, so a client whose socket is on *this* replica
	// receives an event published on *any* replica. The handler also
	// replays missed events on reconnect.
	bus := wireEventBus(d, hub, wsHandler)
	if d.OnBus != nil {
		d.OnBus(bus)
	}

	// Plan 06-11 queue control centre. The bus (when wired) carries the
	// durable queue.control / pool.updated events; snapshots go straight
	// to the hub every 2 s while someone is subscribed to /ws/queues.
	// Whole-library transcription report (/transcription page). It
	// rides the same /ws/queues + jobs streams for liveness, and gives
	// the Transcribe card its time left.
	transcriptionHandler := &transcription.Handler{DB: d.DB}
	// Epic 52: word review, the review plugin's since Epic 62 story 62.08: the core keeps its
	// own routes (a home admin's); the rest are aliases of the plugin's actions, through the
	// same door as its screens (reviewers in their libraries, the plugin on)
	reviewService := &reviewops.Service{}
	if d.URLSigner != nil {
		reviewService.Signer = d.URLSigner
	}
	reviewHandler := &review.Handler{DB: d.DB, Service: reviewService,
		Door: pluginDoor(d.DB, nil, d.Capabilities, "", nil)}
	reviewHandler.Components = func(ctx context.Context) ([]map[string]any, error) {
		v, err := components.NewService(d.DB).List(ctx)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(v.Components)
		if err != nil {
			return nil, err
		}
		var out []map[string]any
		return out, json.Unmarshal(raw, &out)
	}
	reviewHandler.Mount(r)
	// Epic 61: custom ML models & A/B eval runs (home admins only)
	(&ml.Handler{DB: d.DB}).Mount(r)
	queuesHandler := &queues.Handler{DB: d.DB, Hub: hub, StageETA: map[string]func(context.Context, time.Time) (*float64, error){
		"transcribe": transcriptionHandler.ETASeconds,
	}}
	if bus != nil {
		queuesHandler.Events = bus
	}
	queuesHandler.Secrets = d.Secrets
	queuesHandler.Sources = ytdlp
	queuesHandler.LocalPath = libpaths.ToLocal
	queuesHandler.HostLoad = HostLoad.State
	if pk := componentsh.PacksFromEnv(); pk != nil {
		// the admin's "restart the workers" of the Queues page: the components' restart
		queuesHandler.RestartWorkers = pk.RestartWorkers
	}
	if d.OnQueues != nil {
		d.OnQueues(queuesHandler)
	}
	queuesHandler.Mount(r)
	wsHandler.Initial = queuesHandler.InitialFrame
	if d.BusCtx != nil {
		d.Loops.Declare("queues_snapshots", runner.Bound(d.BusCtx, runner.Func(func(ctx context.Context) {
			queuesHandler.PublishSnapshots(ctx, queues.DefaultSnapshotInterval)
		})))
	}
	wsHandler.Mount(r)

	transcriptionHandler.Mount(r)
	// Control-centre reports: the review pages, channel plan (and its
	// dry-run preview) and channel audit the pipeline writes to its
	// reports folder, plus the small thumbnails the review pages link.
	reportsHandler := &reports.Handler{DB: d.DB}
	if d.PipelineClient != nil {
		reportsHandler.Pipeline = d.PipelineClient
	}
	reportsHandler.Mount(r)

	// GraphQL (Story 7.17): one schema over these REST handlers. Each
	// root field runs its REST route in process through r, so access,
	// rate limits, Idempotency-Key replay and audit are the REST ones;
	// subscriptions read this hub. GET /graphql is the
	// graphql-transport-ws upgrade.
	gqlHandler := graphql.NewHandlerFromEnv(graphql.NewResolvers(r, d.DB, hub))
	// Persisted queries (AC-5): the slot-0140 store; allowlist mode is the
	// graphql.persisted_only runtime setting (default off).
	gqlHandler.Persisted = graphql.NewPersistedStore(d.DB)
	gqlHandler.PersistedOnly = func(ctx context.Context) bool {
		on, _ := runtimeSettings.Bool(ctx, runtimecfg.GraphQLPersistedOnly)
		return on
	}
	r.Method(http.MethodPost, "/graphql", gqlHandler)
	r.Method(http.MethodGet, "/graphql", gqlHandler)
	r.Method(http.MethodGet, "/graphql/schema", gqlHandler)
}

// analyticsSalt is the home's salt for the viewers' addresses (AnalyticsSalt), from the
// store P6 is given; without one, no address is hashed.
func analyticsSalt(d P6Deps) string {
	if d.Secrets == nil {
		return ""
	}
	return AnalyticsSalt(context.Background(), d.Secrets, nil)
}

// enqueueKeywordIndex queues the videos' keyword_index stage at the normal priority, ahead
// of the stage's own backfill (Epic 49 story 49.6): their keyword search documents are
// built again with what an admin just changed.
func enqueueKeywordIndex(ctx context.Context, db *sql.DB, videoIDs []string, why string) error {
	for _, id := range videoIDs {
		if _, err := queues.Enqueue(ctx, db, queues.EnqueueParams{
			SubjectKind: queues.KindVideo, SubjectID: id, Stage: "keyword_index",
			Reason: queues.ReasonFor(ctx, why, nil),
		}); err != nil {
			return err
		}
	}
	return nil
}

// searchLLMOn reports whether the llm component is on, for AI mode (story 49.12); nil
// without capabilities (the language model is taken as on).
func searchLLMOn(caps *components.Capabilities) func() bool {
	if caps == nil {
		return nil
	}
	return func() bool {
		_, off := caps.Snapshot().ComponentOff("llm")
		return !off
	}
}
