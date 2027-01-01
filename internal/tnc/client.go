package tnc

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultHost        = "127.0.0.1"
	DefaultControlPort = 8300
	DefaultDataPort    = 8301

	defaultDialTimeout    = 5 * time.Second
	defaultCommandTimeout = 5 * time.Second
	defaultConnectTimeout = 60 * time.Second
)

var (
	ErrClosed       = errors.New("tnc: connection closed")
	ErrTimeout      = errors.New("tnc: timeout")
	ErrDisconnected = errors.New("tnc: disconnected")
	ErrNotConnected = errors.New("tnc: not connected")
)

// Options configures a real IonLink TCP client.
type Options struct {
	Host           string
	ControlPort    int
	DataPort       int
	MyCall         string
	Bandwidth      int
	DialTimeout    time.Duration
	CommandTimeout time.Duration
	ConnectTimeout time.Duration
	Reconnect      bool
}

// Client is a live IonLink command/data TCP client.
type Client struct {
	opts Options

	mu         sync.Mutex
	writeMu    sync.Mutex
	cmd        net.Conn
	data       net.Conn
	closed     bool
	pending    chan cmdResult
	pendingCmd string
	calling    bool
	myCall     string

	telem Telemetry

	events chan Event

	connectMu sync.Mutex
	waiting   bool
	gotPeer   string
	gotDisc   bool
	connectCh chan connectResult

	readerDone   chan struct{}
	reconnecting bool
}

type cmdResult struct {
	line string
	err  error
}

type connectResult struct {
	peer string
	err  error
}

// Dial opens the IonLink command and data ports and performs the host handshake.
func Dial(ctx context.Context, opt Options) (*Client, error) {
	opt = opt.normalized()
	c := &Client{
		opts:      opt,
		myCall:    strings.ToUpper(strings.TrimSpace(opt.MyCall)),
		events:    make(chan Event, 64),
		connectCh: make(chan connectResult, 1),
		telem:     Telemetry{State: StateDisc},
	}
	if err := c.openPorts(ctx); err != nil {
		return nil, err
	}
	if err := c.handshake(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

func (o Options) normalized() Options {
	o.Host = strings.TrimSpace(o.Host)
	if o.Host == "" {
		o.Host = DefaultHost
	}
	if o.ControlPort <= 0 {
		o.ControlPort = DefaultControlPort
	}
	if o.DataPort <= 0 {
		o.DataPort = o.ControlPort + 1
	}
	if o.Bandwidth == 0 {
		o.Bandwidth = 2300
	}
	if o.DialTimeout <= 0 {
		o.DialTimeout = defaultDialTimeout
	}
	if o.CommandTimeout <= 0 {
		o.CommandTimeout = defaultCommandTimeout
	}
	if o.ConnectTimeout <= 0 {
		o.ConnectTimeout = defaultConnectTimeout
	}
	return o
}

func (c *Client) controlAddr() string {
	return net.JoinHostPort(c.opts.Host, strconv.Itoa(c.opts.ControlPort))
}

func (c *Client) dataAddr() string {
	return net.JoinHostPort(c.opts.Host, strconv.Itoa(c.opts.DataPort))
}

func (c *Client) openPorts(ctx context.Context) error {
	d := net.Dialer{Timeout: c.opts.DialTimeout}
	cmd, err := d.DialContext(ctx, "tcp", c.controlAddr())
	if err != nil {
		return fmt.Errorf("ionlink control port %s: %w", c.controlAddr(), err)
	}
	data, err := d.DialContext(ctx, "tcp", c.dataAddr())
	if err != nil {
		_ = cmd.Close()
		return fmt.Errorf("ionlink data port %s: %w", c.dataAddr(), err)
	}
	c.mu.Lock()
	c.cmd = cmd
	c.data = data
	c.readerDone = make(chan struct{})
	c.mu.Unlock()
	go c.readLoop()
	return nil
}

func (c *Client) handshake(ctx context.Context) error {
	if _, err := c.Version(ctx); err != nil {
		return err
	}
	if c.myCall != "" {
		if !ValidCallsign(c.myCall) {
			return fmt.Errorf("tnc: invalid MYCALL %q", c.myCall)
		}
		if err := c.commandOK(ctx, "MYCALL "+c.myCall); err != nil {
			return err
		}
	}
	bw := "BW2300"
	if c.opts.Bandwidth == 500 {
		bw = "BW500"
	}
	if err := c.commandOK(ctx, bw); err != nil {
		return err
	}
	if err := c.commandOK(ctx, "LISTEN ON"); err != nil {
		return err
	}
	if err := c.commandOK(ctx, "APPSIG ON"); err != nil {
		return err
	}
	c.queryTelemetry(ctx)
	return nil
}

func (c *Client) queryTelemetry(ctx context.Context) {
	for _, q := range []string{"BUFFER", "GEAR", "SNR"} {
		line, err := c.command(ctx, q)
		if err != nil {
			continue
		}
		if ev, ok := ParseLine(line); ok {
			c.mu.Lock()
			mergeTelemetry(&c.telem, ev.Telemetry)
			c.mu.Unlock()
		}
	}
}

// SetListen turns inbound CONNECT acceptance on or off.
func (c *Client) SetListen(ctx context.Context, on bool) error {
	if on {
		return c.commandOK(ctx, "LISTEN ON")
	}
	return c.commandOK(ctx, "LISTEN OFF")
}

// MyCall returns the local station callsign.
func (c *Client) MyCall() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.myCall
}

// SetMyCall sends MYCALL and stores the new local callsign.
func (c *Client) SetMyCall(ctx context.Context, call string) error {
	call = strings.ToUpper(strings.TrimSpace(call))
	if !ValidCallsign(call) {
		return fmt.Errorf("tnc: invalid MYCALL %q", call)
	}
	if err := c.commandOK(ctx, "MYCALL "+call); err != nil {
		return err
	}
	c.mu.Lock()
	c.myCall = call
	c.mu.Unlock()
	return nil
}

// Version queries VERSION.
func (c *Client) Version(ctx context.Context) (string, error) {
	line, err := c.command(ctx, "VERSION")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(line)
	if len(fields) < 2 || !strings.EqualFold(fields[0], "VERSION") {
		return "", fmt.Errorf("ionlink VERSION: unexpected reply %q", line)
	}
	return fields[1], nil
}

// ConnectRF starts an ARQ session to dest. dest may be a bare callsign.
func (c *Client) ConnectRF(ctx context.Context, dest string) error {
	dest = strings.ToUpper(strings.TrimSpace(dest))
	my := c.MyCall()
	if !ValidCallsign(my) {
		return fmt.Errorf("tnc: MYCALL is required")
	}
	if !ValidCallsign(dest) {
		return fmt.Errorf("tnc: invalid destination callsign %q", dest)
	}

	select {
	case <-c.connectCh:
	default:
	}

	c.connectMu.Lock()
	c.waiting = true
	c.gotPeer = ""
	c.gotDisc = false
	c.connectMu.Unlock()

	c.mu.Lock()
	c.calling = true
	c.telem.State = StateCalling
	c.mu.Unlock()
	c.emit(Event{Kind: EventTelemetry, Line: "STATE CALLING", Telemetry: Telemetry{State: StateCalling}})

	if err := c.commandOK(ctx, "CONNECT "+my+" "+dest); err != nil {
		c.connectMu.Lock()
		c.waiting = false
		c.connectMu.Unlock()
		c.mu.Lock()
		c.calling = false
		c.mu.Unlock()
		return err
	}

	timeout := c.opts.ConnectTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if remain := time.Until(deadline); remain > 0 && remain < timeout {
			timeout = remain
		}
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case res := <-c.connectCh:
		c.connectMu.Lock()
		c.waiting = false
		c.connectMu.Unlock()
		c.mu.Lock()
		c.calling = false
		c.mu.Unlock()
		return res.err
	case <-ctx.Done():
		c.connectMu.Lock()
		c.waiting = false
		c.connectMu.Unlock()
		_ = c.commandOK(context.Background(), "ABORT")
		return ctx.Err()
	case <-timer.C:
		c.connectMu.Lock()
		c.waiting = false
		c.connectMu.Unlock()
		_ = c.commandOK(context.Background(), "ABORT")
		return fmt.Errorf("%w waiting for CONNECTED", ErrTimeout)
	case <-c.readerDone:
		return ErrClosed
	}
}

// DisconnectRF requests orderly teardown.
func (c *Client) DisconnectRF(ctx context.Context) error {
	return c.commandOK(ctx, "DISCONNECT")
}

// Over is a no-op on today's IonLink. OVER is not a host command; the modem
// yields the turn when the TX queue drains.
func (c *Client) Over(ctx context.Context) error {
	return nil
}

// Break is a no-op on today's IonLink. BREAK is not a host command; queued
// IRS payload is sent when the modem takes the turn.
func (c *Client) Break(ctx context.Context) error {
	return nil
}

// Write sends payload bytes on the data port.
func (c *Client) Write(p []byte) (int, error) {
	c.mu.Lock()
	data := c.data
	closed := c.closed
	c.mu.Unlock()
	if closed || data == nil {
		return 0, ErrClosed
	}
	n, err := data.Write(p)
	if err == nil && n > 0 {
		c.mu.Lock()
		if c.telem.State == StateConnected && c.telem.Role != RoleISS {
			c.telem.Role = RoleISS
		}
		c.mu.Unlock()
	}
	return n, err
}

// Read receives payload bytes from the data port.
func (c *Client) Read(p []byte) (int, error) {
	c.mu.Lock()
	data := c.data
	closed := c.closed
	c.mu.Unlock()
	if closed || data == nil {
		return 0, ErrClosed
	}
	n, err := data.Read(p)
	if n > 0 {
		c.mu.Lock()
		if c.telem.State == StateConnected {
			c.telem.Role = RoleIRS
		}
		c.mu.Unlock()
	}
	return n, err
}

// Events returns asynchronous TNC notifications.
func (c *Client) Events() <-chan Event { return c.events }

// Snapshot returns the latest telemetry.
func (c *Client) Snapshot() Telemetry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.telem
}

// Close closes both TCP ports.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	cmd := c.cmd
	data := c.data
	pending := c.pending
	c.pending = nil
	c.pendingCmd = ""
	c.mu.Unlock()

	if pending != nil {
		select {
		case pending <- cmdResult{err: ErrClosed}:
		default:
		}
	}
	c.notifyConnect(connectResult{err: ErrClosed})

	var err error
	if data != nil {
		err = data.Close()
	}
	if cmd != nil {
		if cerr := cmd.Close(); err == nil {
			err = cerr
		}
	}
	return err
}

func (c *Client) commandOK(ctx context.Context, line string) error {
	resp, err := c.command(ctx, line)
	if err != nil {
		return err
	}
	if resp != "OK" {
		return fmt.Errorf("ionlink %s: unexpected reply %q", line, resp)
	}
	return nil
}

func (c *Client) command(ctx context.Context, line string) (string, error) {
	c.mu.Lock()
	if c.closed || c.cmd == nil {
		c.mu.Unlock()
		return "", ErrClosed
	}
	if c.pending != nil {
		c.mu.Unlock()
		return "", fmt.Errorf("tnc: command already in flight")
	}
	ch := make(chan cmdResult, 1)
	c.pending = ch
	c.pendingCmd = commandVerb(line)
	cmd := c.cmd
	timeout := c.opts.CommandTimeout
	c.mu.Unlock()

	c.writeMu.Lock()
	_, err := io.WriteString(cmd, line+"\r")
	c.writeMu.Unlock()
	if err != nil {
		c.clearPending(ch)
		return "", fmt.Errorf("ionlink write %s: %w", line, err)
	}

	if deadline, ok := ctx.Deadline(); ok {
		if remain := time.Until(deadline); remain > 0 && remain < timeout {
			timeout = remain
		}
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case res := <-ch:
			if res.err != nil {
				c.clearPending(ch)
				return "", res.err
			}
			c.clearPending(ch)
			upper := strings.ToUpper(res.line)
			if strings.HasPrefix(upper, "ERR ") {
				return "", fmt.Errorf("ionlink %s: %s", line, res.line)
			}
			return res.line, nil
		case <-ctx.Done():
			c.clearPending(ch)
			return "", ctx.Err()
		case <-timer.C:
			c.clearPending(ch)
			return "", fmt.Errorf("%w waiting for reply to %s", ErrTimeout, line)
		case <-c.readerDoneLocked():
			c.clearPending(ch)
			return "", ErrClosed
		}
	}
}

func commandVerb(line string) string {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToUpper(fields[0])
}

// replyMatchesCommand reports whether line is the reply to the in-flight
// command. Unsolicited PTT, GEAR, SNR, BUFFER, and other status lines are
// never treated as a reply unless that query is the command that was sent.
func replyMatchesCommand(cmd, line string) bool {
	cmd = commandVerb(cmd)
	upper := strings.ToUpper(strings.TrimSpace(line))
	if cmd == "" || upper == "" {
		return false
	}
	if upper == "OK" || strings.HasPrefix(upper, "ERR ") {
		return true
	}
	switch cmd {
	case "VERSION":
		return strings.HasPrefix(upper, "VERSION ")
	case "GEAR":
		return strings.HasPrefix(upper, "GEAR ")
	case "SNR":
		return strings.HasPrefix(upper, "SNR ") || strings.HasPrefix(upper, "SN ")
	case "BUFFER":
		return strings.HasPrefix(upper, "BUFFER ")
	case "PTT":
		return strings.HasPrefix(upper, "PTT ")
	case "PTTMODE":
		return strings.HasPrefix(upper, "PTTMODE")
	case "STATE":
		return strings.HasPrefix(upper, "STATE ")
	default:
		return false
	}
}

func (c *Client) readerDoneLocked() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.readerDone
}

func (c *Client) clearPending(ch chan cmdResult) {
	c.mu.Lock()
	if c.pending == ch {
		c.pending = nil
		c.pendingCmd = ""
	}
	c.mu.Unlock()
}

func (c *Client) readLoop() {
	c.mu.Lock()
	cmd := c.cmd
	done := c.readerDone
	c.mu.Unlock()
	defer close(done)

	rd := bufio.NewReader(cmd)
	for {
		line, err := readLine(rd)
		if err != nil {
			c.failPending(err)
			c.notifyConnect(connectResult{err: ErrClosed})
			c.emit(Event{Kind: EventError, Err: err, Line: err.Error()})
			if c.opts.Reconnect {
				go c.reconnect()
			}
			return
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		c.handleLine(line)
	}
}

func (c *Client) handleLine(line string) {
	c.mu.Lock()
	pendingCmd := c.pendingCmd
	pending := c.pending != nil
	c.mu.Unlock()
	if pending && replyMatchesCommand(pendingCmd, line) {
		c.deliverReply(line)
		upper := strings.ToUpper(line)
		if upper == "OK" || strings.HasPrefix(upper, "VERSION ") || strings.HasPrefix(upper, "ERR ") {
			return
		}
	}

	ev, ok := ParseLine(line)
	if !ok {
		return
	}
	c.mu.Lock()
	calling := c.calling
	my := c.myCall
	if ev.Kind == EventConnected {
		peer := ev.Telemetry.Peer
		if peer == my {
			// IonLink answerer currently reports CONNECTED <mycall>.
			peer = c.telem.Peer
		}
		if peer == "" {
			peer = ev.Telemetry.Peer
		}
		ev.Telemetry.Peer = peer
		ev.Telemetry.State = StateConnected
		if calling {
			ev.Telemetry.Role = RoleISS
		} else {
			ev.Telemetry.Role = RoleIRS
		}
	}
	mergeTelemetry(&c.telem, ev.Telemetry)
	if ev.Kind == EventDisconnected {
		c.telem.State = StateDisc
		c.telem.Role = RoleNone
		c.calling = false
	}
	snap := c.telem
	c.mu.Unlock()

	ev.Telemetry = snap
	c.emit(ev)

	if ev.Kind == EventConnected {
		c.noteConnected(snap.Peer)
	}
	if ev.Kind == EventDisconnected {
		c.noteDisconnected()
	}
}

func (c *Client) deliverReply(line string) {
	c.mu.Lock()
	ch := c.pending
	c.mu.Unlock()
	if ch == nil {
		c.emit(Event{Kind: EventLog, Line: "Unexpected TNC reply: " + line})
		return
	}
	select {
	case ch <- cmdResult{line: line}:
	default:
	}
}

func (c *Client) failPending(err error) {
	c.mu.Lock()
	ch := c.pending
	c.pending = nil
	c.pendingCmd = ""
	c.mu.Unlock()
	if ch != nil {
		select {
		case ch <- cmdResult{err: err}:
		default:
		}
	}
}

func (c *Client) noteConnected(peer string) {
	c.connectMu.Lock()
	c.gotPeer = peer
	waiting := c.waiting
	c.connectMu.Unlock()
	if waiting {
		c.notifyConnect(connectResult{peer: peer})
	}
}

func (c *Client) noteDisconnected() {
	c.connectMu.Lock()
	c.gotDisc = true
	waiting := c.waiting
	c.connectMu.Unlock()
	if waiting {
		c.notifyConnect(connectResult{err: ErrDisconnected})
	}
}

func (c *Client) notifyConnect(res connectResult) {
	select {
	case c.connectCh <- res:
	default:
	}
}

func (c *Client) emit(ev Event) {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return
	}
	select {
	case c.events <- ev:
	default:
	}
}

func (c *Client) reconnect() {
	c.mu.Lock()
	if c.closed || c.reconnecting {
		c.mu.Unlock()
		return
	}
	c.reconnecting = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.reconnecting = false
		c.mu.Unlock()
	}()

	backoff := 500 * time.Millisecond
	for {
		c.mu.Lock()
		closed := c.closed
		c.mu.Unlock()
		if closed {
			return
		}
		c.emit(Event{Kind: EventLog, Line: "Reconnecting to IonLink TNC"})
		ctx, cancel := context.WithTimeout(context.Background(), c.opts.DialTimeout)
		err := c.openPorts(ctx)
		cancel()
		if err == nil {
			hs, hcancel := context.WithTimeout(context.Background(), 8*time.Second)
			err = c.handshake(hs)
			hcancel()
			if err == nil {
				c.emit(Event{Kind: EventLog, Line: "Reconnected to IonLink TNC"})
				return
			}
		}
		c.emit(Event{Kind: EventError, Err: err, Line: fmt.Sprintf("TNC reconnect failed: %v", err)})
		time.Sleep(backoff)
		if backoff < 8*time.Second {
			backoff *= 2
		}
	}
}

func readLine(rd *bufio.Reader) (string, error) {
	var b strings.Builder
	for {
		ch, err := rd.ReadByte()
		if err != nil {
			if b.Len() > 0 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
				return b.String(), nil
			}
			return "", err
		}
		if ch == '\n' {
			return b.String(), nil
		}
		if ch == '\r' {
			if rd.Buffered() > 0 {
				next, err := rd.ReadByte()
				if err == nil && next != '\n' {
					_ = rd.UnreadByte()
				}
			}
			return b.String(), nil
		}
		b.WriteByte(ch)
	}
}
