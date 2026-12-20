package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/e14tech/ionchat/internal/proto"
	"github.com/e14tech/ionchat/internal/tnc"
)

func TestTwoStationLoopback(t *testing.T) {
	_, linkA, linkB := tnc.NewFabric("KE0AAA", "KE0BBB")

	dirA := t.TempDir()
	dirB := t.TempDir()
	a := New(Options{
		Link:           linkA,
		MyCall:         "KE0AAA",
		DownloadsDir:   dirA,
		Keepalive:      time.Hour,
		TypingInterval: 50 * time.Millisecond,
		TypingTimeout:  200 * time.Millisecond,
	})
	b := New(Options{
		Link:           linkB,
		MyCall:         "KE0BBB",
		DownloadsDir:   dirB,
		Keepalive:      time.Hour,
		TypingInterval: 50 * time.Millisecond,
		TypingTimeout:  200 * time.Millisecond,
	})
	a.Start()
	b.Start()
	defer a.Close()
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := linkA.ConnectRF(ctx, "KE0BBB"); err != nil {
		t.Fatal(err)
	}
	waitTelemetry(t, a, tnc.RoleISS)
	waitTelemetry(t, b, tnc.RoleIRS)

	if err := a.SendText("hello from alpha"); err != nil {
		t.Fatal(err)
	}
	got := waitText(t, b, "hello from alpha")
	if got.From != "KE0AAA" {
		t.Fatalf("from %q", got.From)
	}

	if err := a.SetTyping(true); err != nil {
		t.Fatal(err)
	}
	waitKind(t, b, EventTyping)

	src := filepath.Join(dirA, "note.bin")
	payload := []byte("binary-attachment-\x00\x01\x02-payload")
	if err := os.WriteFile(src, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.SendFile(src); err != nil {
		t.Fatal(err)
	}
	done := waitFileDone(t, b)
	gotBytes, err := os.ReadFile(done.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(payload) {
		t.Fatalf("file payload mismatch")
	}
	sum, _, err := proto.HashFile(done.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	want := proto.Sum256(payload)
	if err := proto.VerifyHash(sum, want); err != nil {
		t.Fatal(err)
	}

	if err := a.Over(ctx); err != nil {
		t.Fatal(err)
	}
	waitTelemetry(t, b, tnc.RoleISS)
	if err := b.SendText("roger bravo"); err != nil {
		t.Fatal(err)
	}
	waitText(t, a, "roger bravo")
}

func TestCorruptedAttachmentRejected(t *testing.T) {
	_, linkA, linkB := tnc.NewFabric("KE0AAA", "KE0BBB")
	dirB := t.TempDir()
	b := New(Options{Link: linkB, MyCall: "KE0BBB", DownloadsDir: dirB, Keepalive: time.Hour})
	b.Start()
	defer b.Close()
	defer linkA.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := linkA.ConnectRF(ctx, "KE0BBB"); err != nil {
		t.Fatal(err)
	}
	waitTelemetry(t, b, tnc.RoleIRS)

	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	good := []byte("good-bytes")
	sum := proto.Sum256(good)
	bad := sum
	bad[1] ^= 0x5a

	start, err := proto.EncodeFileStart(proto.FileStart{ID: id, Size: uint64(len(good)), SHA256: bad, Name: "bad.bin"})
	if err != nil {
		t.Fatal(err)
	}
	chunk, err := proto.EncodeFileChunk(proto.FileChunk{ID: id, Data: good})
	if err != nil {
		t.Fatal(err)
	}
	for _, fr := range []proto.Frame{start, chunk, proto.EncodeFileEnd(proto.FileEnd{ID: id, SHA256: bad})} {
		raw, err := proto.Encode(fr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := linkA.Write(raw); err != nil {
			t.Fatal(err)
		}
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case ev := <-b.Events():
			if ev.Kind == EventFileError {
				if _, err := os.Stat(filepath.Join(dirB, "bad.bin")); err == nil {
					t.Fatal("rejected file should not remain")
				}
				return
			}
			if ev.Kind == EventFileDone {
				t.Fatal("corrupted hash must not be accepted")
			}
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatal("timed out waiting for hash rejection")
}

func TestUnicodeChatAndFilenameRoundTrip(t *testing.T) {
	_, linkA, linkB := tnc.NewFabric("KE0AAA", "KE0BBB")
	dirA := t.TempDir()
	dirB := t.TempDir()
	a := New(Options{Link: linkA, MyCall: "KE0AAA", DownloadsDir: dirA, Keepalive: time.Hour})
	b := New(Options{Link: linkB, MyCall: "KE0BBB", DownloadsDir: dirB, Keepalive: time.Hour})
	a.Start()
	b.Start()
	defer a.Close()
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := linkA.ConnectRF(ctx, "KE0BBB"); err != nil {
		t.Fatal(err)
	}
	waitTelemetry(t, a, tnc.RoleISS)
	waitTelemetry(t, b, tnc.RoleIRS)

	messages := []string{
		"73 de KE0CPH 📻⚡😂👨‍👩‍👧‍👦",
		"👨‍👩‍👧‍👦",
		"こんにちは世界",
		"Привет, 73!",
	}
	for _, msg := range messages {
		if err := a.SendText(msg); err != nil {
			t.Fatal(err)
		}
		got := waitText(t, b, msg)
		if got.Text != msg {
			t.Fatalf("got %q want %q", got.Text, msg)
		}
		if !utf8.ValidString(got.Text) {
			t.Fatalf("received invalid UTF-8: %q", got.Text)
		}
	}

	srcName := "отчёт-📻.txt"
	src := filepath.Join(dirA, srcName)
	payload := []byte("unicode-filename-payload")
	if err := os.WriteFile(src, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.SendFile(src); err != nil {
		t.Fatal(err)
	}
	done := waitFileDone(t, b)
	if done.FileName != srcName {
		t.Fatalf("filename %q want %q", done.FileName, srcName)
	}
	gotBytes, err := os.ReadFile(done.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(payload) {
		t.Fatal("unicode filename transfer payload mismatch")
	}
}

func TestTXEncodingUTF8AndASCIIWithAutoRX(t *testing.T) {
	_, linkA, linkB := tnc.NewFabric("KE0AAA", "KE0BBB")
	a := New(Options{Link: linkA, MyCall: "KE0AAA", DownloadsDir: t.TempDir(), Keepalive: time.Hour, TextEncoding: proto.EncodingUTF8})
	b := New(Options{Link: linkB, MyCall: "KE0BBB", DownloadsDir: t.TempDir(), Keepalive: time.Hour, TextEncoding: proto.EncodingASCII})
	a.Start()
	b.Start()
	defer a.Close()
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := linkA.ConnectRF(ctx, "KE0BBB"); err != nil {
		t.Fatal(err)
	}
	waitTelemetry(t, a, tnc.RoleISS)
	waitTelemetry(t, b, tnc.RoleIRS)

	unicode := "73 de KE0CPH 📻⚡😂👨‍👩‍👧‍👦"
	if err := a.SendText(unicode); err != nil {
		t.Fatal(err)
	}
	got := waitText(t, b, unicode)
	if got.Text != unicode {
		t.Fatalf("utf8 TX/RX %q", got.Text)
	}

	if err := a.Over(ctx); err != nil {
		t.Fatal(err)
	}
	waitTelemetry(t, b, tnc.RoleISS)

	if err := b.SendText(unicode); err != nil {
		t.Fatal(err)
	}
	asciiWant := proto.ToASCII(unicode)
	got = waitText(t, a, asciiWant)
	if got.Text != asciiWant {
		t.Fatalf("ascii TX %q want %q", got.Text, asciiWant)
	}
	if strings.Contains(got.Text, "📻") {
		t.Fatal("ascii TX leaked emoji")
	}

	// RX stays UTF-8 even when the local station transmits ASCII.
	if err := b.Over(ctx); err != nil {
		t.Fatal(err)
	}
	waitTelemetry(t, a, tnc.RoleISS)
	a.SetTextEncoding(proto.EncodingASCII)
	if err := a.SendText("plain ASCII 73"); err != nil {
		t.Fatal(err)
	}
	waitText(t, b, "plain ASCII 73")

	if err := a.Over(ctx); err != nil {
		t.Fatal(err)
	}
	waitTelemetry(t, b, tnc.RoleISS)
	b.SetTextEncoding(proto.EncodingUTF8)
	if err := b.SendText("こんにちは 📻"); err != nil {
		t.Fatal(err)
	}
	got = waitText(t, a, "こんにちは 📻")
	if got.Text != "こんにちは 📻" {
		t.Fatalf("ascii-mode RX failed to decode UTF-8: %q", got.Text)
	}
}

func TestOversizedUTF8TextSplitsOnRuneBoundary(t *testing.T) {
	_, linkA, linkB := tnc.NewFabric("KE0AAA", "KE0BBB")
	a := New(Options{Link: linkA, MyCall: "KE0AAA", DownloadsDir: t.TempDir(), Keepalive: time.Hour})
	b := New(Options{Link: linkB, MyCall: "KE0BBB", DownloadsDir: t.TempDir(), Keepalive: time.Hour})
	a.Start()
	b.Start()
	defer a.Close()
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := linkA.ConnectRF(ctx, "KE0BBB"); err != nil {
		t.Fatal(err)
	}
	waitTelemetry(t, a, tnc.RoleISS)
	waitTelemetry(t, b, tnc.RoleIRS)

	body := strings.Repeat("a", proto.MaxText-2) + "📻⚡👨‍👩‍👧‍👦"
	if err := a.SendText(body); err != nil {
		t.Fatal(err)
	}

	var got strings.Builder
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && got.Len() < len(body) {
		select {
		case ev := <-b.Events():
			if ev.Kind == EventText && ev.From == "KE0AAA" {
				if !utf8.ValidString(ev.Text) {
					t.Fatalf("split produced invalid UTF-8: %q", ev.Text)
				}
				if len(ev.Text) > proto.MaxText {
					t.Fatalf("part len %d exceeds MaxText", len(ev.Text))
				}
				got.WriteString(ev.Text)
			}
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	if got.String() != body {
		t.Fatalf("reassembled %q want %q", got.String(), body)
	}
}

func waitText(t *testing.T, s *Session, body string) Event {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case ev := <-s.Events():
			if ev.Kind == EventText && ev.Text == body {
				return ev
			}
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatalf("timed out waiting for text %q", body)
	return Event{}
}

func waitKind(t *testing.T, s *Session, kind string) Event {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case ev := <-s.Events():
			if ev.Kind == kind {
				return ev
			}
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatalf("timed out waiting for %s", kind)
	return Event{}
}

func waitFileDone(t *testing.T, s *Session) Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case ev := <-s.Events():
			if ev.Kind == EventFileDone && ev.Incoming {
				return ev
			}
			if ev.Kind == EventFileError {
				t.Fatalf("file error: %s", ev.Text)
			}
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatal("timed out waiting for file")
	return Event{}
}

func waitTelemetry(t *testing.T, s *Session, role tnc.Role) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s.Snapshot().Role == role && s.Snapshot().State == tnc.StateConnected {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("role %s state %s, want %s", s.Snapshot().Role, s.Snapshot().State, role)
}
