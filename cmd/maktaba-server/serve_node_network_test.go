package main

import (
	"net"
	"testing"
)

// The node's agent reports this machine's network for the home it joined (help topic
// machine-network): its own addresses, and the loopback home's address with the source the
// system routes to it from. A node with no home URL reports nothing.
func TestNodeAgentReportsItsWayToTheHome(t *testing.T) {
	if got := nodeNetwork("")(); got != nil {
		t.Fatalf("no home URL: %+v, want no report", got)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	get := nodeNetwork("http://" + ln.Addr().String())
	n := get()
	if n == nil {
		t.Fatal("a home URL: no report")
	}
	if n.HomeIP != "127.0.0.1" {
		t.Errorf("home ip %q, want 127.0.0.1", n.HomeIP)
	}
	if again := get(); again != n {
		t.Errorf("a second read within the minute read the network again")
	}
}
