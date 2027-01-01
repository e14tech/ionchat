// Command ionchat is a native Qt 6 HF keyboard-to-keyboard chat client for IonLink.
package main

import (
	"fmt"
	"os"

	qt "github.com/mappu/miqt/qt6"

	"github.com/e14tech/ionchat/internal/ui"
	"github.com/e14tech/ionchat/internal/version"
)

func main() {
	if wantsVersion(os.Args[1:]) {
		fmt.Println("ionchat " + version.String())
		return
	}

	qt.QCoreApplication_SetOrganizationName("e14tech")
	qt.QCoreApplication_SetApplicationName("ionchat")
	qt.NewQApplication(os.Args)
	qt.QApplication_SetFont(qt.NewQFont3([]string{"DejaVu Sans", "Symbola", "Emoji One", "Noto Color Emoji"}))

	app, err := ui.New()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ionchat: %v\n", err)
		os.Exit(1)
	}
	app.Show()

	if dir := screenshotDir(os.Args[1:]); dir != "" {
		if err := app.SaveScreenshots(dir); err != nil {
			fmt.Fprintf(os.Stderr, "ionchat screenshot: %v\n", err)
			os.Exit(1)
		}
		return
	}

	qt.QApplication_Exec()
}

func wantsVersion(args []string) bool {
	for _, arg := range args {
		if arg == "--version" || arg == "-version" {
			return true
		}
	}
	return false
}

func screenshotDir(args []string) string {
	for i, arg := range args {
		if arg == "--screenshot-dir" && i+1 < len(args) {
			return args[i+1]
		}
		if len(arg) > 17 && arg[:17] == "--screenshot-dir=" {
			return arg[17:]
		}
	}
	return ""
}
