package ws

import (
	"testing"
	"time"
)

func nextEvent(t *testing.T, s *Subscriber) Event {
	t.Helper()
	select {
	case e := <-s.C:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
		return Event{}
	}
}

func TestLibraryChangesGathersAndNamesTheLibrary(t *testing.T) {
	hub := NewHub()
	l := NewLibraryChanges(hub)
	l.wait = 50 * time.Millisecond
	// the change comes first: a page still connecting hears of it
	for range 20 {
		l.Changed("a")
	}
	a, b := hub.Subscribe("library:a"), hub.Subscribe("library:b")
	e := nextEvent(t, a)
	if e.Type != EventLibraryChanged || e.Payload["library_id"] != "a" || e.At.IsZero() {
		t.Fatalf("event %+v", e)
	}
	time.Sleep(3 * l.wait)
	if len(a.C) != 0 || len(b.C) != 0 {
		t.Fatalf("more events: a %d, b %d", len(a.C), len(b.C))
	}
	// a later change is told again
	l.Changed("a")
	nextEvent(t, a)
}

func TestLibraryChangesEveryLibrary(t *testing.T) {
	hub := NewHub()
	l := NewLibraryChanges(hub)
	l.wait = time.Millisecond
	a, b, home := hub.Subscribe("library:a"), hub.Subscribe("library:b"), hub.Subscribe(HomeChannel)
	l.Changed("*")
	if got := nextEvent(t, a).Payload["library_id"]; got != "a" {
		t.Errorf("a's event names %v", got)
	}
	if got := nextEvent(t, b).Payload["library_id"]; got != "b" {
		t.Errorf("b's event names %v", got)
	}
	if len(home.C) != 0 {
		t.Error("the home channel was told")
	}
}
