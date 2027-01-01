package tnc

import (
	"strconv"
	"strings"
	"unicode"
)

// CallsignMaxLen is the longest complete callsign IonChat accepts,
// including an optional -SSID suffix.
const CallsignMaxLen = 10

// ValidCallsign reports whether s is a complete station callsign:
// A-Z and 0-9, plus an optional SSID of -0 through -15. NOCALL is not valid.
func ValidCallsign(s string) bool {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" || s == "NOCALL" || len(s) > CallsignMaxLen {
		return false
	}
	base, ssid, hasSSID := splitCallsign(s)
	if !hasSSID {
		return validCallsignBase(base, 3)
	}
	if !validCallsignBase(base, 3) || !validSSID(ssid, false) {
		return false
	}
	return true
}

// CallsignInputOK reports whether s is a legal intermediate callsign field
// value, including empty text and a trailing hyphen while the SSID is typed.
func CallsignInputOK(s string) bool {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return true
	}
	if len(s) > CallsignMaxLen {
		return false
	}
	base, ssid, hasSSID := splitCallsign(s)
	if !hasSSID {
		return validCallsignBase(base, 0)
	}
	if !validCallsignBase(base, 1) {
		return false
	}
	return validSSID(ssid, true)
}

// SanitizeCallsignInput uppercases s and drops characters that cannot appear
// in a callsign field. The result is always CallsignInputOK.
func SanitizeCallsignInput(s string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToUpper(s) {
		switch {
		case r >= 'A' && r <= 'Z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' && !hyphen && b.Len() > 0:
			b.WriteByte('-')
			hyphen = true
		}
		if b.Len() >= CallsignMaxLen {
			break
		}
	}
	out := b.String()
	for out != "" && !CallsignInputOK(out) {
		out = out[:len(out)-1]
	}
	return out
}

func splitCallsign(s string) (base, ssid string, hasSSID bool) {
	base, ssid, hasSSID = strings.Cut(s, "-")
	if strings.Contains(ssid, "-") {
		return s, "", false
	}
	return base, ssid, hasSSID
}

func validCallsignBase(base string, min int) bool {
	if len(base) < min {
		return false
	}
	for _, r := range base {
		if r > unicode.MaxASCII || !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func validSSID(ssid string, partial bool) bool {
	if ssid == "" {
		return partial
	}
	if ssid != "0" && ssid[0] == '0' {
		return false
	}
	n, err := strconv.Atoi(ssid)
	if err != nil {
		return false
	}
	if partial && ssid == "1" {
		return true
	}
	return n >= 0 && n <= 15
}
