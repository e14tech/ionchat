// Package tnc talks to an IonLink TCP TNC and provides in-memory and TCP mocks
// so two ionchat sessions can run without radio hardware.
package tnc

import (
	"context"
	"io"
	"strconv"
)

// Role is the half-duplex ARQ turn.
type Role string

const (
	RoleNone Role = ""
	RoleISS  Role = "ISS"
	RoleIRS  Role = "IRS"
)

// LinkState is the RF session state reported to the host.
type LinkState string

const (
	StateDisc          LinkState = "DISC"
	StateCalling       LinkState = "CALLING"
	StateConnected     LinkState = "CONNECTED"
	StateDisconnecting LinkState = "DISCONNECTING"
)

// Telemetry is a snapshot of live TNC / RF status.
type Telemetry struct {
	State     LinkState
	Peer      string
	Role      Role
	SNR       float64
	HasSNR    bool
	Gear      int
	HasGear   bool
	PTT       bool
	HasPTT    bool
	Buffer    int
	HasBuffer bool
	Busy      bool
	HasBusy   bool
}

// Event is an asynchronous TNC notification.
type Event struct {
	Kind      string
	Telemetry Telemetry
	Line      string
	Err       error
}

const (
	EventTelemetry    = "telemetry"
	EventConnected    = "connected"
	EventDisconnected = "disconnected"
	EventError        = "error"
	EventLog          = "log"
)

// Link is the host-side IonLink session used by the chat manager.
type Link interface {
	io.ReadWriteCloser
	MyCall() string
	SetMyCall(ctx context.Context, call string) error
	ConnectRF(ctx context.Context, dest string) error
	DisconnectRF(ctx context.Context) error
	SetListen(ctx context.Context, on bool) error
	Over(ctx context.Context) error
	Break(ctx context.Context) error
	Events() <-chan Event
	Snapshot() Telemetry
}

// GearLabel returns L for gear 0 and the decimal label otherwise.
// Pending IonLink reports use codes 0..10; code 4 stays reserved.
func GearLabel(gear int) string {
	if gear == 0 {
		return "L"
	}
	if gear < 0 || gear > 10 {
		return "?"
	}
	return strconv.Itoa(gear)
}
