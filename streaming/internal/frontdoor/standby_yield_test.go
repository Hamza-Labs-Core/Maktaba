package frontdoor

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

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
	if w := sync(); len(w.Channels) != 0 || !w.Exclusive || w.Budget.MaxActive != 1 || !w.Yield {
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
	if w := sync(); len(w.Channels) != 1 || w.Channels[0] != g.ch.String() || w.Yield || w.Budget.MaxActive <= 1 {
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
	if w := last(g.green); w.Role != slot.RoleLive || len(w.Channels) != 1 || w.Exclusive || w.Yield {
		t.Errorf("the new live slot was sent %+v, want its channel", w)
	}
	if w := last(g.blue); w.Role != slot.RoleStandby || len(w.Channels) != 0 {
		t.Errorf("the old live slot was sent %+v, want no channel until the deadline", w)
	}
}

// noEngine is a slot's engine that runs nothing.
type noEngine struct{}

func (noEngine) Hold(context.Context, uuid.UUID) error { return nil }
func (noEngine) StopChannel(uuid.UUID) bool            { return true }
func (noEngine) ActiveIDs() []uuid.UUID                { return nil }
func (noEngine) StopAll()                              {}

// A failover whose roles were never written, then a front door restarted with the roles
// from before it: both slots hold a newer epoch. The slot it puts on air, which had
// yielded, gets its channels and its budget back.
func TestRestartAfterAnUnsavedFailover(t *testing.T) {
	ctx := context.Background()
	ch := uuid.New()
	state := map[string]*slot.State{}
	addrs := map[string]string{}
	for _, n := range []string{slot.Blue, slot.Green} {
		state[n] = slot.NewState(n, "")
		srv := httptest.NewServer((&slot.Server{State: state[n], HostID: "home", Engine: noEngine{}}).Handler())
		t.Cleanup(srv.Close)
		addrs[n] = strings.TrimPrefix(srv.URL, "http://")
	}
	start := func() *Slots { // no table: always blue live under epoch 1
		s := &Slots{Host: "home", Addrs: addrs,
			Demand: func() []ChannelDemand { return []ChannelDemand{{Channel: ch, Humans: 1}} },
			Budget: func(context.Context) (int, int, int) { return 8, 0, 0 }}
		if err := s.Bootstrap(ctx); err != nil {
			t.Fatal(err)
		}
		s.probeAll(ctx)
		return s
	}
	first := start()
	first.SyncWarm(ctx)
	first.mu.Lock()
	first.load.until = time.Now().Add(time.Minute)
	first.mu.Unlock()
	if !first.Failover(ctx, slot.Blue, "test") {
		t.Fatal("no failover")
	}
	first.SyncWarm(ctx)
	first.SyncWarm(ctx) // the first one after the failover may only bring the role
	blue := state[slot.Blue]
	if role, epoch := blue.Role(); role != slot.RoleStandby || epoch != 2 || len(blue.Holds(time.Now())) != 0 ||
		blue.Budget().MaxActive != 1 {
		t.Fatalf("before the restart: %s@%d, holds %v, budget %+v", role, epoch, blue.Holds(time.Now()), blue.Budget())
	}
	start().SyncWarm(ctx)
	if len(blue.Holds(time.Now())) != 1 || blue.Budget().MaxActive <= 1 {
		t.Errorf("on air after the restart: holds %v, budget %+v", blue.Holds(time.Now()), blue.Budget())
	}
}
