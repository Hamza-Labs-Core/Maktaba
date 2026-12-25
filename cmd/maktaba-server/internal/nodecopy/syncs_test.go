package nodecopy

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A table's COPY that receives nothing past the bound is restarted, once per bound; one
// that moves, one waiting for a worker and one catching up are not.
func TestStalledSyncs(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	track := map[string]*syncTrack{}
	list := func(events, jobs int64) []TableSync {
		return []TableSync{
			{Table: "events", State: "copying", Bytes: events, pid: 10},
			{Table: "job_events", State: "copying", Bytes: jobs, pid: 11},
			{Table: "tags", State: "waiting", Bytes: -1},
			{Table: "videos", State: "catching_up", Bytes: -1, pid: 12},
		}
	}
	if got := stalledSyncs(track, list(100, 100), now, 15*time.Minute); len(got) != 0 {
		t.Fatalf("first look: %+v", got)
	}
	// events stops; job_events moves
	now = now.Add(10 * time.Minute)
	l := list(100, 200)
	if got := stalledSyncs(track, l, now, 15*time.Minute); len(got) != 0 {
		t.Fatalf("ten minutes: %+v", got)
	}
	if l[0].IdleS != 600 || l[1].IdleS != 0 {
		t.Fatalf("idle: %+v", l)
	}
	now = now.Add(5 * time.Minute)
	got := stalledSyncs(track, list(100, 300), now, 15*time.Minute)
	if len(got) != 1 || got[0].Table != "events" || got[0].Restarts != 1 || got[0].pid != 10 {
		t.Fatalf("fifteen minutes: %+v", got)
	}
	// its clock starts again: not restarted at the next look
	now = now.Add(time.Minute)
	if got := stalledSyncs(track, list(100, 400), now, 15*time.Minute); len(got) != 0 {
		t.Fatalf("just restarted: %+v", got)
	}
	// a new worker (Postgres started it again) is a COPY that moved
	now = now.Add(14 * time.Minute)
	l = list(100, 500)
	l[0].pid = 20
	if got := stalledSyncs(track, l, now, 15*time.Minute); len(got) != 0 || l[0].Restarts != 1 {
		t.Fatalf("a new worker: %+v %+v", got, l[0])
	}
	// a table copied is forgotten
	stalledSyncs(track, list(100, 500)[1:], now, 15*time.Minute)
	if track["events"] != nil {
		t.Fatal("a copied table is still tracked")
	}
	// no worker: nothing to restart however long it waits
	idle := []TableSync{{Table: "tags", State: "copying", Bytes: -1}}
	stalledSyncs(track, idle, now, time.Minute)
	if got := stalledSyncs(track, idle, now.Add(time.Hour), time.Minute); len(got) != 0 {
		t.Fatalf("no worker: %+v", got)
	}
}

// mendSyncs ends the worker of a stalled COPY, and names the stalled tables in the copy's
// detail before then.
func TestMendSyncsEndsAStalledWorker(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	var ended []string
	m := &Manager{Now: func() time.Time { return now }, SyncStallAfter: 15 * time.Minute,
		endSyncFn: func(_ context.Context, table string, pid int) error {
			ended = append(ended, table)
			if pid != 10 {
				t.Fatalf("pid %d", pid)
			}
			return nil
		}}
	s := Status{State: StateCopying, Syncs: []TableSync{{Table: "events", State: "copying", Bytes: 5, pid: 10,
		Wait: "Client:ClientRead"}}}
	m.mendSyncs(context.Background(), &s)
	now = now.Add(6 * time.Minute)
	s = Status{State: StateCopying, Syncs: []TableSync{{Table: "events", State: "copying", Bytes: 5, pid: 10}}}
	m.mendSyncs(context.Background(), &s)
	if d := syncDetail(s.Syncs, syncShownAfter); !strings.Contains(d, "events") {
		t.Fatalf("detail: %q", d)
	}
	if len(ended) != 0 {
		t.Fatalf("ended early: %v", ended)
	}
	now = now.Add(10 * time.Minute)
	s = Status{State: StateCopying, Syncs: []TableSync{{Table: "events", State: "copying", Bytes: 5, pid: 10}}}
	m.mendSyncs(context.Background(), &s)
	if len(ended) != 1 || s.Syncs[0].Restarts != 1 {
		t.Fatalf("ended %v, %+v", ended, s.Syncs)
	}
	// none left: the tracking goes
	m.mendSyncs(context.Background(), &Status{State: StateFollowing})
	if m.syncs != nil {
		t.Fatal("tracking kept")
	}
}

// A first copy whose COPYs still receive is not stalled, though no table finished for
// hours (a 14 GB table on a slow machine); one whose COPYs receive nothing is.
func TestAFirstCopyThatReceivesIsNotStalled(t *testing.T) {
	c := testCopy(t)
	now := time.Now()
	m := &Manager{Copy: c, Now: func() time.Time { return now }}
	g := Grant{SystemID: "7300", SlotExists: true}
	_ = c.writeMark(Marker{SystemID: "7300", LocalSchema: 144, Subscribed: now})
	copying := func(bytes int64) Status {
		return Status{State: StateCopying, Tables: 178, Ready: 170,
			Syncs: []TableSync{{Table: "events", State: "copying", Bytes: bytes, pid: 1}}}
	}
	for i := int64(1); i <= 30; i++ { // five hours, a little more each time
		m.noteErrors(copying(i << 20))
		now = now.Add(10 * time.Minute)
	}
	if got := m.resubscribeReason(g, 144); got != "" {
		t.Fatalf("a copy that receives: %q", got)
	}
	for i := 0; i < 15; i++ {
		m.noteErrors(copying(30 << 20))
		now = now.Add(10 * time.Minute)
	}
	if got := m.resubscribeReason(g, 144); !strings.Contains(got, "no progress") {
		t.Fatalf("a copy that receives nothing: %q", got)
	}
}

// One error when the home's Postgres crashed, in the middle of a first copy, is not a
// copy that cannot follow: the tables already copied are kept. Errors while the home does
// not answer are not counted at all.
func TestAHomeCrashDoesNotRebuildTheCopy(t *testing.T) {
	c := testCopy(t)
	now := time.Now()
	m := &Manager{Copy: c, Now: func() time.Time { return now }}
	g := Grant{SystemID: "7300", SlotExists: true}
	_ = c.writeMark(Marker{SystemID: "7300", LocalSchema: 144, Subscribed: now})
	st := Status{State: StateCopying, Tables: 178, Ready: 153, Errors: 1}
	m.noteErrors(st)
	st.Errors = 9 // every table's worker lost its connection at the crash
	st.SyncErrors = 8
	for i := 0; i < 12; i++ {
		now = now.Add(time.Minute)
		m.noteErrors(st)
	}
	if got := m.resubscribeReason(g, 144); got != "" {
		t.Fatalf("a crash, then quiet: %q", got)
	}
	// the home away for twenty minutes, its workers failing every few seconds
	m.noteHomeAway()
	for i := int64(0); i < 20; i++ {
		now = now.Add(time.Minute)
		st.Errors += 12
		m.noteErrors(st)
	}
	if got := m.resubscribeReason(g, 144); got != "" {
		t.Fatalf("the home away: %q", got)
	}
}
