package frontdoor

import (
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/streaming/internal/slot"
)

// The hot standby gives way to the channels on air. Its warm set is planned from
// counts (planWarm), and a count says nothing of what an encode costs: on 2026-12-27
// five more channels were opened within 70 s, the standby copied each, and with about
// twelve encodes on the host three live channels ran at 0.57-0.71x of real time. So the
// live slot's stations are measured as a staging run's are (stationPace), and while one
// is off the clock and runs below real time the standby keeps no channel warm. A
// failover in that time starts the channels on the new live slot (one stall), as for
// any channel that was not warm.
//
// A slot that does not report its stations' output (an older version) is not measured,
// and the standby keeps its set.

// standbyYieldFor is how long after a live station last fell behind the standby stays
// without warm channels.
const standbyYieldFor = time.Minute

// liveLoad is what the front door knows of the live slot's pace.
type liveLoad struct {
	slot     string                  // the live slot measured
	pace     map[string]*stationPace // per channel
	until    time.Time               // the standby yields until then
	yielding bool                    // as last logged
}

// observe measures the live slot's stations from its status as of now.
func (l *liveLoad) observe(name string, st slot.Status, now time.Time) {
	if l.slot != name {
		// another slot is measured from its own start; the host is the same, so the old
		// live slot, now the standby, waits out the deadline too
		l.slot, l.pace = name, nil
	}
	pace := map[string]*stationPace{}
	for _, c := range st.Channels {
		if c.Reached == nil {
			continue
		}
		p := l.pace[c.ID]
		if p == nil {
			p = &stationPace{}
		}
		p.observe(*c.Reached, now)
		pace[c.ID] = p
		if p.measured && p.rate < paceFloor && p.behind > onClock {
			l.until = now.Add(standbyYieldFor)
		}
	}
	l.pace = pace // a station that stopped is forgotten
}

// standbyYields reports whether the standby gives up its warm channels now. A standby
// that a rollback is about to put on air keeps them.
func (s *Slots) standbyYields(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	yields := now.Before(s.load.until) && (s.op == nil || s.op.To != s.standby)
	if yields != s.load.yielding {
		s.load.yielding = yields
		msg := "tv: the standby keeps channels warm again"
		if yields {
			msg = "tv: a live channel falls behind the clock; the standby gives up its warm channels"
		}
		s.log().Info(msg, "live", s.live, "standby", s.standby, "yielding", yields, "event", "tv_standby_yield")
	}
	return yields
}
