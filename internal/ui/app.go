// Package ui implements the native Qt 6 ionchat window.
package ui

import (
	"context"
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

// App is the main chat window.
type App struct {
	cfg config.Config

	window *qt.QMainWindow
	status *qt.QStatusBar

	remoteCall  *qt.QLineEdit
	connectBtn  *qt.QPushButton
	encodingBox *qt.QComboBox
	statusLbl   *qt.QLabel
	turnLbl     *qt.QLabel
	snrLbl      *qt.QLabel
	gearLbl     *qt.QLabel

	transcript *qt.QTextBrowser
	typingLbl  *qt.QLabel
	progress   *qt.QProgressBar

	compose   *qt.QLineEdit
	attachBtn *qt.QPushButton
	sendBtn   *qt.QPushButton
	turnBtn   *qt.QPushButton

	mu    sync.Mutex
	link  tnc.Link
	sess  *session.Session
	files map[string]string
}

// New loads configuration and builds the main window.
func New() (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		cfg = config.Default()
	}
	a := &App{cfg: cfg.Normalize(), files: make(map[string]string)}
	a.build()
	if a.cfg.MyCallsign == "" {
		a.status.ShowMessage("Set My Callsign in Settings before connecting")
	}
	return a, nil
}

// Show displays the main window.
func (a *App) Show() {
	a.window.Show()
}

func (a *App) build() {
	a.window = qt.NewQMainWindow2()
	a.window.SetWindowTitle("ionchat")
	a.window.Resize(860, 620)

	a.buildMenus()

	central := qt.NewQWidget2()
	root := qt.NewQVBoxLayout(central)
	central.SetLayout(root.QLayout)

	top := qt.NewQHBoxLayout2()
	root.AddLayout(top.QLayout)

	top.AddWidget(qt.NewQLabel3("Callsign").QWidget)
	a.remoteCall = qt.NewQLineEdit2()
	a.remoteCall.SetPlaceholderText("Remote callsign")
	a.remoteCall.SetMaxLength(10)
	top.AddWidget(a.remoteCall.QWidget)

	a.connectBtn = qt.NewQPushButton3("Connect")
	top.AddWidget(a.connectBtn.QWidget)
	a.connectBtn.OnClicked(a.toggleConnect)

	a.statusLbl = qt.NewQLabel3("Status: DISC")
	a.turnLbl = qt.NewQLabel3("Turn: —")
	a.snrLbl = qt.NewQLabel3("SNR: —")
	a.gearLbl = qt.NewQLabel3("Gear: —")
	top.AddWidget(a.statusLbl.QWidget)
	top.AddWidget(a.turnLbl.QWidget)
	top.AddWidget(a.snrLbl.QWidget)
	top.AddWidget(a.gearLbl.QWidget)
	top.AddWidget(qt.NewQLabel3("Encoding").QWidget)
	a.encodingBox = qt.NewQComboBox2()
	a.encodingBox.AddItem("Unicode (UTF-8)")
	a.encodingBox.AddItem("ASCII")
	a.syncEncodingBox()
	a.encodingBox.OnCurrentIndexChanged(func(index int) {
		a.onEncodingChanged(index)
	})
	top.AddWidget(a.encodingBox.QWidget)
	top.AddStretch()

	a.transcript = qt.NewQTextBrowser2()
	a.transcript.SetReadOnly(true)
	a.transcript.SetOpenLinks(false)
	a.transcript.SetOpenExternalLinks(false)
	a.transcript.OnAnchorClicked(a.onAnchor)
	root.AddWidget(a.transcript.QWidget)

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
	a.compose = qt.NewQLineEdit2()
	a.compose.SetPlaceholderText("Type a message")
	bottom.AddWidget(a.compose.QWidget)
	a.attachBtn = qt.NewQPushButton3("Attach File...")
	a.sendBtn = qt.NewQPushButton3("Send")
	a.turnBtn = qt.NewQPushButton3("Over / Break")
	bottom.AddWidget(a.attachBtn.QWidget)
	bottom.AddWidget(a.sendBtn.QWidget)
	bottom.AddWidget(a.turnBtn.QWidget)

	a.compose.OnReturnPressed(a.sendClicked)
	a.compose.OnTextEdited(func(text string) {
		a.mu.Lock()
		sess := a.sess
		a.mu.Unlock()
		if sess != nil {
			_ = sess.SetTyping(composeText(text) != "")
		}
	})
	a.sendBtn.OnClicked(a.sendClicked)
	a.attachBtn.OnClicked(a.attachClicked)
	a.turnBtn.OnClicked(a.turnClicked)

	a.window.SetCentralWidget(central)
	a.status = qt.NewQStatusBar2()
	a.window.SetStatusBar(a.status)
	a.status.ShowMessage("Ready")
	a.setSessionEnabled(false)

	a.window.OnCloseEvent(func(super func(event *qt.QCloseEvent), event *qt.QCloseEvent) {
		a.disconnect()
		super(event)
	})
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
	about := helpMenu.QWidget.AddActionWithText("&About ionchat")
	about.SetMenuRole(qt.QAction__AboutRole)
	about.OnTriggered(func() {
		qt.QMessageBox_Information(a.window.QWidget, "About ionchat",
			"ionchat "+version.String()+"\nHF keyboard-to-keyboard chat and file transfer\nIonLink TCP TNC  ·  Qt 6")
	})
	a.window.SetMenuBar(bar)
}

func (a *App) toggleConnect() {
	a.mu.Lock()
	connected := a.link != nil
	a.mu.Unlock()
	if connected {
		a.disconnect()
		return
	}
	a.connect()
}

func (a *App) connect() {
	if strings.TrimSpace(a.cfg.MyCallsign) == "" {
		a.errorBox("Connect", "Set My Callsign in Settings before connecting.")
		a.openSettings()
		if strings.TrimSpace(a.cfg.MyCallsign) == "" {
			return
		}
	}
	dest := strings.ToUpper(strings.TrimSpace(a.remoteCall.Text()))
	a.connectBtn.SetEnabled(false)
	a.status.ShowMessage("Connecting to IonLink TNC...")
	cfg := a.cfg

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		link, err := tnc.Dial(ctx, tnc.Options{
			Host:        cfg.Host,
			ControlPort: cfg.ControlPort,
			DataPort:    cfg.DataPort,
			MyCall:      cfg.MyCallsign,
			Reconnect:   true,
		})
		if err != nil {
			mainthread.Start(func() {
				a.connectBtn.SetEnabled(true)
				a.errorBox("IonLink TNC", err.Error())
				a.status.ShowMessage("TNC connection failed")
			})
			return
		}
		sess := session.New(session.Options{
			Link:         link,
			MyCall:       cfg.MyCallsign,
			DownloadsDir: cfg.DownloadsDir,
			Keepalive:    time.Duration(cfg.KeepaliveSeconds) * time.Second,
			TextEncoding: cfg.TextEncoding,
		})
		sess.Start()
		go a.pump(sess)

		if dest != "" {
			cctx, ccancel := context.WithTimeout(context.Background(), 60*time.Second)
			err = link.ConnectRF(cctx, dest)
			ccancel()
			if err != nil {
				sess.Close()
				mainthread.Start(func() {
					a.connectBtn.SetEnabled(true)
					a.errorBox("Connect", err.Error())
					a.status.ShowMessage("RF connect failed")
				})
				return
			}
		}

		mainthread.Start(func() {
			a.mu.Lock()
			a.link = link
			a.sess = sess
			a.mu.Unlock()
			a.connectBtn.SetText("Disconnect")
			a.connectBtn.SetEnabled(true)
			a.setSessionEnabled(true)
			a.applyEncodingToSession()
			a.applyTelemetry(link.Snapshot())
			if dest == "" {
				a.appendSystem("Listening on IonLink. Waiting for an incoming connect, or enter a callsign and Connect again after Disconnect.")
				a.status.ShowMessage("TNC connected; listening")
			} else {
				a.appendSystem("Connected to " + dest)
				a.status.ShowMessage("Connected to " + dest)
			}
		})
	}()
}

func (a *App) disconnect() {
	a.mu.Lock()
	sess := a.sess
	link := a.link
	a.sess = nil
	a.link = nil
	a.mu.Unlock()
	if sess != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = link.DisconnectRF(ctx)
		cancel()
		sess.Close()
	} else if link != nil {
		_ = link.Close()
	}
	a.connectBtn.SetText("Connect")
	a.connectBtn.SetEnabled(true)
	a.setSessionEnabled(false)
	a.applyTelemetry(tnc.Telemetry{State: tnc.StateDisc})
	a.typingLbl.SetText("")
	a.progress.SetVisible(false)
	a.status.ShowMessage("Disconnected")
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
		if who == "" {
			who = a.cfg.MyCallsign
		}
		a.transcript.Append(transcriptMessageHTML(ts, who, ev.Text))
		a.transcript.MoveCursor(qt.QTextCursor__End)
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
			a.transcript.Append(transcriptAttachmentHTML(ev.FileName, formatSize(ev.Total), ev.FileID))
		} else {
			a.appendSystem("Sent file " + ev.FileName + " (SHA-256 verified)")
		}
		a.transcript.MoveCursor(qt.QTextCursor__End)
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
	text := composeText(a.compose.Text())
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
	a.compose.SetText("")
}

func (a *App) attachClicked() {
	path := qt.QFileDialog_GetOpenFileName3(a.window.QWidget, "Attach File", a.cfg.DownloadsDir)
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

func (a *App) turnClicked() {
	a.mu.Lock()
	sess := a.sess
	a.mu.Unlock()
	if sess == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap := sess.Snapshot()
	var err error
	if snap.Role == tnc.RoleISS {
		err = sess.Over(ctx)
	} else {
		err = sess.Break(ctx)
	}
	if err != nil {
		a.errorBox("Turn", err.Error())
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
		dest := qt.QFileDialog_GetSaveFileName3(a.window.QWidget, "Save Attachment", filepath.Join(a.cfg.DownloadsDir, filepath.Base(path)))
		if dest == "" {
			return
		}
		if err := copyFile(path, dest); err != nil {
			a.errorBox("Save", err.Error())
		}
	}
}

func (a *App) openSettings() {
	dlg := newSettingsDialog(a.window.QWidget, a.cfg)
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
	a.cfg = next
	a.syncEncodingBox()
	a.applyEncodingToSession()
	a.status.ShowMessage("Settings saved")
}

func (a *App) encodingFromIndex(index int) string {
	if index == 1 {
		return config.EncodingASCII
	}
	return config.EncodingUTF8
}

func (a *App) syncEncodingBox() {
	if a.encodingBox == nil {
		return
	}
	if a.cfg.TextEncoding == config.EncodingASCII {
		a.encodingBox.SetCurrentIndex(1)
		return
	}
	a.encodingBox.SetCurrentIndex(0)
}

func (a *App) onEncodingChanged(index int) {
	enc := a.encodingFromIndex(index)
	if a.cfg.TextEncoding == enc {
		return
	}
	a.cfg.TextEncoding = enc
	a.cfg = a.cfg.Normalize()
	if err := a.cfg.Save(); err != nil {
		a.status.ShowMessage("Could not save encoding: " + err.Error())
	} else if enc == config.EncodingASCII {
		a.status.ShowMessage("TX encoding: ASCII")
	} else {
		a.status.ShowMessage("TX encoding: Unicode (UTF-8)")
	}
	a.applyEncodingToSession()
}

func (a *App) applyEncodingToSession() {
	a.mu.Lock()
	sess := a.sess
	a.mu.Unlock()
	if sess != nil {
		sess.SetTextEncoding(a.cfg.TextEncoding)
	}
}

func (a *App) applyTelemetry(t tnc.Telemetry) {
	state := string(t.State)
	if state == "" {
		state = "DISC"
	}
	if t.Peer != "" && t.State == tnc.StateConnected {
		state = "CONNECTED " + t.Peer
	}
	a.statusLbl.SetText("Status: " + state)
	switch t.Role {
	case tnc.RoleISS:
		a.turnLbl.SetText("Turn: Your Turn (ISS)")
		a.turnBtn.SetText("Over")
	case tnc.RoleIRS:
		a.turnLbl.SetText("Turn: Receiving (IRS)")
		a.turnBtn.SetText("Break")
	default:
		a.turnLbl.SetText("Turn: —")
		a.turnBtn.SetText("Over / Break")
	}
	if t.HasSNR {
		a.snrLbl.SetText(fmt.Sprintf("SNR: %.1f dB", t.SNR))
	} else {
		a.snrLbl.SetText("SNR: —")
	}
	if t.HasGear {
		a.gearLbl.SetText("Gear: " + tnc.GearLabel(t.Gear))
	} else {
		a.gearLbl.SetText("Gear: —")
	}
}

func (a *App) setSessionEnabled(on bool) {
	a.compose.SetEnabled(on)
	a.attachBtn.SetEnabled(on)
	a.sendBtn.SetEnabled(on)
	a.turnBtn.SetEnabled(on)
	a.remoteCall.SetEnabled(!on)
}

func (a *App) appendSystem(text string) {
	a.transcript.Append(transcriptSystemHTML(text))
	a.transcript.MoveCursor(qt.QTextCursor__End)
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
