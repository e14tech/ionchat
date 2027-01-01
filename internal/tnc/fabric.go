package tnc

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Fabric is a two-station IonLink stand-in with ISS/IRS turn-taking.
type Fabric struct {
	mu sync.Mutex
	a  *station
	b  *station
}

type station struct {
	fab     *Fabric
	call    string
	listen  bool
	calling bool
	linked  bool
	peer    string
	role    Role
	pending []byte
	rx      *bytePipe
	events  chan Event
	closed  bool
	snr     float64
	gear    int
}

// NewFabric returns two linked mock stations with the given callsigns.
func NewFabric(callA, callB string) (*Fabric, *MemLink, *MemLink) {
	f := &Fabric{}
	f.a = newStation(f, callA)
	f.b = newStation(f, callB)
	return f, &MemLink{st: f.a}, &MemLink{st: f.b}
}

func newStation(f *Fabric, call string) *station {
	return &station{
		fab:    f,
		call:   strings.ToUpper(strings.TrimSpace(call)),
		listen: true,
		rx:     newBytePipe(),
		events: make(chan Event, 32),
		snr:    12.0,
		gear:   3,
	}
}

// MemLink is an in-memory Link attached to a Fabric station.
type MemLink struct {
	st *station
}

func (m *MemLink) MyCall() string { return m.st.call }

func (m *MemLink) SetMyCall(ctx context.Context, call string) error {
	call = strings.ToUpper(strings.TrimSpace(call))
	if !ValidCallsign(call) {
		return fmt.Errorf("tnc: invalid MYCALL %q", call)
	}
	m.st.fab.mu.Lock()
	m.st.call = call
	m.st.fab.mu.Unlock()
	return nil
}

func (m *MemLink) ConnectRF(ctx context.Context, dest string) error {
	return m.st.connect(ctx, dest)
}

func (m *MemLink) DisconnectRF(ctx context.Context) error {
	return m.st.disconnect()
}

func (m *MemLink) SetListen(ctx context.Context, on bool) error {
	m.st.fab.mu.Lock()
	m.st.listen = on
	m.st.fab.mu.Unlock()
	return nil
}

func (m *MemLink) Over(ctx context.Context) error {
	return m.st.over()
}

func (m *MemLink) Break(ctx context.Context) error {
	return m.st.brk()
}

func (m *MemLink) Read(p []byte) (int, error)  { return m.st.rx.Read(p) }
func (m *MemLink) Write(p []byte) (int, error) { return m.st.write(p) }

func (m *MemLink) Events() <-chan Event { return m.st.events }

func (m *MemLink) Snapshot() Telemetry { return m.st.snapshot() }

func (m *MemLink) Close() error { return m.st.close() }

func (s *station) snapshot() Telemetry {
	s.fab.mu.Lock()
	defer s.fab.mu.Unlock()
	st := StateDisc
	if s.linked {
		st = StateConnected
	} else if s.calling {
		st = StateCalling
	}
	return Telemetry{
		State:   st,
		Peer:    s.peer,
		Role:    s.role,
		SNR:     s.snr,
		HasSNR:  s.linked,
		Gear:    s.gear,
		HasGear: s.linked,
	}
}

func (s *station) connect(ctx context.Context, dest string) error {
	dest = strings.ToUpper(strings.TrimSpace(dest))
	if dest == "" {
		return fmt.Errorf("tnc: destination callsign is required")
	}
	s.fab.mu.Lock()
	peer := s.fab.other(s)
	if peer == nil || peer.call != dest {
		s.fab.mu.Unlock()
		return fmt.Errorf("tnc: no station %s", dest)
	}
	if !peer.listen {
		s.fab.mu.Unlock()
		return fmt.Errorf("tnc: %s is not listening", dest)
	}
	if s.linked || peer.linked {
		s.fab.mu.Unlock()
		return fmt.Errorf("tnc: already connected")
	}
	s.calling = true
	s.emitLocked(Event{Kind: EventTelemetry, Telemetry: Telemetry{State: StateCalling}, Line: "STATE CALLING"})
	s.linked = true
	peer.linked = true
	s.calling = false
	s.peer = peer.call
	peer.peer = s.call
	s.role = RoleISS
	peer.role = RoleIRS
	s.fab.mu.Unlock()

	s.emit(connectedEvent(peer.call, RoleISS))
	peer.emit(connectedEvent(s.call, RoleIRS))
	select {
	case <-ctx.Done():
		_ = s.disconnect()
		return ctx.Err()
	default:
		return nil
	}
}

func connectedEvent(peer string, role Role) Event {
	return Event{
		Kind: EventConnected,
		Line: "CONNECTED " + peer,
		Telemetry: Telemetry{
			State:   StateConnected,
			Peer:    peer,
			Role:    role,
			SNR:     12.0,
			HasSNR:  true,
			Gear:    3,
			HasGear: true,
		},
	}
}

func (s *station) disconnect() error {
	s.fab.mu.Lock()
	peer := s.fab.other(s)
	was := s.linked
	s.linked = false
	s.calling = false
	s.role = RoleNone
	s.peer = ""
	s.pending = nil
	if peer != nil {
		peer.linked = false
		peer.calling = false
		peer.role = RoleNone
		peer.peer = ""
		peer.pending = nil
	}
	s.fab.mu.Unlock()
	if was {
		s.emit(Event{Kind: EventDisconnected, Line: "DISCONNECTED", Telemetry: Telemetry{State: StateDisc}})
		if peer != nil {
			peer.emit(Event{Kind: EventDisconnected, Line: "DISCONNECTED", Telemetry: Telemetry{State: StateDisc}})
		}
	}
	return nil
}

func (s *station) over() error {
	s.fab.mu.Lock()
	if !s.linked {
		s.fab.mu.Unlock()
		return fmt.Errorf("tnc: not connected")
	}
	if s.role != RoleISS {
		s.fab.mu.Unlock()
		return nil
	}
	peer := s.fab.other(s)
	s.role = RoleIRS
	if peer != nil {
		peer.role = RoleISS
		if len(peer.pending) > 0 {
			_, _ = s.rx.Write(peer.pending)
			peer.pending = nil
		}
	}
	s.fab.mu.Unlock()
	s.emit(roleEvent(RoleIRS))
	if peer != nil {
		peer.emit(roleEvent(RoleISS))
	}
	return nil
}

func (s *station) brk() error {
	s.fab.mu.Lock()
	if !s.linked {
		s.fab.mu.Unlock()
		return fmt.Errorf("tnc: not connected")
	}
	if s.role != RoleIRS {
		s.fab.mu.Unlock()
		return nil
	}
	peer := s.fab.other(s)
	s.fab.mu.Unlock()
	if peer != nil {
		return peer.over()
	}
	return nil
}

func (s *station) write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.fab.mu.Lock()
	if s.closed {
		s.fab.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	if !s.linked {
		s.fab.mu.Unlock()
		return 0, fmt.Errorf("tnc: not connected")
	}
	peer := s.fab.other(s)
	if s.role == RoleIRS {
		s.pending = append(s.pending, p...)
		s.fab.mu.Unlock()
		_ = s.brk()
		return len(p), nil
	}
	s.fab.mu.Unlock()
	if peer == nil {
		return 0, fmt.Errorf("tnc: no peer")
	}
	return peer.rx.Write(p)
}

func (s *station) close() error {
	s.fab.mu.Lock()
	if s.closed {
		s.fab.mu.Unlock()
		return nil
	}
	s.closed = true
	s.fab.mu.Unlock()
	_ = s.disconnect()
	_ = s.rx.Close()
	return nil
}

func (s *station) emit(ev Event) {
	s.fab.mu.Lock()
	defer s.fab.mu.Unlock()
	s.emitLocked(ev)
}

func (s *station) emitLocked(ev Event) {
	if s.closed {
		return
	}
	select {
	case s.events <- ev:
	default:
	}
}

func roleEvent(role Role) Event {
	line := string(role)
	return Event{
		Kind: EventTelemetry,
		Line: line,
		Telemetry: Telemetry{
			State: StateConnected,
			Role:  role,
		},
	}
}

func (f *Fabric) other(s *station) *station {
	if s == f.a {
		return f.b
	}
	if s == f.b {
		return f.a
	}
	return nil
}
