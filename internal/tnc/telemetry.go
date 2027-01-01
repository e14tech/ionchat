package tnc

import (
	"strconv"
	"strings"
)

// ParseGear parses an IonLink GEAR token. Today's TNC reports an integer
// (Gear L is 0, range 0..8). A pending change reports "L" for gear 0 and
// integer codes 0..10, with code 4 reserved. Both forms are accepted.
func ParseGear(token string) (int, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return 0, false
	}
	if strings.EqualFold(token, "L") {
		return 0, true
	}
	n := 0
	for i := 0; i < len(token); i++ {
		c := token[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
		if n > 10 {
			return 0, false
		}
	}
	return n, true
}

// ParseLine classifies an asynchronous IonLink command-port status line.
func ParseLine(line string) (Event, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return Event{}, false
	}
	fields := strings.Fields(line)
	head := strings.ToUpper(fields[0])
	ev := Event{Kind: EventTelemetry, Line: line}

	switch head {
	case "CONNECTED":
		ev.Kind = EventConnected
		ev.Telemetry.State = StateConnected
		if len(fields) >= 3 {
			ev.Telemetry.Peer = strings.ToUpper(fields[2])
		} else if len(fields) >= 2 {
			ev.Telemetry.Peer = strings.ToUpper(fields[1])
		}
		return ev, true
	case "DISCONNECTED":
		ev.Kind = EventDisconnected
		ev.Telemetry.State = StateDisc
		ev.Telemetry.Role = RoleNone
		return ev, true
	case "SNR", "SN":
		if len(fields) < 2 {
			return Event{}, false
		}
		v, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			return Event{}, false
		}
		ev.Telemetry.HasSNR = true
		ev.Telemetry.SNR = v
		return ev, true
	case "GEAR":
		if len(fields) < 2 {
			return Event{}, false
		}
		n, ok := ParseGear(fields[1])
		if !ok {
			return Event{}, false
		}
		ev.Telemetry.HasGear = true
		ev.Telemetry.Gear = n
		return ev, true
	case "BUFFER":
		if len(fields) < 2 {
			return Event{}, false
		}
		n, err := strconv.Atoi(fields[1])
		if err != nil {
			return Event{}, false
		}
		ev.Telemetry.HasBuffer = true
		ev.Telemetry.Buffer = n
		return ev, true
	case "PTT":
		if len(fields) < 2 {
			return Event{}, false
		}
		ev.Telemetry.HasPTT = true
		ev.Telemetry.PTT = strings.EqualFold(fields[1], "ON")
		return ev, true
	case "BUSY":
		if len(fields) < 2 {
			return Event{}, false
		}
		ev.Telemetry.HasBusy = true
		ev.Telemetry.Busy = strings.EqualFold(fields[1], "ON")
		return ev, true
	case "ISS":
		ev.Telemetry.Role = RoleISS
		ev.Telemetry.State = StateConnected
		return ev, true
	case "IRS":
		ev.Telemetry.Role = RoleIRS
		ev.Telemetry.State = StateConnected
		return ev, true
	case "STATE", "TURN":
		if len(fields) < 2 {
			return Event{}, false
		}
		switch strings.ToUpper(fields[1]) {
		case "ISS":
			ev.Telemetry.Role = RoleISS
			ev.Telemetry.State = StateConnected
		case "IRS":
			ev.Telemetry.Role = RoleIRS
			ev.Telemetry.State = StateConnected
		case "DISC", "DISCONNECTED":
			ev.Telemetry.State = StateDisc
			ev.Telemetry.Role = RoleNone
		case "CALLING", "CONNECTING":
			ev.Telemetry.State = StateCalling
		case "CONNECTED":
			ev.Telemetry.State = StateConnected
		default:
			ev.Telemetry.State = LinkState(strings.ToUpper(fields[1]))
		}
		return ev, true
	default:
		return Event{Kind: EventLog, Line: line}, true
	}
}

func mergeTelemetry(dst *Telemetry, src Telemetry) {
	if src.State != "" {
		dst.State = src.State
	}
	if src.Peer != "" {
		dst.Peer = src.Peer
	}
	if src.Role != RoleNone || src.State == StateDisc {
		dst.Role = src.Role
	}
	if src.HasSNR {
		dst.HasSNR = true
		dst.SNR = src.SNR
	}
	if src.HasGear {
		dst.HasGear = true
		dst.Gear = src.Gear
	}
	if src.HasPTT {
		dst.HasPTT = true
		dst.PTT = src.PTT
	}
	if src.HasBuffer {
		dst.HasBuffer = true
		dst.Buffer = src.Buffer
	}
	if src.HasBusy {
		dst.HasBusy = true
		dst.Busy = src.Busy
	}
}
