package ui

import "testing"

func TestRXMeterColor(t *testing.T) {
	cases := []struct {
		pct  int
		want string
	}{
		{0, rxColorRed},
		{10, rxColorRed},
		{11, rxColorYellow},
		{25, rxColorYellow},
		{26, rxColorGreen},
		{65, rxColorGreen},
		{66, rxColorYellow},
		{80, rxColorYellow},
		{81, rxColorOrange},
		{90, rxColorOrange},
		{91, rxColorRed},
		{100, rxColorRed},
	}
	for _, tc := range cases {
		if got := rxMeterColor(tc.pct); got != tc.want {
			t.Errorf("rxMeterColor(%d) = %s, want %s", tc.pct, got, tc.want)
		}
	}
}

func TestFormatDriveDB(t *testing.T) {
	cases := []struct {
		tenths int
		want   string
	}{
		{-60, "-6.0 dB"},
		{0, "0.0 dB"},
		{-300, "-30.0 dB"},
		{-1, "-0.1 dB"},
		{-125, "-12.5 dB"},
	}
	for _, tc := range cases {
		if got := formatDriveDB(tc.tenths); got != tc.want {
			t.Errorf("formatDriveDB(%d) = %q, want %q", tc.tenths, got, tc.want)
		}
	}
}
