package tnc

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestReplyMatchesCommand(t *testing.T) {
	if !replyMatchesCommand("LISTEN ON", "OK") {
		t.Fatal("OK should match LISTEN")
	}
	if replyMatchesCommand("LISTEN ON", "PTT ON") {
		t.Fatal("unsolicited PTT must not match LISTEN")
	}
	if replyMatchesCommand("MYCALL KE0AAA", "GEAR 3") {
		t.Fatal("unsolicited GEAR must not match MYCALL")
	}
	if replyMatchesCommand("BW2300", "SNR 12.0") {
		t.Fatal("unsolicited SNR must not match BW2300")
	}
	if replyMatchesCommand("LISTEN ON", "BUFFER 0") {
		t.Fatal("unsolicited BUFFER must not match LISTEN")
	}
	if !replyMatchesCommand("GEAR", "GEAR 3") {
		t.Fatal("GEAR query should accept GEAR reply")
	}
	if !replyMatchesCommand("VERSION", "VERSION 0.7.0") {
		t.Fatal("VERSION should accept VERSION reply")
	}
}

func TestAsyncStatusIsNotCommandReply(t *testing.T) {
	lnCmd, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lnCmd.Close()
	lnData, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lnData.Close()

	go serveStatusMock(lnCmd)
	go func() {
		c, err := lnData.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 16)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
		}
	}()

	host, port, err := splitAddr(lnCmd.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_, dataPort, err := splitAddr(lnData.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cl, err := Dial(ctx, Options{Host: host, ControlPort: port, DataPort: dataPort, MyCall: "KE0AAA"})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()

	if err := cl.SetListen(ctx, true); err != nil {
		t.Fatalf("LISTEN should ignore interleaved PTT: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		snap := cl.Snapshot()
		if snap.HasPTT && snap.PTT && snap.HasGear && snap.Gear == 3 && snap.HasSNR {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("async status not applied: %+v", cl.Snapshot())
}

func serveStatusMock(ln net.Listener) {
	c, err := ln.Accept()
	if err != nil {
		return
	}
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Split(scanCRLF)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "VERSION":
			_, _ = fmt.Fprintf(c, "VERSION 0.7.0\r")
		case "BUFFER":
			_, _ = fmt.Fprintf(c, "BUFFER 0\r")
		case "GEAR":
			_, _ = fmt.Fprintf(c, "GEAR 3\r")
		case "SNR":
			_, _ = fmt.Fprintf(c, "SNR 12.0\r")
		case "LISTEN":
			_, _ = fmt.Fprintf(c, "PTT ON\r")
			_, _ = fmt.Fprintf(c, "GEAR 3\r")
			_, _ = fmt.Fprintf(c, "SNR 12.0\r")
			_, _ = fmt.Fprintf(c, "BUFFER 1\r")
			_, _ = fmt.Fprintf(c, "OK\r")
		default:
			_, _ = fmt.Fprintf(c, "OK\r")
		}
	}
}
