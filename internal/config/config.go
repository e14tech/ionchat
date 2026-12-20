// Package config loads and saves ionchat settings as JSON in the OS user config dir.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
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

	// EncodingUTF8 sends TEXT as full Unicode UTF-8.
	EncodingUTF8 = "utf8"
	// EncodingASCII sanitises outgoing TEXT to 7-bit printable ASCII.
	EncodingASCII = "ascii"
)

// Config holds operator settings for the chat window and IonLink TNC.
type Config struct {
	MyCallsign       string `json:"my_callsign"`
	Host             string `json:"host"`
	ControlPort      int    `json:"control_port"`
	DataPort         int    `json:"data_port"`
	KeepaliveSeconds int    `json:"keepalive_seconds"`
	DownloadsDir     string `json:"downloads_dir"`
	TextEncoding     string `json:"text_encoding"`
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
		TextEncoding:     EncodingUTF8,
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
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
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
	c.Host = strings.TrimSpace(c.Host)
	c.DownloadsDir = strings.TrimSpace(c.DownloadsDir)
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
	c.TextEncoding = NormalizeEncoding(c.TextEncoding)
	return c
}

// NormalizeEncoding returns utf8 or ascii. Unknown values become utf8.
func NormalizeEncoding(enc string) string {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case EncodingASCII, "ascii7", "7bit":
		return EncodingASCII
	default:
		return EncodingUTF8
	}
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

// ValidCallsign reports whether s looks like an amateur callsign.
func ValidCallsign(s string) bool {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) < 3 || len(s) > 10 {
		return false
	}
	for _, r := range s {
		if r == '-' {
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
