package tnc

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
)

// MockTNC is a TCP IonLink stand-in with command and data ports.
type MockTNC struct {
	st     *station
	cmdLn  net.Listener
	dataLn net.Listener

	mu       sync.Mutex
	cmdConn  net.Conn
	dataConn net.Conn
	closed   bool
}

// MockPair is two TCP mock TNCs joined by an in-memory RF fabric.
type MockPair struct {
	Fabric *Fabric
	A      *MockTNC
	B      *MockTNC
}

// StartMockPair listens on ephemeral localhost ports for two stations.
func StartMockPair(callA, callB string) (*MockPair, error) {
	fab, memA, memB := NewFabric(callA, callB)
	a, err := startMockTNC(memA.st)
	if err != nil {
		return nil, err
	}
	b, err := startMockTNC(memB.st)
	if err != nil {
		_ = a.Close()
		return nil, err
	}
	return &MockPair{Fabric: fab, A: a, B: b}, nil
}

func startMockTNC(st *station) (*MockTNC, error) {
	cmdLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	dataLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = cmdLn.Close()
		return nil, err
	}
	m := &MockTNC{st: st, cmdLn: cmdLn, dataLn: dataLn}
	go m.serveCmd()
	go m.serveData()
	go m.pumpEvents()
	go m.pumpRX()
	return m, nil
}

// Listening reports whether the mock currently accepts inbound CONNECT.
func (m *MockTNC) Listening() bool {
	m.st.fab.mu.Lock()
	defer m.st.fab.mu.Unlock()
	return m.st.listen
}

// CmdAddr is the mock command-port address.
func (m *MockTNC) CmdAddr() string { return m.cmdLn.Addr().String() }

// DataAddr is the mock data-port address.
func (m *MockTNC) DataAddr() string { return m.dataLn.Addr().String() }

// Close shuts down the mock listeners.
func (m *MockTNC) Close() error {
	m.mu.Lock()
	m.closed = true
	cmd := m.cmdConn
	data := m.dataConn
	m.mu.Unlock()
	if cmd != nil {
		_ = cmd.Close()
	}
	if data != nil {
		_ = data.Close()
	}
	_ = m.cmdLn.Close()
	_ = m.dataLn.Close()
	_ = m.st.close()
	return nil
}

func (m *MockTNC) serveCmd() {
	for {
		c, err := m.cmdLn.Accept()
		if err != nil {
			return
		}
		m.mu.Lock()
		m.cmdConn = c
		m.mu.Unlock()
		go m.handleCmd(c)
	}
}

func (m *MockTNC) serveData() {
	for {
		c, err := m.dataLn.Accept()
		if err != nil {
			return
		}
		m.mu.Lock()
		m.dataConn = c
		m.mu.Unlock()
		go m.handleData(c)
	}
}

func (m *MockTNC) handleCmd(c net.Conn) {
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Split(scanCRLF)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		resp := m.exec(line)
		if resp != "" {
			_, _ = fmt.Fprintf(c, "%s\r", resp)
		}
	}
}

func (m *MockTNC) handleData(c net.Conn) {
	defer c.Close()
	buf := make([]byte, 2048)
	for {
		n, err := c.Read(buf)
		if n > 0 {
			if _, werr := m.st.write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (m *MockTNC) pumpRX() {
	buf := make([]byte, 2048)
	for {
		n, err := m.st.rx.Read(buf)
		if n > 0 {
			m.mu.Lock()
			c := m.dataConn
			m.mu.Unlock()
			if c != nil {
				if _, werr := c.Write(buf[:n]); werr != nil {
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (m *MockTNC) pumpEvents() {
	for ev := range m.st.events {
		line := ev.Line
		if line == "" {
			continue
		}
		m.notify(line)
		if ev.Kind == EventConnected {
			m.notify(string(ev.Telemetry.Role))
			m.notify("SNR 12.0")
			m.notify("GEAR 3")
		}
	}
}

func (m *MockTNC) notify(line string) {
	m.mu.Lock()
	c := m.cmdConn
	m.mu.Unlock()
	if c != nil {
		_, _ = fmt.Fprintf(c, "%s\r", line)
	}
}

func (m *MockTNC) exec(line string) string {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	cmd := strings.ToUpper(fields[0])
	switch cmd {
	case "VERSION":
		return "VERSION 0.5.0"
	case "MYCALL":
		if len(fields) < 2 {
			return "ERR MYCALL"
		}
		m.st.fab.mu.Lock()
		m.st.call = strings.ToUpper(fields[1])
		m.st.fab.mu.Unlock()
		return "OK"
	case "BW500", "BW2300", "COMP", "APPSIG":
		return "OK"
	case "LISTEN":
		if len(fields) < 2 {
			return "ERR LISTEN"
		}
		m.st.fab.mu.Lock()
		m.st.listen = strings.ToUpper(fields[1]) == "ON"
		m.st.fab.mu.Unlock()
		return "OK"
	case "CONNECT":
		dest := ""
		switch len(fields) {
		case 2:
			dest = fields[1]
		case 3:
			dest = fields[2]
			m.st.fab.mu.Lock()
			m.st.call = strings.ToUpper(fields[1])
			m.st.fab.mu.Unlock()
		default:
			return "ERR CONNECT"
		}
		go func() {
			if err := m.st.connect(context.Background(), dest); err != nil {
				m.notify("DISCONNECTED")
			}
		}()
		return "OK"
	case "DISCONNECT", "ABORT":
		_ = m.st.disconnect()
		return "OK"
	case "OVER":
		_ = m.st.over()
		return "OK"
	case "BREAK":
		_ = m.st.brk()
		return "OK"
	case "PING":
		return "OK"
	case "BUFFER":
		return "BUFFER 0"
	case "GEAR":
		return fmt.Sprintf("GEAR %d", m.st.gear)
	case "SNR":
		return fmt.Sprintf("SNR %.1f", m.st.snr)
	case "PTT":
		if len(fields) < 2 {
			return "ERR PTT"
		}
		if strings.ToUpper(fields[1]) == "ON" {
			return "PTT ON"
		}
		return "PTT OFF"
	case "STATE":
		snap := m.st.snapshot()
		if snap.Role != RoleNone {
			return "STATE " + string(snap.Role)
		}
		return "STATE " + string(snap.State)
	default:
		return "ERR UNKNOWN"
	}
}

func scanCRLF(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	for i, b := range data {
		if b == '\n' || b == '\r' {
			adv := i + 1
			if b == '\r' && adv < len(data) && data[adv] == '\n' {
				adv++
			}
			return adv, data[:i], nil
		}
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// Drain reads leftover bytes; used by tests.
func Drain(r io.Reader) string {
	b, _ := io.ReadAll(r)
	return string(b)
}
