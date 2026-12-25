package browse

import (
	"context"
	"log/slog"
	"testing"

	"github.com/lib/pq"
)

// What the listener hears is passed on: each library that changed, and every
// one when it connects.
func TestRowCacheOnChange(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := NewRowCache(ctx)
	heard := make(chan string, 4)
	c.OnChange = func(lib string) { heard <- lib }
	notify := make(chan *pq.Notification)
	listened := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.listenOn(ctx, &pq.Listener{Notify: notify}, listened, nil, "dsn", nil, slog.Default())
	}()
	listened <- nil
	if got := <-heard; got != "*" {
		t.Errorf("connected: %q", got)
	}
	notify <- &pq.Notification{Extra: libA}
	if got := <-heard; got != libA {
		t.Errorf("a change: %q, want %q", got, libA)
	}
	cancel()
	<-done
}
