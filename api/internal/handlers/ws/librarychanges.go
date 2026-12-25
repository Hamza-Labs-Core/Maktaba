package ws

import (
	"strings"
	"sync"
	"time"
)

// EventLibraryChanged is a library channel's event for a change to its videos
// (added, removed, or what a card shows of one). It names the library and
// nothing else: the client reads its page again, with its own access.
const EventLibraryChanged = "library.changed"

const libraryChannel = "library:"

// libraryChangeWait gathers the changes of one library into one event: a scan
// writes many videos in a row. It also covers a page that is still connecting
// while the library changes.
const libraryChangeWait = 2 * time.Second

// LibraryChanges tells the open library pages that their library changed, at
// most once per libraryChangeWait for each library.
type LibraryChanges struct {
	hub  *Hub
	wait time.Duration

	mu      sync.Mutex
	pending map[string]struct{}
}

// NewLibraryChanges publishes on hub.
func NewLibraryChanges(hub *Hub) *LibraryChanges {
	return &LibraryChanges{hub: hub, wait: libraryChangeWait, pending: map[string]struct{}{}}
}

// Changed says library lib changed ("*": every one). It returns at once.
func (l *LibraryChanges) Changed(lib string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.pending[lib]; ok {
		return
	}
	l.pending[lib] = struct{}{}
	time.AfterFunc(l.wait, func() { l.publish(lib) })
}

func (l *LibraryChanges) publish(lib string) {
	// before publishing: a change from here on needs an event of its own
	l.mu.Lock()
	delete(l.pending, lib)
	l.mu.Unlock()
	channels := []string{libraryChannel + lib}
	if lib == "*" {
		channels = l.hub.channels(libraryChannel)
	}
	for _, ch := range channels {
		l.hub.Publish(ch, Event{Type: EventLibraryChanged,
			Payload: map[string]any{"library_id": strings.TrimPrefix(ch, libraryChannel)}})
	}
}

// channels are the channels under prefix with a subscriber.
func (h *Hub) channels(prefix string) []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []string
	for ch, subs := range h.subscribers {
		if len(subs) > 0 && strings.HasPrefix(ch, prefix) {
			out = append(out, ch)
		}
	}
	return out
}
