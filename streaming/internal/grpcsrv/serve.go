// serve.go exposes the in-process Server over a real gRPC server using
// the JSON-on-bytes codec convention (same wire format the pipeline
// gRPC server uses). This is a thin registration/adapter layer: each
// handler JSON-decodes a flat dict into the existing Server method
// args and JSON-encodes the result. The Server struct itself is not
// reshaped.
package grpcsrv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	mlog "github.com/Hamza-Labs-Core/Maktaba/shared/log/go"
	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/capability"
	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/timelimit"
)

// StreamingServiceName is the gRPC service path. The api streaming
// client (api/internal/grpcclients/streaming) Invokes
// /maktaba.streaming.v1.Streaming/<Method> against this.
const StreamingServiceName = "maktaba.streaming.v1.Streaming"

// jsonHandler adapts a (request map) -> (response map, error) function
// into a grpc unary method handler that uses the JSON codec.
func jsonHandler(fn func(context.Context, map[string]any) (map[string]any, error)) func(any, context.Context, func(any) error, grpc.UnaryServerInterceptor) (any, error) {
	return func(_ any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
		req := map[string]any{}
		if err := dec(&req); err != nil {
			return nil, err
		}
		if interceptor == nil {
			return fn(ctx, req)
		}
		info := &grpc.UnaryServerInfo{Server: nil}
		return interceptor(ctx, req, info, func(ctx context.Context, _ any) (any, error) {
			return fn(ctx, req)
		})
	}
}

// serviceDesc builds the grpc.ServiceDesc binding the five RPCs to the
// Server's methods via JSON adapters.
func serviceDesc(s *Server) *grpc.ServiceDesc {
	return &grpc.ServiceDesc{
		ServiceName: StreamingServiceName,
		HandlerType: (*any)(nil),
		Methods: []grpc.MethodDesc{
			{MethodName: "OpenSession", Handler: jsonHandler(s.handleOpenSession)},
			{MethodName: "CloseSession", Handler: jsonHandler(s.handleCloseSession)},
			{MethodName: "EvictHashCache", Handler: jsonHandler(s.handleEvictHashCache)},
			{MethodName: "GetCapabilities", Handler: jsonHandler(s.handleGetCapabilities)},
			{MethodName: "HealthCheck", Handler: jsonHandler(s.handleHealthCheck)},
			{MethodName: "SetTimeLimit", Handler: jsonHandler(s.handleSetTimeLimit)},
			{MethodName: "TimeServed", Handler: jsonHandler(s.handleTimeServed)},
			{MethodName: "SetTimeKept", Handler: jsonHandler(s.handleSetTimeKept)},
		},
	}
}

// NewGRPCServer returns a *grpc.Server with the Streaming service
// registered under the JSON codec. Application errors are returned
// in-band as {"error": "..."} so the wire stays gRPC-OK, matching the
// pipeline server's convention; the api client scans for that key.
func NewGRPCServer(s *Server) *grpc.Server {
	srv := grpc.NewServer(grpc.ForceServerCodec(jsonCodec{}), grpc.UnaryInterceptor(RequestIDInterceptor))
	desc := serviceDesc(s)
	var impl any = struct{}{}
	srv.RegisterService(desc, impl)
	return srv
}

// Serve registers the service and blocks serving on lis until the
// returned *grpc.Server is stopped. Callers own graceful shutdown via
// the returned server's GracefulStop.
func Serve(s *Server, lis net.Listener) (*grpc.Server, error) {
	srv := NewGRPCServer(s)
	go func() { _ = srv.Serve(lis) }()
	return srv, nil
}

// --- handlers: JSON dict <-> existing Server method args ---

func errResp(err error) (map[string]any, error) {
	return map[string]any{"error": err.Error()}, nil
}

func (s *Server) handleOpenSession(ctx context.Context, m map[string]any) (map[string]any, error) {
	req := OpenSessionRequest{
		VideoID:        jsonString(m["video_id"]),
		UserID:         jsonString(m["user_id"]),
		ClientProfile:  jsonString(m["client_profile"]),
		AudioTrack:     jsonInt(m["audio_track"]),
		SubtitleTrack:  jsonInt(m["subtitle_track"]),
		StartSec:       jsonInt(m["start_sec"]),
		MaxBitrateKbps: jsonInt(m["max_bitrate_kbps"]),
		Format:         jsonString(m["format"]),
		ForceSoftware:  jsonBool(m["force_software"]),
		ForceTranscode: jsonBool(m["force_transcode"]),
		BurnSubs:       jsonBool(m["burn_subs"]),
		AcceptQueue:    jsonBool(m["accept_queue"]),
	}
	if raw, ok := m["device_caps"]; ok && raw != nil {
		b, err := json.Marshal(raw)
		if err != nil {
			return errResp(err)
		}
		caps, err := capability.ParseDeviceCaps(b)
		if err != nil {
			return errResp(err)
		}
		req.DeviceCaps = caps
	}
	resp, err := s.OpenSession(ctx, req)
	if err != nil {
		return errResp(err)
	}
	out := map[string]any{
		"session_id":    resp.SessionID,
		"mode":          resp.Mode,
		"manifest_path": resp.ManifestPath,
		"expires_at":    resp.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		"state":         resp.State,
		"start_sec":     resp.StartSec,
		// this service marks the Quran in subtitles (handlers/subtitle.go): the API passes
		// it on, so a service older than that is never taken for one that does
		"quran_marked": true,
	}
	ladder := make([]map[string]any, 0, len(resp.Ladder))
	for _, r := range resp.Ladder {
		ladder = append(ladder, map[string]any{
			"name": r.Name, "width": r.Width, "height": r.Height, "bitrate_kbps": r.BitrateKbps,
		})
	}
	out["ladder"] = ladder
	if resp.Queue != nil {
		out["queue"] = map[string]any{"position": resp.Queue.Position, "eta_sec": resp.Queue.ETASec}
	}
	return out, nil
}

func (s *Server) handleCloseSession(ctx context.Context, m map[string]any) (map[string]any, error) {
	if err := s.CloseSession(ctx, jsonString(m["session_id"])); err != nil {
		return errResp(err)
	}
	return map[string]any{"ok": true}, nil
}

// handleSetTimeLimit keeps what the API pushed of a restricted account's time limit
// (Epic 57 story 57.14): the account's end in a library, and one stream session's
// lease. Anything it cannot read is an error, so the API refuses the stream.
func (s *Server) handleSetTimeLimit(_ context.Context, m map[string]any) (map[string]any, error) {
	if s.TimeLimits == nil {
		return errResp(errors.New("time limits are not kept here"))
	}
	userID := jsonString(m["user_id"])
	if userID == "" {
		return errResp(errors.New("user_id is required"))
	}
	if jsonBool(m["clear_all"]) {
		// the account has no time rule left: its end goes in every library
		s.TimeLimits.ClearEnds(userID)
		return map[string]any{"ok": true}, nil
	}
	if jsonBool(m["clear"]) {
		s.TimeLimits.Set(userID, jsonString(m["library_id"]), nil)
		return map[string]any{"ok": true}, nil
	}
	lim := &timelimit.Limit{Reason: jsonString(m["reason"]), SessionID: jsonString(m["session_id"])}
	for key, into := range map[string]**time.Time{"end_at": &lim.EndAt, "next_allowed_at": &lim.NextAllowedAt, "lease_until": &lim.LeaseUntil} {
		v := jsonString(m[key])
		if v == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return errResp(fmt.Errorf("%s: %w", key, err))
		}
		*into = &at
	}
	if (lim.SessionID == "") != (lim.LeaseUntil == nil) {
		return errResp(errors.New("session_id and lease_until go together"))
	}
	s.TimeLimits.Set(userID, jsonString(m["library_id"]), lim)
	return map[string]any{"ok": true}, nil
}

// handleSetTimeKept keeps the API's word that an account's playback time is kept
// from now on (it was made restricted) or no longer is (the restriction was
// lifted): see timelimit.Registry.SetKept. kept must be said: a body without it
// changes nothing.
func (s *Server) handleSetTimeKept(_ context.Context, m map[string]any) (map[string]any, error) {
	if s.TimeLimits == nil {
		return errResp(errors.New("time limits are not kept here"))
	}
	userID := jsonString(m["user_id"])
	if userID == "" {
		return errResp(errors.New("user_id is required"))
	}
	kept, said := m["kept"].(bool)
	if !said {
		return errResp(errors.New("kept is required"))
	}
	s.TimeLimits.SetKept(userID, kept)
	return map[string]any{"ok": true}, nil
}

// handleTimeServed says when a stream session of a restricted account was last
// served anything; known is false when no lease is held for it.
func (s *Server) handleTimeServed(_ context.Context, m map[string]any) (map[string]any, error) {
	if s.TimeLimits == nil {
		return errResp(errors.New("time limits are not kept here"))
	}
	at, known := s.TimeLimits.Served(jsonString(m["user_id"]), jsonString(m["session_id"]))
	out := map[string]any{"known": known}
	if known && !at.IsZero() {
		out["served_at"] = at.UTC().Format(time.RFC3339Nano)
	}
	return out, nil
}

func (s *Server) handleEvictHashCache(ctx context.Context, m map[string]any) (map[string]any, error) {
	n, err := s.EvictHashCache(ctx, jsonString(m["hash"]))
	if err != nil {
		return errResp(err)
	}
	return map[string]any{"evicted": n}, nil
}

func (s *Server) handleGetCapabilities(ctx context.Context, _ map[string]any) (map[string]any, error) {
	c, err := s.GetCapabilities(ctx)
	if err != nil {
		return errResp(err)
	}
	return map[string]any{
		"codecs":               c.Codecs,
		"hwaccel":              c.HWAccel,
		"max_bitrate_kbps":     c.MaxBitrateKbps,
		"supported_containers": c.SupportedContainers,
		"transcode_used":       c.TranscodeUsed,
		"transcode_capacity":   c.TranscodeCapacity,
		"software_only":        c.SoftwareOnly,
		"client_profiles":      c.ClientProfiles,
	}, nil
}

func (s *Server) handleHealthCheck(ctx context.Context, _ map[string]any) (map[string]any, error) {
	st, err := s.HealthCheck(ctx)
	if err != nil {
		return errResp(err)
	}
	return map[string]any{"healthy": st.Healthy, "detail": st.Detail}, nil
}

// --- JSON scalar coercion (numbers decode as float64) ---

func jsonString(v any) string {
	s, _ := v.(string)
	return s
}

func jsonBool(v any) bool {
	b, _ := v.(bool)
	return b
}

func jsonInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}

// RequestIDMetadata is the api's request id in a call's metadata (Epic 53 story 53.08).
const RequestIDMetadata = "maktaba-request-id"

// RequestIDInterceptor puts the api's request id on the call's context: every line the
// call logs with it (a session opened, a transcode started) names the request.
func RequestIDInterceptor(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get(RequestIDMetadata); len(v) > 0 && v[0] != "" && len(v[0]) <= 64 {
			ctx = mlog.WithRequestID(ctx, v[0])
		}
	}
	return handler(ctx, req)
}
