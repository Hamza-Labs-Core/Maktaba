package plugins

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginmanifest"
)

// Rate limits of one invocation (54.04 §5, README §4.7).
const (
	RatePerSecond = 200.0
	RateBurst     = 200.0
	// MaxBody is the largest request a plugin call may send (an artifact, base64).
	MaxBody = 6 << 20
	// MaxTrustedBody is the largest call of Maktaba's own plugins (a statement's rows,
	// executemany): the §4.7 limits are for third-party plugins (54.24 edge cases).
	MaxTrustedBody = 256 << 20
)

// Server serves /plugin-api/v1/<interface>/<function> to maktaba-plugind. It is mounted
// only on the unix socket (ListenUnix), never on the TCP API (54.04 §1).
type Server struct {
	DB     *sql.DB
	Tokens *Tokens
	Logger *slog.Logger
	// Media reads video files and decodes frames and audio (54.05).
	Media *Media
	// ArtifactsDir is <data>/plugins/artifacts: subtitles and artwork plugins write.
	ArtifactsDir string
	// ToLocal maps a stored media path to this machine's own (a joined machine's share
	// mapping, story 54.42 §3); nil: paths are the home's.
	ToLocal func(string) string
	// Statements runs Maktaba's own plugins' named statements (story 54.24); nil: the
	// embedded first-party bundle's, on DB (holding at most statements.MaxConns of it). The
	// home gives it a pool of its own (statements.Open), so plugins never starve the API's.
	Statements *statements.Executor
	// Compute answers compute.embed and compute.llm (54.21; nil: unavailable).
	Compute *Compute
	// Service is the home's service door (story 54.35: trusted/service); nil on a joined
	// machine, whose stages reach it through their worker.
	Service ServiceDoor
	// HostOps are the host operations trusted/hostop runs (story 62.09; nil: the release's
	// registry); SQLite reports a SQLite home (nil: store.IsSQLite(DB)).
	HostOps hostops.Registry
	SQLite  func() bool
	// Spent counts the time a third-party plugin's calls kept the database busy (story
	// 54.53; nil: not counted). Maktaba's own plugins' statements count themselves.
	Spent    func(plugin string, d time.Duration)
	routes   map[string]route
	once     sync.Once
	stmtOnce sync.Once
}

// call is one plugin call, checked: its invocation and its JSON body.
type call struct {
	ctx  context.Context
	inv  *Invocation
	body json.RawMessage
	s    *Server
}

type route func(c *call) (any, *Refusal)

// binary is an answer sent as application/octet-stream (media reads, frames, audio).
type binary []byte

var (
	metricsOnce sync.Once
	refusals    *prometheus.CounterVec
	callsTotal  *prometheus.CounterVec
)

func metrics() {
	metricsOnce.Do(func() {
		refusals = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "maktaba_plugin_refusals_total",
			Help: "Plugin API calls refused, by plugin and code (Epic 54)."}, []string{"plugin", "code"})
		callsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "maktaba_plugin_api_calls_total",
			Help: "Plugin API calls, by plugin and route (Epic 54)."}, []string{"plugin", "route"})
		_ = prometheus.DefaultRegisterer.Register(refusals)
		_ = prometheus.DefaultRegisterer.Register(callsTotal)
	})
}

// capabilityOf answers the capabilities that unlock interface/function ("" none needed),
// from capabilities.toml. media/info answers to library.read (54.05 §1).
func capabilityOf(iface, fn string) []string {
	switch iface {
	case "job", "log", "data", "events":
		return nil
	}
	if iface == "media" && fn == "info" {
		return []string{"library.read"}
	}
	var out []string
	for _, c := range pluginmanifest.Capabilities() {
		if c.Interface != iface {
			continue
		}
		for _, f := range c.Functions {
			if f == "*" || f == fn {
				out = append(out, c.Name)
			}
		}
	}
	if out == nil {
		out = []string{"-"} // a gated interface with no such function: never granted
	}
	return out
}

func (s *Server) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Server) init() {
	s.once.Do(func() {
		metrics()
		s.routes = map[string]route{}
		s.dataRoutes()
		s.libraryRoutes()
		s.writeRoutes()
		s.otherRoutes()
		s.eventRoutes()
		s.mediaRoutes()
		s.trustedRoutes()
		s.serviceRoute()
		s.hostopRoute()
		s.computeRoutes()
	})
}

// databaseWork: the call's time is the database's (story 54.53). The others read and write
// files, decode media, ask the model server, or answer from memory.
func databaseWork(iface, fn string) bool {
	switch iface {
	case "data", "library", "transcript", "exports", "suggest", "queue", "notify":
		return true
	case "job":
		return fn == "settings"
	case "write":
		return fn != "set-artwork" && fn != "add-subtitle"
	}
	return false
}

// ServeHTTP is the plugin API's whole handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.init()
	rest, ok := strings.CutPrefix(r.URL.Path, "/plugin-api/v1/")
	if !ok || r.Method != http.MethodPost {
		writeRefusal(w, refuse(404, CodeNotFound, "no such route"))
		return
	}
	iface, fn, _ := strings.Cut(rest, "/")
	// an emit refused before its route runs is logged as the route's own refusals are
	emit := iface+"/"+fn == emitRoute
	auth := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(auth, "Plugin ")
	if !ok {
		ref := refuse(401, CodeToken, "Authorization: Plugin <token>")
		if emit {
			s.emitRefusedEarly(r, nil, nil, "", EmitToken, ref)
		}
		writeRefusal(w, ref)
		return
	}
	inv, ref := s.Tokens.Check(r.Context(), token)
	if ref != nil {
		if emit {
			s.emitRefusedEarly(r, nil, nil, s.Tokens.claimant(token), EmitToken, ref)
		}
		writeRefusal(w, ref)
		return
	}
	rt := s.routes[iface+"/"+fn]
	if rt == nil {
		s.refused(w, inv, iface+"/"+fn, refuse(404, CodeNotFound, "no such route"))
		return
	}
	callsTotal.WithLabelValues(inv.PluginID, iface+"/"+fn).Inc()
	if iface == "trusted" {
		// Maktaba's own plugins only (story 54.22): a third-party token never reaches a
		// statement, whatever it was granted
		if !inv.Trusted {
			s.refused(w, inv, iface+"/"+fn, refuse(403, CodeCapability, "trusted calls are Maktaba's own plugins'"))
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxTrustedBody+1))
		if err != nil || len(body) > MaxTrustedBody {
			s.refused(w, inv, iface+"/"+fn, refuse(413, CodeTooLarge, "request over 256 MB"))
			return
		}
		out, ref := rt(&call{ctx: r.Context(), inv: inv, body: body, s: s})
		if ref != nil {
			s.refused(w, inv, iface+"/"+fn, ref)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	if !inv.takeRate(s.Tokens.Now()) {
		ref := refuse(403, CodeRate, "over 200 calls a second")
		if emit {
			s.emitRefusedEarly(r, nil, inv, inv.PluginID, EmitRate, ref)
		}
		s.refused(w, inv, iface+"/"+fn, ref)
		return
	}
	if need := capabilityOf(iface, fn); need != nil {
		granted := false
		for _, c := range need {
			if inv.Granted(c) {
				granted = true
			}
		}
		if !granted {
			s.refused(w, inv, iface+"/"+fn, refuse(403, CodeCapability, strings.Join(need, " or ")))
			return
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
	if err != nil {
		ref := refuse(400, CodeInvalid, err.Error())
		if emit {
			s.logEmitRefused(inv, inv.PluginID, emitShape{size: len(body)}, EmitDecode,
				refuse(ref.Status, ref.Code, "the request could not be read"))
		}
		writeRefusal(w, ref)
		return
	}
	if len(body) > MaxBody {
		ref := refuse(413, CodeTooLarge, "request over 6 MB")
		if emit {
			s.logEmitRefused(inv, inv.PluginID, emitShape{size: len(body)}, EmitOversize, ref)
		}
		s.refused(w, inv, iface+"/"+fn, ref)
		return
	}
	if len(body) == 0 {
		body = []byte("{}")
	}
	if s.Tokens.Remote != nil && IsForwarded(iface+"/"+fn) {
		// a machine sends a write to the home, which checks and applies it (54.42 §3)
		status, ctype, out, err := s.Tokens.Remote.Call(r.Context(), iface+"/"+fn, token, body)
		if err != nil {
			ref := refuse(503, CodeHomeUnreachable, err.Error())
			if emit {
				s.emitRefusedEarly(r, body, inv, inv.PluginID, EmitHomeUnreachable, ref)
			}
			s.refused(w, inv, iface+"/"+fn, ref)
			return
		}
		if ctype == "" {
			ctype = "application/json"
		}
		w.Header().Set("Content-Type", ctype)
		w.WriteHeader(status)
		_, _ = w.Write(out)
		return
	}
	start := time.Now()
	out, ref := rt(&call{ctx: r.Context(), inv: inv, body: body, s: s})
	if s.Spent != nil && databaseWork(iface, fn) {
		s.Spent(inv.PluginID, time.Since(start))
	}
	if ref != nil {
		s.refused(w, inv, iface+"/"+fn, ref)
		return
	}
	switch v := out.(type) {
	case binary:
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(v)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
}

// emitRefusedEarly logs an emit refused before its route ran (plugin_emit_refused): body
// is what was read of the request, nil when nothing was, in which case it reads up to the
// 6 MB cap for the kind and the size. Nothing of the body is logged.
func (s *Server) emitRefusedEarly(r *http.Request, body []byte, inv *Invocation, plugin, reason string, ref *Refusal) {
	if body == nil {
		body, _ = io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
	}
	s.logEmitRefused(inv, plugin, peekEmit(body), reason, ref)
}

// refused logs and counts a refusal, then answers it (54.04 §5).
func (s *Server) refused(w http.ResponseWriter, inv *Invocation, route string, ref *Refusal) {
	refusals.WithLabelValues(inv.PluginID, ref.Code).Inc()
	inv.mu.Lock()
	inv.refusalsTotal++
	inv.mu.Unlock()
	s.logger().Warn("plugin_call_refused", "plugin", inv.PluginID, "job_id", inv.JobID, "route", route, "code", ref.Code,
		"detail", ref.Detail)
	writeRefusal(w, ref)
}

// writeRefusal answers a refusal: its code, and its detail when the detail is the
// plugin's to read. A refusal of the plugin's own call (4xx: plugin_scope,
// plugin_capability, plugin_invalid, …) says why, from what the call itself named (the
// statement, the id, the scope it is not in): without it a job failed "plugin_scope: " and
// nobody could tell which statement or which row (the home's youtube_sync, 2026-11). A
// first-party statement's own failure (plugin_database) carries its Postgres code and
// message, which its code reads (a unique violation it handles, say). Any other failure of
// the API (5xx: a model server, the network) keeps its detail in the API's log.
func writeRefusal(w http.ResponseWriter, ref *Refusal) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(ref.Status)
	_ = json.NewEncoder(w).Encode(refusalBody(ref))
}

// refusalBody is what writeRefusal answers.
func refusalBody(ref *Refusal) map[string]string {
	out := map[string]string{"code": ref.Code}
	if ref.Detail != "" && (ref.Code == "plugin_database" || ref.Status < 500) {
		out["detail"] = ref.Detail
	}
	return out
}

// takeRate spends one call from the invocation's token bucket.
func (inv *Invocation) takeRate(now time.Time) bool {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	inv.bucket += now.Sub(inv.bucketAt).Seconds() * RatePerSecond
	if inv.bucket > RateBurst {
		inv.bucket = RateBurst
	}
	inv.bucketAt = now
	if inv.bucket < 1 {
		return false
	}
	inv.bucket--
	return true
}

func (c *call) decode(v any) *Refusal {
	if err := json.Unmarshal(c.body, v); err != nil {
		return refuse(400, CodeInvalid, err.Error())
	}
	return nil
}

// ListenUnix serves the plugin API on a unix socket only (mode 0660), until ctx ends.
func ListenUnix(ctx context.Context, path string, s *Server) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	_ = os.Chmod(path, 0o660)
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	err = srv.Serve(l)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
