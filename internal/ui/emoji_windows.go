//go:build windows

package ui

import (
	"syscall"
	"unsafe"
)

const (
	vkLWin        = 0x5B
	vkOEMPeriod   = 0xBE
	inputKeyboard = 1
	keyeventfUp   = 0x0002
)

type winKeybdInput struct {
	vk        uint16
	scan      uint16
	flags     uint32
	time      uint32
	extraInfo uintptr
}

type winInput struct {
	typ uint32
	_   uint32
	ki  winKeybdInput
	_   [8]byte
}

var (
	user32        = syscall.NewLazyDLL("user32.dll")
	procSendInput = user32.NewProc("SendInput")
)

func showNativeEmojiPicker() bool {
	inputs := []winInput{
		keyboardEvent(vkLWin, false),
		keyboardEvent(vkOEMPeriod, false),
		keyboardEvent(vkOEMPeriod, true),
		keyboardEvent(vkLWin, true),
	}
	n, _, _ := procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	return n == uintptr(len(inputs))
}

func keyboardEvent(vk uint16, up bool) winInput {
	in := winInput{typ: inputKeyboard}
	in.ki.vk = vk
	if up {
		in.ki.flags = keyeventfUp
	}
	return in
}

func startPlasmaEmojier() bool { return false }
