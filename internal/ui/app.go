// Package ui implements the native Qt 6 ionchat window.
package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/e14tech/ionchat/internal/config"
	"github.com/e14tech/ionchat/internal/session"
	"github.com/e14tech/ionchat/internal/tnc"
	"github.com/e14tech/ionchat/internal/version"
)

const windowStyle = `
QMainWindow, QDialog, QWidget { background: #f3f6fa; color: #1d2430; font-size: 13px; }
QTextBrowser { background: #ffffff; border: 1px solid #c9d4e3; border-radius: 6px; padding: 8px; }
QPlainTextEdit { background: #ffffff; border: 1px solid #c9d4e3; border-radius: 6px; padding: 6px; }
QLineEdit, QComboBox, QSpinBox { background: #ffffff; border: 1px solid #c9d4e3; border-radius: 4px; padding: 3px 6px; }
QPushButton { background: #e7eef7; border: 1px solid #b7c6d8; border-radius: 4px; padding: 5px 12px; }
QPushButton:hover { background: #d7e4f4; }
QPushButton:disabled { color: #8a93a0; background: #eef1f5; }
QPushButton#sendBtn { background: #2f6fbf; color: white; border: 1px solid #255a9c; font-weight: bold; }
QPushButton#sendBtn:hover { background: #3b7dcf; }
QPushButton#listenBtn:checked { background: #f0c14b; border-color: #c9a227; }
`

// App is the main chat window.
type App struct {
	window *qt.QMainWindow
	status *qt.QStatusBar

	remoteCall    *qt.QLineEdit
	connectBtn    *qt.QPushButton
	disconnectBtn *qt.QPushButton
	listenBtn     *qt.QPushButton
	hintLbl       *qt.QLabel

	connLbl   *qt.QLabel
	turnLbl   *qt.QLabel
	busyLight *qt.QLabel
	busyText  *qt.QLabel
	pttLight  *qt.QLabel
	snrLbl    *qt.QLabel
	gearLbl   *qt.QLabel
	bufLbl    *qt.QLabel

	transcript *qt.QTextBrowser
	typingLbl  *qt.QLabel
	progress   *qt.QProgressBar

	emojiBtn  *qt.QPushButton
	attachBtn *qt.QPushButton
	compose   *qt.QPlainTextEdit
	sendBtn   *qt.QPushButton

	mu          sync.Mutex
	startMu     sync.Mutex
	applyMu     sync.Mutex
	cfg         config.Config
	applied     config.Config
	settingsGen uint64
	link        tnc.Link
	sess        *session.Session
	proc        *tnc.Process
	starting    bool
	closed      bool
	txBlocked   bool
	startCancel context.CancelFunc
	stopWait    chan struct{}
	files       map[string]string
	settings    *settingsDialog
}

var errAppClosed = errors.New("ionchat: shutting down")

func (a *App) currentConfig() config.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

func (a *App) storeConfig(cfg config.Config) {
	a.mu.Lock()
	a.cfg = cfg.Normalize()
	a.mu.Unlock()
}

// New loads configuration and builds the main window.
func New() (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		cfg = config.Default()
	}
	a := &App{files: make(map[string]string)}
	a.storeConfig(cfg)
	a.mu.Lock()
	a.applied = a.cfg
	a.mu.Unlock()
	a.build()
	a.refreshGate()
	return a, nil
}

// Show displays the main window.
func (a *App) Show() {
	a.window.Show()
}

func (a *App) build() {
	a.window = qt.NewQMainWindow2()
	a.window.SetWindowTitle("IonChat")
	a.window.Resize(920, 680)
	a.window.SetStyleSheet(windowStyle)

	a.buildMenus()

	central := qt.NewQWidget2()
	root := qt.NewQVBoxLayout(central)
	root.SetContentsMargins(10, 10, 10, 10)
	central.SetLayout(root.QLayout)

	top := qt.NewQHBoxLayout2()
	root.AddLayout(top.QLayout)
	top.AddWidget(qt.NewQLabel3("Call").QWidget)
	a.remoteCall = qt.NewQLineEdit2()
	a.remoteCall.SetPlaceholderText("Other station")
	bindCallsignEdit(a.remoteCall, a.refreshGate)
	top.AddWidget(a.remoteCall.QWidget)
	a.connectBtn = qt.NewQPushButton3("Connect")
	a.disconnectBtn = qt.NewQPushButton3("Disconnect")
	a.listenBtn = qt.NewQPushButton3("Listen")
	a.listenBtn.SetCheckable(true)
	top.AddWidget(a.connectBtn.QWidget)
	top.AddWidget(a.disconnectBtn.QWidget)
	top.AddWidget(a.listenBtn.QWidget)
	top.AddStretch()
	a.connectBtn.OnClicked(a.connectClicked)
	a.disconnectBtn.OnClicked(a.disconnectClicked)
	a.listenBtn.OnClicked(a.listenClicked)

	a.hintLbl = qt.NewQLabel3(config.CallsignHint)
	a.hintLbl.SetStyleSheet("color:#8a5a00;")
	root.AddWidget(a.hintLbl.QWidget)

	strip := qt.NewQHBoxLayout2()
	root.AddLayout(strip.QLayout)
	a.connLbl = qt.NewQLabel3("Disconnected")
	a.turnLbl = qt.NewQLabel3("Turn: —")
	a.busyLight = newLight()
	a.busyText = qt.NewQLabel3("BUSY")
	a.pttLight = newLight()
	a.snrLbl = qt.NewQLabel3("SNR: —")
	a.gearLbl = qt.NewQLabel3("GEAR: —")
	a.bufLbl = qt.NewQLabel3("BUFFER: —")
	strip.AddWidget(a.connLbl.QWidget)
	strip.AddWidget(a.turnLbl.QWidget)
	strip.AddWidget(a.busyLight.QWidget)
	strip.AddWidget(a.busyText.QWidget)
	strip.AddWidget(qt.NewQLabel3("TX").QWidget)
	strip.AddWidget(a.pttLight.QWidget)
	strip.AddWidget(a.snrLbl.QWidget)
	strip.AddWidget(a.gearLbl.QWidget)
	strip.AddWidget(a.bufLbl.QWidget)
	strip.AddStretch()
	a.setBusyLight("off")
	a.setPTTLight(false)

	a.transcript = qt.NewQTextBrowser2()
	a.transcript.SetReadOnly(true)
	a.transcript.SetOpenLinks(false)
	a.transcript.SetOpenExternalLinks(false)
	a.transcript.OnAnchorClicked(a.onAnchor)
	root.AddWidget2(a.transcript.QWidget, 1)

	a.typingLbl = qt.NewQLabel3("")
	a.typingLbl.SetStyleSheet("color: #666; font-style: italic;")
	root.AddWidget(a.typingLbl.QWidget)

	a.progress = qt.NewQProgressBar2()
	a.progress.SetRange(0, 100)
	a.progress.SetValue(0)
	a.progress.SetVisible(false)
	root.AddWidget(a.progress.QWidget)

	bottom := qt.NewQHBoxLayout2()
	root.AddLayout(bottom.QLayout)
	a.emojiBtn = qt.NewQPushButton3("😊")
	a.emojiBtn.SetToolTip("Insert emoji")
	a.attachBtn = qt.NewQPushButton3("📎")
	a.attachBtn.SetToolTip("Attach a file")
	a.compose = qt.NewQPlainTextEdit2()
	a.compose.SetPlaceholderText("Type a message. Enter sends, Shift+Enter adds a line.")
	a.compose.SetMinimumHeight(88)
	a.compose.SetTabChangesFocus(true)
	a.sendBtn = qt.NewQPushButton3("Send")
	bottom.AddWidget(a.emojiBtn.QWidget)
	bottom.AddWidget(a.attachBtn.QWidget)
	bottom.AddWidget2(a.compose.QWidget, 1)
	bottom.AddWidget(a.sendBtn.QWidget)

	a.compose.OnKeyPressEvent(func(super func(e *qt.QKeyEvent), e *qt.QKeyEvent) {
		key := e.Key()
		if (key == int(qt.Key_Return) || key == int(qt.Key_Enter)) && e.Modifiers()&qt.ShiftModifier == 0 {
			a.sendClicked()
			return
		}
		super(e)
	})
	a.compose.OnTextChanged(func() {
		a.mu.Lock()
		sess := a.sess
		a.mu.Unlock()
		if sess != nil && a.txAllowed() {
			_ = sess.SetTyping(composeText(a.compose.ToPlainText()) != "")
		}
	})
	a.sendBtn.OnClicked(a.sendClicked)
	a.attachBtn.OnClicked(a.attachClicked)
	a.emojiBtn.OnClicked(a.openEmojiPicker)

	a.window.SetCentralWidget(central)
	a.status = qt.NewQStatusBar2()
	a.window.SetStatusBar(a.status)
	a.status.ShowMessage("Ready")
	a.setSessionEnabled(false)
	a.disconnectBtn.SetEnabled(false)

	a.window.OnCloseEvent(func(super func(event *qt.QCloseEvent), event *qt.QCloseEvent) {
		a.shutdown()
		super(event)
	})
}

func newLight() *qt.QLabel {
	lbl := qt.NewQLabel3("")
	lbl.SetFixedSize2(14, 14)
	return lbl
}

func (a *App) setBusyLight(state string) {
	color := "#c5cdd6"
	label := "BUSY"
	switch state {
	case "busy":
		color = "#d32f2f"
	case "listening":
		color = "#f0a202"
		label = "LISTENING"
	}
	a.busyLight.SetStyleSheet("background:" + color + "; border-radius:7px; border:1px solid #8a93a0;")
	a.busyText.SetText(label)
}

func (a *App) setPTTLight(on bool) {
	color := "#c5cdd6"
	if on {
		color = "#d32f2f"
	}
	a.pttLight.SetStyleSheet("background:" + color + "; border-radius:7px; border:1px solid #8a93a0;")
}

func (a *App) buildMenus() {
	bar := qt.NewQMenuBar2()
	fileMenu := bar.AddMenuWithTitle("&File")
	settings := fileMenu.QWidget.AddActionWithText("&Settings...")
	settings.SetShortcut(qt.NewQKeySequence2("Ctrl+,"))
	settings.SetMenuRole(qt.QAction__PreferencesRole)
	settings.OnTriggered(a.openSettings)
	fileMenu.AddSeparator()
	quit := fileMenu.QWidget.AddActionWithText("&Quit")
	quit.SetShortcut(qt.NewQKeySequence2("Ctrl+Q"))
	quit.SetMenuRole(qt.QAction__QuitRole)
	quit.OnTriggered(func() { a.window.Close() })

	helpMenu := bar.AddMenuWithTitle("&Help")
	about := helpMenu.QWidget.AddActionWithText("&About IonChat")
	about.SetMenuRole(qt.QAction__AboutRole)
	about.OnTriggered(func() {
		qt.QMessageBox_Information(a.window.QWidget, "About IonChat",
			"IonChat "+version.String()+"\nHF keyboard-to-keyboard chat and file transfer\nIonLink TCP TNC  ·  Qt 6")
	})
	a.window.SetMenuBar(bar)
}

func (a *App) refreshGate() {
	if a.connectBtn == nil || a.remoteCall == nil {
		return
	}
	ready := a.currentConfig().CallsignReady()
	destOK := config.ValidCallsign(a.remoteCall.Text())
	a.hintLbl.SetVisible(!ready)
	a.connectBtn.SetEnabled(ready && destOK)
	a.listenBtn.SetEnabled(ready)
	if !ready {
		a.sendBtn.SetEnabled(false)
		a.status.ShowMessage(config.CallsignHint)
	}
}

func (a *App) txAllowed() bool {
	a.mu.Lock()
	blocked := a.txBlocked
	ready := a.cfg.CallsignReady()
	a.mu.Unlock()
	return ready && !blocked
}

func (a *App) connectClicked() {
	if !a.txAllowed() {
		a.errorBox("Connect", config.CallsignHint)
		a.openSettings()
		return
	}
	dest := strings.ToUpper(strings.TrimSpace(a.remoteCall.Text()))
	if !config.ValidCallsign(dest) {
		a.errorBox("Connect", "Enter the other station's callsign.")
		return
	}
	a.connectBtn.SetEnabled(false)
	a.status.ShowMessage("Connecting...")
	go a.connectRF(dest)
}

func (a *App) listenClicked() {
	on := a.listenBtn.IsChecked()
	if on && !a.txAllowed() {
		a.listenBtn.SetChecked(false)
		a.errorBox("Listen", config.CallsignHint)
		return
	}
	go func() {
		if on {
			if err := a.ensureTNC(); err != nil {
				mainthread.Start(func() {
					a.listenBtn.SetChecked(false)
					a.showTNCError(err)
				})
				return
			}
		}
		a.mu.Lock()
		link := a.link
		a.mu.Unlock()
		if link == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := link.SetListen(ctx, on)
		cancel()
		mainthread.Start(func() {
			if err != nil {
				a.listenBtn.SetChecked(!on)
				a.errorBox("Listen", err.Error())
				return
			}
			if on {
				a.appendSystem("Listening for incoming connects")
				a.status.ShowMessage("Listening")
			} else {
				a.appendSystem("Listen off")
				a.status.ShowMessage("Listen off")
			}
		})
	}()
}

func (a *App) connectRF(dest string) {
	if !a.txAllowed() {
		mainthread.Start(func() {
			a.refreshGate()
			a.errorBox("Connect", config.CallsignHint)
		})
		return
	}
	if err := a.ensureTNC(); err != nil {
		mainthread.Start(func() {
			a.refreshGate()
			a.showTNCError(err)
		})
		return
	}
	a.mu.Lock()
	link := a.link
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	err := link.ConnectRF(ctx, dest)
	cancel()
	mainthread.Start(func() {
		a.refreshGate()
		if err != nil {
			a.errorBox("Connect", err.Error())
			a.status.ShowMessage("RF connect failed")
			return
		}
		a.disconnectBtn.SetEnabled(true)
		a.setSessionEnabled(true)
		a.applyTelemetry(link.Snapshot())
		a.appendSystem("Connected to " + dest)
		a.status.ShowMessage("Connected to " + dest)
	})
}

func (a *App) ensureTNC() error {
	a.startMu.Lock()
	defer a.startMu.Unlock()

	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return errAppClosed
	}
	if a.link != nil {
		a.mu.Unlock()
		return nil
	}
	cfg := a.cfg
	if !cfg.CallsignReady() {
		a.mu.Unlock()
		return fmt.Errorf("%s", config.CallsignHint)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.startCancel = cancel
	a.starting = true
	a.mu.Unlock()
	defer func() {
		cancel()
		a.mu.Lock()
		a.starting = false
		a.startCancel = nil
		a.mu.Unlock()
	}()

	if cfg.LaunchIonLink {
		if tnc.PortInUse(cfg.Host, cfg.ControlPort) {
			return tnc.ErrInUse
		}
		startCtx, startCancel := context.WithTimeout(ctx, 10*time.Second)
		proc, err := tnc.StartIonLink(startCtx, cfg.LaunchOptions())
		startCancel()
		if err != nil {
			return err
		}
		a.mu.Lock()
		closed := a.closed
		if !closed {
			a.proc = proc
		}
		a.mu.Unlock()
		if closed {
			_ = proc.Stop()
			return errAppClosed
		}
	}

	dialCtx, dialCancel := context.WithTimeout(ctx, 15*time.Second)
	link, err := tnc.Dial(dialCtx, tnc.Options{
		Host:        cfg.Host,
		ControlPort: cfg.ControlPort,
		DataPort:    cfg.DataPort,
		MyCall:      cfg.MyCallsign,
		Bandwidth:   cfg.Bandwidth,
		Reconnect:   true,
	})
	dialCancel()
	if err != nil {
		a.stopIonLink()
		if a.isClosed() {
			return errAppClosed
		}
		if tnc.PortInUse(cfg.Host, cfg.ControlPort) && cfg.LaunchIonLink {
			return tnc.ErrInUse
		}
		return err
	}
	sess := session.New(session.Options{
		Link:         link,
		MyCall:       cfg.MyCallsign,
		DownloadsDir: cfg.DownloadsDir,
		Keepalive:    time.Duration(cfg.KeepaliveSeconds) * time.Second,
	})
	if !cfg.CallsignReady() {
		sess.SetTXEnabled(false)
	}
	sess.Start()
	go a.pump(sess)

	a.mu.Lock()
	closed := a.closed
	if !closed {
		a.link = link
		a.sess = sess
	}
	a.mu.Unlock()
	if closed {
		sess.SetTXEnabled(false)
		sess.Close()
		a.stopIonLink()
		return errAppClosed
	}
	if err := a.reconcileAfterStart(cfg); err != nil {
		return err
	}
	if a.window != nil {
		mainthread.Start(func() {
			a.disconnectBtn.SetEnabled(true)
			a.setSessionEnabled(true)
			a.applyTelemetry(link.Snapshot())
		})
	}
	return nil
}

// reconcileAfterStart applies a callsign or halt that arrived while IonLink
// was starting, so MYCALL is not skipped just because the link was not up yet.
func (a *App) reconcileAfterStart(started config.Config) error {
	next := a.currentConfig()
	if !next.CallsignReady() {
		a.haltInvalidCallsign()
		return fmt.Errorf("%s", config.CallsignHint)
	}
	a.mu.Lock()
	a.txBlocked = false
	link := a.link
	sess := a.sess
	a.mu.Unlock()
	if sess != nil {
		sess.SetTXEnabled(true)
		sess.SetMyCall(next.MyCallsign)
		sess.SetKeepalive(time.Duration(next.KeepaliveSeconds) * time.Second)
	}
	if link != nil && next.MyCallsign != started.MyCallsign {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := link.SetMyCall(ctx, next.MyCallsign)
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *App) isClosed() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closed
}

func (a *App) showTNCError(err error) {
	if errors.Is(err, tnc.ErrInUse) {
		a.errorBox("IonLink", "IonLink is already in use")
		a.status.ShowMessage("IonLink is already in use")
		return
	}
	a.errorBox("IonLink", err.Error())
	a.status.ShowMessage("IonLink connection failed")
}

func (a *App) disconnectClicked() {
	a.mu.Lock()
	link := a.link
	a.mu.Unlock()
	if link != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = link.DisconnectRF(ctx)
		cancel()
	}
	a.appendSystem("Disconnected")
	a.applyTelemetry(tnc.Telemetry{State: tnc.StateDisc})
	a.status.ShowMessage("Disconnected")
}

func (a *App) shutdown() {
	a.mu.Lock()
	a.closed = true
	cancelStart := a.startCancel
	sess := a.sess
	link := a.link
	a.sess = nil
	a.link = nil
	a.mu.Unlock()
	if cancelStart != nil {
		cancelStart()
	}
	a.startMu.Lock()
	a.startMu.Unlock()
	a.waitForStop()

	if a.status != nil {
		a.status.ShowMessage("Sending station ID…")
	}
	if sess != nil {
		sess.SetTXEnabled(false)
	}
	if link != nil && link.Snapshot().State == tnc.StateConnected {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = link.DisconnectRF(ctx)
		cancel()
	}
	if sess != nil {
		sess.Close()
	} else if link != nil {
		_ = link.Close()
	}
	a.stopIonLink()
}

func (a *App) waitForStop() {
	a.mu.Lock()
	wait := a.stopWait
	a.mu.Unlock()
	if wait != nil {
		<-wait
	}
}

func (a *App) stopIonLink() {
	a.mu.Lock()
	if a.stopWait != nil {
		wait := a.stopWait
		a.mu.Unlock()
		<-wait
		return
	}
	proc := a.proc
	if proc == nil {
		a.mu.Unlock()
		return
	}
	wait := make(chan struct{})
	a.stopWait = wait
	a.mu.Unlock()

	_ = proc.Stop()

	a.mu.Lock()
	if a.proc == proc {
		a.proc = nil
	}
	a.stopWait = nil
	close(wait)
	a.mu.Unlock()
}

func (a *App) pump(sess *session.Session) {
	for ev := range sess.Events() {
		ev := ev
		mainthread.Start(func() {
			a.handleSessionEvent(ev)
		})
	}
}

func (a *App) handleSessionEvent(ev session.Event) {
	switch ev.Kind {
	case session.EventText:
		ts := time.UnixMilli(ev.UnixMilli).Local().Format("15:04:05")
		who := ev.From
		myCall := a.currentConfig().MyCallsign
		if who == "" {
			who = myCall
		}
		a.appendHTML(transcriptMessageHTML(ts, who, ev.Text, myCall))
		a.typingLbl.SetText("")
	case session.EventTyping:
		call := ev.From
		if call == "" {
			call = "PEER"
		}
		a.typingLbl.SetText(call + " is typing...")
	case session.EventIdle:
		a.typingLbl.SetText("")
	case session.EventFileStart:
		dir := "Sending"
		if ev.Incoming {
			dir = "Receiving"
		}
		a.appendSystem(fmt.Sprintf("%s %s (%s)", dir, ev.FileName, formatSize(ev.Total)))
		a.progress.SetVisible(true)
		a.progress.SetValue(0)
	case session.EventFileProgress:
		a.progress.SetVisible(true)
		if ev.Total > 0 {
			a.progress.SetValue(int(ev.Sent * 100 / ev.Total))
		}
	case session.EventFileDone:
		a.progress.SetVisible(false)
		if ev.FileID != "" && ev.FilePath != "" {
			a.mu.Lock()
			a.files[ev.FileID] = ev.FilePath
			a.mu.Unlock()
		}
		if ev.Incoming {
			a.appendHTML(transcriptAttachmentHTML(ev.FileName, formatSize(ev.Total), ev.FileID))
			a.appendSystem("File received: " + ev.FileName)
		} else {
			a.appendSystem("Sent file " + ev.FileName + " (SHA-256 verified)")
		}
	case session.EventFileError:
		a.progress.SetVisible(false)
		a.appendSystem(ev.Text)
	case session.EventTelemetry:
		a.applyTelemetry(ev.Telemetry)
		if ev.Text != "" {
			a.status.ShowMessage(ev.Text)
		}
	case session.EventSystem:
		if ev.Text != "" {
			a.appendSystem(ev.Text)
		}
	case session.EventError:
		msg := ev.Text
		if msg == "" && ev.Err != nil {
			msg = ev.Err.Error()
		}
		a.appendSystem("Error: " + msg)
		a.status.ShowMessage(msg)
	}
}

func (a *App) sendClicked() {
	if !a.txAllowed() {
		return
	}
	text := composeText(a.compose.ToPlainText())
	if text == "" {
		return
	}
	a.mu.Lock()
	sess := a.sess
	a.mu.Unlock()
	if sess == nil {
		return
	}
	if err := sess.SendText(text); err != nil {
		a.errorBox("Send", err.Error())
		return
	}
	a.compose.SetPlainText("")
}

func (a *App) attachClicked() {
	if !a.txAllowed() {
		return
	}
	path := qt.QFileDialog_GetOpenFileName3(a.window.QWidget, "Attach File", a.currentConfig().DownloadsDir)
	if path == "" {
		return
	}
	a.mu.Lock()
	sess := a.sess
	a.mu.Unlock()
	if sess == nil {
		return
	}
	if err := sess.SendFile(path); err != nil {
		a.errorBox("Attach File", err.Error())
	}
}

func (a *App) onAnchor(u *qt.QUrl) {
	if u == nil {
		return
	}
	raw := u.ToString()
	kind, id, ok := strings.Cut(raw, ":")
	if !ok {
		return
	}
	a.mu.Lock()
	path := a.files[id]
	a.mu.Unlock()
	if path == "" {
		return
	}
	switch kind {
	case "open":
		qt.QDesktopServices_OpenUrl(qt.NewQUrl3(fileURL(path)))
	case "save":
		dest := qt.QFileDialog_GetSaveFileName3(a.window.QWidget, "Save Attachment", filepath.Join(a.currentConfig().DownloadsDir, filepath.Base(path)))
		if dest == "" {
			return
		}
		if err := copyFile(path, dest); err != nil {
			a.errorBox("Save", err.Error())
		}
	}
}

func (a *App) openSettings() {
	prev := a.currentConfig()
	dlg := newSettingsDialog(a.window.QWidget, prev)
	if !dlg.exec() {
		return
	}
	next := dlg.config()
	if err := next.Validate(); err != nil {
		a.errorBox("Settings", err.Error())
		return
	}
	if err := next.Save(); err != nil {
		a.errorBox("Settings", err.Error())
		return
	}
	a.storeConfig(next)
	a.refreshGate()
	a.status.ShowMessage("Settings saved")
	gen := a.bumpSettingsGen()
	go a.applyLiveSettings(prev, next, gen)
}

func (a *App) bumpSettingsGen() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.settingsGen++
	return a.settingsGen
}

func (a *App) applyLiveSettings(prev, next config.Config, gen uint64) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()

	a.mu.Lock()
	if gen != a.settingsGen {
		a.mu.Unlock()
		return
	}
	prev = a.applied
	next = a.cfg
	a.mu.Unlock()

	a.mu.Lock()
	sess := a.sess
	link := a.link
	running := a.link != nil || a.proc != nil || a.starting
	a.mu.Unlock()

	if next.CallsignReady() {
		a.mu.Lock()
		a.txBlocked = false
		a.mu.Unlock()
		if sess != nil {
			sess.SetTXEnabled(true)
		}
	}
	if sess != nil {
		sess.SetKeepalive(time.Duration(next.KeepaliveSeconds) * time.Second)
		if next.CallsignReady() {
			sess.SetMyCall(next.MyCallsign)
		}
	}

	switch classifySettings(prev, next, running) {
	case settingsHaltTX:
		a.haltInvalidCallsign()
		a.uiAsync(func() {
			if a.listenBtn != nil {
				a.listenBtn.SetChecked(false)
			}
			if a.disconnectBtn != nil {
				a.disconnectBtn.SetEnabled(false)
			}
			if a.window != nil {
				a.setSessionEnabled(false)
				a.applyTelemetry(tnc.Telemetry{State: tnc.StateDisc})
				a.status.ShowMessage(config.CallsignHint)
				a.appendSystem("Callsign cleared; transmit stopped")
			}
		})
	case settingsRestart:
		a.stopRunningTNC()
		if next.CallsignReady() {
			if err := a.ensureTNC(); err != nil {
				a.uiAsync(func() { a.showTNCError(err) })
				return
			}
		}
		a.uiAsync(func() {
			a.status.ShowMessage("IonLink restarted for the new settings")
		})
	case settingsSetCall:
		if link == nil {
			// Startup will apply the latest callsign in reconcileAfterStart.
			break
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := link.SetMyCall(ctx, next.MyCallsign)
		cancel()
		if err != nil {
			a.uiAsync(func() {
				a.errorBox("Settings", err.Error())
				a.status.ShowMessage("Could not update IonLink callsign")
			})
			return
		}
		a.mu.Lock()
		a.txBlocked = false
		a.mu.Unlock()
		if sess != nil {
			sess.SetTXEnabled(true)
		}
		a.uiAsync(func() {
			a.status.ShowMessage("Callsign updated")
		})
	}
	a.mu.Lock()
	a.applied = next
	a.mu.Unlock()
}

func (a *App) uiAsync(fn func()) {
	if a.window == nil || a.status == nil {
		return
	}
	mainthread.Start(fn)
}

func (a *App) haltInvalidCallsign() {
	a.mu.Lock()
	a.txBlocked = true
	sess := a.sess
	link := a.link
	proc := a.proc
	a.mu.Unlock()
	if sess != nil {
		sess.SetTXEnabled(false)
		_ = sess.SetTyping(false)
	}
	if link != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = link.SetListen(ctx, false)
		cancel()
	}
	if proc != nil {
		a.stopRunningTNC()
	}
}

func (a *App) stopRunningTNC() {
	a.mu.Lock()
	cancelStart := a.startCancel
	sess := a.sess
	link := a.link
	a.sess = nil
	a.link = nil
	a.mu.Unlock()
	if cancelStart != nil {
		cancelStart()
	}
	a.startMu.Lock()
	a.startMu.Unlock()
	a.waitForStop()
	a.mu.Lock()
	if sess == nil {
		sess = a.sess
	}
	if link == nil {
		link = a.link
	}
	a.sess = nil
	a.link = nil
	a.mu.Unlock()
	if sess != nil {
		sess.SetTXEnabled(false)
	}
	if link != nil && link.Snapshot().State == tnc.StateConnected {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = link.DisconnectRF(ctx)
		cancel()
	}
	if sess != nil {
		sess.Close()
	} else if link != nil {
		_ = link.Close()
	}
	if a.status != nil {
		mainthread.Start(func() {
			a.status.ShowMessage("Sending station ID…")
		})
	}
	a.stopIonLink()
}

func (a *App) applyTelemetry(t tnc.Telemetry) {
	state := "Disconnected"
	if t.State == tnc.StateCalling {
		state = "Calling"
	}
	if t.State == tnc.StateConnected {
		state = "Connected"
		if t.Peer != "" {
			state = "Connected to " + t.Peer
		}
	}
	a.connLbl.SetText(state)
	switch t.Role {
	case tnc.RoleISS:
		a.turnLbl.SetText("Turn: yours")
	case tnc.RoleIRS:
		a.turnLbl.SetText("Turn: theirs")
	default:
		a.turnLbl.SetText("Turn: —")
	}
	if t.HasBusy && t.Busy {
		a.setBusyLight("busy")
	} else {
		a.setBusyLight("off")
	}
	a.setPTTLight(t.HasPTT && t.PTT)
	if t.HasSNR {
		a.snrLbl.SetText(fmt.Sprintf("SNR: %.1f dB", t.SNR))
	} else {
		a.snrLbl.SetText("SNR: —")
	}
	if t.HasGear {
		a.gearLbl.SetText("GEAR: " + tnc.GearLabel(t.Gear))
	} else {
		a.gearLbl.SetText("GEAR: —")
	}
	if t.HasBuffer {
		a.bufLbl.SetText(fmt.Sprintf("BUFFER: %d", t.Buffer))
	} else {
		a.bufLbl.SetText("BUFFER: —")
	}
}

func (a *App) setSessionEnabled(on bool) {
	ready := a.txAllowed()
	a.compose.SetEnabled(on && ready)
	a.attachBtn.SetEnabled(on && ready)
	a.sendBtn.SetEnabled(on && ready)
	a.emojiBtn.SetEnabled(true)
	a.remoteCall.SetEnabled(true)
}

func (a *App) atBottom() bool {
	bar := a.transcript.VerticalScrollBar()
	if bar == nil {
		return true
	}
	return bar.Value() >= bar.Maximum()-8
}

func (a *App) appendHTML(htmlText string) {
	stick := a.atBottom()
	a.transcript.Append(htmlText)
	if stick {
		a.transcript.MoveCursor(qt.QTextCursor__End)
	}
}

func (a *App) appendSystem(text string) {
	a.appendHTML(transcriptSystemHTML(text))
}

func (a *App) errorBox(title, text string) {
	qt.QMessageBox_Critical(a.window.QWidget, title, text)
}

func formatSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
