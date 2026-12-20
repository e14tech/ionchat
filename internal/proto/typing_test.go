package proto

import (
	"testing"
	"time"
)

func TestTypingThrottle(t *testing.T) {
	g := TypingGate{Interval: 9 * time.Second}
	t0 := time.Unix(1_700_000_000, 0)

	if !g.NoteTyping(t0) {
		t.Fatal("first keystroke should send TYPING")
	}
	if g.NoteTyping(t0.Add(3 * time.Second)) {
		t.Fatal("TYPING should be throttled inside the interval")
	}
	if g.NoteTyping(t0.Add(8 * time.Second)) {
		t.Fatal("TYPING should still be throttled before 9s")
	}
	if !g.NoteTyping(t0.Add(9 * time.Second)) {
		t.Fatal("TYPING should send again after the interval")
	}
	if !g.NoteIdle(t0.Add(10 * time.Second)) {
		t.Fatal("IDLE should send when leaving the typing state")
	}
	if g.NoteIdle(t0.Add(11 * time.Second)) {
		t.Fatal("second IDLE should not send")
	}
}

func TestTypingAutoClear(t *testing.T) {
	w := TypingWatch{Timeout: 12 * time.Second}
	t0 := time.Unix(1_700_000_000, 0)

	w.OnTyping(t0)
	if !w.Showing(t0.Add(11 * time.Second)) {
		t.Fatal("indicator should remain before 12s")
	}
	if w.Showing(t0.Add(12 * time.Second)) {
		t.Fatal("indicator should auto-clear at 12s")
	}

	w.OnTyping(t0.Add(20 * time.Second))
	if !w.Showing(t0.Add(21 * time.Second)) {
		t.Fatal("fresh TYPING should show again")
	}
	w.OnIdle(t0.Add(22 * time.Second))
	if w.Showing(t0.Add(22 * time.Second)) {
		t.Fatal("IDLE should clear immediately")
	}
}
