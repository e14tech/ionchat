package tnc

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
)

func TestParseGearIntegerAndL(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"0", 0, true},
		{"L", 0, true},
		{"l", 0, true},
		{"1", 1, true},
		{"4", 4, true},
		{"8", 8, true},
		{"10", 10, true},
		{"11", 0, false},
		{"", 0, false},
		{"X", 0, false},
		{"1.0", 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseGear(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("ParseGear(%q) = %d, %v; want %d, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	if GearLabel(0) != "L" {
		t.Fatalf("GearLabel(0) = %q", GearLabel(0))
	}
	if GearLabel(10) != "10" {
		t.Fatalf("GearLabel(10) = %q", GearLabel(10))
	}

	ev, ok := ParseLine("GEAR L")
	if !ok || !ev.Telemetry.HasGear || ev.Telemetry.Gear != 0 || GearLabel(ev.Telemetry.Gear) != "L" {
		t.Fatalf("GEAR L: %+v", ev)
	}
	ev, ok = ParseLine("GEAR 7")
	if !ok || ev.Telemetry.Gear != 7 {
		t.Fatalf("GEAR 7: %+v", ev)
	}
	ev, ok = ParseLine("BUSY ON")
	if !ok || !ev.Telemetry.HasBusy || !ev.Telemetry.Busy {
		t.Fatalf("BUSY ON: %+v", ev)
	}
}

func TestParseListAudioHidesMonitorsAndMarksDefault(t *testing.T) {
	in := strings.Join([]string{
		"capture\talsa_input.usb\tUSB Audio",
		"capture\talsa_output.pci.monitor\tMonitor of Built-in Audio",
		"capture\tdefault\tDefault Capture default",
		"playback\talsa_output.pci\tBuilt-in Audio default",
		"playback\talsa_output.usb\tUSB Speakers",
		"not-a-device",
	}, "\n")
	got := ParseListAudio(in)
	if len(got) != 4 {
		t.Fatalf("got %d devices: %+v", len(got), got)
	}
	for _, d := range got {
		if strings.HasPrefix(strings.ToLower(d.Name), "monitor of ") {
			t.Fatalf("monitor entry was not hidden: %+v", d)
		}
	}
	caps := FilterAudio(got, "capture")
	if len(caps) != 2 {
		t.Fatalf("capture count %d", len(caps))
	}
	if !caps[1].IsDefault || caps[1].DisplayName() != "Default Capture (default)" {
		t.Fatalf("default capture %+v display %q", caps[1], caps[1].DisplayName())
	}
	plays := FilterAudio(got, "playback")
	if len(plays) != 2 || !plays[0].IsDefault || plays[0].ID != "alsa_output.pci" {
		t.Fatalf("playback %+v", plays)
	}
	if plays[0].DisplayName() != "Built-in Audio (default)" {
		t.Fatalf("display %q", plays[0].DisplayName())
	}
}

func TestLaunchArgsFromSettings(t *testing.T) {
	args := LaunchArgs(LaunchOptions{
		Call:       "ke0cph",
		InDev:      "alsa_input.usb",
		OutDev:     "alsa_output.usb",
		Bandwidth:  500,
		Port:       8300,
		PTTMode:    "xmlrpc",
		XMLRPCURL:  "http://127.0.0.1:12345",
		SerialPort: "/dev/ttyUSB0",
	})
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--call KE0CPH",
		"--in-dev alsa_input.usb",
		"--out-dev alsa_output.usb",
		"--bw 500",
		"--port 8300",
		"--ptt-mode xmlrpc",
		"--xmlrpc-url http://127.0.0.1:12345",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
	if strings.Contains(joined, "--serial-port") {
		t.Fatalf("xmlrpc launch should not pass serial flags: %q", joined)
	}

	serial := strings.Join(LaunchArgs(LaunchOptions{
		Call:       "KE0CPH",
		PTTMode:    "serial",
		SerialPort: "/dev/ttyUSB0",
		Bandwidth:  2300,
		Port:       8300,
	}), " ")
	if !strings.Contains(serial, "--ptt-mode serial") || !strings.Contains(serial, "--serial-port /dev/ttyUSB0") {
		t.Fatalf("serial args %q", serial)
	}
	if strings.Contains(serial, "--xmlrpc-url") {
		t.Fatalf("serial launch should not pass xmlrpc url: %q", serial)
	}

	flrig := strings.Join(LaunchArgs(LaunchOptions{
		Call:      "KE0CPH",
		PTTMode:   "flrig",
		XMLRPCURL: "http://127.0.0.1:12345",
	}), " ")
	if !strings.Contains(flrig, "--ptt-mode xmlrpc") || !strings.Contains(flrig, "--xmlrpc-url http://127.0.0.1:12345") {
		t.Fatalf("flrig should launch as xmlrpc: %q", flrig)
	}
}

func TestLevelsNotSupported(t *testing.T) {
	var lv Levels = UnsupportedLevels{}
	ctx := context.Background()
	if err := lv.SetFSKDrive(ctx, 40); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("FSK drive: %v", err)
	}
	if err := lv.SetOFDMDrive(ctx, 40); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("OFDM drive: %v", err)
	}
	if err := lv.SetRXGain(ctx, 40); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("RX gain: %v", err)
	}
	if err := lv.TuneFSK(ctx); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("Tune FSK: %v", err)
	}
	if err := lv.TuneOFDM(ctx); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("Tune OFDM: %v", err)
	}
	if _, _, _, err := lv.Meters(ctx); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("meters: %v", err)
	}
	c := &Client{}
	if err := c.Levels().TuneFSK(ctx); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("client levels: %v", err)
	}
}

func TestPortInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, err := splitAddr(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if !PortInUse("127.0.0.1", port) {
		t.Fatal("expected port in use")
	}
}
