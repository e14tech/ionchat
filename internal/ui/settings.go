package ui

import (
	qt "github.com/mappu/miqt/qt6"

	"github.com/e14tech/ionchat/internal/config"
)

type settingsDialog struct {
	dlg *qt.QDialog

	call     *qt.QLineEdit
	host     *qt.QLineEdit
	control  *qt.QSpinBox
	data     *qt.QSpinBox
	keep     *qt.QSpinBox
	download *qt.QLineEdit
	encoding *qt.QComboBox
}

func newSettingsDialog(parent *qt.QWidget, cfg config.Config) *settingsDialog {
	cfg = cfg.Normalize()
	s := &settingsDialog{}
	s.dlg = qt.NewQDialog(parent)
	s.dlg.SetWindowTitle("Settings")
	s.dlg.Resize(460, 320)

	form := qt.NewQFormLayout(s.dlg.QWidget)
	s.dlg.SetLayout(form.QLayout)

	s.call = qt.NewQLineEdit2()
	s.call.SetText(cfg.MyCallsign)
	form.AddRow3("My Callsign", s.call.QWidget)

	s.host = qt.NewQLineEdit2()
	s.host.SetText(cfg.Host)
	form.AddRow3("IonLink TCP Host", s.host.QWidget)

	s.control = qt.NewQSpinBox2()
	s.control.SetRange(1, 65535)
	s.control.SetValue(cfg.ControlPort)
	form.AddRow3("Control Port", s.control.QWidget)

	s.data = qt.NewQSpinBox2()
	s.data.SetRange(1, 65535)
	s.data.SetValue(cfg.DataPort)
	form.AddRow3("Data Port", s.data.QWidget)

	s.keep = qt.NewQSpinBox2()
	s.keep.SetRange(5, 600)
	s.keep.SetSuffix(" s")
	s.keep.SetValue(cfg.KeepaliveSeconds)
	form.AddRow3("Keepalive Interval", s.keep.QWidget)

	row := qt.NewQWidget2()
	rowLayout := qt.NewQHBoxLayout(row)
	row.SetLayout(rowLayout.QLayout)
	s.download = qt.NewQLineEdit2()
	s.download.SetText(cfg.DownloadsDir)
	browse := qt.NewQPushButton3("Browse...")
	rowLayout.AddWidget(s.download.QWidget)
	rowLayout.AddWidget(browse.QWidget)
	browse.OnClicked(func() {
		dir := qt.QFileDialog_GetExistingDirectory3(s.dlg.QWidget, "Downloads Folder", s.download.Text())
		if dir != "" {
			s.download.SetText(dir)
		}
	})
	form.AddRow3("Downloads Folder", row)

	s.encoding = qt.NewQComboBox2()
	s.encoding.AddItem("Unicode (UTF-8)")
	s.encoding.AddItem("ASCII")
	if cfg.TextEncoding == config.EncodingASCII {
		s.encoding.SetCurrentIndex(1)
	}
	form.AddRow3("TX Encoding", s.encoding.QWidget)

	buttons := qt.NewQDialogButtonBox4(qt.QDialogButtonBox__Ok | qt.QDialogButtonBox__Cancel)
	form.AddRowWithWidget(buttons.QWidget)
	buttons.OnAccepted(s.dlg.Accept)
	buttons.OnRejected(s.dlg.Reject)
	return s
}

func (s *settingsDialog) exec() bool {
	return s.dlg.Exec() == int(qt.QDialog__Accepted)
}

func (s *settingsDialog) config() config.Config {
	return config.Config{
		MyCallsign:       s.call.Text(),
		Host:             s.host.Text(),
		ControlPort:      s.control.Value(),
		DataPort:         s.data.Value(),
		KeepaliveSeconds: s.keep.Value(),
		DownloadsDir:     s.download.Text(),
		TextEncoding:     encodingFromCombo(s.encoding.CurrentIndex()),
	}.Normalize()
}

func encodingFromCombo(index int) string {
	if index == 1 {
		return config.EncodingASCII
	}
	return config.EncodingUTF8
}
