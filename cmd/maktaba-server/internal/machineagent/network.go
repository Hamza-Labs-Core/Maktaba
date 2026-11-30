package machineagent

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"sort"
	"sync"
	"time"
)

// Network is this machine's word on its own network, in its update.state (the home's
// cluster.MachineNetwork): its addresses, the home's address it dials, and the address its
// system sends to the home from. The home compares them with where it sees this machine's
// connections come from: another device in between (a router that rewrites the source, a
// Tailscale subnet route) is shown on the Machines page, with what to change.
type Network struct {
	Addrs      []Addr `json:"addrs"`
	HomeIP     string `json:"home_ip,omitempty"`
	RouteSrc   string `json:"route_src,omitempty"`
	RouteIface string `json:"route_iface,omitempty"`
}

// Addr is one of this machine's addresses and its interface.
type Addr struct {
	Iface string `json:"iface,omitempty"`
	IP    string `json:"ip"`
}

// Key is the network in a form two words compare by (the agent says it again when it
// changes).
func (n *Network) Key() string {
	if n == nil {
		return ""
	}
	k := n.HomeIP + "|" + n.RouteSrc + "|" + n.RouteIface
	for _, a := range n.Addrs {
		k += "|" + a.Iface + "=" + a.IP
	}
	return k
}

// ifaceAddr is an interface's address, as the system lists it.
type ifaceAddr struct {
	iface string
	ip    netip.Addr
}

func systemAddrs() []ifaceAddr {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []ifaceAddr
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if p, ok := netip.AddrFromSlice(ip); ok {
				out = append(out, ifaceAddr{iface: ifc.Name, ip: p.Unmap()})
			}
		}
	}
	return out
}

// buildNetwork is the word from the system's addresses, the home's address and the
// address the system sends to it from (each may be unknown).
func buildNetwork(addrs []ifaceAddr, home, src netip.Addr) *Network {
	n := &Network{Addrs: []Addr{}}
	for _, a := range addrs {
		if !a.ip.IsValid() || a.ip.IsLoopback() || a.ip.IsLinkLocalUnicast() || a.ip.IsUnspecified() {
			continue
		}
		n.Addrs = append(n.Addrs, Addr{Iface: a.iface, IP: a.ip.String()})
		if src.IsValid() && a.ip == src && n.RouteIface == "" {
			n.RouteIface = a.iface
		}
	}
	sort.SliceStable(n.Addrs, func(i, j int) bool {
		if n.Addrs[i].Iface != n.Addrs[j].Iface {
			return n.Addrs[i].Iface < n.Addrs[j].Iface
		}
		return n.Addrs[i].IP < n.Addrs[j].IP
	})
	if home.IsValid() {
		n.HomeIP = home.String()
	}
	if src.IsValid() {
		n.RouteSrc = src.String()
	}
	return n
}

// homeAddr is the home URL's host as an address and its port (resolved when it is a name;
// an IPv4 address first).
func homeAddr(ctx context.Context, homeURL string) (netip.AddrPort, bool) {
	u, err := url.Parse(homeURL)
	if err != nil || u.Hostname() == "" {
		return netip.AddrPort{}, false
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	p, err := net.LookupPort("tcp", port)
	if err != nil {
		return netip.AddrPort{}, false
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		return netip.AddrPortFrom(ip.Unmap(), uint16(p)), true
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil || len(ips) == 0 {
		return netip.AddrPort{}, false
	}
	pick := ips[0]
	for _, ip := range ips {
		if ip.Unmap().Is4() {
			pick = ip
			break
		}
	}
	return netip.AddrPortFrom(pick.Unmap(), uint16(p)), true
}

// routeSrc is the address the system sends to home from: a UDP socket "connected" to it
// takes the route the system would use, and sends nothing.
func routeSrc(home netip.AddrPort) netip.Addr {
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(home))
	if err != nil {
		return netip.Addr{}
	}
	defer func() { _ = c.Close() }()
	if la, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return la.AddrPort().Addr().Unmap()
	}
	return netip.Addr{}
}

// NetworkProbe reads this machine's network toward its home, at most once a minute (the
// agent asks each time it says its state).
type NetworkProbe struct {
	HomeURL string
	// Every is how long an answer is kept (0: a minute).
	Every time.Duration

	mu   sync.Mutex
	at   time.Time
	last *Network
}

// Get is the network, read again when the kept one is older than Every.
func (p *NetworkProbe) Get() *Network {
	if p == nil || p.HomeURL == "" {
		return nil
	}
	every := p.Every
	if every == 0 {
		every = time.Minute
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.last != nil && time.Since(p.at) < every {
		return p.last
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var home, src netip.Addr
	if ap, ok := homeAddr(ctx, p.HomeURL); ok {
		home, src = ap.Addr(), routeSrc(ap)
	}
	p.last, p.at = buildNetwork(systemAddrs(), home, src), time.Now()
	return p.last
}
