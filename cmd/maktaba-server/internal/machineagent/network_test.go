package machineagent

import (
	"context"
	"net/netip"
	"testing"
	"time"
)

func mustAddr(s string) netip.Addr { return netip.MustParseAddr(s) }

// The word names every address but loopback and link-local, the home's address and the
// interface the system sends to it from: a Tailscale one when a subnet route takes it.
func TestBuildNetwork(t *testing.T) {
	addrs := []ifaceAddr{
		{"Ethernet", mustAddr("192.168.50.24")},
		{"Ethernet", mustAddr("fe80::1")},
		{"Loopback", mustAddr("127.0.0.1")},
		{"Tailscale", mustAddr("100.101.102.103")},
	}
	n := buildNetwork(addrs, mustAddr("192.168.50.177"), mustAddr("100.101.102.103"))
	if len(n.Addrs) != 2 || n.Addrs[0] != (Addr{"Ethernet", "192.168.50.24"}) ||
		n.Addrs[1] != (Addr{"Tailscale", "100.101.102.103"}) {
		t.Fatalf("addrs: %+v", n.Addrs)
	}
	if n.HomeIP != "192.168.50.177" || n.RouteSrc != "100.101.102.103" || n.RouteIface != "Tailscale" {
		t.Fatalf("network: %+v", n)
	}
	direct := buildNetwork(addrs, mustAddr("192.168.50.177"), mustAddr("192.168.50.24"))
	if direct.RouteIface != "Ethernet" || direct.Key() == n.Key() {
		t.Fatalf("direct: %+v (key %q)", direct, direct.Key())
	}
	none := buildNetwork(nil, netip.Addr{}, netip.Addr{})
	if none.HomeIP != "" || none.RouteSrc != "" || none.Addrs == nil {
		t.Fatalf("nothing known: %+v", none)
	}
	if (*Network)(nil).Key() != "" {
		t.Fatal("nil key")
	}
}

func TestHomeAddr(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		url, want string
		ok        bool
	}{
		{"http://192.168.50.177:8080", "192.168.50.177:8080", true},
		{"https://192.168.50.177", "192.168.50.177:443", true},
		{"http://[fd00::1]", "[fd00::1]:80", true},
		{"http://localhost:9", "127.0.0.1:9", true},
		{"", "", false},
		{"::nope", "", false},
	} {
		ap, ok := homeAddr(ctx, c.url)
		if ok != c.ok || (ok && ap.String() != c.want) {
			t.Errorf("homeAddr(%q) = %v %v, want %q %v", c.url, ap, ok, c.want, c.ok)
		}
	}
}

// A home on this machine is reached from loopback; the probe keeps its answer for Every.
func TestNetworkProbe(t *testing.T) {
	p := &NetworkProbe{HomeURL: "http://127.0.0.1:9", Every: time.Hour}
	n := p.Get()
	if n == nil || n.HomeIP != "127.0.0.1" || n.RouteSrc != "127.0.0.1" {
		t.Fatalf("probe: %+v", n)
	}
	if p.Get() != n {
		t.Fatal("not kept")
	}
	if (&NetworkProbe{}).Get() != nil || (*NetworkProbe)(nil).Get() != nil {
		t.Fatal("no home: nil")
	}
}
