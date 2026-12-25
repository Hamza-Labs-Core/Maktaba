package cluster

import (
	"encoding/json"
	"testing"
)

func pcNet(routeSrc, homeIP string) *MachineNetwork {
	return &MachineNetwork{
		Addrs: []MachineAddr{
			{Iface: "Ethernet", IP: "192.168.50.24"},
			{Iface: "Tailscale", IP: "100.101.102.103"},
			{Iface: "Ethernet", IP: "fd00::24"},
		},
		HomeIP: homeIP, RouteSrc: routeSrc,
	}
}

func TestClassifyPath(t *testing.T) {
	cases := []struct {
		name   string
		seen   []string
		nw     *MachineNetwork
		want   NetPath
		flagge bool
	}{
		{"direct: the home sees the machine's own address",
			[]string{"192.168.50.24"}, pcNet("192.168.50.24", "192.168.50.177"),
			NetPath{State: PathDirect, HomeIP: "192.168.50.177"}, false},
		{"direct: its own IPv6 address, mapped forms alike",
			[]string{"fd00::24", "::ffff:192.168.50.24"}, pcNet("192.168.50.24", "192.168.50.177"),
			NetPath{State: PathDirect, HomeIP: "192.168.50.177"}, false},
		{"indirect: another LAN host forwards it with its own address (SNAT)",
			[]string{"192.168.50.94"}, pcNet("192.168.50.24", "192.168.50.177"),
			NetPath{State: PathIndirect, Seen: "192.168.50.94", HomeIP: "192.168.50.177"}, true},
		{"indirect: some sessions direct, some through another host",
			[]string{"192.168.50.24", "192.168.50.94"}, pcNet("192.168.50.24", "192.168.50.177"),
			NetPath{State: PathIndirect, Seen: "192.168.50.94", HomeIP: "192.168.50.177"}, true},
		{"tailscale subnet route: its system sends to the LAN home from its Tailscale address",
			[]string{"192.168.50.94"}, pcNet("100.101.102.103", "192.168.50.177"),
			NetPath{State: PathTailscaleSubnet, Seen: "192.168.50.94", TailscaleIP: "100.101.102.103",
				HomeIP: "192.168.50.177"}, true},
		{"tailscale subnet route, said by the machine before the home sees a session",
			nil, pcNet("100.101.102.103", "192.168.50.177"),
			NetPath{State: PathTailscaleSubnet, TailscaleIP: "100.101.102.103", HomeIP: "192.168.50.177"}, true},
		{"tailscale on purpose: it dials the home's own Tailscale address",
			[]string{"100.101.102.103"}, pcNet("100.101.102.103", "100.90.1.2"),
			NetPath{State: PathDirect, HomeIP: "100.90.1.2"}, false},
		{"cloud relay: it reaches the home at a public address",
			[]string{"127.0.0.1"}, pcNet("192.168.50.24", "203.0.113.7"),
			NetPath{State: PathRemote, HomeIP: "203.0.113.7"}, false},
		{"cloud relay: sessions arrive from the home itself (a tunnel ends there)",
			[]string{"127.0.0.1", "::1"}, pcNet("192.168.50.24", "192.168.50.177"),
			NetPath{State: PathUnknown, HomeIP: "192.168.50.177"}, false},
		{"public client address (the internet, a relay): not a LAN device",
			[]string{"198.51.100.4"}, pcNet("192.168.50.24", "192.168.50.177"),
			NetPath{State: PathUnknown, HomeIP: "192.168.50.177"}, false},
		{"an older machine says nothing: not guessed",
			[]string{"192.168.50.94"}, nil, NetPath{State: PathUnknown}, false},
		{"a machine with no addresses: not guessed",
			[]string{"192.168.50.94"}, &MachineNetwork{HomeIP: "192.168.50.177"},
			NetPath{State: PathUnknown, HomeIP: "192.168.50.177"}, false},
		{"no session seen yet: not known",
			nil, pcNet("192.168.50.24", "192.168.50.177"),
			NetPath{State: PathUnknown, HomeIP: "192.168.50.177"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ClassifyPath(c.seen, c.nw)
			if got != c.want {
				t.Fatalf("ClassifyPath = %+v, want %+v", got, c.want)
			}
			if got.Flagged() != c.flagge {
				t.Fatalf("Flagged = %v, want %v", got.Flagged(), c.flagge)
			}
		})
	}
}

func TestNetworkOf(t *testing.T) {
	if NetworkOf(nil) != nil || NetworkOf(json.RawMessage(`{"version":"1"}`)) != nil || NetworkOf(json.RawMessage(`x`)) != nil {
		t.Fatal("no network: nil")
	}
	nw := NetworkOf(json.RawMessage(`{"version":"1","network":{"addrs":[{"iface":"en0","ip":"10.0.0.2"}],
		"home_ip":"10.0.0.1","route_src":"10.0.0.2","route_iface":"en0"}}`))
	if nw == nil || len(nw.Addrs) != 1 || nw.Addrs[0].IP != "10.0.0.2" || nw.HomeIP != "10.0.0.1" || nw.RouteIface != "en0" {
		t.Fatalf("NetworkOf = %+v", nw)
	}
}

func TestNodeSeen(t *testing.T) {
	role := "maktaba_node_0123456789abcdef0123456789abcdef"
	rep, _, ok := CopyNames(role)
	if !ok {
		t.Skip("role shape changed")
	}
	seen := map[string][]string{role: {"192.168.50.94"}, rep: {"192.168.50.94", "192.168.50.24"},
		"maktaba_node_other": {"10.0.0.9"}}
	got := NodeSeen(seen, role)
	if len(got) != 2 || got[0] != "192.168.50.24" || got[1] != "192.168.50.94" {
		t.Fatalf("NodeSeen = %v", got)
	}
	if NodeSeen(seen, "") != nil {
		t.Fatal("no role: none")
	}
}
