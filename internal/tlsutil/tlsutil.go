// Package tlsutil manages auto-generated ECDSA P-256 and custom PEM TLS certificates for the RPC listener.
package tlsutil

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/config"
)

// BuildTLSConfig resolves a *tls.Config according to cfg.Mode (auto, custom, or off).
func BuildTLSConfig(cfg config.TLSConfig, dataDir string, extraIPs []string) (*tls.Config, error) {
	switch cfg.Mode {
	case config.TLSOff:
		return nil, nil
	case config.TLSCustom:
		cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("failed loading custom TLS keypair: %w", err)
		}
		return &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert},
		}, nil
	case config.TLSAuto, "":
		certPath, keyPath := AutoCertPaths(dataDir)
		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err == nil {
			return &tls.Config{
				MinVersion:   tls.VersionTLS12,
				Certificates: []tls.Certificate{cert},
			}, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("failed reading auto TLS keypair: %w", err)
		}
		return RegenerateSelfSigned(dataDir, extraIPs)
	default:
		return nil, fmt.Errorf("unsupported tls mode %q", cfg.Mode)
	}
}

// AutoCertPaths returns the standard auto-generated certificate and private key paths under dataDir.
func AutoCertPaths(dataDir string) (certPath string, keyPath string) {
	certsDir := filepath.Join(dataDir, "certs")
	return filepath.Join(certsDir, "server.crt"), filepath.Join(certsDir, "server.key")
}

// RegenerateSelfSigned generates a new ECDSA P-256 certificate persisted in <dataDir>/certs/ and returns its *tls.Config.
func RegenerateSelfSigned(dataDir string, extraIPs []string) (*tls.Config, error) {
	certPath, keyPath := AutoCertPaths(dataDir)
	if err := os.MkdirAll(filepath.Dir(certPath), 0o750); err != nil {
		return nil, err
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	dnsNames := []string{"localhost"}
	if host, err := os.Hostname(); err == nil && host != "" && host != "localhost" {
		dnsNames = append(dnsNames, host)
		if !hasSuffixFold(host, ".local") {
			dnsNames = append(dnsNames, host+".local")
		}
	}

	ipSet := map[string]net.IP{
		"127.0.0.1": net.ParseIP("127.0.0.1"),
		"::1":       net.ParseIP("::1"),
	}
	for _, rawIP := range extraIPs {
		if parsed := net.ParseIP(rawIP); parsed != nil {
			ipSet[parsed.String()] = parsed
		}
	}
	ips := make([]net.IP, 0, len(ipSet))
	for _, ip := range ipSet {
		ips = append(ips, ip)
	}

	tmpl := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName:   "ffmpeg-gui-quorator",
			Organization: []string{"ffmpeg-gui"},
		},
		NotBefore:             now.Add(-1 * time.Hour),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, err
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := writeFileMode(certPath, certPEM, 0o644); err != nil {
		return nil, err
	}
	if err := writeFileMode(keyPath, keyPEM, 0o600); err != nil {
		return nil, err
	}

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{tlsCert},
	}, nil
}

// CertCoversIPs reports whether the persisted auto-generated certificate includes all supplied IPs in its SANs.
func CertCoversIPs(dataDir string, ips []string) bool {
	certPath, keyPath := AutoCertPaths(dataDir)
	tlsCert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil || len(tlsCert.Certificate) == 0 {
		return false
	}
	leaf, err := x509.ParseCertificate(tlsCert.Certificate[0])
	if err != nil {
		return false
	}
	present := make(map[string]struct{}, len(leaf.IPAddresses))
	for _, ip := range leaf.IPAddresses {
		present[ip.String()] = struct{}{}
	}
	for _, raw := range ips {
		parsed := net.ParseIP(raw)
		if parsed == nil {
			continue
		}
		if _, ok := present[parsed.String()]; !ok {
			return false
		}
	}
	return true
}

func hasSuffixFold(s, suffix string) bool {
	if len(s) < len(suffix) {
		return false
	}
	tail := s[len(s)-len(suffix):]
	for i := 0; i < len(suffix); i++ {
		a, b := tail[i], suffix[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}

func writeFileMode(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tls.*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
