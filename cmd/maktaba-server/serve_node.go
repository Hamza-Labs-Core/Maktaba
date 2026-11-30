package main

// Epic 35 phase C in the supervisor (stories 35.8, 35.10, 35.11, design §9, §11.3, §12):
// a machine with a joined node config runs as a full node — the machine agent holds the
// cluster channel and serves the delegation key and the revocations to the node's API
// on the supervisor's loopback admin; the web port sends live TV, the guide and the
// lineup to the home's front door (with the home away, live TV to this machine's own
// channels, from its copy of the home's database: Epic 37), and VOD the home serves
// (the fallback) to the home's streaming port; every machine advertises itself over
// mDNS.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/machineagent"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/mdns"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/supervisor"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/version"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/webui"
)

// nodeServices is what the supervisor runs for node mode (nil on the home).
type nodeServices struct {
	node  config.NodeConfig
	agent *machineagent.Agent
	token string
	// homeAway: this machine's API says it cannot reach its home (watchHome)
	homeAway atomic.Bool
	// homeDB: this machine's login to its home's database (serve_homeaccess.go)
	homeDB *homeDBWatch
	// rejoin: the join flow again when the home no longer takes this machine (serve_rejoin.go)
	rejoin *rejoinWatch
}

// HomeAway reports whether this machine cannot reach its home now.
func (ns *nodeServices) HomeAway() bool { return ns != nil && ns.homeAway.Load() }

// watchHome follows the API's view of the home (/api/cluster/self, every 5 s): an API
// that does not answer leaves the last view, and live TV moves only on two answers alike
// in a row (one blip does not move every viewer).
func (ns *nodeServices) watchHome(ctx context.Context, api *url.URL) {
	if api == nil {
		return
	}
	client := &http.Client{Timeout: 3 * time.Second}
	last, have := false, false
	for {
		if away, ok := homeAway(client, api); ok {
			if have && away == last && ns.homeAway.Load() != away {
				ns.homeAway.Store(away)
				if away {
					fmt.Fprintln(os.Stderr, "[serve] node: the home is away: live TV from this machine's own channels")
				} else {
					fmt.Fprintln(os.Stderr, "[serve] node: the home answers again: live TV from its front door")
				}
			}
			last, have = away, true
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// homeAway asks the API whether the home is away (ok false: the API did not answer).
func homeAway(client *http.Client, api *url.URL) (away, ok bool) {
	resp, err := client.Get(api.String() + "/api/cluster/self")
	if err != nil {
		return false, false
	}
	defer resp.Body.Close()
	var s struct {
		Home *struct {
			Reachable bool `json:"reachable"`
		} `json:"home"`
	}
	if json.NewDecoder(resp.Body).Decode(&s) != nil || s.Home == nil {
		return false, false
	}
	return !s.Home.Reachable, true
}

// startNodeServices starts the machine agent when this machine is a full node; a node
// config that cannot be read is an error (supervisor.NodeOf), never a home's start.
func startNodeServices(ctx context.Context, cfg config.Config, commands machineagent.Command, upd func() *updates) (*nodeServices, error) {
	n, err := supervisor.NodeOf(cfg)
	if err != nil {
		return nil, err
	}
	if !supervisor.NodeMode(cfg, n) {
		return nil, nil
	}
	ns := &nodeServices{node: n, rejoin: newRejoinWatch()}
	// the home's live TV port, before any process's environment names it (Epic 59 story 59.08)
	learnHomeStreamPort(ctx, n, &http.Client{Timeout: 3 * time.Second})
	// this machine's login to its home's database, in its update.state (serve_homeaccess.go)
	ns.homeDB = newHomeDBWatch(func() {
		if ns.agent != nil {
			ns.agent.Nudge()
		}
	})
	tok, err := machineagent.WriteToken(supervisor.LocalTokenPath(cfg))
	if err != nil {
		fmt.Fprintf(os.Stderr, "[serve] level=error node: cannot write the local token (the API cannot reach the machine agent): %v\n", err)
	}
	ns.token = tok
	host, _ := os.Hostname()
	ns.agent = &machineagent.Agent{
		ID: machineagent.Identity{NodeID: n.NodeID, Node8: n.Node8(), PrivateKey: n.PrivateKey,
			ClusterPub: n.Home.ClusterPub, HomeURL: n.HomeURL(), Host: host,
			// the cluster link (story 35.16): its certificate beside node.json, and the
			// node api's loopback route to the home's channel over it
			CertDir: filepath.Dir(config.LocalNodeConfigPath()), LocalURL: supervisor.LocalAgentURL(cfg)},
		// this machine's addresses and its way to the home, which the home compares with
		// where it sees this machine's connections come from (help topic machine-network)
		Network: nodeNetwork(n.HomeURL()),
		State: func() machineagent.UpdateState {
			st := machineagent.UpdateState{Version: version.Version, Platform: runtime.GOOS + "-" + runtime.GOARCH,
				Layout: "flat"}
			if os.Getenv("MAKTABA_RELEASE_DIR") != "" {
				st.Layout = "layout"
			}
			if u := upd(); u != nil {
				u.agentState(&st)
			}
			st.HomeDB = ns.homeDB.State()
			st.DBClientCert = supervisor.PresentsClientCert(supervisor.NodeConfig())
			return st
		},
		// the home's switch to another machine (serve_switchover.go)
		Commands: commands,
		// a check of the home's database made after the home heard from this machine again;
		// a home that takes this machine needs no re-join
		OnConnect: func() {
			ns.rejoin.connected()
			ns.homeDB.reconnected()
		},
		// the home's answer to this machine's request for its database access: one that
		// does not know this machine, said again and again (rejoinWatch.unknown), sends it
		// back to the join flow
		OnAccessAnswer: func(a machineagent.AccessAnswer) {
			ns.homeDB.answered(a)
			switch {
			case a.Code == "unknown" || a.Code == "not_approved":
				ns.rejoin.unknown(ctx)
			case a.OK:
				ns.rejoin.known()
			}
		},
		// the home refuses this machine's sessions (removed, rejected, revoked): the join
		// flow again, as itself
		OnRefused:   func(code int) { ns.rejoin.refused(ctx, code) },
		RejoinState: ns.rejoin.State,
	}
	ns.homeDB.ask = func(st machineagent.HomeDB) bool { return ns.agent.RequestAccess(&st) }
	if d, err := time.ParseDuration(os.Getenv("MAKTABA_E2E_ACCESS_ASK")); err == nil && d > 0 {
		ns.homeDB.askAfter, ns.homeDB.askFirst = d, d // the end-to-end tests ask sooner
	}
	go ns.agent.Run(ctx)
	if os.Getenv(envLauncherRoot) != "" || os.Getenv("MAKTABA_RELEASE_DIR") != "" {
		// an installed full node: the worker units of its worker-only install a conversion
		// left would run a second pipeline (story 35.8 AC8)
		go leftoverWorkerUnits(ctx)
	}
	go ns.watchHome(ctx, apiOrigin(cfg.Server.Listen))
	go ns.homeDB.run(ctx)
	fmt.Fprintf(os.Stderr, "[serve] full node of %s (node %s): api, web, pipeline, streaming\n", n.HomeURL(), n.Node8())
	return ns, nil
}

// adminHandler adds the machine agent's /agent/* to the supervisor's loopback admin.
func (ns *nodeServices) adminHandler(base http.Handler) http.Handler {
	if ns == nil || ns.agent == nil {
		return base
	}
	mux := http.NewServeMux()
	mux.Handle("/agent/", ns.agent.Handler(ns.token))
	mux.Handle("/", base)
	return mux
}

// homeStreamProxy reverse-proxies to the home's streaming port (the TV front door).
func homeStreamProxy(target string) http.Handler {
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			webui.Error(w, r, http.StatusBadGateway, "This machine cannot reach its home",
				"The home's address is not known.")
		})
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	director := proxy.Director               //nolint:staticcheck // SA1019: Director, not Rewrite, until its own change (cmd_serve.go)
	proxy.Director = func(r *http.Request) { //nolint:staticcheck // SA1019, as above
		director(r)
		r.Host = u.Host
		// the web session is for the API only, never a streaming service
		r.Header.Del("Cookie")
		r.Header.Del("Authorization")
		r.Header.Del("X-Maktaba-Via")
		// the home's front door trusts it only from its own gate (loopback)
		r.Header.Del(viewerHeader)
		r.Header.Del(adminTokenHeader)
	}
	proxy.FlushInterval = -1
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		stderrProxyError(homeStreamProxyErrs, "home stream proxy", r, err)
		webui.Error(w, r, http.StatusBadGateway, "This machine cannot reach its home",
			"The home's live TV is not reachable ("+err.Error()+").")
	}
	return proxy
}

// viaHomePrefix is a VOD session the home serves (the fallback, design §11.5).
const viaHomePrefix = "/stream/via-home/"

// offlineChannels is this machine's own channels on its streaming port (streaming
// offline_tv.go), for its viewers while the home is away.
const offlineChannels = "/stream/offline"

// nodeStreamRouter sends a node web port's /stream/ by kind (design §11.3): live TV
// (channels) to the home's front door, or with the home away (homeAway) to this
// machine's own channels; a session the home serves (/stream/via-home/…) to the home's
// streaming port; everything else (VOD) to this machine's streaming role, which reads
// the NAS itself.
func nodeStreamRouter(local, home http.Handler, homeAway func() bool, vod ...http.Handler) http.Handler {
	viaHome := home
	if len(vod) > 0 && vod[0] != nil {
		viaHome = vod[0]
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasPrefix(p, "/stream/channel/") && homeAway != nil && homeAway():
			out := r.Clone(r.Context())
			out.URL.Path = offlineChannels + p
			out.URL.RawPath = ""
			w.Header().Set("X-Maktaba-Stream", "local-offline")
			local.ServeHTTP(w, out)
		case strings.HasPrefix(p, "/stream/channel/"):
			w.Header().Set("X-Maktaba-Stream", "home-front-door")
			home.ServeHTTP(w, r)
		case strings.HasPrefix(p, viaHomePrefix):
			out := r.Clone(r.Context())
			out.URL.Path = "/stream/" + strings.TrimPrefix(p, viaHomePrefix)
			out.URL.RawPath = ""
			w.Header().Set("X-Maktaba-Stream", "home-vod-fallback")
			viaHome.ServeHTTP(w, out)
		default:
			w.Header().Set("X-Maktaba-Stream", "local")
			local.ServeHTTP(w, r)
		}
	})
}

// allowedNodeStreamPath is allowedStreamPath plus the fallback's /stream/via-home/.
func allowedNodeStreamPath(p string) bool {
	if strings.HasPrefix(p, viaHomePrefix) {
		return allowedStreamPath("/stream/" + strings.TrimPrefix(p, viaHomePrefix))
	}
	return allowedStreamPath(p)
}

// ---------- mDNS (story 35.11) ----------

type selfInfo struct {
	Role        string `json:"role"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	SchemaRev   int    `json:"schema_rev"`
	AcceptJoins bool   `json:"accept_joins"`
	Home        *struct {
		InstanceID string `json:"instance_id"`
	} `json:"home"`
}

// advertiseMachine is the supervisor's single mDNS publication of this machine. It
// learns what to say from its own API's /api/cluster/self (re-checked every 30 s: a
// renamed home, joins switched on, the home's id once a node reached it) and from the
// node config.
func advertiseMachine(ctx context.Context, cfg config.Config, ns *nodeServices) {
	v := strings.TrimSpace(strings.ToLower(os.Getenv("MAKTABA_DISCOVERY_MDNS")))
	if v == "0" || v == "false" || v == "off" {
		return
	}
	// the ports the household's devices reach (Epic 59 story 59.08: a published port that
	// differs from the one Maktaba listens on, [server] public_*_port)
	apiPort, webPort := cfg.PublicAPIPort(), cfg.PublicWebPort()
	host, _ := os.Hostname()
	m := mdns.Machine{Role: "home", Name: host, WebPort: webPort, Version: version.Version}
	// the web base path (Epic 42 story 42.2: TXT path, sent only when it is not "/")
	if u, err := url.Parse(cfg.PublicWebURL()); err == nil {
		m.Path, m.TLS = u.Path, strings.EqualFold(u.Scheme, "https")
	}
	if ns != nil {
		m.Role, m.ID, m.HomeID = "node", ns.node.NodeID, ns.node.Home.InstanceID
		if ns.node.Name != "" {
			m.Name = ns.node.Name
		}
	}
	pub := mdns.NewPublisher()
	defer pub.Close()
	api := apiOrigin(cfg.Server.Listen)
	client := &http.Client{Timeout: 3 * time.Second}
	logged := false
	for {
		if api != nil {
			if resp, err := client.Get(api.String() + "/api/cluster/self"); err == nil {
				var s selfInfo
				if json.NewDecoder(resp.Body).Decode(&s) == nil {
					switch {
					case s.Role == "home" && s.ID != "":
						m.ID, m.HomeID, m.SchemaRev, m.Join = s.ID, s.ID, s.SchemaRev, s.AcceptJoins
						if s.Name != "" {
							m.Name = s.Name
						}
					case s.Role == "node" && s.Home != nil && s.Home.InstanceID != "":
						m.HomeID = s.Home.InstanceID
					}
				}
				_ = resp.Body.Close()
			}
		}
		if changed, err := pub.Publish(m, apiPort); err != nil {
			if !logged {
				fmt.Fprintf(os.Stderr, "[serve] mDNS advertisement failed (continuing): %v\n", err)
				logged = true
			}
		} else if changed {
			fmt.Fprintf(os.Stderr, "[serve] advertising _maktaba._tcp role=%s on port %d (%s)\n", m.Role, apiPort, mdns.Responder())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

// vodOverLink sends a VOD session the home serves (the fallback, design §11.5) over the
// machine's cluster link (story 35.16 AC14: the node API's loopback fetch, purpose vod),
// and to the home's streaming port (direct) while the link is not up.
func vodOverLink(api, tokenFile string, direct http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, err := os.ReadFile(tokenFile) //nolint:gosec // this machine's own token file
		if err != nil || r.Method != http.MethodGet {
			direct.ServeHTTP(w, r)
			return
		}
		q := url.Values{"purpose": {"vod"}, "path": {r.URL.RequestURI()}}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, strings.TrimRight(api, "/")+
			"/api/cluster/link/local/fetch?"+q.Encode(), nil)
		if err != nil {
			direct.ServeHTTP(w, r)
			return
		}
		for _, h := range []string{"Range", "If-Range", "Accept"} {
			if v := r.Header.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
		req.Header.Set("X-Maktaba-Local-Token", strings.TrimSpace(string(tok)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil || (resp.StatusCode == http.StatusServiceUnavailable && resp.Header.Get("X-Maktaba-Link") == "down") {
			if resp != nil {
				_ = resp.Body.Close()
			}
			direct.ServeHTTP(w, r)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			w.Header()[k] = vs
		}
		w.Header().Set("X-Maktaba-Stream-Link", "1")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

// learnHomeStreamPort asks the home its live TV port (GET /api/discovery/home's stream_port,
// Epic 59 story 59.08) and records it for HomeStreamURL: a home whose port was set in its
// container, or moved off a taken one, is not on 8081. A home that does not answer, or does
// not say, leaves 8081.
func learnHomeStreamPort(ctx context.Context, n config.NodeConfig, client *http.Client) {
	for _, base := range []string{n.Home.APIURL, n.HomeURL()} {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base == "" {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/discovery/home", nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		var h struct {
			StreamPort int `json:"stream_port"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&h)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		if h.StreamPort > 0 {
			supervisor.SetHomeStreamPort(h.StreamPort)
			fmt.Fprintf(os.Stderr, "[serve] node: the home's live TV is on port %d\n", h.StreamPort)
		}
		return
	}
}

// nodeNetwork is the machine agent's network report for a node of the home at homeURL: this
// machine's addresses and the one it reaches the home from, read at most once a minute. The
// home compares it with where it sees this machine's connections come from (help topic
// machine-network). No home URL: no report.
func nodeNetwork(homeURL string) func() *machineagent.Network {
	return (&machineagent.NetworkProbe{HomeURL: homeURL}).Get
}
