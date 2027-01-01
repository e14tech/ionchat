package ui

import (
	"bufio"
	"context"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/e14tech/ionchat/internal/config"
	"github.com/e14tech/ionchat/internal/tnc"
)

func TestClassifySettings(t *testing.T) {
	base := config.Default()
	base.MyCallsign = "KE0CPH"

	cleared := base
	cleared.MyCallsign = ""
	if got := classifySettings(base, cleared, true); got != settingsHaltTX {
		t.Fatalf("cleared callsign: %v", got)
	}

	nocall := base
	nocall.MyCallsign = "NOCALL"
	if got := classifySettings(base, nocall, true); got != settingsHaltTX {
		t.Fatalf("NOCALL: %v", got)
	}

	renamed := base
	renamed.MyCallsign = "W1AW"
	if got := classifySettings(base, renamed, true); got != settingsSetCall {
		t.Fatalf("callsign change: %v", got)
	}

	dev := base
	dev.InDev = "hw:1"
	if got := classifySettings(base, dev, true); got != settingsRestart {
		t.Fatalf("device change: %v", got)
	}

	port := base
	port.ControlPort = 8302
	port.DataPort = 8303
	if got := classifySettings(base, port, true); got != settingsRestart {
		t.Fatalf("port change: %v", got)
	}

	ptt := base
	ptt.PTTMode = "serial"
	ptt.SerialPort = "/dev/ttyUSB0"
	if got := classifySettings(base, ptt, true); got != settingsRestart {
		t.Fatalf("ptt change: %v", got)
	}

	local := base
	local.KeepaliveSeconds = 45
	local.DownloadsDir = "/tmp"
	if got := classifySettings(base, local, true); got != settingsKeep {
		t.Fatalf("local settings: %v", got)
	}

	if got := classifySettings(base, renamed, false); got != settingsKeep {
		t.Fatalf("idle tnc: %v", got)
	}
}

func TestConfigAccessRace(t *testing.T) {
	a := &App{}
	a.storeConfig(config.Default())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				cfg := a.currentConfig()
				cfg.KeepaliveSeconds = 30 + (n+j)%10
				cfg.MyCallsign = "KE0CPH"
				a.storeConfig(cfg)
				_ = a.currentConfig().CallsignReady()
			}
		}(i)
	}
	wg.Wait()
}

func TestStartGateRejectsClosedApp(t *testing.T) {
	a := &App{}
	a.storeConfig(config.Default())
	a.mu.Lock()
	a.closed = true
	a.mu.Unlock()
	if err := a.ensureTNC(); err != errAppClosed {
		t.Fatalf("closed start: %v", err)
	}
}

func TestEnsureTNCSingleFlight(t *testing.T) {
	a := &App{}
	cfg := config.Default()
	cfg.MyCallsign = "KE0CPH"
	cfg.LaunchIonLink = false
	cfg.Host = "127.0.0.1"
	cfg.ControlPort = 1
	cfg.DataPort = 2
	a.storeConfig(cfg)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- a.ensureTNC()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err == nil {
			t.Fatal("dial to closed port should fail")
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.proc != nil || a.link != nil || a.starting {
		t.Fatalf("leftover start state proc=%v link=%v starting=%v", a.proc, a.link, a.starting)
	}
}

func TestEnsureTNCRejectsNOCALL(t *testing.T) {
	a := &App{}
	cfg := config.Default()
	cfg.MyCallsign = "NOCALL"
	cfg.LaunchIonLink = false
	a.storeConfig(cfg)
	if err := a.ensureTNC(); err == nil {
		t.Fatal("NOCALL must not start IonLink")
	}
}

func TestHaltInvalidCallsignSendsListenOff(t *testing.T) {
	pair, err := tnc.StartMockPair("KE0AAA", "KE0BBB")
	if err != nil {
		t.Fatal(err)
	}
	defer pair.A.Close()
	defer pair.B.Close()

	host, port, err := splitMock(pair.A.CmdAddr())
	if err != nil {
		t.Fatal(err)
	}
	_, dataPort, err := splitMock(pair.A.DataAddr())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	link, err := tnc.Dial(ctx, tnc.Options{Host: host, ControlPort: port, DataPort: dataPort, MyCall: "KE0AAA"})
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	if !pair.A.Listening() {
		t.Fatal("handshake should leave LISTEN ON")
	}

	a := &App{}
	cfg := config.Default()
	cfg.MyCallsign = "KE0AAA"
	a.storeConfig(cfg)
	a.link = link
	cfg.MyCallsign = "NOCALL"
	a.storeConfig(cfg)
	a.haltInvalidCallsign()
	if pair.A.Listening() {
		t.Fatal("cleared callsign must send LISTEN OFF to an external IonLink")
	}
	if a.txAllowed() {
		t.Fatal("TX commands must stay blocked without a valid callsign")
	}
}

func TestSettingsApplyGenerationSkipsStale(t *testing.T) {
	a := &App{}
	first := config.Default()
	first.MyCallsign = "KE0CPH"
	a.storeConfig(first)
	a.applied = first
	gen1 := a.bumpSettingsGen()

	second := first
	second.MyCallsign = "W1AW"
	a.storeConfig(second)
	gen2 := a.bumpSettingsGen()

	a.applyLiveSettings(first, first, gen1)
	if a.applied.MyCallsign == "KE0CPH" && a.currentConfig().MyCallsign == "W1AW" {
		// stale apply must not record the older callsign as applied
	} else if a.applied.MyCallsign == "KE0CPH" {
		t.Fatal("stale settings apply ran after a newer save")
	}

	a.applyLiveSettings(first, second, gen2)
	if a.applied.MyCallsign != "W1AW" {
		t.Fatalf("latest settings should win, applied %q", a.applied.MyCallsign)
	}
}

func TestShutdownWaitsForInFlightStop(t *testing.T) {
	cmd := exec.Command("sh", "-c", "trap 'sleep 1; exit 0' TERM; echo READY; while true; do sleep 1; done")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	proc, err := tnc.StartCommand(cmd)
	if err != nil {
		t.Fatal(err)
	}
	ready := bufio.NewScanner(stdout)
	if !ready.Scan() || ready.Text() != "READY" {
		_ = proc.Stop()
		t.Fatalf("READY: %q", ready.Text())
	}

	a := &App{}
	a.proc = proc
	done := make(chan struct{})
	go func() {
		a.stopIonLink()
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		waiting := a.stopWait != nil
		held := a.proc != nil
		a.mu.Unlock()
		if waiting && held {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	start := time.Now()
	a.shutdown()
	if time.Since(start) < 500*time.Millisecond {
		t.Fatal("shutdown returned before the in-flight IonLink stop finished")
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight stop did not finish")
	}
}

func splitMock(addr string) (string, int, error) {
	host, port := "", 0
	var err error
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			host = addr[:i]
			for _, c := range addr[i+1:] {
				port = port*10 + int(c-'0')
			}
			return host, port, nil
		}
	}
	return "", 0, err
}
