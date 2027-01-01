package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/e14tech/ionchat/internal/config"
	"github.com/e14tech/ionchat/internal/tnc"
)

// Drive sliders are tenths of a dB. IonLink has no drive command yet, so
// the range follows the usual digital-mode TX scale of -30.0 dB to 0.0 dB.
const (
	driveMinTenths     = -300
	driveMaxTenths     = 0
	driveDefaultTenths = -60
)

func formatDriveDB(tenths int) string {
	return fmt.Sprintf("%.1f dB", float64(tenths)/10)
}

// RX meter zones match a WSJT-style level display. Tune these thresholds
// in one place; rxMeterColor maps a 0-100 reading onto the zone color.
const (
	rxTooQuietMax = 10
	rxLowMax      = 25
	rxGoodMax     = 65
	rxHotMax      = 80
	rxClipMax     = 90

	rxColorRed    = "#c62828"
	rxColorYellow = "#f9a825"
	rxColorGreen  = "#2e7d32"
	rxColorOrange = "#ef6c00"
	rxColorGray   = "#9aa3ad"
)

func rxMeterColor(pct int) string {
	switch {
	case pct <= rxTooQuietMax:
		return rxColorRed
	case pct <= rxLowMax:
		return rxColorYellow
	case pct <= rxGoodMax:
		return rxColorGreen
	case pct <= rxHotMax:
		return rxColorYellow
	case pct <= rxClipMax:
		return rxColorOrange
	default:
		return rxColorRed
	}
}

func rxMeterStyle(pct int, live bool) string {
	color := rxColorGray
	if live {
		color = rxMeterColor(pct)
	}
	return "QProgressBar { border: 1px solid #c9d4e3; border-radius: 4px; text-align: center; background: #eef1f5; }" +
		"QProgressBar::chunk { background: " + color + "; }"
}

const levelsExplainer = "Why two drive levels? IonLink sends data two ways. FSK (used for calling, control and slow data) is a steady tone, so its power stays even. OFDM (used for fast data) is many tones at once, and its peaks run much higher than its average. At the same setting, OFDM can push your radio's ALC much harder than FSK, which distorts the signal and causes splatter. So each one gets its own level.\n\nHow to set them: press Tune for each one. IonLink sends a few seconds of that exact signal carrying your callsign. Turn the slider up until you reach the power you want with no ALC movement at all. Ideally the ALC shouldn't move. Any ALC action means the radio is squashing the signal. Each setting is saved for this sound card.\n\nRX gain sets how loud the radio's audio comes in. Aim for the meter in the green, never the red."

const (
	tipFSKDrive  = "FSK drive level. Turn the slider up until you reach the power you want with no ALC movement at all. Ideally the ALC shouldn't move. Any ALC action means the radio is squashing the signal."
	tipOFDMDrive = "OFDM drive level. Turn the slider up until you reach the power you want with no ALC movement at all. Ideally the ALC shouldn't move. Any ALC action means the radio is squashing the signal."
	tipRXGain    = "Receive audio gain. Aim for the meter in the green. Yellow or red at either end means the audio is too quiet or too hot."
	tipTuneFSK   = "Send a few seconds of FSK carrying your callsign. Turn the slider up until you reach the power you want with no ALC movement at all. Ideally the ALC shouldn't move. Any ALC action means the radio is squashing the signal."
	tipTuneOFDM  = "Send a few seconds of OFDM carrying your callsign. Turn the slider up until you reach the power you want with no ALC movement at all. Ideally the ALC shouldn't move. Any ALC action means the radio is squashing the signal."
)

type settingsDialog struct {
	dlg   *qt.QDialog
	tabs  *qt.QTabWidget
	okBtn *qt.QPushButton

	call     *qt.QLineEdit
	keep     *qt.QSpinBox
	download *qt.QLineEdit

	inDev     *qt.QComboBox
	outDev    *qt.QComboBox
	audioNote *qt.QLabel

	rigChoice  *qt.QComboBox
	rigStack   *qt.QStackedWidget
	noneRadio  *qt.QRadioButton
	voxRadio   *qt.QRadioButton
	xmlrpcURL  *qt.QLineEdit
	serialPort *qt.QLineEdit
	pttLead    *qt.QSpinBox
	pttTail    *qt.QSpinBox

	launchBox *qt.QCheckBox
	ionPath   *qt.QLineEdit
	host      *qt.QLineEdit
	control   *qt.QSpinBox
	bw        *qt.QComboBox

	fskDrive  *qt.QSlider
	ofdmDrive *qt.QSlider
	rxGain    *qt.QSlider
	fskLevel  *qt.QLabel
	ofdmLevel *qt.QLabel
	rxMeter   *qt.QProgressBar
	tuneFSK   *qt.QPushButton
	tuneOFDM  *qt.QPushButton

	inIDs  []string
	outIDs []string
}

func newSettingsDialog(parent *qt.QWidget, cfg config.Config) *settingsDialog {
	cfg = cfg.Normalize()
	s := &settingsDialog{}
	s.dlg = qt.NewQDialog(parent)
	s.dlg.SetWindowTitle("Settings")
	s.dlg.Resize(680, 720)

	root := qt.NewQVBoxLayout(s.dlg.QWidget)
	s.dlg.SetLayout(root.QLayout)

	s.tabs = qt.NewQTabWidget(s.dlg.QWidget)
	root.AddWidget(s.tabs.QWidget)

	s.tabs.AddTab(s.buildStation(cfg), "Station")
	s.tabs.AddTab(s.buildSound(cfg), "Sound card")
	s.tabs.AddTab(s.buildRig(cfg), "Rig control")
	s.tabs.AddTab(s.buildIonLink(cfg), "IonLink")
	s.tabs.AddTab(s.buildLevels(), "Levels && Tune")

	buttons := qt.NewQDialogButtonBox4(qt.QDialogButtonBox__Ok | qt.QDialogButtonBox__Cancel)
	root.AddWidget(buttons.QWidget)
	s.okBtn = buttons.Button(qt.QDialogButtonBox__Ok)
	buttons.OnAccepted(s.dlg.Accept)
	buttons.OnRejected(s.dlg.Reject)
	s.refreshSaveEnabled()
	return s
}

func (s *settingsDialog) refreshSaveEnabled() {
	if s.okBtn == nil || s.call == nil {
		return
	}
	text := strings.TrimSpace(s.call.Text())
	s.okBtn.SetEnabled(text == "" || config.ValidCallsign(text))
}

func (s *settingsDialog) buildStation(cfg config.Config) *qt.QWidget {
	page := qt.NewQWidget2()
	form := qt.NewQFormLayout(page)
	page.SetLayout(form.QLayout)

	s.call = qt.NewQLineEdit2()
	s.call.SetText(cfg.MyCallsign)
	bindCallsignEdit(s.call, s.refreshSaveEnabled)
	s.call.SetPlaceholderText("Required before IonChat will transmit")
	form.AddRow3("Callsign", s.call.QWidget)

	hint := qt.NewQLabel3("IonChat never transmits until a callsign is set.")
	hint.SetWordWrap(true)
	form.AddRowWithWidget(hint.QWidget)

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
	return page
}

func (s *settingsDialog) buildSound(cfg config.Config) *qt.QWidget {
	page := qt.NewQWidget2()
	form := qt.NewQFormLayout(page)
	page.SetLayout(form.QLayout)

	s.inDev = qt.NewQComboBox2()
	s.outDev = qt.NewQComboBox2()
	form.AddRow3("Input", s.inDev.QWidget)
	form.AddRow3("Output", s.outDev.QWidget)

	refresh := qt.NewQPushButton3("Refresh devices")
	form.AddRowWithWidget(refresh.QWidget)
	s.audioNote = qt.NewQLabel3("")
	s.audioNote.SetWordWrap(true)
	form.AddRowWithWidget(s.audioNote.QWidget)

	s.fillAudio(cfg)
	refresh.OnClicked(func() { s.fillAudio(s.partialConfig(cfg)) })
	return page
}

func (s *settingsDialog) fillAudio(cfg config.Config) {
	s.inDev.Clear()
	s.outDev.Clear()
	s.inIDs = nil
	s.outIDs = nil

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	devs, err := tnc.ListAudio(ctx, cfg.IonLinkPath)
	if err != nil {
		s.audioNote.SetText("Could not list sound cards. IonLink --list-audio is needed. Using saved device IDs.")
		s.addAudioFallback(s.inDev, &s.inIDs, cfg.InDev)
		s.addAudioFallback(s.outDev, &s.outIDs, cfg.OutDev)
		return
	}
	s.audioNote.SetText("Friendly names come from ionlink --list-audio. Monitor capture devices are hidden.")
	s.addAudioDevices(s.inDev, &s.inIDs, tnc.FilterAudio(devs, "capture"), cfg.InDev)
	s.addAudioDevices(s.outDev, &s.outIDs, tnc.FilterAudio(devs, "playback"), cfg.OutDev)
}

func (s *settingsDialog) addAudioFallback(box *qt.QComboBox, ids *[]string, saved string) {
	if saved == "" {
		saved = "default"
	}
	box.AddItem3(saved, qt.NewQVariant11(saved))
	*ids = append(*ids, saved)
}

func (s *settingsDialog) addAudioDevices(box *qt.QComboBox, ids *[]string, devs []tnc.AudioDevice, saved string) {
	if len(devs) == 0 {
		s.addAudioFallback(box, ids, saved)
		return
	}
	selected := 0
	for i, d := range devs {
		box.AddItem3(d.DisplayName(), qt.NewQVariant11(d.ID))
		*ids = append(*ids, d.ID)
		if d.ID == saved || (saved == "default" && d.IsDefault) {
			selected = i
		}
	}
	box.SetCurrentIndex(selected)
}

func (s *settingsDialog) selectedID(box *qt.QComboBox, ids []string) string {
	i := box.CurrentIndex()
	if i >= 0 && i < len(ids) {
		return ids[i]
	}
	if data := box.ItemData(i); data != nil {
		if id := strings.TrimSpace(data.ToString()); id != "" {
			return id
		}
	}
	return "default"
}

func (s *settingsDialog) buildRig(cfg config.Config) *qt.QWidget {
	page := qt.NewQWidget2()
	layout := qt.NewQVBoxLayout(page)
	page.SetLayout(layout.QLayout)

	s.rigChoice = qt.NewQComboBox2()
	s.rigChoice.AddItem("None/VOX")
	s.rigChoice.AddItem("XML-RPC (flrig)")
	s.rigChoice.AddItem("Serial RTS/DTR")
	layout.AddWidget(s.rigChoice.QWidget)

	s.rigStack = qt.NewQStackedWidget(page)
	layout.AddWidget(s.rigStack.QWidget)

	nonePage := qt.NewQWidget2()
	noneForm := qt.NewQVBoxLayout(nonePage)
	nonePage.SetLayout(noneForm.QLayout)
	s.noneRadio = qt.NewQRadioButton3("None (no PTT)")
	s.voxRadio = qt.NewQRadioButton3("VOX")
	noneForm.AddWidget(s.noneRadio.QWidget)
	noneForm.AddWidget(s.voxRadio.QWidget)
	noneForm.AddStretch()
	s.rigStack.AddWidget(nonePage)

	xmlPage := qt.NewQWidget2()
	xmlForm := qt.NewQFormLayout(xmlPage)
	xmlPage.SetLayout(xmlForm.QLayout)
	s.xmlrpcURL = qt.NewQLineEdit2()
	s.xmlrpcURL.SetText(cfg.XMLRPCURL)
	xmlForm.AddRow3("XML-RPC URL", s.xmlrpcURL.QWidget)
	s.rigStack.AddWidget(xmlPage)

	serPage := qt.NewQWidget2()
	serForm := qt.NewQFormLayout(serPage)
	serPage.SetLayout(serForm.QLayout)
	s.serialPort = qt.NewQLineEdit2()
	s.serialPort.SetText(cfg.SerialPort)
	s.serialPort.SetPlaceholderText("/dev/ttyUSB0")
	serForm.AddRow3("Serial port", s.serialPort.QWidget)
	s.pttLead = qt.NewQSpinBox2()
	s.pttLead.SetRange(0, 2000)
	s.pttLead.SetSuffix(" ms")
	s.pttLead.SetValue(cfg.PTTLeadMs)
	serForm.AddRow3("PTT lead", s.pttLead.QWidget)
	s.pttTail = qt.NewQSpinBox2()
	s.pttTail.SetRange(0, 2000)
	s.pttTail.SetSuffix(" ms")
	s.pttTail.SetValue(cfg.PTTTailMs)
	serForm.AddRow3("PTT tail", s.pttTail.QWidget)
	s.rigStack.AddWidget(serPage)

	switch cfg.PTTMode {
	case "xmlrpc":
		s.rigChoice.SetCurrentIndex(1)
		s.rigStack.SetCurrentIndex(1)
	case "serial":
		s.rigChoice.SetCurrentIndex(2)
		s.rigStack.SetCurrentIndex(2)
	default:
		s.rigChoice.SetCurrentIndex(0)
		s.rigStack.SetCurrentIndex(0)
		if cfg.PTTMode == "none" {
			s.noneRadio.SetChecked(true)
		} else {
			s.voxRadio.SetChecked(true)
		}
	}
	s.rigChoice.OnCurrentIndexChanged(func(index int) {
		s.rigStack.SetCurrentIndex(index)
	})
	layout.AddStretch()
	return page
}

func (s *settingsDialog) buildIonLink(cfg config.Config) *qt.QWidget {
	page := qt.NewQWidget2()
	form := qt.NewQFormLayout(page)
	page.SetLayout(form.QLayout)

	s.launchBox = qt.NewQCheckBox3("Launch the bundled IonLink")
	s.launchBox.SetChecked(cfg.LaunchIonLink)
	form.AddRowWithWidget(s.launchBox.QWidget)

	pathRow := qt.NewQWidget2()
	pathLayout := qt.NewQHBoxLayout(pathRow)
	pathRow.SetLayout(pathLayout.QLayout)
	s.ionPath = qt.NewQLineEdit2()
	s.ionPath.SetText(cfg.IonLinkPath)
	browse := qt.NewQPushButton3("Browse...")
	pathLayout.AddWidget(s.ionPath.QWidget)
	pathLayout.AddWidget(browse.QWidget)
	browse.OnClicked(func() {
		path := qt.QFileDialog_GetOpenFileName3(s.dlg.QWidget, "IonLink program", s.ionPath.Text())
		if path != "" {
			s.ionPath.SetText(path)
		}
	})
	form.AddRow3("IonLink program", pathRow)

	note := qt.NewQLabel3("Uncheck launch to attach to an IonLink that is already running.")
	note.SetWordWrap(true)
	form.AddRowWithWidget(note.QWidget)

	s.host = qt.NewQLineEdit2()
	s.host.SetText(cfg.Host)
	form.AddRow3("Existing host", s.host.QWidget)

	s.control = qt.NewQSpinBox2()
	s.control.SetRange(1, 65535)
	s.control.SetValue(cfg.ControlPort)
	form.AddRow3("Port", s.control.QWidget)

	s.bw = qt.NewQComboBox2()
	s.bw.AddItem("2300")
	s.bw.AddItem("500")
	if cfg.Bandwidth == 500 {
		s.bw.SetCurrentIndex(1)
	}
	form.AddRow3("Bandwidth", s.bw.QWidget)
	return page
}

func (s *settingsDialog) buildLevels() *qt.QWidget {
	page := qt.NewQWidget2()
	layout := qt.NewQVBoxLayout(page)
	page.SetLayout(layout.QLayout)

	explainer := qt.NewQLabel3(levelsExplainer)
	explainer.SetWordWrap(true)
	explainer.SetStyleSheet("background:#eef4fb; border:1px solid #c5d4e8; padding:8px; color:#222;")
	layout.AddWidget(explainer.QWidget)

	note := qt.NewQLabel3("Needs a newer IonLink")
	note.SetStyleSheet("color:#8a5a00; font-weight:bold;")
	layout.AddWidget(note.QWidget)

	s.fskDrive, s.fskLevel, s.tuneFSK = s.addDriveRow(layout, "FSK drive", tipFSKDrive, "Tune FSK", tipTuneFSK)
	s.ofdmDrive, s.ofdmLevel, s.tuneOFDM = s.addDriveRow(layout, "OFDM drive", tipOFDMDrive, "Tune OFDM", tipTuneOFDM)

	rxRow := qt.NewQWidget2()
	rxLayout := qt.NewQHBoxLayout(rxRow)
	rxRow.SetLayout(rxLayout.QLayout)
	rxLayout.AddWidget(qt.NewQLabel3("RX gain").QWidget)
	s.rxGain = qt.NewQSlider3(qt.Horizontal)
	s.rxGain.SetRange(0, 100)
	s.rxGain.SetValue(50)
	s.rxGain.SetToolTip(tipRXGain)
	rxLayout.AddWidget(s.rxGain.QWidget)
	s.rxMeter = qt.NewQProgressBar2()
	s.rxMeter.SetRange(0, 100)
	s.rxMeter.SetValue(0)
	s.rxMeter.SetTextVisible(true)
	s.rxMeter.SetFormat("RX %p%")
	s.setRXMeter(0, false)
	s.rxMeter.OnValueChanged(func(value int) {
		s.rxMeter.SetStyleSheet(rxMeterStyle(value, s.rxMeter.IsEnabled()))
	})
	rxLayout.AddWidget(s.rxMeter.QWidget)
	layout.AddWidget(rxRow)

	s.fskDrive.SetEnabled(false)
	s.ofdmDrive.SetEnabled(false)
	s.rxGain.SetEnabled(false)
	s.fskLevel.SetEnabled(false)
	s.ofdmLevel.SetEnabled(false)
	s.rxMeter.SetEnabled(false)
	s.tuneFSK.SetEnabled(false)
	s.tuneOFDM.SetEnabled(false)

	layout.AddStretch()
	return page
}

func (s *settingsDialog) setRXMeter(pct int, live bool) {
	if s.rxMeter == nil {
		return
	}
	s.rxMeter.SetEnabled(live)
	s.rxMeter.SetValue(pct)
	s.rxMeter.SetStyleSheet(rxMeterStyle(pct, live))
}

func (s *settingsDialog) addDriveRow(layout *qt.QVBoxLayout, label, tip, tune, tuneTip string) (*qt.QSlider, *qt.QLabel, *qt.QPushButton) {
	row := qt.NewQWidget2()
	rowLayout := qt.NewQHBoxLayout(row)
	row.SetLayout(rowLayout.QLayout)
	rowLayout.AddWidget(qt.NewQLabel3(label).QWidget)
	slider := qt.NewQSlider3(qt.Horizontal)
	slider.SetRange(driveMinTenths, driveMaxTenths)
	slider.SetSingleStep(1)
	slider.SetPageStep(10)
	slider.SetValue(driveDefaultTenths)
	slider.SetToolTip(tip)
	rowLayout.AddWidget(slider.QWidget)
	level := qt.NewQLabel3(formatDriveDB(slider.Value()))
	level.SetAlignment(qt.AlignRight | qt.AlignVCenter)
	level.SetMinimumWidth(64)
	level.SetToolTip(tip)
	slider.OnValueChanged(func(value int) {
		level.SetText(formatDriveDB(value))
	})
	rowLayout.AddWidget(level.QWidget)
	btn := qt.NewQPushButton3(tune)
	btn.SetToolTip(tuneTip)
	rowLayout.AddWidget(btn.QWidget)
	layout.AddWidget(row)
	return slider, level, btn
}

func (s *settingsDialog) exec() bool {
	return s.dlg.Exec() == int(qt.QDialog__Accepted)
}

func (s *settingsDialog) showTab(index int) {
	s.tabs.SetCurrentIndex(index)
	s.dlg.Show()
	s.dlg.Raise()
}

func (s *settingsDialog) partialConfig(base config.Config) config.Config {
	base.IonLinkPath = s.ionPath.Text()
	return base.Normalize()
}

func (s *settingsDialog) config() config.Config {
	ptt := "vox"
	switch s.rigChoice.CurrentIndex() {
	case 1:
		ptt = "xmlrpc"
	case 2:
		ptt = "serial"
	default:
		if s.noneRadio.IsChecked() {
			ptt = "none"
		}
	}
	bw := 2300
	if s.bw.CurrentText() == "500" {
		bw = 500
	}
	port := s.control.Value()
	return config.Config{
		MyCallsign:       s.call.Text(),
		Host:             s.host.Text(),
		ControlPort:      port,
		DataPort:         port + 1,
		KeepaliveSeconds: s.keep.Value(),
		DownloadsDir:     s.download.Text(),
		LaunchIonLink:    s.launchBox.IsChecked(),
		IonLinkPath:      s.ionPath.Text(),
		Bandwidth:        bw,
		InDev:            s.selectedID(s.inDev, s.inIDs),
		OutDev:           s.selectedID(s.outDev, s.outIDs),
		PTTMode:          ptt,
		XMLRPCURL:        s.xmlrpcURL.Text(),
		SerialPort:       s.serialPort.Text(),
		PTTLeadMs:        s.pttLead.Value(),
		PTTTailMs:        s.pttTail.Value(),
	}.Normalize()
}
