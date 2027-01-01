package tnc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrInUse is reported when the TNC port is already taken or another
// IonLink process (for example HamMail's) is already running.
var ErrInUse = errors.New("IonLink is already in use")

// LaunchOptions are the IonLink CLI flags derived from settings.
type LaunchOptions struct {
	Path       string
	Call       string
	InDev      string
	OutDev     string
	Bandwidth  int
	Port       int
	PTTMode    string
	XMLRPCURL  string
	SerialPort string
	PTTLead    time.Duration
	PTTTail    time.Duration
}

// LaunchArgs builds the IonLink argument list from settings.
// Only flags that exist on today's ionlink binary are emitted.
func LaunchArgs(opt LaunchOptions) []string {
	opt = opt.normalized()
	args := []string{
		"--call", opt.Call,
		"--in-dev", opt.InDev,
		"--out-dev", opt.OutDev,
		"--bw", strconv.Itoa(opt.Bandwidth),
		"--port", strconv.Itoa(opt.Port),
		"--ptt-mode", opt.PTTMode,
	}
	switch opt.PTTMode {
	case "xmlrpc":
		args = append(args, "--xmlrpc-url", opt.XMLRPCURL)
	case "serial":
		args = append(args, "--serial-port", opt.SerialPort)
		args = append(args, "--ptt-lead", opt.PTTLead.String())
		args = append(args, "--ptt-tail", opt.PTTTail.String())
	}
	return args
}

func (o LaunchOptions) normalized() LaunchOptions {
	o.Path = strings.TrimSpace(o.Path)
	if o.Path == "" {
		o.Path = DefaultIonLinkPath()
	}
	o.Call = strings.ToUpper(strings.TrimSpace(o.Call))
	o.InDev = strings.TrimSpace(o.InDev)
	if o.InDev == "" {
		o.InDev = "default"
	}
	o.OutDev = strings.TrimSpace(o.OutDev)
	if o.OutDev == "" {
		o.OutDev = "default"
	}
	if o.Bandwidth != 500 {
		o.Bandwidth = 2300
	}
	if o.Port <= 0 {
		o.Port = DefaultControlPort
	}
	o.PTTMode = strings.ToLower(strings.TrimSpace(o.PTTMode))
	switch o.PTTMode {
	case "flrig":
		o.PTTMode = "xmlrpc"
	case "none", "vox", "xmlrpc", "serial":
	default:
		o.PTTMode = "vox"
	}
	o.XMLRPCURL = strings.TrimSpace(o.XMLRPCURL)
	if o.XMLRPCURL == "" {
		o.XMLRPCURL = "http://127.0.0.1:12345"
	}
	o.SerialPort = strings.TrimSpace(o.SerialPort)
	if o.PTTLead <= 0 {
		o.PTTLead = 80 * time.Millisecond
	}
	if o.PTTTail <= 0 {
		o.PTTTail = 50 * time.Millisecond
	}
	return o
}

// DefaultIonLinkPath returns the bundled ionlink next to this executable,
// then ionlink on PATH, then the bare program name.
func DefaultIonLinkPath() string {
	name := "ionlink"
	if runtime.GOOS == "windows" {
		name = "ionlink.exe"
	}
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), name)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return name
}

// PortInUse reports whether a TCP listener already accepts connections
// on host:port.
func PortInUse(host string, port int) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		host = DefaultHost
	}
	if port <= 0 {
		port = DefaultControlPort
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// StartCommand starts cmd as a tracked child process.
func StartCommand(cmd *exec.Cmd) (*Process, error) {
	if cmd == nil {
		return nil, fmt.Errorf("tnc: missing command")
	}
	applySysProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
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
	return p, nil
}

// Process is a launched IonLink child.
type Process struct {
	cmd    *exec.Cmd
	stderr *bytes.Buffer
	done   chan struct{}

	mu     sync.Mutex
	exited bool
	err    error
}

// StartIonLink launches IonLink with the given settings. If the TNC
// port is already taken, it returns ErrInUse and does not start a child.
// IonLink today waits for SIGINT/SIGTERM and does not exit when stdin
// closes, so the child is placed in its own process group and, on Linux,
// asked to die with the parent.
func StartIonLink(ctx context.Context, opt LaunchOptions) (*Process, error) {
	opt = opt.normalized()
	if opt.Call == "" {
		return nil, fmt.Errorf("tnc: callsign is required to start IonLink")
	}
	if PortInUse(DefaultHost, opt.Port) || PortInUse(DefaultHost, opt.Port+1) {
		return nil, ErrInUse
	}
	cmd := exec.Command(opt.Path, LaunchArgs(opt)...)
	var stderr bytes.Buffer
	cmd.Stdout = &stderr
	cmd.Stderr = &stderr
	applySysProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start IonLink: %w", err)
	}
	p := &Process{cmd: cmd, stderr: &stderr, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		p.exited = true
		p.err = err
		p.mu.Unlock()
		close(p.done)
	}()

	deadline := time.Now().Add(8 * time.Second)
	if ctx != nil {
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
	}
	for time.Now().Before(deadline) {
		if PortInUse(DefaultHost, opt.Port) {
			return p, nil
		}
		var done <-chan struct{}
		if ctx != nil {
			done = ctx.Done()
		}
		select {
		case <-p.done:
			p.mu.Lock()
			err := p.err
			p.mu.Unlock()
			msg := strings.TrimSpace(stderr.String())
			if looksInUse(msg) {
				return nil, ErrInUse
			}
			if msg != "" {
				return nil, fmt.Errorf("IonLink exited: %s", msg)
			}
			if err != nil {
				return nil, fmt.Errorf("IonLink exited: %w", err)
			}
			return nil, fmt.Errorf("IonLink exited before the TNC port opened")
		case <-done:
			_ = p.Stop()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	msg := strings.TrimSpace(stderr.String())
	_ = p.Stop()
	if looksInUse(msg) {
		return nil, ErrInUse
	}
	if msg != "" {
		return nil, fmt.Errorf("IonLink did not open the TNC port: %s", msg)
	}
	return nil, fmt.Errorf("IonLink did not open the TNC port")
}

func looksInUse(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "address already in use") ||
		strings.Contains(lower, "only one usage of each socket address")
}

// ionLinkStopWait is how long IonChat waits after SIGTERM so IonLink can
// send its final station ID. Tests may shorten this.
var ionLinkStopWait = 30 * time.Second

// Stop asks IonLink to shut down cleanly, then kills the process group
// if it is still running after the station-ID wait.
func (p *Process) Stop() error {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return nil
	}
	p.mu.Lock()
	exited := p.exited
	p.mu.Unlock()
	if exited {
		return nil
	}
	terminateProcess(p.cmd)
	select {
	case <-p.done:
		return nil
	case <-time.After(ionLinkStopWait):
		killProcess(p.cmd)
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
		}
		return nil
	}
}
