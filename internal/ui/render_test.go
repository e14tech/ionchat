package ui

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTranscriptHTMLPreservesUnicode(t *testing.T) {
	text := "73 de KE0CPH 📻⚡😂👨‍👩‍👧‍👦"
	html := transcriptMessageHTML("12:00:00", "KE0CPH", text, "KE0CPH")
	if !strings.Contains(html, text) {
		t.Fatalf("emoji lost in transcript HTML: %s", html)
	}
	if !utf8.ValidString(html) {
		t.Fatal("transcript HTML is not valid UTF-8")
	}

	escaped := transcriptMessageHTML("12:00:00", "KE0CPH", `<b>hi</b> 📻`, "KE0CPH")
	if strings.Contains(escaped, "<b>hi</b>") {
		t.Fatal("raw HTML from the peer must be escaped")
	}
	if !strings.Contains(escaped, "📻") {
		t.Fatal("escaping removed emoji")
	}

	card := transcriptAttachmentHTML("отчёт-📻.txt", "12 B", "abcd")
	if !strings.Contains(card, "отчёт-📻.txt") {
		t.Fatalf("filename lost: %s", card)
	}
}

func TestComposeTextKeepsEmoji(t *testing.T) {
	in := "  73 de KE0CPH 📻⚡😂👨‍👩‍👧‍👦  "
	got := composeText(in)
	want := "73 de KE0CPH 📻⚡😂👨‍👩‍👧‍👦"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestFileURLEncodesUnicodePath(t *testing.T) {
	got := fileURL("/tmp/отчёт-📻.txt")
	if !strings.HasPrefix(got, "file://") {
		t.Fatalf("url %q", got)
	}
	if strings.Contains(got, "📻") {
		// PathEscape / URL encoding should percent-encode non-ASCII.
		t.Fatalf("expected encoded path, got %q", got)
	}
}
