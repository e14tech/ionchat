package proto

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	sampleChat   = "73 de KE0CPH 📻⚡😂👨‍👩‍👧‍👦"
	sampleFamily = "👨‍👩‍👧‍👦"
	sampleCJK    = "こんにちは世界"
	sampleCyr    = "Привет, 73!"
	sampleName   = "отчёт-📻.txt"
)

func TestTextUTF8RoundTrip(t *testing.T) {
	bodies := []string{sampleChat, sampleFamily, sampleCJK, sampleCyr, "ASCII only", "mixed café ⚡"}
	for _, body := range bodies {
		frame, err := EncodeText(Text{UnixMilli: 99, Body: body})
		if err != nil {
			t.Fatalf("%q: %v", body, err)
		}
		if !bytes.Contains(frame.Payload, []byte(body)) {
			t.Fatalf("%q: payload does not contain raw UTF-8 bytes", body)
		}
		got, err := DecodeText(frame.Payload)
		if err != nil {
			t.Fatal(err)
		}
		if got.Body != body {
			t.Fatalf("got %q want %q", got.Body, body)
		}
		if !utf8.ValidString(got.Body) {
			t.Fatalf("decoded body is not valid UTF-8: %q", got.Body)
		}
	}
}

func TestTextPartialTCPReadsPreserveEmoji(t *testing.T) {
	frame, err := EncodeText(Text{UnixMilli: 7, Body: sampleChat})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := Encode(frame)
	if err != nil {
		t.Fatal(err)
	}
	var dec Decoder
	var got []Frame
	for i := 0; i < len(wire); i++ {
		frames, err := dec.Feed(wire[i : i+1])
		if err != nil {
			t.Fatalf("byte %d: %v", i, err)
		}
		got = append(got, frames...)
	}
	if len(got) != 1 {
		t.Fatalf("frames %d", len(got))
	}
	msg, err := DecodeText(got[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Body != sampleChat {
		t.Fatalf("got %q", msg.Body)
	}
}

func TestDecodeTextReplacesInvalidUTF8(t *testing.T) {
	frame, err := EncodeText(Text{Body: "ok"})
	if err != nil {
		t.Fatal(err)
	}
	payload := append([]byte(nil), frame.Payload...)
	payload[len(payload)-1] = 0xff
	got, err := DecodeText(payload)
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(got.Body) {
		t.Fatalf("replacement left invalid UTF-8: %q", got.Body)
	}
	if !strings.Contains(got.Body, "\uFFFD") {
		t.Fatalf("expected replacement rune, got %q", got.Body)
	}
}

func TestFileStartUTF8FilenameRoundTrip(t *testing.T) {
	var id [IDSize]byte
	sum := Sum256([]byte("x"))
	frame, err := EncodeFileStart(FileStart{ID: id, Size: 1, SHA256: sum, Name: sampleName})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(frame.Payload, []byte(sampleName)) {
		t.Fatal("filename bytes were altered")
	}
	got, err := DecodeFileStart(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != sampleName {
		t.Fatalf("name %q", got.Name)
	}
}

func TestTruncateAndSplitUTF8Boundaries(t *testing.T) {
	// 📻 is 4 bytes. A cut at MaxText-1 or inside the rune must back up.
	prefix := strings.Repeat("a", MaxText-2)
	body := prefix + "📻⚡"
	if utf8.ValidString(body[:MaxText]) {
		t.Fatal("fixture should land inside a multi-byte rune")
	}
	clipped := TruncateUTF8(body, MaxText)
	if !utf8.ValidString(clipped) {
		t.Fatalf("truncated string is invalid UTF-8")
	}
	if len(clipped) > MaxText {
		t.Fatalf("len %d", len(clipped))
	}
	if strings.Contains(clipped, "\uFFFD") {
		t.Fatalf("truncate introduced replacement: %q", clipped)
	}
	if !strings.HasPrefix(body, clipped) {
		t.Fatalf("truncate changed earlier runes")
	}

	parts := SplitUTF8(body, MaxText)
	if len(parts) < 2 {
		t.Fatalf("expected a split, got %d parts", len(parts))
	}
	var joined strings.Builder
	for i, part := range parts {
		if !utf8.ValidString(part) {
			t.Fatalf("part %d invalid UTF-8", i)
		}
		if len(part) > MaxText {
			t.Fatalf("part %d len %d", i, len(part))
		}
		joined.WriteString(part)
	}
	if joined.String() != body {
		t.Fatalf("split lost data: %q", joined.String())
	}

	longName := strings.Repeat("測", 84) + "📻.bin" // 84*3 = 252; 📻 would cross MaxName
	if utf8.ValidString(longName[:MaxName]) {
		t.Fatal("filename fixture should land inside a multi-byte rune")
	}
	clippedName := ClipFilename(longName)
	if len(clippedName) > MaxName {
		t.Fatalf("filename len %d", len(clippedName))
	}
	if !utf8.ValidString(clippedName) {
		t.Fatal("clipped filename is invalid UTF-8")
	}
	if strings.Contains(clippedName, "\uFFFD") {
		t.Fatalf("filename clip split a rune: %q", clippedName)
	}
}

func TestEncodeTXUTF8AndASCII(t *testing.T) {
	unicode := "73 de KE0CPH 📻⚡😂👨‍👩‍👧‍👦"
	if got := EncodeTX(unicode, EncodingUTF8); got != unicode {
		t.Fatalf("utf8 TX changed body: %q", got)
	}
	ascii := EncodeTX(unicode, EncodingASCII)
	if ascii != "73 de KE0CPH ??????????" {
		// 📻 ⚡ 😂 plus the 7-rune family sequence (man ZWJ woman ZWJ girl ZWJ boy).
		t.Fatalf("ascii TX %q", ascii)
	}
	for i := 0; i < len(ascii); i++ {
		if ascii[i] < 0x20 || ascii[i] > 0x7e {
			t.Fatalf("non-ascii byte 0x%02x in %q", ascii[i], ascii)
		}
	}

	folded := ToASCII("“Hello” — it’s fine…")
	if folded != "\"Hello\" - it's fine..." {
		t.Fatalf("folded %q", folded)
	}
	if ToASCII("café") != "caf?" {
		t.Fatalf("latin-1 fold %q", ToASCII("café"))
	}
}

func TestEncodeTextRejectsOversizeAndInvalidUTF8(t *testing.T) {
	if _, err := EncodeText(Text{Body: strings.Repeat("a", MaxText+1)}); err == nil {
		t.Fatal("expected oversize rejection")
	}
	if _, err := EncodeText(Text{Body: string([]byte{0xff, 0xfe})}); err == nil {
		t.Fatal("expected invalid UTF-8 rejection on encode")
	}
}
