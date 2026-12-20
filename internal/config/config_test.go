package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	in := Config{
		MyCallsign:       "ke0cph",
		Host:             "127.0.0.1",
		ControlPort:      8300,
		DataPort:         8301,
		KeepaliveSeconds: 45,
		DownloadsDir:     dir,
	}
	if err := in.SaveTo(path); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("perm %o", st.Mode().Perm())
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.MyCallsign != "KE0CPH" {
		t.Fatalf("callsign %q", got.MyCallsign)
	}
	if got.KeepaliveSeconds != 45 {
		t.Fatalf("keepalive %d", got.KeepaliveSeconds)
	}
	if got.ControlAddr() != "127.0.0.1:8300" || got.DataAddr() != "127.0.0.1:8301" {
		t.Fatalf("addrs %s %s", got.ControlAddr(), got.DataAddr())
	}
}

func TestLoadMissingIsDefault(t *testing.T) {
	got, err := LoadFrom(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ControlPort != DefaultControlPort || got.DataPort != DefaultDataPort {
		t.Fatalf("ports %d %d", got.ControlPort, got.DataPort)
	}
}
