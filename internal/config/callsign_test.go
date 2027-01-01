package config

import "testing"

func TestValidCallsign(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"KE0CPH", true},
		{"KE0CPH-1", true},
		{"KE0CPH-0", true},
		{"KE0CPH-15", true},
		{"ke0cph", true},
		{"ke0cph-1", true},
		{"W1AW", true},
		{"NOCALL", false},
		{"nocall", false},
		{"KE0CPH📻", false},
		{"KE0 CPH", false},
		{" KE0CPH", true},
		{"KE0CPH-", false},
		{"KE0CPH-16", false},
		{"KE0CPH-99", false},
		{"KE0CPH-01", false},
		{"TOOLONGCALL", false},
		{"AB", false},
		{"", false},
		{"KE0-CPH", false},
	}
	for _, tc := range cases {
		if got := ValidCallsign(tc.in); got != tc.want {
			t.Errorf("ValidCallsign(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestCallsignInputOK(t *testing.T) {
	if !CallsignInputOK("KE0CPH-") {
		t.Fatal("trailing hyphen should be allowed while typing")
	}
	if !CallsignInputOK("ke0cph") {
		t.Fatal("lowercase should be accepted as input")
	}
	if CallsignInputOK("KE0CPH📻") || CallsignInputOK("KE0 CPH") {
		t.Fatal("emoji and spaces must be rejected")
	}
}

func TestLoadClearsBadCallsign(t *testing.T) {
	cfg := Default()
	cfg.MyCallsign = "KE0CPH📻"
	if cfg.Normalize().MyCallsign != "" {
		t.Fatal("bad callsign should be treated as unset")
	}
	nocall := Default()
	nocall.MyCallsign = "NOCALL"
	if nocall.Normalize().CallsignReady() {
		t.Fatal("NOCALL must not be ready")
	}
}
