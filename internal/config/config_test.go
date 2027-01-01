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
	if !got.LaunchIonLink {
		t.Fatal("default config should launch IonLink")
	}
}

func TestCallsignRequiredGate(t *testing.T) {
	empty := Default()
	if empty.CallsignReady() {
		t.Fatal("empty callsign must not be ready")
	}
	bad := Default()
	bad.MyCallsign = "!!"
	if bad.CallsignReady() {
		t.Fatal("invalid callsign must not be ready")
	}
	ok := Default()
	ok.MyCallsign = "ke0cph"
	if !ok.Normalize().CallsignReady() {
		t.Fatal("valid callsign should be ready")
	}
	nocall := Default()
	nocall.MyCallsign = "nocall"
	if nocall.CallsignReady() {
		t.Fatal("NOCALL must not be ready")
	}
}

func TestFlrigPTTModeMigratesToXMLRPC(t *testing.T) {
	cfg := Default()
	cfg.PTTMode = "flrig"
	got := cfg.Normalize()
	if got.PTTMode != "xmlrpc" {
		t.Fatalf("flrig should map to xmlrpc, got %q", got.PTTMode)
	}

	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"ptt_mode":"flrig","xmlrpc_url":"http://127.0.0.1:12345"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.PTTMode != "xmlrpc" {
		t.Fatalf("saved flrig config: %q", loaded.PTTMode)
	}
}

func TestLaunchFlagsFromSettings(t *testing.T) {
	cfg := Default()
	cfg.MyCallsign = "ke0cph"
	cfg.InDev = "cap-1"
	cfg.OutDev = "play-1"
	cfg.Bandwidth = 500
	cfg.ControlPort = 8300
	cfg.PTTMode = "serial"
	cfg.SerialPort = "/dev/ttyUSB0"
	cfg.PTTLeadMs = 80
	cfg.PTTTailMs = 50
	args := cfg.LaunchOptions()
	if args.Call != "KE0CPH" || args.InDev != "cap-1" || args.OutDev != "play-1" {
		t.Fatalf("%+v", args)
	}
	if args.Bandwidth != 500 || args.Port != 8300 || args.PTTMode != "serial" {
		t.Fatalf("%+v", args)
	}
}
