package ui

import (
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

func (a *App) openEmojiPicker() {
	dlg := qt.NewQDialog(a.window.QWidget)
	dlg.SetWindowTitle("Emoji")
	dlg.Resize(320, 240)
	grid := qt.NewQGridLayout(dlg.QWidget)
	dlg.SetLayout(grid.QLayout)
	cols := 8
	for i, em := range commonEmoji {
		em := em
		btn := qt.NewQPushButton3(em)
		btn.SetFixedSize2(32, 32)
		btn.OnClicked(func() {
			a.insertEmoji(em)
			dlg.Accept()
		})
		grid.AddWidget2(btn.QWidget, i/cols, i%cols)
	}
	dlg.Exec()
}

func (a *App) insertEmoji(em string) {
	if a.compose == nil {
		return
	}
	a.compose.InsertPlainText(em)
	a.compose.SetFocus()
}
