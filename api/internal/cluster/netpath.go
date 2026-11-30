package cluster

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/netip"
	"sort"
	"strings"
)

// A machine's way to the home (help topic machine-network): whether its connections reach
// the home straight from the machine, or through another device that forwards them with
// its own address (a router that rewrites the source: SNAT). The home's database and API
// then see that device's address, and a machine's copy of the database and its media go
// through it: slower, and cut whenever that device stalls.
//
// What each side knows:
//   - the home sees where the machine's database sessions come from (pg_stat_activity's
//     client_addr for the machine's role and its copy's replication role);
//   - the machine says what its own addresses are, the home address it dials, and the
//     address its system picks to send to it (its machine agent's update.state network).
//
// The home flags a machine only when it can tell: an address it sees that is none of the
// machine's own is a device in between (indirect), whatever that device is. The machine's
// own word adds one case it can name: its system sends to a home on the LAN from a
// Tailscale address (100.64.0.0/10), so a Tailscale subnet route takes its LAN traffic
// (tailscale_subnet). A machine that reaches its home at a public address (the cloud relay,
// or the internet, by its settings) is not flagged, nor are sessions from the home itself
// (loopback: a tunnel that ends on the home, the cluster link or the relay agent).

// Path states.
const (
	PathDirect          = "direct"
	PathIndirect        = "indirect"
	PathTailscaleSubnet = "tailscale_subnet"
	PathRemote          = "remote"
	PathUnknown         = "unknown"
)

// MachineNetwork is a machine's word on its own network (its update.state network).
type MachineNetwork struct {
	// Addrs are its interfaces' addresses (no loopback or link-local).
	Addrs []MachineAddr `json:"addrs"`
	// HomeIP is the home's address it dials (its home URL's host, resolved).
	HomeIP string `json:"home_ip,omitempty"`
	// RouteSrc is the address its system sends to HomeIP from, and RouteIface that
	// address's interface.
	RouteSrc   string `json:"route_src,omitempty"`
	RouteIface string `json:"route_iface,omitempty"`
}

// MachineAddr is one of a machine's addresses and its interface.
type MachineAddr struct {
	Iface string `json:"iface,omitempty"`
	IP    string `json:"ip"`
}

// NetPath is a machine's way to the home, as the Machines page and System health show it.
type NetPath struct {
	State string `json:"state"`
	// Seen is the address the home sees the machine's connections come from that is not
	// the machine's own (indirect, tailscale_subnet when the home sees it).
	Seen string `json:"seen,omitempty"`
	// TailscaleIP is the machine's Tailscale address its system sends to the home from.
	TailscaleIP string `json:"tailscale_ip,omitempty"`
	// HomeIP is the home's address the machine dials.
	HomeIP string `json:"home_ip,omitempty"`
}

// Flagged reports whether the admin is told (another device is in the way).
func (p NetPath) Flagged() bool { return p.State == PathIndirect || p.State == PathTailscaleSubnet }

// MachinePath is a machine's way to the home, with its name (System health).
type MachinePath struct {
	ID   string
	Name string
	Path NetPath
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func parseAddr(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(s), "[]"))
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap().WithZone(""), true
}

// lanAddr: an address on a private network (RFC 1918, IPv6 ULA), not a Tailscale one.
func lanAddr(a netip.Addr) bool { return a.IsPrivate() && !cgnat.Contains(a) }

// ClassifyPath is a machine's way to the home from the addresses the home sees its
// sessions come from (seen) and the machine's own word (nw; nil: it said nothing, as an
// older release does).
func ClassifyPath(seen []string, nw *MachineNetwork) NetPath {
	if nw == nil {
		return NetPath{State: PathUnknown}
	}
	out := NetPath{State: PathUnknown, HomeIP: nw.HomeIP}
	own := map[netip.Addr]bool{}
	for _, a := range nw.Addrs {
		if ip, ok := parseAddr(a.IP); ok {
			own[ip] = true
		}
	}
	// the first address the home sees that is not the machine's own; the sessions from
	// the home itself and from a public address are a tunnel or a relay, not a LAN device
	foreign, sawLAN := "", false
	for _, s := range seen {
		ip, ok := parseAddr(s)
		if !ok || ip.IsLoopback() || ip.IsUnspecified() || (!ip.IsPrivate() && !cgnat.Contains(ip)) {
			continue
		}
		sawLAN = true
		if !own[ip] && foreign == "" {
			foreign = ip.String()
		}
	}
	home, homeOK := parseAddr(nw.HomeIP)
	if homeOK && !home.IsLoopback() && !home.IsPrivate() && !cgnat.Contains(home) {
		return NetPath{State: PathRemote, HomeIP: nw.HomeIP}
	}
	if src, ok := parseAddr(nw.RouteSrc); ok && cgnat.Contains(src) && homeOK && lanAddr(home) {
		out.State, out.TailscaleIP, out.Seen = PathTailscaleSubnet, src.String(), foreign
		return out
	}
	switch {
	case !sawLAN || len(own) == 0:
		return out
	case foreign != "":
		out.State, out.Seen = PathIndirect, foreign
	default:
		out.State = PathDirect
	}
	return out
}

// NetworkOf is the network a machine's update.state carries (nil: none).
func NetworkOf(updateState json.RawMessage) *MachineNetwork {
	if len(updateState) == 0 {
		return nil
	}
	var st struct {
		Network *MachineNetwork `json:"network"`
	}
	if json.Unmarshal(updateState, &st) != nil {
		return nil
	}
	return st.Network
}

// SeenAddrs are the addresses this database sees the machines' sessions come from, by
// role (their database roles and their copies' replication roles); best effort: a home
// whose user may not read the other roles' client addresses sees none.
func SeenAddrs(ctx context.Context, db *sql.DB) (map[string][]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT usename::text, host(client_addr) FROM pg_stat_activity
	  WHERE client_addr IS NOT NULL AND (usename LIKE 'maktaba\_node\_%' OR usename LIKE 'maktaba\_rep\_%')
	  GROUP BY 1, 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var role, addr string
		if err := rows.Scan(&role, &addr); err != nil {
			return nil, err
		}
		out[role] = append(out[role], addr)
	}
	return out, rows.Err()
}

// NodeSeen are the addresses seen for a machine's database role and its copy's role,
// sorted (the same answer every time).
func NodeSeen(seen map[string][]string, dbRole string) []string {
	if dbRole == "" {
		return nil
	}
	set := map[string]bool{}
	for _, a := range seen[dbRole] {
		set[a] = true
	}
	if rep, _, ok := CopyNames(dbRole); ok {
		for _, a := range seen[rep] {
			set[a] = true
		}
	}
	out := make([]string, 0, len(set))
	for a := range set {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}
