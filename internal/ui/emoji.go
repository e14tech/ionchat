package ui

import (
	"os/exec"
	"runtime"

	qt "github.com/mappu/miqt/qt6"
)

var commonEmoji = []string{
	"😀", "😁", "😂", "🤣", "😊", "😍", "😘", "😎",
	"🙂", "😉", "😢", "😭", "😡", "🤔", "😴", "🤗",
	"👍", "👎", "👏", "🙏", "💪", "👋", "🤝", "✌️",
	"❤️", "💙", "💚", "💛", "⭐", "🔥", "✨", "🎉",
	"📻", "📡", "⚡", "☀️", "🌙", "☁️", "🌧️", "❄️",
	"✅", "❌", "❓", "❗", "💬", "📎", "📷", "🎵",
}

type emojiPickerKind int

const (
	emojiPickerNative emojiPickerKind = iota
	emojiPickerPlasma
	emojiPickerGrid
)

// chooseEmojiPicker picks the OS picker when one exists. Linux uses
// plasma-emojier when it is on PATH, otherwise the in-app grid.
func chooseEmojiPicker(goos string, plasmaAvailable bool) emojiPickerKind {
	switch goos {
	case "darwin", "windows":
		return emojiPickerNative
	case "linux":
		if plasmaAvailable {
			return emojiPickerPlasma
		}
	}
	return emojiPickerGrid
}

func plasmaEmojierAvailable() bool {
	_, err := exec.LookPath("plasma-emojier")
	return err == nil
}

func (a *App) openEmojiPicker() {
	if a.compose != nil {
		a.compose.SetFocus()
	}
	switch chooseEmojiPicker(runtime.GOOS, plasmaEmojierAvailable()) {
	case emojiPickerNative:
		if showNativeEmojiPicker() {
			return
		}
	case emojiPickerPlasma:
		if startPlasmaEmojier() {
			if a.status != nil {
				a.status.ShowMessage("Pick an emoji, then paste")
			}
			return
		}
	}
	a.openEmojiGrid()
}

func (a *App) openEmojiGrid() {
	dlg := qt.NewQDialog(a.window.QWidget)
	dlg.SetWindowTitle("Emoji")
	grid := qt.NewQGridLayout(dlg.QWidget)
	dlg.SetLayout(grid.QLayout)
	cols := 8
	for i, em := range commonEmoji {
		em := em
		btn := qt.NewQPushButton3(em)
		btn.OnClicked(func() {
			a.insertEmoji(em)
			dlg.Accept()
		})
		grid.AddWidget2(btn.QWidget, i/cols, i%cols)
	}
	dlg.AdjustSize()
	dlg.Exec()
}

func (a *App) insertEmoji(em string) {
	if a.compose == nil {
		return
	}
	a.compose.InsertPlainText(em)
	a.compose.SetFocus()
}
