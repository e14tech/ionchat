//go:build darwin

package ui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

static void ionchatShowEmojiPalette(void) {
	[NSApp orderFrontCharacterPalette:nil];
}
*/
import "C"

func showNativeEmojiPicker() bool {
	C.ionchatShowEmojiPalette()
	return true
}

func startPlasmaEmojier() bool { return false }
