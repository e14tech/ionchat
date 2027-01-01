package tnc

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestProcessStopWaitsForSIGTERM(t *testing.T) {
	old := ionLinkStopWait
	ionLinkStopWait = 6 * time.Second
	defer func() { ionLinkStopWait = old }()

	cmd := exec.Command("sh", "-c", "trap 'sleep 4; exit 0' TERM; echo READY; while true; do sleep 1; done")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	applySysProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready := bufio.NewScanner(stdout)
	if !ready.Scan() || ready.Text() != "READY" {
		_ = cmd.Process.Kill()
		t.Fatalf("child did not report READY after installing the SIGTERM trap: %q", ready.Text())
	}

	p := &Process{cmd: cmd, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		p.exited = true
		p.err = err
		p.mu.Unlock()
		close(p.done)
	}()

	start := time.Now()
	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	if elapsed < 3*time.Second {
		t.Fatalf("Stop returned after %s; IonLink needs time to send its station ID", elapsed)
	}
	if elapsed > 6*time.Second {
		t.Fatalf("Stop waited too long: %s", elapsed)
	}
}

func TestStartIonLinkHonorsCancel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ionlink")
	script := "#!/bin/sh\ntrap 'exit 0' TERM\necho READY\nwhile true; do sleep 1; done\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	old := ionLinkStopWait
	ionLinkStopWait = 2 * time.Second
	defer func() { ionLinkStopWait = old }()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := StartIonLink(ctx, LaunchOptions{Path: path, Call: "KE0AAA", Port: 59991})
		done <- err
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if processNamedRunning(path) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled start should fail")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled start did not return")
	}
}

func processNamedRunning(path string) bool {
	cmd := exec.Command("pgrep", "-f", path)
	return cmd.Run() == nil
}
