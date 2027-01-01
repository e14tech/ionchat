package ui

import "testing"

func TestChooseEmojiPicker(t *testing.T) {
	cases := []struct {
		goos   string
		plasma bool
		want   emojiPickerKind
	}{
		{"darwin", false, emojiPickerNative},
		{"windows", true, emojiPickerNative},
		{"linux", true, emojiPickerPlasma},
		{"linux", false, emojiPickerGrid},
		{"freebsd", true, emojiPickerGrid},
	}
	for _, tc := range cases {
		if got := chooseEmojiPicker(tc.goos, tc.plasma); got != tc.want {
			t.Errorf("chooseEmojiPicker(%q, %v) = %v, want %v", tc.goos, tc.plasma, got, tc.want)
		}
	}
}
