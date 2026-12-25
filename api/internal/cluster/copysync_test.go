package cluster

import (
	"testing"
	"time"
)

const (
	syncNode = "1e943eda006442e98692851ebab36f54"
	syncSys  = "7710172712502822932"
)

func syncSlot(sub, rel string) string { return "pg_" + sub + "_sync_" + rel + "_" + syncSys }

// Which table-sync slots a machine's report claims, and which of them its subscription
// needs.
func TestAReportClaimsItsOwnSlots(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	r := nodeReport{hex: syncNode, sub: "6236463", system: syncSys, at: now.Add(-time.Minute),
		syncs: []syncReport{{Table: "events", State: "copying", Slot: syncSlot("6236463", "18018")}}}
	for _, c := range []struct {
		slot            string
		claimed, needed bool
		at              time.Time
	}{
		{syncSlot("6236463", "18018"), true, true, r.at},
		// a table copied since: its slot is an orphan
		{syncSlot("6236463", "16924"), true, false, r.at},
		// a subscription made anew since: the old one's
		{syncSlot("6236000", "18018"), true, false, r.at},
		// another machine's (another system)
		{"pg_6236463_sync_18018_42", false, false, r.at},
		{"maktaba_copy_" + syncNode, false, false, r.at},
		// a report too old says nothing
		{syncSlot("6236463", "16924"), false, false, now.Add(-time.Hour)},
	} {
		rr := r
		rr.at = c.at
		claimed, needed := rr.needs(c.slot, now)
		if claimed != c.claimed || needed != c.needed {
			t.Errorf("%s (report at %s): claimed %v needed %v, want %v %v", c.slot, c.at, claimed, needed, c.claimed, c.needed)
		}
	}
	// a machine of an older Maktaba reports no system: it claims nothing
	if claimed, _ := (nodeReport{at: now}).needs(syncSlot("1", "2"), now); claimed {
		t.Fatal("a report without its system claimed a slot")
	}
}

// A COPY that sent nothing past the bound is ended; one that moves is not; a COPY whose
// table's slot was lost is ended at once.
func TestPlanEndsStalledAndLostCopies(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	track := map[int]*sendTrack{}
	rows := []sendRow{
		{pid: 20569, hex: syncNode, table: "job_events", bytes: 331989237},
		{pid: 27760, hex: syncNode, table: "processing_jobs", bytes: 64036585},
		{pid: 15233, hex: syncNode, table: "events", bytes: 333892944},
	}
	noteSends(track, rows, now)
	reports := map[string]nodeReport{syncNode: {hex: syncNode, sub: "6236463", system: syncSys, at: now,
		syncs: []syncReport{
			{Table: "job_events", State: "copying", Slot: syncSlot("6236463", "18883")},
			{Table: "processing_jobs", State: "copying", Slot: syncSlot("6236463", "16924")},
			{Table: "events", State: "copying", Slot: syncSlot("6236463", "18018")},
		}}}
	slots := []slotRowH{
		{name: "maktaba_copy_" + syncNode, active: true, held: 125 << 20, status: "reserved", streaming: true},
		{name: syncSlot("6236463", "18883"), held: 10 << 30, status: "extended"},
		{name: syncSlot("6236463", "16924"), held: 9 << 30, status: "extended"},
		{name: syncSlot("6236463", "18018"), held: 3 << 30, status: "extended"},
	}
	orphan := map[string]time.Time{}
	if end, drop := planSyncs(track, slots, reports, orphan, now, SyncStallAfter, ""); len(end)+len(drop) != 0 {
		t.Fatalf("at once: %+v %+v", end, drop)
	}
	// half an hour on: processing_jobs moved, the other two did not
	now = now.Add(SyncStallAfter)
	rows[1].bytes = 861 << 20
	noteSends(track, rows, now)
	end, drop := planSyncs(track, slots, reports, orphan, now, SyncStallAfter, "")
	if len(drop) != 0 || len(end) != 2 || end[0].Table != "events" || end[1].Table != "job_events" ||
		end[0].Kind != "ended_stalled" || end[0].pid != 15233 || end[0].IdleS != int64(SyncStallAfter/time.Second) {
		t.Fatalf("stalled: %+v %+v", end, drop)
	}
	// only one machine: another's COPYs are not touched
	if end, _ := planSyncs(track, slots, reports, orphan, now, SyncStallAfter, "ffff"); len(end) != 0 {
		t.Fatalf("another machine's: %+v", end)
	}
	// processing_jobs's slot lost (the cap): its COPY ends now, though it moves
	slots[2].status, slots[2].held = "lost", -1
	r := reports[syncNode]
	r.at = now
	reports[syncNode] = r
	end, _ = planSyncs(track, slots, reports, orphan, now, SyncStallAfter, "")
	var lost bool
	for _, a := range end {
		if a.Kind == "ended_lost" && a.Table == "processing_jobs" && a.pid == 27760 && a.Slot == slots[2].name {
			lost = true
		}
	}
	if !lost || len(end) != 3 {
		t.Fatalf("lost: %+v", end)
	}
}

// A table-sync slot its machine does not need is dropped once it was seen so twice, with
// a report of the machine's between; one in use, one it needs, and one no machine claims
// are kept.
func TestPlanDropsOrphansItsMachineDisowns(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	needed, done, old, active, unknown := syncSlot("6236463", "18018"), syncSlot("6236463", "16924"),
		syncSlot("6230000", "17059"), syncSlot("6236463", "21656"), "pg_1_sync_2_3"
	slots := []slotRowH{{name: needed, held: 1 << 30}, {name: done, held: 9 << 30}, {name: old, held: 10 << 30},
		{name: active, active: true}, {name: unknown, held: 5 << 30}}
	report := func(at time.Time) map[string]nodeReport {
		return map[string]nodeReport{syncNode: {hex: syncNode, sub: "6236463", system: syncSys, at: at,
			syncs: []syncReport{{Table: "events", State: "copying", Slot: needed}}}}
	}
	orphan := map[string]time.Time{}
	track := map[int]*sendTrack{}
	if _, drop := planSyncs(track, slots, report(now.Add(-30*time.Second)), orphan, now, SyncStallAfter, ""); len(drop) != 0 {
		t.Fatalf("first sight: %+v", drop)
	}
	if len(orphan) != 2 {
		t.Fatalf("noted: %v", orphan)
	}
	// no new report yet: kept
	now = now.Add(time.Minute)
	if _, drop := planSyncs(track, slots, report(now.Add(-90*time.Second)), orphan, now, SyncStallAfter, ""); len(drop) != 0 {
		t.Fatalf("no report since: %+v", drop)
	}
	// a report since still does not need them: dropped
	_, drop := planSyncs(track, slots, report(now.Add(-10*time.Second)), orphan, now, SyncStallAfter, "")
	if len(drop) != 2 || drop[0].Slot != old || drop[1].Slot != done || drop[1].HeldBytes != 9<<30 {
		t.Fatalf("dropped: %+v", drop)
	}
	// a slot its machine needs again (a table re-added) is not an orphan any more
	orphan[needed] = now.Add(-time.Hour)
	planSyncs(track, slots, report(now), orphan, now, SyncStallAfter, "")
	if _, ok := orphan[needed]; ok {
		t.Fatal("a needed slot stays noted as an orphan")
	}
	// gone slots are forgotten
	planSyncs(track, nil, report(now), orphan, now, SyncStallAfter, "")
	if len(orphan) != 0 {
		t.Fatalf("forgotten: %v", orphan)
	}
}

// The disk holds the cap under half the room the slots could take, never under 1 GB, and
// a bound moving about a GB's edge keeps the cap set.
func TestTheDiskBoundsTheCap(t *testing.T) {
	const gb = int64(1) << 30
	for _, c := range []struct {
		free, wal int64
		want      int
	}{
		{900 * gb, 10 * gb, 455},
		{30 * gb, 10 * gb, 20},
		{3 * gb, 0, 1},
		{0, 0, 1},
	} {
		if got := diskBound(c.free, c.wal); got != c.want {
			t.Errorf("free %d GB, wal %d GB: %d, want %d", c.free/gb, c.wal/gb, got, c.want)
		}
	}
	for _, c := range []struct{ kept, bound, rule, want int }{
		{-1, 12, 20, 12},
		{12, 13, 20, 12},
		{12, 11, 20, 12},
		{12, 9, 20, 9},
		{20, 19, 20, 19}, // the rule's own cap is not kept past the bound
	} {
		if got := steadyCap(c.kept, c.bound, c.rule); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
}
