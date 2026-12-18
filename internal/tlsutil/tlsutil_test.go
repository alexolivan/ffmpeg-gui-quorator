package tlsutil

import (
	"crypto/x509"
	"os"
	"testing"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/config"
)

func TestAutoTLSGenerationReloadAndRegenerate(t *testing.T) {
	dir := t.TempDir()
	cfg := config.TLSConfig{Mode: config.TLSAuto}

	tlsCfg1, err := BuildTLSConfig(cfg, dir, []string{"10.10.10.50"})
	if err != nil {
		t.Fatalf("BuildTLSConfig auto failed: %v", err)
	}
	if tlsCfg1 == nil || len(tlsCfg1.Certificates) != 1 {
		t.Fatalf("expected 1 certificate, got %+v", tlsCfg1)
	}

	certPath, keyPath := AutoCertPaths(dir)
	keyInfo, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("Stat key failed: %v", err)
	}
	if perm := keyInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("server.key mode = %o, want 0600", perm)
	}
	if _, err := os.Stat(certPath); err != nil {
		t.Fatalf("Stat cert failed: %v", err)
	}

	// Reload returns same serial
	tlsCfg2, err := BuildTLSConfig(cfg, dir, nil)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	c1, _ := x509.ParseCertificate(tlsCfg1.Certificates[0].Certificate[0])
	c2, _ := x509.ParseCertificate(tlsCfg2.Certificates[0].Certificate[0])
	if c1.SerialNumber.Cmp(c2.SerialNumber) != 0 {
		t.Fatalf("expected identical serial on reload: %v vs %v", c1.SerialNumber, c2.SerialNumber)
	}

	// Regenerate produces new serial
	tlsCfg3, err := RegenerateSelfSigned(dir, []string{"192.168.1.99"})
	if err != nil {
		t.Fatalf("RegenerateSelfSigned failed: %v", err)
	}
	c3, _ := x509.ParseCertificate(tlsCfg3.Certificates[0].Certificate[0])
	if c1.SerialNumber.Cmp(c3.SerialNumber) == 0 {
		t.Fatal("expected new serial number after RegenerateSelfSigned")
	}

	// Off returns nil
	offCfg, err := BuildTLSConfig(config.TLSConfig{Mode: config.TLSOff}, dir, nil)
	if err != nil || offCfg != nil {
		t.Fatalf("expected (nil, nil) for tls=off, got (%v, %v)", offCfg, err)
	}

	// Custom missing files returns error
	if _, err := BuildTLSConfig(config.TLSConfig{Mode: config.TLSCustom, CertFile: "/nope.crt", KeyFile: "/nope.key"}, dir, nil); err == nil {
		t.Fatal("expected error for missing custom cert files")
	}
}
