package ui

import (
	"github.com/e14tech/ionchat/internal/config"
)

// settingsAction is what a running TNC needs after Settings is saved.
type settingsAction int

const (
	settingsKeep settingsAction = iota
	settingsHaltTX
	settingsSetCall
	settingsRestart
)

// classifySettings decides how a settings change reaches a live IonLink.
// Launch-time options restart the modem. A valid callsign change sends
// MYCALL. A cleared or NOCALL callsign stops TX and the TNC.
func classifySettings(prev, next config.Config, tncRunning bool) settingsAction {
	prev = prev.Normalize()
	next = next.Normalize()
	if !next.CallsignReady() {
		if tncRunning || prev.CallsignReady() {
			return settingsHaltTX
		}
		return settingsKeep
	}
	if !tncRunning {
		return settingsKeep
	}
	if launchSettingsChanged(prev, next) {
		return settingsRestart
	}
	if prev.MyCallsign != next.MyCallsign {
		return settingsSetCall
	}
	return settingsKeep
}

func launchSettingsChanged(prev, next config.Config) bool {
	prev = prev.Normalize()
	next = next.Normalize()
	return prev.LaunchIonLink != next.LaunchIonLink ||
		prev.IonLinkPath != next.IonLinkPath ||
		prev.Host != next.Host ||
		prev.ControlPort != next.ControlPort ||
		prev.DataPort != next.DataPort ||
		prev.Bandwidth != next.Bandwidth ||
		prev.InDev != next.InDev ||
		prev.OutDev != next.OutDev ||
		prev.PTTMode != next.PTTMode ||
		prev.XMLRPCURL != next.XMLRPCURL ||
		prev.SerialPort != next.SerialPort ||
		prev.PTTLeadMs != next.PTTLeadMs ||
		prev.PTTTailMs != next.PTTTailMs
}
