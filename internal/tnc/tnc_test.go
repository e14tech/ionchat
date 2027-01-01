package tnc

import (
	"context"
	"io"
	"testing"
	"time"
)

func TestParseLineTelemetry(t *testing.T) {
	ev, ok := ParseLine("CONNECTED KE0BBB")
	if !ok || ev.Kind != EventConnected || ev.Telemetry.Peer != "KE0BBB" {
		t.Fatalf("%+v", ev)
	}
	ev, ok = ParseLine("SNR 7.5")
	if !ok || !ev.Telemetry.HasSNR || ev.Telemetry.SNR != 7.5 {
		t.Fatalf("snr %+v", ev)
	}
	ev, ok = ParseLine("GEAR 0")
	if !ok || ev.Telemetry.Gear != 0 || GearLabel(0) != "L" {
		t.Fatalf("gear %+v", ev)
	}
	ev, ok = ParseLine("STATE IRS")
	if !ok || ev.Telemetry.Role != RoleIRS {
		t.Fatalf("role %+v", ev)
	}
}

func TestMemoryPairChatBytesAndTurns(t *testing.T) {
	_, a, b := NewFabric("KE0AAA", "KE0BBB")
	defer a.Close()
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := a.ConnectRF(ctx, "KE0BBB"); err != nil {
		t.Fatal(err)
	}
	if a.Snapshot().Role != RoleISS || b.Snapshot().Role != RoleIRS {
		t.Fatalf("roles %s %s", a.Snapshot().Role, b.Snapshot().Role)
	}
	if _, err := a.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	n, err := b.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if string(buf[:n]) != "hello" {
		t.Fatalf("got %q", buf[:n])
	}
	if err := a.Over(ctx); err != nil {
		t.Fatal(err)
	}
	if a.Snapshot().Role != RoleIRS || b.Snapshot().Role != RoleISS {
		t.Fatalf("after over %s %s", a.Snapshot().Role, b.Snapshot().Role)
	}
	if _, err := b.Write([]byte("reply")); err != nil {
		t.Fatal(err)
	}
	n, err = a.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if string(buf[:n]) != "reply" {
		t.Fatalf("got %q", buf[:n])
	}
}

func TestTCPMockAndClient(t *testing.T) {
	pair, err := StartMockPair("KE0AAA", "KE0BBB")
	if err != nil {
		t.Fatal(err)
	}
	defer pair.A.Close()
	defer pair.B.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	hostA, portA := splitHostPort(t, pair.A.CmdAddr())
	_, dataA := splitHostPort(t, pair.A.DataAddr())
	hostB, portB := splitHostPort(t, pair.B.CmdAddr())
	_, dataB := splitHostPort(t, pair.B.DataAddr())

	ca, err := Dial(ctx, Options{Host: hostA, ControlPort: portA, DataPort: dataA, MyCall: "KE0AAA"})
	if err != nil {
		t.Fatal(err)
	}
	defer ca.Close()
	cb, err := Dial(ctx, Options{Host: hostB, ControlPort: portB, DataPort: dataB, MyCall: "KE0BBB"})
	if err != nil {
		t.Fatal(err)
	}
	defer cb.Close()

	if err := ca.SetMyCall(ctx, "KE0AAC"); err != nil {
		t.Fatal(err)
	}
	if ca.MyCall() != "KE0AAC" {
		t.Fatalf("mycall %q", ca.MyCall())
	}

	if err := ca.ConnectRF(ctx, "KE0BBB"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ca.Snapshot().State == StateConnected && cb.Snapshot().State == StateConnected {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if ca.Snapshot().State != StateConnected || cb.Snapshot().State != StateConnected {
		t.Fatalf("state %s %s", ca.Snapshot().State, cb.Snapshot().State)
	}

	if _, err := ca.Write([]byte("tnc-bytes")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 9)
	if _, err := io.ReadFull(cb, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != "tnc-bytes" {
		t.Fatalf("got %q", got)
	}

	if err := ca.Over(ctx); err != nil {
		t.Fatal(err)
	}
	if err := cb.Break(ctx); err != nil {
		t.Fatal(err)
	}
}

func splitHostPort(t *testing.T, addr string) (string, int) {
	t.Helper()
	host, port, err := splitAddr(addr)
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}
