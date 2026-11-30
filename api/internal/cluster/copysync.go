package cluster

// The machines' first copies of the home's tables, on the home's side (specs/epics/
// 37-node-replica): a machine's subscription copies each table with a table-sync worker,
// which makes a slot here (pg_<subscription oid>_sync_<table oid>_<its system id>) and
// runs a COPY over a replication connection served by a walsender here. Three things go
// wrong, and none of them ends on its own:
//
//   - A COPY stops moving while its connection lives (the machine's worker waits on a
//     lock, or on something that will not come): the walsender waits on the machine for
//     ever (wal_sender_timeout covers streaming only, not a COPY; TCP keepalives are
//     answered while the machine's process lives), and its slot holds every change this
//     home makes meanwhile. On 2026-11-30 a home's 8 table copies waited on their machine
//     for hours after the home's Postgres crashed, the slots holding up to 10 GB each.
//     The machine restarts such a copy itself (nodecopy.SyncStallAfter, 15 min); the home
//     ends the walsender past SyncStallAfter (30 min) for a machine that cannot: its
//     worker sees the connection end, Postgres starts it again, and it drops its old slot
//     and copies that table anew (tablesync.c: a table not copied yet, 'd').
//   - A table-sync slot outlives the copy it was for: its worker was gone between making
//     it and dropping it (a crash, a subscription made anew). Postgres never drops it, and
//     it holds this home's changes until the cap gives up on it. The machine reports which
//     table-sync slots its subscription needs (nodecopy.Status.Syncs, SyncSub,
//     SyncSystem); a slot named for that machine's system that it does not need, seen so
//     twice with a report between, is dropped. A slot no machine claims is left alone.
//   - The cap (max_slot_wal_keep_size) gives up on a slot whose table is still being
//     copied (wal_status lost): once copied, that table could never catch up, and the
//     machine would copy its whole database anew. Its COPY is ended at once, so that one
//     table starts over instead.
//
// Postgres 18's idle_replication_slot_timeout is not used: a table-sync slot is idle
// (inactive) for as long as its COPY runs, hours for a large table, and it would be given
// up on in the middle of a copy that moves.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// SyncStallAfter: a machine's table COPY that this home sent nothing for this long is
// ended (twice the machine's own bound: it acts first, knowing why).
const SyncStallAfter = 30 * time.Minute

// RepairStallAfter: the admin's Repair ends a table COPY this home sent nothing for this
// long (CopyHealth shows such a COPY as stuck).
const RepairStallAfter = 5 * time.Minute

// syncReportFresh: a machine's report older than this says nothing of which table-sync
// slots it needs (its reports come every minute).
const syncReportFresh = 5 * time.Minute

// tableSyncParts reads a table-sync slot's name: its subscription's oid, its table's oid
// and its machine's system identifier.
var tableSyncParts = regexp.MustCompile(`^pg_([0-9]+)_sync_([0-9]+)_([0-9]+)$`)

// syncReport is one table of a machine's first copy, as it reported it (nodecopy.TableSync).
type syncReport struct {
	Table    string `json:"table"`
	State    string `json:"state"`
	Slot     string `json:"slot"`
	Bytes    int64  `json:"bytes"`
	Wait     string `json:"wait,omitempty"`
	IdleS    int64  `json:"idle_s,omitempty"`
	Restarts int    `json:"restarts,omitempty"`
}

// nodeReport is what a machine last reported of its copy's first copies.
type nodeReport struct {
	id, name    string // its id (with dashes), its name
	hex         string // its id without dashes (its slot's and role's suffix)
	sub, system string
	syncs       []syncReport
	at          time.Time
	state       string
	detail      string
}

// needs reports whether the machine's report (fresh at now) claims slot as its own, and
// whether its subscription needs it; claimed false: not this machine's to say.
func (r nodeReport) needs(slot string, now time.Time) (claimed, needed bool) {
	m := tableSyncParts.FindStringSubmatch(slot)
	if m == nil || r.system == "" || m[3] != r.system || now.Sub(r.at) > syncReportFresh {
		return false, false
	}
	if m[1] != r.sub {
		return true, false // its subscription made anew since: the old one's slot
	}
	for _, s := range r.syncs {
		if s.Slot == slot && s.State != "" {
			return true, true
		}
	}
	return true, false
}

// sendRow is a walsender of a machine's replication role running a table's COPY.
type sendRow struct {
	pid   int
	hex   string // the machine (its role's suffix)
	table string
	bytes int64
}

// sendTrack is what the home remembers of one COPY.
type sendTrack struct {
	sendRow
	moved time.Time
}

// slotRowH is a slot of this database as the health and the mending see it.
type slotRowH struct {
	name      string
	active    bool
	held      int64 // bytes of WAL it holds (-1: none, or lost)
	status    string
	streaming bool
}

// SyncAction is one thing the mending did.
type SyncAction struct {
	Kind  string `json:"kind"` // ended_stalled, ended_lost, dropped_orphan
	Node  string `json:"node"`
	Table string `json:"table,omitempty"`
	Slot  string `json:"slot,omitempty"`
	// IdleS: how long the COPY had sent nothing; HeldBytes: what the slot held
	IdleS     int64  `json:"idle_s,omitempty"`
	HeldBytes int64  `json:"held_bytes,omitempty"`
	Error     string `json:"error,omitempty"`

	pid int // the COPY's walsender
}

// noteSends records the COPYs under way at now: a COPY whose bytes changed (or a new
// one) moved now. The ones gone are forgotten.
func noteSends(track map[int]*sendTrack, rows []sendRow, now time.Time) {
	seen := map[int]bool{}
	for _, r := range rows {
		seen[r.pid] = true
		t := track[r.pid]
		if t == nil || t.bytes != r.bytes || t.table != r.table {
			track[r.pid] = &sendTrack{sendRow: r, moved: now}
		}
	}
	for pid := range track {
		if !seen[pid] {
			delete(track, pid)
		}
	}
}

// planSyncs decides what to mend: the COPYs to end (sent nothing for stall, or their
// table's slot lost: reports say which slot is whose table), and the table-sync slots to
// drop (orphans: claimed by a machine's fresh report and not needed, seen so since before
// that report; first sightings are noted in orphan). only, when not "", limits it to one
// machine (its hex id).
func planSyncs(track map[int]*sendTrack, slots []slotRowH, reports map[string]nodeReport,
	orphan map[string]time.Time, now time.Time, stall time.Duration, only string) (end []SyncAction, drop []SyncAction) {
	ending := map[int]bool{}
	for _, t := range track {
		if only != "" && t.hex != only {
			continue
		}
		if idle := now.Sub(t.moved); idle >= stall {
			ending[t.pid] = true
			end = append(end, SyncAction{Kind: "ended_stalled", Node: t.hex, Table: t.table,
				IdleS: int64(idle / time.Second), pid: t.pid})
		}
	}
	present := map[string]bool{}
	for _, s := range slots {
		present[s.name] = true
		if !tableSyncName.MatchString(s.name) {
			continue
		}
		for hex, r := range reports {
			if only != "" && hex != only {
				continue
			}
			claimed, needed := r.needs(s.name, now)
			if !claimed {
				continue
			}
			if needed {
				delete(orphan, s.name)
				if s.status == "lost" {
					// its table's COPY cannot be caught up from it any more
					table := ""
					for _, sr := range r.syncs {
						if sr.Slot == s.name {
							table = sr.Table
						}
					}
					for _, t := range track {
						if t.hex == hex && t.table == table && !ending[t.pid] {
							ending[t.pid] = true
							end = append(end, SyncAction{Kind: "ended_lost", Node: hex, Table: t.table, Slot: s.name, pid: t.pid})
						}
					}
				}
				break
			}
			if s.active {
				break
			}
			first, ok := orphan[s.name]
			switch {
			case !ok:
				orphan[s.name] = now
			case r.at.After(first):
				drop = append(drop, SyncAction{Kind: "dropped_orphan", Node: hex, Slot: s.name,
					HeldBytes: max(s.held, 0)})
			}
			break
		}
	}
	for name := range orphan {
		if !present[name] {
			delete(orphan, name)
		}
	}
	sort.Slice(end, func(i, j int) bool { return end[i].Table < end[j].Table })
	sort.Slice(drop, func(i, j int) bool { return drop[i].Slot < drop[j].Slot })
	return end, drop
}

// readSends reads the machines' table COPYs under way on this database (pg_monitor
// reads every session's).
func (c *Copies) readSends(ctx context.Context) ([]sendRow, map[int]bool, error) {
	rows, err := c.DB.QueryContext(ctx, `SELECT a.pid, substr(a.usename, 13), p.relid::regclass::text, p.bytes_processed
	  FROM pg_stat_activity a JOIN pg_stat_progress_copy p ON p.pid = a.pid
	 WHERE a.backend_type = 'walsender' AND a.usename LIKE 'maktaba\_rep\_%'`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []sendRow
	pids := map[int]bool{}
	for rows.Next() {
		var r sendRow
		if err := rows.Scan(&r.pid, &r.hex, &r.table, &r.bytes); err != nil {
			return nil, nil, err
		}
		out = append(out, r)
		pids[r.pid] = true
	}
	return out, pids, rows.Err()
}

// readSlots reads this database's logical slots, with the WAL each holds and whether a
// copy streams from it.
func (c *Copies) readSlots(ctx context.Context) ([]slotRowH, error) {
	rows, err := c.DB.QueryContext(ctx, `SELECT s.slot_name, s.active,
	       COALESCE(pg_wal_lsn_diff(pg_current_wal_lsn(), s.restart_lsn)::bigint, -1), COALESCE(s.wal_status, ''),
	       COALESCE((SELECT r.state = 'streaming' FROM pg_stat_replication r WHERE r.pid = s.active_pid), false)
	  FROM pg_replication_slots s
	 WHERE s.slot_type = 'logical' AND s.database = current_database()
	 ORDER BY s.slot_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []slotRowH
	for rows.Next() {
		var s slotRowH
		if err := rows.Scan(&s.name, &s.active, &s.held, &s.status, &s.streaming); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// readReports reads what the approved full machines last reported of their copies.
func (c *Copies) readReports(ctx context.Context) (map[string]nodeReport, error) {
	rows, err := c.DB.QueryContext(ctx, `SELECT id::text, name, COALESCE(replica, '{}'::jsonb), replica_reported_at
	  FROM cluster_nodes WHERE state = 'approved' AND full_node`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]nodeReport{}
	for rows.Next() {
		var id, name string
		var raw []byte
		var at sql.NullTime
		if err := rows.Scan(&id, &name, &raw, &at); err != nil {
			return nil, err
		}
		var rep struct {
			State      string       `json:"state"`
			Detail     string       `json:"detail"`
			Syncs      []syncReport `json:"syncs"`
			SyncSub    string       `json:"sync_sub"`
			SyncSystem string       `json:"sync_system"`
		}
		_ = json.Unmarshal(raw, &rep)
		hex := strings.ReplaceAll(strings.ToLower(id), "-", "")
		out[hex] = nodeReport{id: id, name: name, hex: hex, sub: rep.SyncSub, system: rep.SyncSystem,
			syncs: rep.Syncs, at: at.Time, state: rep.State, detail: rep.Detail}
	}
	return out, rows.Err()
}

// mendSyncs mends the machines' first copies (see the file's doc): ends the COPYs that
// sent nothing for stall or whose slot was lost, and drops the table-sync slots no
// machine needs. only limits it to one machine (its id; "": all). What it did.
func (c *Copies) mendSyncs(ctx context.Context, stall time.Duration, only string) ([]SyncAction, error) {
	mctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	only = strings.ReplaceAll(strings.ToLower(only), "-", "")
	rows, pids, err := c.readSends(mctx)
	if err != nil {
		return nil, err
	}
	slots, err := c.readSlots(mctx)
	if err != nil {
		return nil, err
	}
	reports, err := c.readReports(mctx)
	if err != nil {
		return nil, err
	}
	now := c.clock()
	c.syncMu.Lock()
	if c.sends == nil {
		c.sends, c.orphans = map[int]*sendTrack{}, map[string]time.Time{}
	}
	noteSends(c.sends, rows, now)
	end, drop := planSyncs(c.sends, slots, reports, c.orphans, now, stall, only)
	c.syncMu.Unlock()
	var done []SyncAction
	for _, a := range end {
		pid := a.pid
		if !pids[pid] {
			continue
		}
		// only a walsender of that machine's role, still running that table's COPY
		var ok sql.NullBool
		err := c.DB.QueryRowContext(mctx, `SELECT pg_terminate_backend(a.pid) FROM pg_stat_activity a
		  JOIN pg_stat_progress_copy p ON p.pid = a.pid
		 WHERE a.pid = $1 AND a.backend_type = 'walsender' AND a.usename = 'maktaba_rep_' || $2`, pid, a.Node).Scan(&ok)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			a.Error = err.Error()
		}
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		done = append(done, a)
		why := "this home sent it nothing for " + time.Duration(a.IdleS*int64(time.Second)).String()
		if a.Kind == "ended_lost" {
			why = "its slot " + a.Slot + " lost the changes made since it began (the cap): copied, the table could never catch up"
		}
		c.log().Warn("cluster: a machine's first copy of a table was ended: the machine copies that table anew",
			"node", a.Node, "table", a.Table, "why", why, "err", a.Error, "event", "cluster_copy_sync_"+a.Kind)
	}
	for _, a := range drop {
		d := c.dropSlot(mctx, slotRow{name: a.Slot})
		switch {
		case d.dropped:
		case d.gone:
			continue
		default:
			a.Error = d.problem
		}
		c.syncMu.Lock()
		delete(c.orphans, a.Slot)
		c.syncMu.Unlock()
		done = append(done, a)
		c.log().Warn("cluster: a table-sync slot no copy needs any more was dropped", "node", a.Node, "slot", a.Slot,
			"held_bytes", a.HeldBytes, "why", "its machine's subscription does not copy that table any more "+
				"(its worker was gone between making the slot and dropping it)", "err", a.Error,
			"event", "cluster_copy_sync_orphan_dropped")
	}
	return done, nil
}

func (c *Copies) clock() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// CopyHealth is a machine's copy as its admin sees it: what the machine reported, the
// slots this home keeps for it with the changes each holds, and each table still being
// copied (both ends' view).
type CopyHealth struct {
	Node       string     `json:"node"`
	State      string     `json:"state,omitempty"`
	Detail     string     `json:"detail,omitempty"`
	ReportedAt *time.Time `json:"reported_at,omitempty"`
	// CapBytes is this home's cap on what a slot holds (max_slot_wal_keep_size; -1: none)
	CapBytes int64         `json:"cap_bytes"`
	Slots    []SlotHealth  `json:"slots"`
	Tables   []TableHealth `json:"tables"`
	// Actions is what a repair did (Repair only)
	Actions []SyncAction `json:"actions,omitempty"`
}

// SlotHealth is one slot this home keeps for a machine's copy.
type SlotHealth struct {
	Name string `json:"name"`
	// Kind: copy (the copy's own), sync (a table's first copy), orphan (a table-sync slot
	// its machine does not need: dropped at the next check)
	Kind      string `json:"kind"`
	Table     string `json:"table,omitempty"`
	Active    bool   `json:"active"`
	Streaming bool   `json:"streaming,omitempty"`
	HeldBytes int64  `json:"held_bytes"`
	WALStatus string `json:"wal_status,omitempty"`
}

// TableHealth is one table whose first copy is not done.
type TableHealth struct {
	Table string `json:"table"`
	// State: the machine's (waiting, copying, catching_up, done), or stuck: its COPY has
	// sent or received nothing for RepairStallAfter
	State     string `json:"state"`
	Received  int64  `json:"received_bytes"`
	Sent      int64  `json:"sent_bytes"`
	IdleS     int64  `json:"idle_s"`
	Restarts  int    `json:"restarts,omitempty"`
	Wait      string `json:"wait,omitempty"`
	Slot      string `json:"slot,omitempty"`
	HeldBytes int64  `json:"held_bytes"`
}

// ErrNoCopy: the machine is not an approved full machine of this home.
var ErrNoCopy = errors.New("cluster: this machine keeps no copy of this home's database")

// Health is a machine's copy (its id) as its admin sees it.
func (c *Copies) Health(ctx context.Context, node string) (CopyHealth, error) {
	hctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	hex := strings.ReplaceAll(strings.ToLower(node), "-", "")
	reports, err := c.readReports(hctx)
	if err != nil {
		return CopyHealth{}, err
	}
	r, ok := reports[hex]
	if !ok {
		return CopyHealth{}, ErrNoCopy
	}
	rows, _, err := c.readSends(hctx)
	if err != nil {
		return CopyHealth{}, err
	}
	slots, err := c.readSlots(hctx)
	if err != nil {
		return CopyHealth{}, err
	}
	now := c.clock()
	c.syncMu.Lock()
	if c.sends == nil {
		c.sends, c.orphans = map[int]*sendTrack{}, map[string]time.Time{}
	}
	noteSends(c.sends, rows, now)
	sends := map[string]sendTrack{}
	for _, t := range c.sends {
		if t.hex == hex {
			sends[t.table] = *t
		}
	}
	c.syncMu.Unlock()
	h := CopyHealth{Node: r.id, State: r.state, Detail: r.detail, CapBytes: -1, Slots: []SlotHealth{}, Tables: []TableHealth{}}
	if !r.at.IsZero() {
		at := r.at
		h.ReportedAt = &at
	}
	var mb int64
	if err := c.DB.QueryRowContext(hctx, `SELECT setting::bigint FROM pg_settings WHERE name = 'max_slot_wal_keep_size'`).Scan(&mb); err == nil && mb >= 0 {
		h.CapBytes = mb << 20
	}
	bySlot := map[string]syncReport{}
	for _, s := range r.syncs {
		bySlot[s.Slot] = s
	}
	held := map[string]slotRowH{}
	for _, s := range slots {
		switch {
		case s.name == "maktaba_copy_"+hex:
			h.Slots = append(h.Slots, SlotHealth{Name: s.name, Kind: "copy", Active: s.active, Streaming: s.streaming,
				HeldBytes: s.held, WALStatus: s.status})
		case tableSyncName.MatchString(s.name):
			claimed, needed := r.needs(s.name, now)
			if !claimed {
				continue
			}
			kind := "sync"
			if !needed {
				kind = "orphan"
			}
			held[s.name] = s
			h.Slots = append(h.Slots, SlotHealth{Name: s.name, Kind: kind, Table: bySlot[s.name].Table, Active: s.active,
				HeldBytes: s.held, WALStatus: s.status})
		}
	}
	for _, s := range r.syncs {
		t := TableHealth{Table: s.Table, State: s.State, Received: s.Bytes, Sent: -1, IdleS: s.IdleS,
			Restarts: s.Restarts, Wait: s.Wait, Slot: s.Slot, HeldBytes: -1}
		if sl, ok := held[s.Slot]; ok {
			t.HeldBytes = sl.held
		}
		if snd, ok := sends[s.Table]; ok {
			t.Sent = snd.bytes
			t.IdleS = max(t.IdleS, int64(now.Sub(snd.moved)/time.Second))
		}
		if t.State == "copying" && time.Duration(t.IdleS)*time.Second >= RepairStallAfter {
			t.State = "stuck"
		}
		h.Tables = append(h.Tables, t)
	}
	return h, nil
}

// Repair mends one machine's copy now, as the home does every minute, with the admin's
// shorter bound for a COPY that stopped (RepairStallAfter), and says what it did and how
// the copy is after.
func (c *Copies) Repair(ctx context.Context, node string) (CopyHealth, error) {
	if _, err := c.Health(ctx, node); err != nil {
		return CopyHealth{}, err
	}
	done, err := c.mendSyncs(ctx, RepairStallAfter, node)
	if err != nil {
		return CopyHealth{}, fmt.Errorf("cluster: mending the copy: %w", err)
	}
	h, err := c.Health(ctx, node)
	if err != nil {
		return CopyHealth{}, err
	}
	h.Actions = done
	if h.Actions == nil {
		h.Actions = []SyncAction{}
	}
	return h, nil
}
