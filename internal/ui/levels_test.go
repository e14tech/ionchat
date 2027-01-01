package ui

import "testing"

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
