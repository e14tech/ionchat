package proto

import "time"

const (
	// TypingInterval is the minimum gap between TYPING pings while ISS.
	TypingInterval = 9 * time.Second
	// TypingTimeout is how long the IRS keeps a remote typing indicator
	// after the last TYPING ping.
	TypingTimeout = 12 * time.Second
)

// TypingGate throttles local TYPING pings so HF airtime is not wasted.
type TypingGate struct {
	Interval time.Duration
	last     time.Time
	active   bool
}

// NoteTyping records local compose activity. send is true when a TYPING
// frame should go on the air.
func (g *TypingGate) NoteTyping(now time.Time) (send bool) {
	if g.Interval <= 0 {
		g.Interval = TypingInterval
	}
	if !g.active || g.last.IsZero() || now.Sub(g.last) >= g.Interval {
		g.active = true
		g.last = now
		return true
	}
	g.active = true
	return false
}

// NoteIdle records that local compose is idle or a message was sent.
// send is true when an IDLE frame should go on the air.
func (g *TypingGate) NoteIdle(now time.Time) (send bool) {
	if !g.active {
		return false
	}
	g.active = false
	g.last = now
	return true
}

// Active reports whether the local station currently considers itself typing.
func (g *TypingGate) Active() bool { return g.active }

// TypingWatch tracks a remote typing indicator and auto-clears it after Timeout.
type TypingWatch struct {
	Timeout time.Duration
	last    time.Time
	active  bool
}

// OnTyping records a remote TYPING ping.
func (w *TypingWatch) OnTyping(now time.Time) {
	if w.Timeout <= 0 {
		w.Timeout = TypingTimeout
	}
	w.active = true
	w.last = now
}

// OnIdle records a remote IDLE ping and clears the indicator immediately.
func (w *TypingWatch) OnIdle(now time.Time) {
	w.active = false
	w.last = now
}

// Showing reports whether the remote typing indicator should be visible.
// It auto-clears after Timeout with no TYPING ping.
func (w *TypingWatch) Showing(now time.Time) bool {
	if !w.active {
		return false
	}
	timeout := w.Timeout
	if timeout <= 0 {
		timeout = TypingTimeout
	}
	if now.Sub(w.last) >= timeout {
		w.active = false
		return false
	}
	return true
}
