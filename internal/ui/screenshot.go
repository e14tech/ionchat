package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/e14tech/ionchat/internal/tnc"
)

// PrepareScreenshot fills the main window with sample traffic for docs.
func (a *App) PrepareScreenshot() {
	cfg := a.currentConfig()
	cfg.MyCallsign = "KE0CPH"
	a.storeConfig(cfg)
	a.refreshGate()
	a.remoteCall.SetText("W1AW")
	a.applyTelemetry(tnc.Telemetry{
		State:     tnc.StateConnected,
		Peer:      "W1AW",
		Role:      tnc.RoleISS,
		SNR:       12.4,
		HasSNR:    true,
		Gear:      0,
		HasGear:   true,
		Buffer:    0,
		HasBuffer: true,
	})
	a.transcript.Clear()
	a.appendSystem("Connected to W1AW")
	a.appendHTML(transcriptMessageHTML("16:02:11", "KE0CPH", "Hello from the shack 📻⚡", "KE0CPH"))
	a.appendHTML(transcriptMessageHTML("16:02:18", "W1AW", "Copy that 😂 73 de W1AW", "KE0CPH"))
	a.typingLbl.SetText("W1AW is typing...")
	a.compose.SetPlainText("See you on 20m 📻 73")
	a.status.ShowMessage("Connected to W1AW")
}

// SaveScreenshots writes the main window and two Settings pages.
func (a *App) SaveScreenshots(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	a.PrepareScreenshot()
	a.window.Show()
	a.window.Raise()
	settle()
	if err := grabWidget(a.window.QWidget, filepath.Join(dir, "ionchat-main.png")); err != nil {
		return err
	}

	dlg := newSettingsDialog(a.window.QWidget, a.currentConfig())
	a.settings = dlg
	dlg.showTab(2) // Rig control
	settle()
	if err := grabWidget(dlg.dlg.QWidget, filepath.Join(dir, "ionchat-settings-rig.png")); err != nil {
		return err
	}
	dlg.showTab(4) // Levels & Tune
	settle()
	if err := grabWidget(dlg.dlg.QWidget, filepath.Join(dir, "ionchat-settings-levels.png")); err != nil {
		return err
	}
	dlg.dlg.Close()
	return nil
}

func settle() {
	for i := 0; i < 8; i++ {
		qt.QCoreApplication_ProcessEvents()
		time.Sleep(40 * time.Millisecond)
	}
}

func grabWidget(w *qt.QWidget, path string) error {
	pix := w.Grab()
	if pix == nil || pix.IsNull() {
		return fmt.Errorf("grab %s: empty pixmap", path)
	}
	if !pix.Save(path) {
		return fmt.Errorf("save %s failed", path)
	}
	return nil
}
