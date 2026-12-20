package proto

import (
	"strings"
	"unicode/utf8"
)

const replacement = "\uFFFD"

// SanitizeUTF8 returns s with invalid UTF-8 sequences replaced by U+FFFD.
// Valid strings, including emoji and other non-ASCII runes, are unchanged.
func SanitizeUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, replacement)
}

// SanitizeUTF8Bytes converts b to a string, replacing invalid UTF-8 with U+FFFD.
func SanitizeUTF8Bytes(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return strings.ToValidUTF8(string(b), replacement)
}

// TruncateUTF8 shortens s to at most maxBytes without splitting a rune.
func TruncateUTF8(s string, maxBytes int) string {
	s = SanitizeUTF8(s)
	if maxBytes <= 0 || s == "" {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	i := 0
	for i < len(s) {
		_, size := utf8.DecodeRuneInString(s[i:])
		if size <= 0 {
			size = 1
		}
		if i+size > maxBytes {
			break
		}
		i += size
	}
	return s[:i]
}

// SplitUTF8 divides s into chunks of at most maxBytes, cutting only on rune
// boundaries so a multi-byte character or emoji is never split.
func SplitUTF8(s string, maxBytes int) []string {
	s = SanitizeUTF8(s)
	if s == "" {
		return nil
	}
	if maxBytes <= 0 {
		maxBytes = MaxText
	}
	var out []string
	for len(s) > 0 {
		part := TruncateUTF8(s, maxBytes)
		if part == "" {
			_, size := utf8.DecodeRuneInString(s)
			if size <= 0 {
				size = 1
			}
			s = s[size:]
			continue
		}
		out = append(out, part)
		s = s[len(part):]
	}
	return out
}

// ClipFilename sanitises a FILE_START name to valid UTF-8 of at most MaxName bytes.
func ClipFilename(name string) string {
	name = TruncateUTF8(strings.TrimSpace(name), MaxName)
	if name == "" {
		return "attachment.bin"
	}
	return name
}

// TX encoding names used by the session and UI.
const (
	EncodingUTF8  = "utf8"
	EncodingASCII = "ascii"
)

var asciiFold = map[rune]string{
	'\u00a0': " ", // no-break space
	'\u2018': "'", // left single quotation
	'\u2019': "'", // right single quotation
	'\u201a': "'",
	'\u201b': "'",
	'\u201c': "\"", // left double quotation
	'\u201d': "\"",
	'\u201e': "\"",
	'\u201f': "\"",
	'\u2013': "-", // en dash
	'\u2014': "-", // em dash
	'\u2015': "-",
	'\u2212': "-", // minus
	'\u2026': "...",
}

// ToASCII converts s to clean 7-bit printable ASCII for rough HF conditions.
// Common smart quotes, dashes, ellipsis, and no-break spaces are folded to
// ASCII equivalents. Every remaining non-ASCII or non-printable rune becomes '?'.
func ToASCII(s string) string {
	s = SanitizeUTF8(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if folded, ok := asciiFold[r]; ok {
			b.WriteString(folded)
			continue
		}
		if r >= 0x20 && r <= 0x7e {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('?')
	}
	return b.String()
}

// EncodeTX prepares an outgoing TEXT body for the selected TX encoding.
// "ascii" yields 7-bit printable ASCII. Any other value keeps full UTF-8.
func EncodeTX(body, encoding string) string {
	body = SanitizeUTF8(body)
	if encoding == EncodingASCII {
		return ToASCII(body)
	}
	return body
}
