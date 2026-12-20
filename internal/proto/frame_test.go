package proto

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"testing"
)

func TestRoundTripAllTypes(t *testing.T) {
	var id [IDSize]byte
	if _, err := rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	sum := Sum256([]byte("payload"))

	text, err := EncodeText(Text{ID: id, UnixMilli: 1_700_000_000_000, Body: "CQ CQ de KE0CPH"})
	if err != nil {
		t.Fatal(err)
	}
	start, err := EncodeFileStart(FileStart{ID: id, Size: 7, SHA256: sum, Name: "note.txt"})
	if err != nil {
		t.Fatal(err)
	}
	chunk, err := EncodeFileChunk(FileChunk{ID: id, Offset: 0, Seq: 1, Data: []byte("payload")})
	if err != nil {
		t.Fatal(err)
	}

	frames := []Frame{
		text,
		EncodeTyping(),
		EncodeIdle(),
		start,
		chunk,
		EncodeFileEnd(FileEnd{ID: id, SHA256: sum}),
		EncodeFileAck(FileAck{ID: id, Status: AckOK, SHA256: sum}),
		EncodeKeepalive(),
	}

	var wire bytes.Buffer
	for _, f := range frames {
		if err := WriteFrame(&wire, f); err != nil {
			t.Fatal(err)
		}
	}

	var dec Decoder
	got, err := dec.Feed(wire.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(frames) {
		t.Fatalf("got %d frames, want %d", len(got), len(frames))
	}
	for i := range frames {
		if got[i].Type != frames[i].Type {
			t.Fatalf("frame %d type %d want %d", i, got[i].Type, frames[i].Type)
		}
		if !bytes.Equal(got[i].Payload, frames[i].Payload) {
			t.Fatalf("frame %d payload mismatch", i)
		}
	}

	decoded, err := DecodeText(got[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Body != "CQ CQ de KE0CPH" || decoded.UnixMilli != 1_700_000_000_000 {
		t.Fatalf("text %+v", decoded)
	}
	fs, err := DecodeFileStart(got[3].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if fs.Name != "note.txt" || fs.Size != 7 || !EqualHash(fs.SHA256, sum) {
		t.Fatalf("file start %+v", fs)
	}
	ch, err := DecodeFileChunk(got[4].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if string(ch.Data) != "payload" || ch.Seq != 1 {
		t.Fatalf("chunk %+v", ch)
	}
}

func TestPartialTCPReads(t *testing.T) {
	text, err := EncodeText(Text{UnixMilli: 42, Body: "partial"})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := Encode(text)
	if err != nil {
		t.Fatal(err)
	}
	ka, err := Encode(EncodeKeepalive())
	if err != nil {
		t.Fatal(err)
	}
	wire = append(wire, ka...)

	var dec Decoder
	var got []Frame
	for i := 0; i < len(wire); i++ {
		frames, err := dec.Feed(wire[i : i+1])
		if err != nil {
			t.Fatalf("byte %d: %v", i, err)
		}
		got = append(got, frames...)
	}
	if dec.Buffered() != 0 {
		t.Fatalf("leftover %d", dec.Buffered())
	}
	if len(got) != 2 {
		t.Fatalf("got %d frames", len(got))
	}
	msg, err := DecodeText(got[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Body != "partial" {
		t.Fatalf("body %q", msg.Body)
	}
	if got[1].Type != TypeKeepalive {
		t.Fatalf("second type %d", got[1].Type)
	}
}

func TestDecoderRejectsCorruptCRC(t *testing.T) {
	wire, err := Encode(EncodeTyping())
	if err != nil {
		t.Fatal(err)
	}
	wire[len(wire)-1] ^= 0xff
	_, _, err = Decode(wire)
	if !errors.Is(err, ErrBadCRC) {
		t.Fatalf("err %v", err)
	}
}

func TestReadFromPartial(t *testing.T) {
	wire, err := Encode(EncodeIdle())
	if err != nil {
		t.Fatal(err)
	}
	r := &oneByteReader{b: wire}
	var dec Decoder
	var n int
	if err := dec.ReadStream(r, func(f Frame) error {
		n++
		if f.Type != TypeIdle {
			t.Fatalf("type %d", f.Type)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("frames %d", n)
	}
}

func TestCorruptedSHA256Rejected(t *testing.T) {
	good := Sum256([]byte("attachment-bytes"))
	bad := good
	bad[0] ^= 0xff
	if err := VerifyHash(good, good); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHash(good, bad); err == nil {
		t.Fatal("expected mismatch")
	}
	if EqualHash(good, bad) {
		t.Fatal("equalHash should be false")
	}
}

type oneByteReader struct {
	b []byte
	i int
}

func (r *oneByteReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = r.b[r.i]
	r.i++
	return 1, nil
}
