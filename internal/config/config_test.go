package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	confPath := filepath.Join(dir, "quorator.conf")

	orig := DefaultSystemConfig()
	orig.Witness.Name = "Studio-Witness-01"
	orig.RPC.Bind = "10.10.10.50"
	orig.RPC.Port = 9555
	orig.TLS.Mode = TLSOff
	orig.Storage.DataDir = filepath.Join(dir, "data")
	orig.Control.Socket = filepath.Join(dir, "ctl.sock")
	orig.Logging.Level = "debug"
	orig.Logging.Format = "json"
	orig.Logging.File = filepath.Join(dir, "quorator.log")
	orig.Discovery.BeaconEnabled = false
	orig.Discovery.BeaconPort = 59991
	orig.Discovery.BeaconIntervalSeconds = 10
	orig.Discovery.Contenders = []string{"http://10.10.20.11:8000", "https://10.10.20.13:8443"}
	orig.Desktop.AutoStart = false
	orig.Desktop.MinimizeToTray = false
	orig.Desktop.Language = "es"
	orig.Desktop.Theme = "nordic-frost"

	if err := Save(confPath, orig); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	info, err := os.Stat(confPath)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o640 {
		t.Fatalf("config file mode = %o, want 0640", perm)
	}

	loaded, err := Load(confPath, DefaultSystemConfig(), false)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.Witness != orig.Witness || loaded.RPC != orig.RPC || loaded.TLS != orig.TLS || loaded.Storage != orig.Storage || loaded.Control != orig.Control || loaded.Logging != orig.Logging || loaded.Desktop != orig.Desktop {
		t.Fatalf("round-trip mismatch:\n got: %+v\nwant: %+v", *loaded, *orig)
	}
	if loaded.Discovery.BeaconEnabled != orig.Discovery.BeaconEnabled ||
		loaded.Discovery.BeaconPort != orig.Discovery.BeaconPort ||
		loaded.Discovery.BeaconIntervalSeconds != orig.Discovery.BeaconIntervalSeconds ||
		len(loaded.Discovery.Contenders) != 2 ||
		loaded.Discovery.Contenders[0] != "http://10.10.20.11:8000" ||
		loaded.Discovery.Contenders[1] != "https://10.10.20.13:8443" {
		t.Fatalf("discovery round-trip mismatch:\n got: %+v\nwant: %+v", loaded.Discovery, orig.Discovery)
	}
	if loaded.Scheme() != "http" {
		t.Fatalf("Scheme() = %q, want http", loaded.Scheme())
	}
	if loaded.ListenAddr() != "10.10.10.50:9555" {
		t.Fatalf("ListenAddr() = %q, want 10.10.10.50:9555", loaded.ListenAddr())
	}
}

func TestEnvOverridesAndValidation(t *testing.T) {
	cfg := DefaultSystemConfig()
	t.Setenv("QUORATOR_PORT", "9600")
	t.Setenv("QUORATOR_TLS_MODE", "off")
	t.Setenv("QUORATOR_LOG_FORMAT", "json")

	if err := ApplyEnv(cfg); err != nil {
		t.Fatalf("ApplyEnv failed: %v", err)
	}
	if err := Validate(cfg); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if cfg.RPC.Port != 9600 || cfg.TLS.Mode != TLSOff || cfg.Logging.Format != "json" {
		t.Fatalf("unexpected env values: %+v", cfg)
	}

	badPort := DefaultSystemConfig()
	badPort.RPC.Port = 70000
	if err := Validate(badPort); err == nil {
		t.Fatal("expected error for port 70000")
	}

	badTLS := DefaultSystemConfig()
	badTLS.TLS.Mode = TLSCustom
	if err := Validate(badTLS); err == nil {
		t.Fatal("expected error for custom TLS without files")
	}

	badFormat := DefaultSystemConfig()
	badFormat.Logging.Format = "xml"
	if err := Validate(badFormat); err == nil {
		t.Fatal("expected error for invalid logging.format")
	}

	badContender := DefaultSystemConfig()
	badContender.Discovery.Contenders = []string{"ftp://10.0.0.1"}
	if err := Validate(badContender); err == nil {
		t.Fatal("expected error for invalid contender scheme")
	}
}

func TestLoadAllowMissing(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nonexistent.conf"), DefaultUserConfig(), true)
	if err != nil {
		t.Fatalf("expected missing allowed, got %v", err)
	}
	if cfg.RPC.Port != 9443 || cfg.TLS.Mode != TLSAuto {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}
