// Package session manages half-duplex ionchat turns, queues, typing, keepalive,
// and binary attachment streaming over an IonLink data link.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/e14tech/ionchat/internal/proto"
	"github.com/e14tech/ionchat/internal/tnc"
)

const (
	EventText         = "text"
	EventTyping       = "typing"
	EventIdle         = "idle"
	EventFileStart    = "file_start"
	EventFileProgress = "file_progress"
	EventFileDone     = "file_done"
	EventFileError    = "file_error"
	EventSystem       = "system"
	EventTelemetry    = "telemetry"
	EventError        = "error"
)

// Event is a UI-facing session notification.
type Event struct {
	Kind      string
	From      string
	Text      string
	UnixMilli int64
	Typing    bool
	FileName  string
	FilePath  string
	FileID    string
	Sent      int64
	Total     int64
	Incoming  bool
	Telemetry tnc.Telemetry
	Err       error
}

// Options configures a chat session.
type Options struct {
	Link           tnc.Link
	MyCall         string
	DownloadsDir   string
	Keepalive      time.Duration
	TypingInterval time.Duration
	TypingTimeout  time.Duration
	Now            func() time.Time
}

type outbound struct {
	kind string
	text string
	path string
}

type incomingFile struct {
	id     [proto.IDSize]byte
	name   string
	size   uint64
	want   [proto.HashSize]byte
	path   string
	file   *os.File
	got    uint64
	hasher hash.Hash
}

// Session is one local chat endpoint.
type Session struct {
	opts Options
	link tnc.Link

	mu       sync.Mutex
	closed   bool
	started  bool
	txOff    bool
	queue    []outbound
	sending  bool
	typing   proto.TypingGate
	watch    proto.TypingWatch
	lastTX   time.Time
	incoming *incomingFile
	acks     map[string]chan proto.FileAck

	events chan Event
	stop   chan struct{}
	wg     sync.WaitGroup
}

// New creates a session bound to link. Call Start to run I/O loops.
func New(opt Options) *Session {
	if opt.Keepalive <= 0 {
		opt.Keepalive = 30 * time.Second
	}
	if opt.TypingInterval <= 0 {
		opt.TypingInterval = proto.TypingInterval
	}
	if opt.TypingTimeout <= 0 {
		opt.TypingTimeout = proto.TypingTimeout
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.DownloadsDir == "" {
		opt.DownloadsDir = os.TempDir()
	}
	return &Session{
		opts:   opt,
		link:   opt.Link,
		events: make(chan Event, 64),
		stop:   make(chan struct{}),
		acks:   make(map[string]chan proto.FileAck),
		typing: proto.TypingGate{Interval: opt.TypingInterval},
		watch:  proto.TypingWatch{Timeout: opt.TypingTimeout},
	}
}

// Events returns session notifications.
func (s *Session) Events() <-chan Event { return s.events }

// Start begins the read, telemetry, keepalive, and typing-watch loops.
func (s *Session) Start() {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()

	s.wg.Add(4)
	go s.readLoop()
	go s.tncLoop()
	go s.timerLoop()
	go s.watchLoop()
}

// Close stops the session. The underlying link is not closed.
func (s *Session) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	close(s.stop)
	if s.link != nil {
		_ = s.link.Close()
	}
	s.wg.Wait()
	close(s.events)
}

// Snapshot returns the latest TNC telemetry.
func (s *Session) Snapshot() tnc.Telemetry {
	if s.link == nil {
		return tnc.Telemetry{}
	}
	return s.link.Snapshot()
}

// SendText queues a UTF-8 chat message. IRS stations request BREAK.
// Oversized bodies are split on rune boundaries so emoji and other
// multi-byte characters are never cut in half.
func (s *Session) SendText(text string) error {
	if !s.TXEnabled() {
		return fmt.Errorf("session: transmit disabled")
	}
	text = strings.TrimRight(text, "\r\n")
	text = proto.SanitizeUTF8(text)
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("session: empty message")
	}
	parts := proto.SplitUTF8(text, proto.MaxText)
	if len(parts) == 0 {
		return fmt.Errorf("session: empty message")
	}
	for _, part := range parts {
		s.enqueue(outbound{kind: "text", text: part})
	}
	_ = s.SetTyping(false)
	return s.kick()
}

// SendFile queues a binary attachment.
func (s *Session) SendFile(path string) error {
	if !s.TXEnabled() {
		return fmt.Errorf("session: transmit disabled")
	}
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("session: file path is required")
	}
	s.enqueue(outbound{kind: "file", path: path})
	return s.kick()
}

// SetTXEnabled allows or blocks all outbound session traffic, including
// typing indicators, keepalives, queued messages, and file replies.
func (s *Session) SetTXEnabled(on bool) {
	s.mu.Lock()
	s.txOff = !on
	if !on {
		s.queue = nil
	}
	s.mu.Unlock()
}

// TXEnabled reports whether the session may transmit.
func (s *Session) TXEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.txOff && !s.closed
}

// SetMyCall updates the local callsign used on outbound chat lines.
func (s *Session) SetMyCall(call string) {
	s.mu.Lock()
	s.opts.MyCall = strings.ToUpper(strings.TrimSpace(call))
	s.mu.Unlock()
}

// SetKeepalive updates the idle heartbeat interval.
func (s *Session) SetKeepalive(d time.Duration) {
	if d <= 0 {
		d = 30 * time.Second
	}
	s.mu.Lock()
	s.opts.Keepalive = d
	s.mu.Unlock()
}

// SetTyping updates the local typing indicator and may emit a throttled TYPING ping.
func (s *Session) SetTyping(on bool) error {
	now := s.opts.Now()
	s.mu.Lock()
	if s.txOff || s.closed {
		s.mu.Unlock()
		return nil
	}
	role := s.roleLocked()
	var sendTyping, sendIdle bool
	if on && role == tnc.RoleISS {
		sendTyping = s.typing.NoteTyping(now)
	} else {
		sendIdle = s.typing.NoteIdle(now)
	}
	s.mu.Unlock()
	if sendTyping {
		return s.writeFrame(proto.EncodeTyping())
	}
	if sendIdle {
		return s.writeFrame(proto.EncodeIdle())
	}
	return nil
}

// Over yields the turn when this station is ISS.
func (s *Session) Over(ctx context.Context) error {
	_ = s.SetTyping(false)
	if err := s.flush(ctx); err != nil {
		return err
	}
	return s.link.Over(ctx)
}

// Break requests the turn when this station is IRS.
func (s *Session) Break(ctx context.Context) error {
	return s.link.Break(ctx)
}

func (s *Session) enqueue(item outbound) {
	s.mu.Lock()
	s.queue = append(s.queue, item)
	s.mu.Unlock()
}

func (s *Session) kick() error {
	if !s.TXEnabled() {
		return nil
	}
	if s.Snapshot().Role == tnc.RoleIRS {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.link.Break(ctx)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_ = s.flush(ctx)
	}()
	return nil
}

func (s *Session) flush(ctx context.Context) error {
	s.mu.Lock()
	if s.sending {
		s.mu.Unlock()
		return nil
	}
	s.sending = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.sending = false
		s.mu.Unlock()
	}()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.TXEnabled() {
			return nil
		}
		if s.Snapshot().State != tnc.StateConnected && s.Snapshot().Role == tnc.RoleNone {
			// Memory links report CONNECTED with a role; real TNCs may lag.
		}
		if s.Snapshot().Role != tnc.RoleISS {
			return nil
		}
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.mu.Unlock()
			return nil
		}
		item := s.queue[0]
		s.queue = s.queue[1:]
		s.mu.Unlock()

		var err error
		switch item.kind {
		case "text":
			err = s.sendTextNow(item.text)
		case "file":
			err = s.sendFileNow(ctx, item.path)
		}
		if err != nil {
			s.emit(Event{Kind: EventError, Err: err, Text: err.Error()})
			return err
		}
	}
}

func (s *Session) sendTextNow(text string) error {
	id, err := newID()
	if err != nil {
		return err
	}
	now := s.opts.Now()
	frame, err := proto.EncodeText(proto.Text{ID: id, UnixMilli: now.UnixMilli(), Body: text})
	if err != nil {
		return err
	}
	if err := s.writeFrame(frame); err != nil {
		return err
	}
	s.mu.Lock()
	from := s.opts.MyCall
	s.mu.Unlock()
	s.emit(Event{
		Kind:      EventText,
		From:      from,
		Text:      text,
		UnixMilli: now.UnixMilli(),
	})
	return nil
}

func (s *Session) sendFileNow(ctx context.Context, path string) error {
	sum, size, err := proto.HashFile(path)
	if err != nil {
		return err
	}
	id, err := newID()
	if err != nil {
		return err
	}
	name := proto.ClipFilename(sanitizeName(filepath.Base(path)))
	start, err := proto.EncodeFileStart(proto.FileStart{ID: id, Size: uint64(size), SHA256: sum, Name: name})
	if err != nil {
		return err
	}
	ackCh := make(chan proto.FileAck, 1)
	key := idKey(id)
	s.mu.Lock()
	s.acks[key] = ackCh
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.acks, key)
		s.mu.Unlock()
	}()

	if err := s.writeFrame(start); err != nil {
		return err
	}
	s.emit(Event{Kind: EventFileStart, FileName: name, FileID: key, Total: size, Incoming: false})

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	buf := make([]byte, proto.ChunkSize)
	var offset uint64
	var seq uint32
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			chunk, err := proto.EncodeFileChunk(proto.FileChunk{ID: id, Offset: offset, Seq: seq, Data: buf[:n]})
			if err != nil {
				return err
			}
			if err := s.writeFrame(chunk); err != nil {
				return err
			}
			offset += uint64(n)
			seq++
			s.emit(Event{Kind: EventFileProgress, FileName: name, FileID: key, Sent: int64(offset), Total: size})
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err := s.writeFrame(proto.EncodeFileEnd(proto.FileEnd{ID: id, SHA256: sum})); err != nil {
		return err
	}

	select {
	case ack := <-ackCh:
		if ack.Status != proto.AckOK {
			err := fmt.Errorf("session: remote rejected %s (status %d)", name, ack.Status)
			s.emit(Event{Kind: EventFileError, FileName: name, FileID: key, Err: err, Text: err.Error()})
			return err
		}
		s.emit(Event{Kind: EventFileDone, FileName: name, FilePath: path, FileID: key, Total: size, Incoming: false})
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-s.stop:
		return fmt.Errorf("session: closed")
	case <-time.After(2 * time.Minute):
		return fmt.Errorf("session: timeout waiting for FILE_ACK")
	}
}

func (s *Session) writeFrame(f proto.Frame) error {
	b, err := proto.Encode(f)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.txOff || s.closed {
		s.mu.Unlock()
		return nil
	}
	s.lastTX = s.opts.Now()
	s.mu.Unlock()
	_, err = s.link.Write(b)
	return err
}

func (s *Session) readLoop() {
	defer s.wg.Done()
	var dec proto.Decoder
	buf := make([]byte, 512)
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		n, err := s.link.Read(buf)
		if n > 0 {
			frames, ferr := dec.Feed(buf[:n])
			if ferr != nil {
				s.emit(Event{Kind: EventError, Err: ferr, Text: ferr.Error()})
				return
			}
			for _, fr := range frames {
				s.handleFrame(fr)
			}
		}
		if err != nil {
			if err != io.EOF {
				select {
				case <-s.stop:
				default:
					s.emit(Event{Kind: EventError, Err: err, Text: err.Error()})
				}
			}
			return
		}
	}
}

func (s *Session) handleFrame(fr proto.Frame) {
	switch fr.Type {
	case proto.TypeText:
		msg, err := proto.DecodeText(fr.Payload)
		if err != nil {
			s.emit(Event{Kind: EventError, Err: err, Text: err.Error()})
			return
		}
		s.mu.Lock()
		s.watch.OnIdle(s.opts.Now())
		s.mu.Unlock()
		s.emit(Event{Kind: EventIdle, Typing: false})
		s.emit(Event{Kind: EventText, From: s.peer(), Text: msg.Body, UnixMilli: msg.UnixMilli})
	case proto.TypeTyping:
		s.mu.Lock()
		s.watch.OnTyping(s.opts.Now())
		s.mu.Unlock()
		s.emit(Event{Kind: EventTyping, From: s.peer(), Typing: true, Text: s.peer() + " is typing..."})
	case proto.TypeIdle:
		s.mu.Lock()
		s.watch.OnIdle(s.opts.Now())
		s.mu.Unlock()
		s.emit(Event{Kind: EventIdle, Typing: false})
	case proto.TypeKeepalive:
		// Heartbeat only; keeps the ARQ session warm.
	case proto.TypeFileStart:
		s.onFileStart(fr.Payload)
	case proto.TypeFileChunk:
		s.onFileChunk(fr.Payload)
	case proto.TypeFileEnd:
		s.onFileEnd(fr.Payload)
	case proto.TypeFileAck:
		ack, err := proto.DecodeFileAck(fr.Payload)
		if err != nil {
			s.emit(Event{Kind: EventError, Err: err, Text: err.Error()})
			return
		}
		s.mu.Lock()
		ch := s.acks[idKey(ack.ID)]
		s.mu.Unlock()
		if ch != nil {
			select {
			case ch <- ack:
			default:
			}
		}
	}
}

func (s *Session) onFileStart(payload []byte) {
	fs, err := proto.DecodeFileStart(payload)
	if err != nil {
		s.emit(Event{Kind: EventFileError, Err: err, Text: err.Error()})
		return
	}
	if err := os.MkdirAll(s.opts.DownloadsDir, 0o700); err != nil {
		s.emit(Event{Kind: EventFileError, Err: err, Text: err.Error()})
		return
	}
	name := proto.ClipFilename(sanitizeName(fs.Name))
	path := uniquePath(filepath.Join(s.opts.DownloadsDir, name))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		s.emit(Event{Kind: EventFileError, Err: err, Text: err.Error()})
		return
	}
	s.mu.Lock()
	if s.incoming != nil && s.incoming.file != nil {
		_ = s.incoming.file.Close()
	}
	s.incoming = &incomingFile{id: fs.ID, name: name, size: fs.Size, want: fs.SHA256, path: path, file: f, hasher: sha256.New()}
	s.mu.Unlock()
	s.emit(Event{Kind: EventFileStart, From: s.peer(), FileName: name, FilePath: path, FileID: idKey(fs.ID), Total: int64(fs.Size), Incoming: true})
}

func (s *Session) onFileChunk(payload []byte) {
	ch, err := proto.DecodeFileChunk(payload)
	if err != nil {
		s.emit(Event{Kind: EventFileError, Err: err, Text: err.Error()})
		return
	}
	s.mu.Lock()
	in := s.incoming
	s.mu.Unlock()
	if in == nil || in.id != ch.ID || in.file == nil {
		return
	}
	if ch.Offset != in.got {
		s.failIncoming(proto.AckIncomplete, fmt.Errorf("session: unexpected chunk offset"))
		return
	}
	if _, err := in.file.Write(ch.Data); err != nil {
		s.failIncoming(proto.AckRejected, err)
		return
	}
	in.got += uint64(len(ch.Data))
	_, _ = in.hasher.Write(ch.Data)
	s.emit(Event{Kind: EventFileProgress, FileName: in.name, FilePath: in.path, FileID: idKey(in.id), Sent: int64(in.got), Total: int64(in.size), Incoming: true})
}

func (s *Session) onFileEnd(payload []byte) {
	fe, err := proto.DecodeFileEnd(payload)
	if err != nil {
		s.emit(Event{Kind: EventFileError, Err: err, Text: err.Error()})
		return
	}
	s.mu.Lock()
	in := s.incoming
	s.incoming = nil
	s.mu.Unlock()
	if in == nil || in.id != fe.ID {
		return
	}
	if in.file != nil {
		_ = in.file.Close()
	}
	var got [proto.HashSize]byte
	copy(got[:], in.hasher.Sum(nil))
	status := proto.AckOK
	if in.got != in.size || proto.VerifyHash(got, in.want) != nil || proto.VerifyHash(got, fe.SHA256) != nil {
		status = proto.AckMismatch
		_ = os.Remove(in.path)
		s.emit(Event{Kind: EventFileError, FileName: in.name, FileID: idKey(in.id), Incoming: true, Err: fmt.Errorf("sha-256 mismatch"), Text: "Attachment rejected: SHA-256 mismatch"})
	} else {
		s.emit(Event{Kind: EventFileDone, From: s.peer(), FileName: in.name, FilePath: in.path, FileID: idKey(in.id), Total: int64(in.size), Incoming: true, Text: in.name})
	}
	_ = s.writeFrame(proto.EncodeFileAck(proto.FileAck{ID: in.id, Status: status, SHA256: got}))
}

func (s *Session) failIncoming(status proto.AckStatus, err error) {
	s.mu.Lock()
	in := s.incoming
	s.incoming = nil
	s.mu.Unlock()
	if in == nil {
		return
	}
	if in.file != nil {
		_ = in.file.Close()
	}
	_ = os.Remove(in.path)
	s.emit(Event{Kind: EventFileError, FileName: in.name, FileID: idKey(in.id), Incoming: true, Err: err, Text: err.Error()})
	var sum [proto.HashSize]byte
	if in.hasher != nil {
		copy(sum[:], in.hasher.Sum(nil))
	}
	_ = s.writeFrame(proto.EncodeFileAck(proto.FileAck{ID: in.id, Status: status, SHA256: sum}))
}

func (s *Session) tncLoop() {
	defer s.wg.Done()
	for {
		select {
		case <-s.stop:
			return
		case ev, ok := <-s.link.Events():
			if !ok {
				return
			}
			switch ev.Kind {
			case tnc.EventConnected, tnc.EventTelemetry, tnc.EventDisconnected:
				s.emit(Event{Kind: EventTelemetry, Telemetry: ev.Telemetry, Text: ev.Line})
				if ev.Telemetry.Role == tnc.RoleISS {
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
						defer cancel()
						_ = s.flush(ctx)
					}()
				}
			case tnc.EventError:
				s.emit(Event{Kind: EventError, Err: ev.Err, Text: ev.Line})
			case tnc.EventLog:
				s.emit(Event{Kind: EventSystem, Text: ev.Line})
			}
		}
	}
}

func (s *Session) timerLoop() {
	defer s.wg.Done()
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.maybeKeepalive()
			if s.Snapshot().Role == tnc.RoleISS {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				_ = s.flush(ctx)
				cancel()
			}
		}
	}
}

func (s *Session) maybeKeepalive() {
	snap := s.Snapshot()
	if snap.State != tnc.StateConnected || snap.Role != tnc.RoleISS {
		return
	}
	s.mu.Lock()
	idle := s.opts.Now().Sub(s.lastTX)
	busy := s.sending || len(s.queue) > 0
	keepalive := s.opts.Keepalive
	txOff := s.txOff
	s.mu.Unlock()
	if txOff || busy || idle < keepalive {
		return
	}
	_ = s.writeFrame(proto.EncodeKeepalive())
}

func (s *Session) watchLoop() {
	defer s.wg.Done()
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	shown := false
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.mu.Lock()
			showing := s.watch.Showing(s.opts.Now())
			s.mu.Unlock()
			if shown && !showing {
				s.emit(Event{Kind: EventIdle, Typing: false})
			}
			shown = showing
		}
	}
}

func (s *Session) emit(ev Event) {
	select {
	case s.events <- ev:
	case <-s.stop:
	default:
	}
}

func (s *Session) peer() string {
	p := s.Snapshot().Peer
	if p == "" {
		return "PEER"
	}
	return p
}

func (s *Session) roleLocked() tnc.Role {
	return s.link.Snapshot().Role
}

func newID() ([proto.IDSize]byte, error) {
	var id [proto.IDSize]byte
	_, err := rand.Read(id[:])
	return id, err
}

func idKey(id [proto.IDSize]byte) string {
	return fmt.Sprintf("%x", id[:])
}

func sanitizeName(name string) string {
	name = proto.SanitizeUTF8(name)
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if r == os.PathSeparator || r == '/' || r == '\\' || r < 32 {
			return '_'
		}
		if unicode.IsControl(r) {
			return '_'
		}
		return r
	}, name)
	name = proto.ClipFilename(name)
	if name == "." || name == ".." {
		return "attachment.bin"
	}
	return name
}

func uniquePath(path string) string {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 1; i < 1000; i++ {
		cand := fmt.Sprintf("%s-%d%s", base, i, ext)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return fmt.Sprintf("%s-%d%s", base, time.Now().UnixNano(), ext)
}
