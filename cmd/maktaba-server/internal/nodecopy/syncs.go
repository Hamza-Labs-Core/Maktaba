package nodecopy

// A table's first copy, as this machine's subscription makes it (Postgres's table-sync
// workers): which tables are still being copied, how far each COPY has come, and the
// rule that restarts one that stopped moving.
//
// Postgres copies each table of a new subscription with a table-sync worker: it makes a
// slot on the home (pg_<subscription oid>_sync_<table oid>_<this machine's system
// identifier>), runs COPY over a replication connection, and catches up from that slot.
// While the COPY runs, the home's slot is idle and holds every change the home made
// since, and the home's server for that COPY (a walsender) waits on this machine to read
// what it sends. Nothing in Postgres bounds a COPY that stopped moving: the home's
// wal_sender_timeout covers only streaming, not a COPY, and TCP keepalives are answered
// while this machine's process lives. On 2026-11-30 a home's table copies waited on their
// machine for hours this way after the home's Postgres crashed, each slot holding up to
// 10 GB of the home's changes.
//
// The documented way to retry one table's copy is to end its worker: Postgres starts it
// again, and a worker whose table was not copied yet (srsubstate 'd') drops its old slot
// on the home and copies the table anew (tablesync.c, LogicalRepSyncTableStart). Only
// that table starts over; the tables already copied are kept.

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

// TableSync is one table whose first copy is not done, as the home and its admin see it.
type TableSync struct {
	Table string `json:"table"`
	// State: waiting (no worker yet), copying (its COPY), catching_up (copied, applying
	// the home's changes made meanwhile from its slot), done (its slot dropped, about to
	// be ready).
	State string `json:"state"`
	// Slot is its table-sync slot on the home.
	Slot string `json:"slot"`
	// Bytes is how much of the table its COPY has received (-1: no COPY under way).
	Bytes int64 `json:"bytes"`
	// Wait is what its worker waits on now (Postgres's wait event), "" when it runs.
	Wait string `json:"wait,omitempty"`
	// IdleS is how long its COPY has received nothing, in seconds (as this machine saw it).
	IdleS int64 `json:"idle_s,omitempty"`
	// Restarts is how many times this machine restarted its copy as stalled.
	Restarts int `json:"restarts,omitempty"`

	pid int // its worker (0: none)
}

// SyncStates are Postgres's srsubstate letters as TableSync.State says them ('r', ready,
// is not listed: its table follows the subscription).
var syncStates = map[string]string{"i": "waiting", "d": "copying", "f": "catching_up", "s": "done"}

// maxSyncsReported bounds what a report carries (a subscription has some 180 tables).
const maxSyncsReported = 64

// syncs reads the tables of the subscription whose first copy is not done, with their
// workers and COPY progress; sub and system name the subscription's table-sync slots on
// the home (its oid and this machine's system identifier).
func syncs(ctx context.Context, db *sql.DB) (list []TableSync, sub, system string, err error) {
	err = db.QueryRowContext(ctx, `SELECT s.oid::text, (SELECT system_identifier::text FROM pg_control_system())
	  FROM pg_subscription s WHERE s.subname = $1`, Subscription).Scan(&sub, &system)
	if err == sql.ErrNoRows {
		return nil, "", "", nil
	}
	if err != nil {
		return nil, "", "", err
	}
	// a table-sync worker is the subscription's worker with the table's relid
	// (pg_stat_subscription); its COPY reports to pg_stat_progress_copy
	rows, err := db.QueryContext(ctx, `SELECT c.relname, r.srsubstate::text,
	       format('pg_%s_sync_%s_%s', s.oid, r.srrelid, $2::text),
	       COALESCE(w.pid, 0), COALESCE(a.wait_event_type || ':' || a.wait_event, ''),
	       COALESCE(p.bytes_processed, -1)
	  FROM pg_subscription s
	  JOIN pg_subscription_rel r ON r.srsubid = s.oid
	  JOIN pg_class c ON c.oid = r.srrelid
	  LEFT JOIN pg_stat_subscription w ON w.subid = s.oid AND w.relid = r.srrelid AND w.pid IS NOT NULL
	  LEFT JOIN pg_stat_activity a ON a.pid = w.pid
	  LEFT JOIN pg_stat_progress_copy p ON p.pid = w.pid
	 WHERE s.subname = $1 AND r.srsubstate <> 'r'
	 ORDER BY c.relname`, Subscription, system)
	if err != nil {
		return nil, "", "", err
	}
	defer rows.Close()
	for rows.Next() {
		var t TableSync
		var st string
		if err := rows.Scan(&t.Table, &st, &t.Slot, &t.pid, &t.Wait, &t.Bytes); err != nil {
			return nil, "", "", err
		}
		t.State = syncStates[st]
		if t.State == "" {
			t.State = st
		}
		list = append(list, t)
	}
	return list, sub, system, rows.Err()
}

// endSync ends a table-sync worker (pid) of the subscription: Postgres starts it again
// and, its table not copied yet, it drops its slot on the home and copies the table anew.
// Only a worker of this subscription's with that table is ended.
func (c Copy) endSync(ctx context.Context, table string, pid int) error {
	db, err := c.super()
	if err != nil {
		return err
	}
	defer db.Close()
	var ok sql.NullBool
	err = db.QueryRowContext(ctx, `SELECT pg_terminate_backend(w.pid) FROM pg_stat_subscription w
	  JOIN pg_class c ON c.oid = w.relid WHERE w.subname = $1 AND w.pid = $2 AND c.relname = $3`,
		Subscription, pid, table).Scan(&ok)
	if err == sql.ErrNoRows {
		return nil // gone already
	}
	return err
}

// SyncStallAfter: a table's COPY that received nothing for this long is restarted. A
// COPY that moves receives something every few seconds, however slow the machine (each
// row is sent as soon as the home reads it); nothing for this long is a worker that waits
// on something that will not come (a lock, a connection gone half-open), while its slot
// on the home keeps every change the home makes. The home ends such a COPY itself past
// twice this (cluster.SyncStallAfter), for a machine that cannot.
const SyncStallAfter = 15 * time.Minute

// syncTrack is what the manager remembers of one table's copy.
type syncTrack struct {
	pid      int
	bytes    int64
	moved    time.Time
	restarts int
}

// stalledSyncs notes each table's copy in list (as observed now) and says which COPYs
// stalled: under way (copying, with a worker) and moved nothing for after. Each one
// returned is noted as restarted (its count up, its clock started again). It fills each
// TableSync's IdleS and Restarts.
func stalledSyncs(track map[string]*syncTrack, list []TableSync, now time.Time, after time.Duration) []TableSync {
	seen := map[string]bool{}
	var stalled []TableSync
	for i := range list {
		t := &list[i]
		seen[t.Table] = true
		tr := track[t.Table]
		if tr == nil {
			tr = &syncTrack{pid: t.pid, bytes: t.Bytes, moved: now}
			track[t.Table] = tr
		}
		if tr.pid != t.pid || tr.bytes != t.Bytes {
			// a new worker, or its COPY received something
			tr.pid, tr.bytes, tr.moved = t.pid, t.Bytes, now
		}
		t.Restarts = tr.restarts
		if t.State != "copying" || t.pid == 0 {
			continue
		}
		idle := now.Sub(tr.moved)
		t.IdleS = int64(idle / time.Second)
		if idle >= after {
			tr.restarts++
			tr.moved = now
			t.Restarts = tr.restarts
			stalled = append(stalled, *t)
		}
	}
	for name := range track {
		if !seen[name] {
			delete(track, name) // copied: ready now
		}
	}
	return stalled
}

// syncBytes is how much the tables' COPYs under way have received in all.
func syncBytes(list []TableSync) int64 {
	var n int64
	for _, t := range list {
		if t.Bytes > 0 {
			n += t.Bytes
		}
	}
	return n
}

// reported is list as a report carries it: the tables that are copying first, at most
// maxSyncsReported.
func reported(list []TableSync) []TableSync {
	out := append([]TableSync(nil), list...)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].State == "copying" && out[j].State != "copying"
	})
	if len(out) > maxSyncsReported {
		out = out[:maxSyncsReported]
	}
	return out
}

// mendSyncs restarts the table copies in s that stalled (stalledSyncs), and says so.
func (m *Manager) mendSyncs(ctx context.Context, s *Status) {
	if len(s.Syncs) == 0 {
		m.mu.Lock()
		m.syncs = nil
		m.mu.Unlock()
		return
	}
	m.mu.Lock()
	if m.syncs == nil {
		m.syncs = map[string]*syncTrack{}
	}
	stalled := stalledSyncs(m.syncs, s.Syncs, m.now(), m.syncStallAfter())
	m.mu.Unlock()
	for _, t := range stalled {
		wait := t.Wait
		if wait == "" {
			wait = "nothing (it runs)"
		}
		if err := m.endSync(ctx, t.Table, t.pid); err != nil {
			m.logf("the first copy of %s received nothing for %s; ending its worker failed: %v", t.Table,
				m.syncStallAfter(), err)
			continue
		}
		m.logf("the first copy of %s received nothing for %s (its worker waited on %s, %d bytes in): "+
			"its worker is restarted, which copies that table anew (restart %d)", t.Table, m.syncStallAfter(), wait,
			max(t.Bytes, 0), t.Restarts)
	}
	s.Syncs = reported(s.Syncs)
}

func (m *Manager) endSync(ctx context.Context, table string, pid int) error {
	if m.endSyncFn != nil {
		return m.endSyncFn(ctx, table, pid)
	}
	ectx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return m.Copy.endSync(ectx, table, pid)
}

func (m *Manager) syncStallAfter() time.Duration {
	if m.SyncStallAfter > 0 {
		return m.SyncStallAfter
	}
	return SyncStallAfter
}

// syncDetail is what Status.Detail adds for the tables still being copied: the ones
// that stalled, by name.
func syncDetail(list []TableSync, shownAfter time.Duration) string {
	var names []string
	for _, t := range list {
		if t.State == "copying" && time.Duration(t.IdleS)*time.Second >= shownAfter {
			names = append(names, t.Table)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf("%d table copies receive nothing (%s)", len(names), joinNames(names, 4))
}

func joinNames(names []string, most int) string {
	if len(names) <= most {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:most], ", ") + fmt.Sprintf(" and %d more", len(names)-most)
}
