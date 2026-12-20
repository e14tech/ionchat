package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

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
