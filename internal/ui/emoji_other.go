//go:build !darwin && !windows

package ui

import (
	"os/exec"
	"syscall"
)

func showNativeEmojiPicker() bool { return false }

func startPlasmaEmojier() bool {
	path, err := exec.LookPath("plasma-emojier")
	if err != nil {
		return false
	}
	cmd := exec.Command(path)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return false
	}
	go func() { _ = cmd.Wait() }()
	return true
}
