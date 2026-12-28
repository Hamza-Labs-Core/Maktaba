package statements

import (
	"context"
	"maps"
	"sync"
	"time"
)

// Story 54.53: the plugins' share of the database's work. The database keeps one count of
// the time it spent running statements (pg_stat_database.active_time); the executor adds up
// what each plugin's statements took. Both are read every minute, and the answer is what they
// moved over the last quarter of an hour.

const (
	useEvery = time.Minute
	useKeep  = 16 // samples: fifteen minutes between the first and the last
	// useFirst is when the first sample is taken, so that a share is known soon after a start
	useFirst = 5 * time.Second
)

// DBUse is the database's work over the last Window: BusyMS of it in all, ByPlugin what each
// plugin's statements took. OK is false until two samples exist, or where the database does
// not say (before Postgres 14).
type DBUse struct {
	OK       bool
	Window   time.Duration
	BusyMS   int64
	ByPlugin map[string]int64
}

type useSample struct {
	at     time.Time
	active float64 // ms since the database's counters were reset
	spent  map[string]time.Duration
}

type useMeter struct {
	mu      sync.Mutex
	spent   map[string]time.Duration // since the executor started
	samples []useSample
}

// Spent adds the time one plugin call kept the database busy.
func (e *Executor) Spent(plugin string, d time.Duration) {
	e.use.mu.Lock()
	defer e.use.mu.Unlock()
	if e.use.spent == nil {
		e.use.spent = map[string]time.Duration{}
	}
	e.use.spent[plugin] += d
}

// sampleUse reads the database's own count beside the plugins'.
func (e *Executor) sampleUse() {
	if e.DB == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var active float64
	if err := e.DB.QueryRowContext(ctx, `SELECT active_time FROM pg_stat_database WHERE datname = current_database()`).Scan(&active); err != nil {
		return
	}
	e.use.add(e.cfg.Now(), active)
}

func (m *useMeter) add(at time.Time, active float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n := len(m.samples); n > 0 && active < m.samples[n-1].active {
		m.samples = nil // the database's counters were reset
	}
	m.samples = append(m.samples, useSample{at: at, active: active, spent: maps.Clone(m.spent)})
	if over := len(m.samples) - useKeep; over > 0 {
		m.samples = append([]useSample(nil), m.samples[over:]...)
	}
}

// Use is the database's work over the last samples.
func (e *Executor) Use() DBUse { return e.use.between() }

func (m *useMeter) between() DBUse {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.samples) < 2 {
		return DBUse{}
	}
	first, last := m.samples[0], m.samples[len(m.samples)-1]
	out := DBUse{OK: true, Window: last.at.Sub(first.at), BusyMS: int64(last.active - first.active), ByPlugin: map[string]int64{}}
	var plugins int64
	for id, d := range last.spent {
		if ms := (d - first.spent[id]).Milliseconds(); ms > 0 {
			out.ByPlugin[id] = ms
			plugins += ms
		}
	}
	// a statement's time as the executor sees it includes the way there and back: the
	// plugins' never add up to more than the whole
	out.BusyMS = max(out.BusyMS, plugins)
	return out
}
