package channel

import (
	"errors"
	"sync"
	"time"
)

// A station that fell behind the wall clock rejoins the schedule. A block starts
// at its place on the clock, but nothing moved it back there when the host could
// not encode it in real time: on 2026-12-27 three channels ran at 0.57-0.71x while
// about twelve encodes shared the host, and were 43-90 s behind with up to 25
// minutes of their programme left. Such a block now ends with ErrFellBehind, the
// feeder plans the same programme again at now, and the output goes on from there
// behind an HLS discontinuity (rejoinMuxer).

// ErrFellBehind ends a file block that is far behind the clock and still losing
// ground. Its file is fine: the feeder plans again at now.
var ErrFellBehind = errors.New("channel: the block fell behind the clock")

// rejoinLimits decide when a block has fallen behind (zero fields: the defaults;
// tests shorten them).
type rejoinLimits struct {
	behind time.Duration // how far behind the clock a block may be
	span   time.Duration // the stretch its rate is measured over
	every  time.Duration // at most one rejoin per station in this time
	jump   time.Duration // a gap in the timeline that gets a fresh muxer
}

const (
	defaultRejoinBehind = 15 * time.Second
	defaultRejoinSpan   = 10 * time.Second
	defaultRejoinEvery  = time.Minute
	// defaultRejoinJump is also what the relay's Retimer calls a discontinuity.
	defaultRejoinJump = 10 * time.Second
	// muxerCloseWait: a muxer that has not ended this long after its input closed is
	// killed.
	muxerCloseWait = 3 * time.Second
)

func (l rejoinLimits) normalised() rejoinLimits {
	if l.behind <= 0 {
		l.behind = defaultRejoinBehind
	}
	if l.span <= 0 {
		l.span = defaultRejoinSpan
	}
	if l.every <= 0 {
		l.every = defaultRejoinEvery
	}
	if l.jump <= 0 {
		l.jump = defaultRejoinJump
	}
	return l
}

// lagSample is how far behind the clock a block's output was at an instant.
type lagSample struct {
	at  time.Time
	lag time.Duration
}

// lagWatch follows how far behind the clock a block's own output is.
type lagWatch struct {
	limits  rejoinLimits
	samples []lagSample
}

// observe records the lag at an instant output arrived, and reports whether the block
// has fallen behind: further than the limit, and further than it was a full span ago
// (it runs below real time). One that gains on the clock is left to catch up. A pause
// in the output starts the measurement afresh: a source that stopped is stallWatch's
// business, and one that came back is given the time to show it catches up.
func (w *lagWatch) observe(at time.Time, lag time.Duration) (rate float64, fell bool) {
	n := len(w.samples)
	if n > 0 {
		since := at.Sub(w.samples[n-1].at)
		if since < w.limits.span/20 {
			return 0, false
		}
		if since > w.limits.span/2 {
			w.samples = w.samples[:0]
		}
	}
	w.samples = append(w.samples, lagSample{at, lag})
	for len(w.samples) > 1 && at.Sub(w.samples[1].at) >= w.limits.span {
		w.samples = w.samples[1:]
	}
	first := w.samples[0]
	span := at.Sub(first.at)
	if span < w.limits.span {
		return 0, false
	}
	rate = 1 - (lag-first.lag).Seconds()/span.Seconds()
	return rate, lag > w.limits.behind && lag > first.lag
}

// rejoinGuard spaces a station's rejoins, so a host that stays too slow does not
// restart its blocks in a loop.
type rejoinGuard struct {
	mu   sync.Mutex
	last time.Time
}

func (g *rejoinGuard) take(now time.Time, every time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.last.IsZero() && now.Sub(g.last) < every {
		return false
	}
	g.last = now
	return true
}

// rejoinMuxer replaces the muxer where the timeline jumps forward, and returns once
// the new one takes input. ffmpeg's HLS muxer would otherwise give the segment open at
// the jump the whole gap as its length (1.4 s of picture listed as 42 s, and the
// target duration with it) and list no discontinuity. Ending the muxer closes that
// segment at its true length; the next one starts behind EXT-X-DISCONTINUITY, with a
// higher media sequence number, as after a muxer restart.
func (s *Station) rejoinMuxer() {
	s.muxMu.Lock()
	m := s.mux
	if m == nil { // being restarted already
		s.muxMu.Unlock()
		return
	}
	up := make(chan struct{})
	s.mux, s.rejoining = nil, up
	s.muxMu.Unlock()
	_ = m.in.Close()
	t := time.NewTimer(muxerCloseWait)
	defer t.Stop()
	select {
	case <-up:
		return
	case <-s.stopping:
	case <-t.C:
	}
	_ = m.cmd.Process.Kill() // stuck, or the station stops (Stop no longer sees it)
	select {
	case <-up:
	case <-s.stopping:
	case <-time.After(muxerCloseWait):
	}
}

// takeRejoin is the planned muxer change waiting for this muxer's end (nil: it died).
func (s *Station) takeRejoin() chan struct{} {
	s.muxMu.Lock()
	defer s.muxMu.Unlock()
	up := s.rejoining
	s.rejoining = nil
	return up
}
