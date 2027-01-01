package ui

import (
	"sync"
	"testing"

	"github.com/e14tech/ionchat/internal/config"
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
