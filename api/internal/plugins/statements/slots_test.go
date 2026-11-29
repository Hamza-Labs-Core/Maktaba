package statements

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// The slots' fair share (slots.go; 2026-11-29: one plugin's index stage held 11 of the 12
// connections and the other stages' calls failed).

func newSlotExecutor(total, per int, slotWait, shareWait time.Duration) *Executor {
	cfg := Config{MaxConns: total, PluginMax: per, SlotWait: slotWait, ShareWait: shareWait}.withDefaults()
	return &Executor{cfg: cfg, slots: newSlots(cfg.MaxConns, cfg.PluginMax), idle: map[string][]parked{}}
}

func TestSlotsDefaultShareLeavesAThird(t *testing.T) {
	for _, c := range []struct{ max, want int }{{12, 8}, {3, 2}, {2, 2}, {1, 1}} {
		if got := (Config{MaxConns: c.max}).withDefaults().PluginMax; got != c.want {
			t.Errorf("MaxConns %d: PluginMax %d, want %d", c.max, got, c.want)
		}
	}
	if got := (Config{MaxConns: 4, PluginMax: 9}).withDefaults().PluginMax; got != 4 {
		t.Errorf("a share past MaxConns: %d", got)
	}
}

func TestSlotsOnePluginTakesAtMostItsShare(t *testing.T) {
	e := newSlotExecutor(12, 8, 50*time.Millisecond, 50*time.Millisecond)
	for i := 0; i < 8; i++ {
		if err := e.take(context.Background(), "index"); err != nil {
			t.Fatalf("take %d: %v", i, err)
		}
	}
	err := e.take(context.Background(), "index")
	if err == nil || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "its plugin database connections") {
		t.Fatalf("a ninth for the same plugin: %v", err)
	}
	// the other plugins still have four, at once
	for i := 0; i < 4; i++ {
		start := time.Now()
		if err := e.take(context.Background(), "thumbnail"); err != nil {
			t.Fatalf("another plugin's take %d: %v", i, err)
		}
		if d := time.Since(start); d > 20*time.Millisecond {
			t.Fatalf("another plugin waited %s", d)
		}
	}
	if err := e.take(context.Background(), "transcribe"); err == nil || !strings.Contains(err.Error(), "all 12 plugin database connections are busy") {
		t.Fatalf("past the pool: %v", err)
	}
	if held, by := e.slots.snapshot(); held != 12 || by["index"] != 8 || by["thumbnail"] != 4 {
		t.Fatalf("held %d by %v", held, by)
	}
}

// A slot freed while calls wait goes to the plugin holding the fewest, not the busy one
// that was first in the queue.
func TestSlotsAFreedSlotGoesToThePluginHoldingTheFewest(t *testing.T) {
	e := newSlotExecutor(3, 3, 5*time.Second, 5*time.Second)
	for i := 0; i < 3; i++ {
		if err := e.take(context.Background(), "busy"); err != nil {
			t.Fatal(err)
		}
	}
	got := make(chan string, 2)
	go func() {
		if e.take(context.Background(), "busy") == nil {
			got <- "busy"
		}
	}()
	eventuallySlots(t, func() bool { return e.slots.waiting() == 1 })
	go func() {
		if e.take(context.Background(), "starved") == nil {
			got <- "starved"
		}
	}()
	eventuallySlots(t, func() bool { return e.slots.waiting() == 2 })
	e.slots.release("busy")
	if w := <-got; w != "starved" {
		t.Fatalf("the freed slot went to %s", w)
	}
	e.slots.release("busy")
	if w := <-got; w != "busy" {
		t.Fatalf("the next freed slot went to %s", w)
	}
	if held, by := e.slots.snapshot(); held != 3 || by["busy"] != 2 || by["starved"] != 1 {
		t.Fatalf("held %d by %v", held, by)
	}
}

// A plugin at its share waits ShareWait for its own (its back pressure), not SlotWait.
func TestSlotsACallAtItsShareWaitsForItsOwn(t *testing.T) {
	e := newSlotExecutor(4, 2, 30*time.Millisecond, 5*time.Second)
	for i := 0; i < 2; i++ {
		if err := e.take(context.Background(), "index"); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- e.take(context.Background(), "index") }()
	eventuallySlots(t, func() bool { return e.slots.waiting() == 1 })
	if !e.slots.wanted("index") || e.slots.wanted("other") {
		t.Fatal("wanted: a plugin's own waiter wants only its own plugin's slots")
	}
	time.Sleep(100 * time.Millisecond) // past SlotWait
	e.slots.release("index")
	if err := <-done; err != nil {
		t.Fatalf("the waiting call: %v", err)
	}
}

func eventuallySlots(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("after 2 s")
		}
		time.Sleep(time.Millisecond)
	}
}
