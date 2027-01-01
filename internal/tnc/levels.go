package tnc

import (
	"context"
	"errors"
)

// ErrNotSupported is returned by Levels methods that today's IonLink
// does not implement. The UI can call the interface now and wire real
// commands later without changing the Settings page.
var ErrNotSupported = errors.New("not supported")

// Levels is the drive, gain, meter, and Tune surface. IonLink does not
// yet expose host commands for these controls.
type Levels interface {
	SetFSKDrive(ctx context.Context, pct int) error
	SetOFDMDrive(ctx context.Context, pct int) error
	SetRXGain(ctx context.Context, pct int) error
	TuneFSK(ctx context.Context) error
	TuneOFDM(ctx context.Context) error
	Meters(ctx context.Context) (fsk, ofdm, rx float64, err error)
}

// UnsupportedLevels is a Levels implementation that always reports
// that the current IonLink cannot service drive, gain, meters, or Tune.
type UnsupportedLevels struct{}

func (UnsupportedLevels) SetFSKDrive(context.Context, int) error  { return ErrNotSupported }
func (UnsupportedLevels) SetOFDMDrive(context.Context, int) error { return ErrNotSupported }
func (UnsupportedLevels) SetRXGain(context.Context, int) error    { return ErrNotSupported }
func (UnsupportedLevels) TuneFSK(context.Context) error           { return ErrNotSupported }
func (UnsupportedLevels) TuneOFDM(context.Context) error          { return ErrNotSupported }
func (UnsupportedLevels) Meters(context.Context) (float64, float64, float64, error) {
	return 0, 0, 0, ErrNotSupported
}

// Levels returns the drive/gain/Tune interface for this client.
// Today's IonLink has no matching host commands, so every method
// returns ErrNotSupported.
func (c *Client) Levels() Levels {
	return UnsupportedLevels{}
}
