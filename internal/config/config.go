// Package config loads and saves ionchat settings as JSON in the OS user config dir.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/e14tech/ionchat/internal/tnc"
)

const (
	appDirName    = "ionchat"
	configFile    = "config.json"
	configPerm    = 0o600
	configDirPerm = 0o700

	DefaultHost            = "127.0.0.1"
	DefaultControlPort     = 8300
	DefaultDataPort        = 8301
	DefaultKeepaliveSecond = 30
	DefaultBandwidth       = 2300
	DefaultPTTMode         = "vox"
	DefaultXMLRPCURL       = "http://127.0.0.1:12345"
	DefaultPTTLeadMs       = 80
	DefaultPTTTailMs       = 50

	CallsignHint = "Set your callsign in Settings first."
)

// Config holds operator settings for the chat window and IonLink TNC.
type Config struct {
	MyCallsign       string `json:"my_callsign"`
	Host             string `json:"host"`
	ControlPort      int    `json:"control_port"`
	DataPort         int    `json:"data_port"`
	KeepaliveSeconds int    `json:"keepalive_seconds"`
	DownloadsDir     string `json:"downloads_dir"`

	LaunchIonLink bool   `json:"launch_ionlink"`
	IonLinkPath   string `json:"ionlink_path"`
	Bandwidth     int    `json:"bandwidth"`
	InDev         string `json:"in_dev"`
	OutDev        string `json:"out_dev"`
	PTTMode       string `json:"ptt_mode"`
	XMLRPCURL     string `json:"xmlrpc_url"`
	SerialPort    string `json:"serial_port"`
	PTTLeadMs     int    `json:"ptt_lead_ms"`
	PTTTailMs     int    `json:"ptt_tail_ms"`
}

// Dir returns the ionchat configuration directory.
func Dir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("user config dir: %w", err)
	}
	return filepath.Join(root, appDirName), nil
}

// Path returns the JSON config file path.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFile), nil
}

// DefaultDownloadsDir returns the OS Downloads folder when it exists.
func DefaultDownloadsDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "."
	}
	dl := filepath.Join(home, "Downloads")
	if st, err := os.Stat(dl); err == nil && st.IsDir() {
		return dl
	}
	return home
}

// Default returns a Config populated with IonLink defaults.
func Default() Config {
	return Config{
		Host:             DefaultHost,
		ControlPort:      DefaultControlPort,
		DataPort:         DefaultDataPort,
		KeepaliveSeconds: DefaultKeepaliveSecond,
		DownloadsDir:     DefaultDownloadsDir(),
		LaunchIonLink:    true,
		IonLinkPath:      tnc.DefaultIonLinkPath(),
		Bandwidth:        DefaultBandwidth,
		InDev:            "default",
		OutDev:           "default",
		PTTMode:          DefaultPTTMode,
		XMLRPCURL:        DefaultXMLRPCURL,
		PTTLeadMs:        DefaultPTTLeadMs,
		PTTTailMs:        DefaultPTTTailMs,
	}.Normalize()
}

// Load reads the config file. A missing file yields Default().
func Load() (Config, error) {
	path, err := Path()
	if err != nil {
		return Config{}, err
	}
	return LoadFrom(path)
}

// LoadFrom reads a config file from path. A missing file yields Default().
func LoadFrom(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if _, ok := raw["launch_ionlink"]; !ok {
		cfg.LaunchIonLink = true
	}
	return cfg.Normalize(), nil
}

// Save writes the config to the default path with mode 0600.
func (c Config) Save() error {
	path, err := Path()
	if err != nil {
		return err
	}
	return c.SaveTo(path)
}

// SaveTo writes the config to path with mode 0600.
func (c Config) SaveTo(path string) error {
	c = c.Normalize()
	if err := os.MkdirAll(filepath.Dir(path), configDirPerm); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, configPerm); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Chmod(path, configPerm); err != nil {
		return fmt.Errorf("chmod config: %w", err)
	}
	return nil
}

// Normalize trims fields, uppercases the callsign, and fills defaults.
func (c Config) Normalize() Config {
	c.MyCallsign = strings.ToUpper(strings.TrimSpace(c.MyCallsign))
	if c.MyCallsign != "" && !ValidCallsign(c.MyCallsign) {
		c.MyCallsign = ""
	}
	c.Host = strings.TrimSpace(c.Host)
	c.DownloadsDir = strings.TrimSpace(c.DownloadsDir)
	c.IonLinkPath = strings.TrimSpace(c.IonLinkPath)
	c.InDev = strings.TrimSpace(c.InDev)
	c.OutDev = strings.TrimSpace(c.OutDev)
	c.PTTMode = strings.ToLower(strings.TrimSpace(c.PTTMode))
	c.XMLRPCURL = strings.TrimSpace(c.XMLRPCURL)
	c.SerialPort = strings.TrimSpace(c.SerialPort)
	if c.Host == "" {
		c.Host = DefaultHost
	}
	if c.ControlPort <= 0 || c.ControlPort > 65535 {
		c.ControlPort = DefaultControlPort
	}
	if c.DataPort <= 0 || c.DataPort > 65535 {
		c.DataPort = c.ControlPort + 1
		if c.DataPort > 65535 {
			c.DataPort = DefaultDataPort
		}
	}
	if c.KeepaliveSeconds <= 0 {
		c.KeepaliveSeconds = DefaultKeepaliveSecond
	}
	if c.DownloadsDir == "" {
		c.DownloadsDir = DefaultDownloadsDir()
	}
	if c.IonLinkPath == "" {
		c.IonLinkPath = tnc.DefaultIonLinkPath()
	}
	if c.Bandwidth != 500 {
		c.Bandwidth = DefaultBandwidth
	}
	if c.InDev == "" {
		c.InDev = "default"
	}
	if c.OutDev == "" {
		c.OutDev = "default"
	}
	switch c.PTTMode {
	case "flrig":
		c.PTTMode = "xmlrpc"
	case "none", "vox", "xmlrpc", "serial":
	default:
		c.PTTMode = DefaultPTTMode
	}
	if c.XMLRPCURL == "" {
		c.XMLRPCURL = DefaultXMLRPCURL
	}
	if c.PTTLeadMs <= 0 {
		c.PTTLeadMs = DefaultPTTLeadMs
	}
	if c.PTTTailMs <= 0 {
		c.PTTTailMs = DefaultPTTTailMs
	}
	return c
}

// ControlAddr returns host:control-port.
func (c Config) ControlAddr() string {
	c = c.Normalize()
	return fmt.Sprintf("%s:%d", c.Host, c.ControlPort)
}

// DataAddr returns host:data-port.
func (c Config) DataAddr() string {
	c = c.Normalize()
	return fmt.Sprintf("%s:%d", c.Host, c.DataPort)
}

// Validate checks fields required to talk to a TNC.
func (c Config) Validate() error {
	c = c.Normalize()
	if c.MyCallsign != "" && !ValidCallsign(c.MyCallsign) {
		return fmt.Errorf("invalid callsign %q", c.MyCallsign)
	}
	if c.ControlPort == c.DataPort {
		return fmt.Errorf("control and data ports must differ")
	}
	return nil
}

// ValidCallsign reports whether s is a complete station callsign.
func ValidCallsign(s string) bool { return tnc.ValidCallsign(s) }

// CallsignInputOK reports whether s is a legal in-progress callsign field.
func CallsignInputOK(s string) bool { return tnc.CallsignInputOK(s) }

// SanitizeCallsignInput uppercases s and drops characters that cannot appear
// in a callsign field.
func SanitizeCallsignInput(s string) string { return tnc.SanitizeCallsignInput(s) }

// CallsignReady reports whether a valid station callsign is set.
// IonChat must never transmit without one. NOCALL is treated as unset.
func (c Config) CallsignReady() bool {
	c = c.Normalize()
	return ValidCallsign(c.MyCallsign)
}

// LaunchOptions returns the IonLink CLI settings for this config.
func (c Config) LaunchOptions() tnc.LaunchOptions {
	c = c.Normalize()
	return tnc.LaunchOptions{
		Path:       c.IonLinkPath,
		Call:       c.MyCallsign,
		InDev:      c.InDev,
		OutDev:     c.OutDev,
		Bandwidth:  c.Bandwidth,
		Port:       c.ControlPort,
		PTTMode:    c.PTTMode,
		XMLRPCURL:  c.XMLRPCURL,
		SerialPort: c.SerialPort,
		PTTLead:    time.Duration(c.PTTLeadMs) * time.Millisecond,
		PTTTail:    time.Duration(c.PTTTailMs) * time.Millisecond,
	}
}
