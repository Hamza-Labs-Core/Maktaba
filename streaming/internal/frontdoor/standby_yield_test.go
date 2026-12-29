package frontdoor

import (
	"context"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/slot"
)

// feed gives l one status a second for secs seconds, the station's output running at
// rate from behind seconds off the clock; it returns the end.
func feed(l *liveLoad, name string, from time.Time, secs int, behind, rate float64) time.Time {
	for i := 0; i <= secs; i++ {
		at := from.Add(time.Duration(i) * time.Second)
		r := from.Add(time.Duration((float64(i)*rate - behind) * float64(time.Second)))
		l.observe(name, slot.Status{Channels: []slot.StationInfo{{ID: "a", Reached: &r}}}, at)
	}
	return from.Add(time.Duration(secs) * time.Second)
}

func TestLiveLoad(t *testing.T) {
	t0 := time.Date(2026, 12, 27, 19, 5, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		behind, rate float64
		yields       bool
	}{
		"overloaded":            {0, 0.6, true}, // 4 s behind after 10 s
		"on the clock":          {0, 1, false},
		"behind, catching up":   {20, 2, false},
		"behind, keeping pace":  {20, 1, false},
		"slow, still on time":   {-5, 0.8, false},
		"slightly slow, behind": {5, 0.9, false},
	} {
		l := &liveLoad{}
		end := feed(l, "blue", t0, 10, c.behind, c.rate)
		if got := end.Before(l.until); got != c.yields {
			t.Errorf("%s: yields %v, want %v", name, got, c.yields)
		}
	}
	// the standby returns a minute after the last slow measurement
	l := &liveLoad{}
	end := feed(l, "blue", t0, 10, 0, 0.6)
	if want := end.Add(standbyYieldFor); !l.until.Equal(want) {
		t.Errorf("yields until %v, want %v", l.until, want)
	}
	// a failover: the new live slot is measured on its own, on the same loaded host
	l.observe("green", slot.Status{}, end)
	if want := end.Add(standbyYieldFor); !l.until.Equal(want) || len(l.pace) != 0 {
		t.Errorf("after a failover: %+v, want no measurements and the deadline kept", l)
	}
}

// The standby is sent an empty set while a live channel falls behind, and its channels
// again afterwards. A slot that reports no output (an older version) changes nothing,
// and a standby that a rollback is putting on air keeps its set.
func TestStandbyYieldsWhileLiveFallsBehind(t *testing.T) {
	g := newSlotRig(t)
	ctx := context.Background()
	g.slots.Demand = func() []ChannelDemand { return []ChannelDemand{{Channel: g.ch, Humans: 1}} }
	sync := func() slot.WarmRequest {
		t.Helper()
		g.slots.SyncWarm(ctx)
		g.green.mu.Lock()
		defer g.green.mu.Unlock()
		if len(g.green.warm) == 0 {
			t.Fatal("the standby was sent nothing")
		}
		return g.green.warm[len(g.green.warm)-1]
	}
	report := func(st *slot.StationInfo) {
		t.Helper()
		g.blue.mu.Lock()
		g.blue.chans = nil
		if st != nil {
			g.blue.chans = []slot.StationInfo{*st}
		}
		g.blue.mu.Unlock()
		if !g.slots.check(ctx, "blue") {
			t.Fatal("the live slot did not answer")
		}
	}
	// an older slot: the channel is on air, its output position is not reported
	report(&slot.StationInfo{ID: g.ch.String()})
	report(nil)
	if w := sync(); len(w.Channels) != 1 {
		t.Fatalf("a slot without output positions: the standby holds %v, want the watched channel", w.Channels)
	}
	// 30 s behind, and as far on as it was 10 s ago: 0x
	reached := time.Now().Add(-30 * time.Second)
	g.slots.mu.Lock()
	g.slots.load.pace = map[string]*stationPace{g.ch.String(): {markReached: reached, markAt: time.Now().Add(-10 * time.Second)}}
	g.slots.mu.Unlock()
	report(&slot.StationInfo{ID: g.ch.String(), Reached: &reached})
	if w := sync(); len(w.Channels) != 0 || !w.Exclusive || w.Budget.MaxActive != 1 {
		t.Fatalf("a live channel falls behind: the standby was sent %+v, want no channel", w)
	}
	// a rollback onto the standby: it is about to be live
	g.slots.mu.Lock()
	g.slots.op = &swapOp{To: "green", From: "blue"}
	g.slots.mu.Unlock()
	if g.slots.standbyYields(time.Now()) {
		t.Error("the target of a rollback gave up its channels")
	}
	g.slots.mu.Lock()
	g.slots.op = nil
	g.slots.mu.Unlock()
	if w := sync(); len(w.Channels) != 0 {
		t.Fatalf("within the minute the standby holds %v", w.Channels)
	}
	// the minute passed
	g.slots.mu.Lock()
	g.slots.load.until = time.Now().Add(-time.Millisecond)
	g.slots.mu.Unlock()
	if w := sync(); len(w.Channels) != 1 || w.Channels[0] != g.ch.String() {
		t.Fatalf("afterwards the standby holds %v, want the watched channel", w.Channels)
	}
}

// A failover while a sync is planned: the standby set planned before it is not sent to
// the slot that is live now (an older slot would stop its channels).
func TestStaleStandbySetIsNotSentAfterAFailover(t *testing.T) {
	g := newSlotRig(t)
	ctx := context.Background()
	g.slots.probeAll(ctx)
	failed := false
	g.slots.Demand = func() []ChannelDemand { // asked after the sync read the roles
		if !failed {
			failed = true
			if !g.slots.Failover(ctx, "blue", "test") {
				t.Error("no failover")
			}
		}
		return []ChannelDemand{{Channel: g.ch, Humans: 1}}
	}
	g.slots.SyncWarm(ctx)
	g.green.mu.Lock()
	defer g.green.mu.Unlock()
	if len(g.green.warm) == 0 {
		t.Fatal("the new live slot was sent nothing")
	}
	for _, w := range g.green.warm {
		if w.Role != slot.RoleLive {
			t.Errorf("the new live slot was sent %+v", w)
		}
	}
}

// A failover while the standby yields: the slot now live gets its channels, and the old
// live slot, back as the standby on the same loaded host, stays empty until the deadline.
func TestFailoverWhileTheStandbyYields(t *testing.T) {
	g := newSlotRig(t)
	ctx := context.Background()
	g.slots.Demand = func() []ChannelDemand { return []ChannelDemand{{Channel: g.ch, Humans: 1}} }
	g.slots.probeAll(ctx)
	g.slots.mu.Lock()
	g.slots.load.until = time.Now().Add(time.Minute)
	g.slots.mu.Unlock()
	if !g.slots.Failover(ctx, "blue", "test") {
		t.Fatal("no failover")
	}
	g.slots.probeAll(ctx) // the new live slot is measured
	g.slots.SyncWarm(ctx)
	last := func(f *fakeSlot) slot.WarmRequest {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.warm) == 0 {
			t.Fatalf("%s was sent nothing", f.name)
		}
		return f.warm[len(f.warm)-1]
	}
	if w := last(g.green); w.Role != slot.RoleLive || len(w.Channels) != 1 || w.Exclusive {
		t.Errorf("the new live slot was sent %+v, want its channel", w)
	}
	if w := last(g.blue); w.Role != slot.RoleStandby || len(w.Channels) != 0 {
		t.Errorf("the old live slot was sent %+v, want no channel until the deadline", w)
	}
}
