package statements

import (
	"testing"
	"time"
)

// Story 54.53: a plugin's part of the database's work is what moved between the first and the
// last sample kept, and never more than the whole.
func TestThePluginsShareOfTheDatabase(t *testing.T) {
	e := &Executor{}
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	e.Spent("a", time.Hour) // before the first sample: not of this window
	e.use.add(at, 1000)
	if e.Use().OK {
		t.Fatal("one sample is no window")
	}
	e.Spent("a", 2*time.Second)
	e.Spent("b", time.Second)
	e.use.add(at.Add(time.Minute), 11000)
	u := e.Use()
	if !u.OK || u.Window != time.Minute || u.BusyMS != 10000 || u.ByPlugin["a"] != 2000 || u.ByPlugin["b"] != 1000 {
		t.Fatalf("%+v", u)
	}
	// more than the database counted (the way there and back): the plugins' is the whole
	e.Spent("a", time.Minute)
	e.use.add(at.Add(2*time.Minute), 11500)
	if u = e.Use(); u.BusyMS != 63000 {
		t.Fatalf("%+v", u)
	}
	// the counters were reset: the window starts again
	e.use.add(at.Add(3*time.Minute), 5)
	if e.Use().OK {
		t.Fatal("a window across a reset")
	}
	for i := range 40 {
		e.use.add(at.Add(time.Duration(4+i)*time.Minute), float64(10+i))
	}
	if u = e.Use(); u.Window != 15*time.Minute || len(u.ByPlugin) != 0 {
		t.Fatalf("a quarter of an hour is kept, and one that did nothing has no part: %+v", u)
	}
}
