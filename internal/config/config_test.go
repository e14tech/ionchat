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
		TextEncoding:     EncodingASCII,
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
	if got.TextEncoding != EncodingASCII {
		t.Fatalf("encoding %q", got.TextEncoding)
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
	if got.TextEncoding != EncodingUTF8 {
		t.Fatalf("default encoding %q", got.TextEncoding)
	}
}

func TestNormalizeEncoding(t *testing.T) {
	if NormalizeEncoding("") != EncodingUTF8 {
		t.Fatal("empty encoding should default to utf8")
	}
	if NormalizeEncoding("ASCII") != EncodingASCII {
		t.Fatal("ASCII should normalize to ascii")
	}
	if NormalizeEncoding("utf-8") != EncodingUTF8 {
		t.Fatal("unknown encoding should fall back to utf8")
	}
}
