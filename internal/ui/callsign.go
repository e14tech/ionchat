package ui

import (
	"strings"

	qt "github.com/mappu/miqt/qt6"

	"github.com/e14tech/ionchat/internal/config"
	"github.com/e14tech/ionchat/internal/tnc"
)

const callsignInputPattern = `^[A-Za-z0-9]{0,10}(-([0-9]|1[0-5])?)?$`

func bindCallsignEdit(edit *qt.QLineEdit, onChange func()) {
	if edit == nil {
		return
	}
	edit.SetMaxLength(tnc.CallsignMaxLen)
	re := qt.NewQRegularExpression2(callsignInputPattern)
	edit.SetValidator(qt.NewQRegularExpressionValidator2(re).QValidator)
	var fixing bool
	edit.OnTextChanged(func(text string) {
		if fixing {
			return
		}
		cleaned := config.SanitizeCallsignInput(text)
		if cleaned != text {
			fixing = true
			pos := edit.CursorPosition()
			edit.SetText(cleaned)
			if pos > len([]rune(cleaned)) {
				pos = len([]rune(cleaned))
			}
			edit.SetCursorPosition(pos)
			fixing = false
		} else if text != strings.ToUpper(text) {
			fixing = true
			pos := edit.CursorPosition()
			edit.SetText(strings.ToUpper(text))
			edit.SetCursorPosition(pos)
			fixing = false
		}
		if onChange != nil {
			onChange()
		}
	})
}
