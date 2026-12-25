package statements

// The executor's connection slots, shared fairly between the plugins (2026-11-29: on a
// home running 0.3.169 the semantic-search plugin's index stage, 14 jobs at once, each
// writing vectors into a 31 GB HNSW index for 30 to 100 s a statement, held 11 of the 12
// connections; the thumbnail, second_listen and transcribe stages' calls waited 10 s and
// failed with "all 12 plugin database connections are busy").
//
//   - One plugin holds at most Config.PluginMax of the slots (by default two thirds of
//     MaxConns): the rest are always there for the other plugins, whose next call starts
//     at once however long the busy plugin's statements run.
//   - A call of a plugin at its own share waits for one of its own plugin's connections,
//     for at most Config.ShareWait: that is the plugin's back pressure, not a starved
//     database, so its job slows down instead of failing after SlotWait.
//   - A slot freed while calls wait goes to the waiting plugin that holds the fewest
//     (oldest call first among equals), never to a plugin past its share.

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type slotWaiter struct {
	plugin  string
	ready   chan struct{}
	granted bool
}

type slots struct {
	max, per int

	mu      sync.Mutex
	held    int
	by      map[string]int
	waiters []*slotWaiter
}

func newSlots(total, per int) *slots {
	if per <= 0 || per > total {
		per = total
	}
	return &slots{max: total, per: per, by: map[string]int{}}
}

// free answers whether plugin may take a slot now (s.mu held).
func (s *slots) free(plugin string) bool { return s.held < s.max && s.by[plugin] < s.per }

func (s *slots) grant(plugin string) {
	s.held++
	s.by[plugin]++
}

// tryTake takes a slot for plugin when one is free to it. A waiting call never could take
// a free slot (dispatch hands each over as it frees), so none comes first.
func (s *slots) tryTake(plugin string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.free(plugin) {
		return false
	}
	s.grant(plugin)
	return true
}

// atShare answers whether plugin holds its whole share.
func (s *slots) atShare(plugin string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.by[plugin] >= s.per
}

// enqueue registers a waiting call of plugin.
func (s *slots) enqueue(plugin string) *slotWaiter {
	w := &slotWaiter{plugin: plugin, ready: make(chan struct{})}
	s.mu.Lock()
	s.waiters = append(s.waiters, w)
	s.dispatch()
	s.mu.Unlock()
	return w
}

// leave takes a waiting call out of the queue, answering whether it was granted a slot
// meanwhile (then it holds it).
func (s *slots) leave(w *slotWaiter) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w.granted {
		return true
	}
	for i, x := range s.waiters {
		if x == w {
			s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
			break
		}
	}
	return false
}

// release frees one of plugin's slots and hands it on.
func (s *slots) release(plugin string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held--
	if s.by[plugin]--; s.by[plugin] <= 0 {
		delete(s.by, plugin)
	}
	s.dispatch()
}

// dispatch (s.mu held) grants the free slots to the waiting calls: each to the call of
// the plugin holding the fewest, the oldest among equals.
func (s *slots) dispatch() {
	for s.held < s.max && len(s.waiters) > 0 {
		best := -1
		for i, w := range s.waiters {
			if s.free(w.plugin) && (best < 0 || s.by[w.plugin] < s.by[s.waiters[best].plugin]) {
				best = i
			}
		}
		if best < 0 {
			return
		}
		w := s.waiters[best]
		s.waiters = append(s.waiters[:best], s.waiters[best+1:]...)
		s.grant(w.plugin)
		w.granted = true
		close(w.ready)
	}
}

// wanted answers whether a call waits that a slot plugin gives back would serve: one of
// plugin's own, or one of a plugin below its share (it waits for the pool).
func (s *slots) wanted(plugin string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.waiters {
		if w.plugin == plugin || s.by[w.plugin] < s.per {
			return true
		}
	}
	return false
}

func (s *slots) waiting() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.waiters)
}

func (s *slots) snapshot() (held int, by map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	by = make(map[string]int, len(s.by))
	for k, v := range s.by {
		by[k] = v
	}
	return s.held, by
}

// take reserves a slot for plugin: a free one, else (evict giving back a kept connection
// that would free one) the first handed to it. A call of a plugin at its share waits
// ShareWait for its own plugin's; any other SlotWait.
func (e *Executor) take(ctx context.Context, plugin string) error {
	for {
		if e.slots.tryTake(plugin) {
			return nil
		}
		if !e.evictFor(plugin) {
			break
		}
	}
	// with no share of its own (PluginMax is MaxConns) its share is the whole pool: SlotWait
	own := e.slots.per < e.slots.max && e.slots.atShare(plugin)
	wait := e.cfg.SlotWait
	if own {
		wait = e.cfg.ShareWait
	}
	w := e.slots.enqueue(plugin)
	// while a call waits, a connection it could use is given back, never kept (release)
	select {
	case <-w.ready:
		return nil
	default:
		e.evictFor(plugin)
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	var err error
	select {
	case <-w.ready:
		return nil
	case <-t.C:
		err = context.DeadlineExceeded
	case <-ctx.Done():
		err = ctx.Err()
	}
	if e.slots.leave(w) {
		return nil
	}
	if own {
		return fmt.Errorf("statements: %s holds all %d of its plugin database connections: %w", plugin, e.slots.per, err)
	}
	return fmt.Errorf("statements: all %d plugin database connections are busy: %w", e.slots.max, err)
}

// evictFor gives back a kept connection whose slot would serve plugin: its own plugin's
// oldest when it is at its share, else the oldest of any plugin.
func (e *Executor) evictFor(plugin string) bool {
	only := ""
	if e.slots.atShare(plugin) {
		only = plugin
	}
	p, ok := e.evictOldest(only)
	if ok {
		e.discard(p.c)
	}
	return ok
}
