// Package config provides INI parsing, environment overrides, validation, and atomic persistence for quorator.conf.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// TLS mode constants.
const (
	TLSAuto   = "auto"
	TLSCustom = "custom"
	TLSOff    = "off"
)

// WitnessConfig holds witness identity metadata.
type WitnessConfig struct {
	Name string
}

// RPCConfig holds RPC listener network binding settings.
type RPCConfig struct {
	Bind string
	Port int
}

// TLSConfig holds TLS transport settings for the RPC listener.
type TLSConfig struct {
	Mode     string
	CertFile string
	KeyFile  string
}

// StorageConfig holds persistent state directory settings.
type StorageConfig struct {
	DataDir string
}

// ControlConfig holds local Unix socket settings for CLI control.
type ControlConfig struct {
	Socket string
}

// LoggingConfig holds structured logging settings.
type LoggingConfig struct {
	Level  string
	Format string
	File   string
}

// DiscoveryConfig holds LAN UDP beacon and optional encrypted unicast announce settings.
type DiscoveryConfig struct {
	BeaconEnabled         bool
	BeaconPort            int
	BeaconIntervalSeconds int
	Contenders            []string
}

// DesktopConfig holds UI and desktop tray preferences.
type DesktopConfig struct {
	AutoStart      bool
	MinimizeToTray bool
	Language       string
	Theme          string
}

// Config is the complete configuration model for ffmpeg-gui-quorator.
type Config struct {
	Witness   WitnessConfig
	RPC       RPCConfig
	TLS       TLSConfig
	Storage   StorageConfig
	Control   ControlConfig
	Logging   LoggingConfig
	Discovery DiscoveryConfig
	Desktop   DesktopConfig
}

// DefaultSystemConfig returns the standard system-wide headless configuration.
func DefaultSystemConfig() *Config {
	return &Config{
		Witness:   WitnessConfig{Name: "Quorator-Witness"},
		RPC:       RPCConfig{Bind: "0.0.0.0", Port: 9443},
		TLS:       TLSConfig{Mode: TLSAuto},
		Storage:   StorageConfig{DataDir: "/var/lib/ffmpeg-gui-quorator"},
		Control:   ControlConfig{Socket: "/run/ffmpeg-gui-quorator/ctl.sock"},
		Logging:   LoggingConfig{Level: "info", Format: "text", File: ""},
		Discovery: DiscoveryConfig{BeaconEnabled: true, BeaconPort: 59990, BeaconIntervalSeconds: 5, Contenders: []string{}},
		Desktop:   DesktopConfig{AutoStart: true, MinimizeToTray: true, Language: "auto", Theme: "studio-dark"},
	}
}

// DefaultUserConfig returns the standard user-space headless configuration.
func DefaultUserConfig() *Config {
	home, _ := os.UserHomeDir()
	if home == "" {
		home = "."
	}
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		runtimeDir = fmt.Sprintf("/tmp/ffmpeg-gui-quorator-%d", os.Getuid())
	} else {
		runtimeDir = filepath.Join(runtimeDir, "ffmpeg-gui-quorator")
	}
	return &Config{
		Witness:   WitnessConfig{Name: "Quorator-Witness"},
		RPC:       RPCConfig{Bind: "0.0.0.0", Port: 9443},
		TLS:       TLSConfig{Mode: TLSAuto},
		Storage:   StorageConfig{DataDir: filepath.Join(home, ".local", "share", "ffmpeg-gui-quorator")},
		Control:   ControlConfig{Socket: filepath.Join(runtimeDir, "ctl.sock")},
		Logging:   LoggingConfig{Level: "info", Format: "text", File: ""},
		Discovery: DiscoveryConfig{BeaconEnabled: true, BeaconPort: 59990, BeaconIntervalSeconds: 5, Contenders: []string{}},
		Desktop:   DesktopConfig{AutoStart: true, MinimizeToTray: true, Language: "auto", Theme: "studio-dark"},
	}
}

// DefaultDesktopConfig returns the standard cross-platform desktop configuration.
func DefaultDesktopConfig() *Config {
	cfg := DefaultUserConfig()
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		cfg.Storage.DataDir = filepath.Join(dir, "ffmpeg-gui-quorator", "data")
	}
	cfg.Control.Socket = ""
	return cfg
}

// DefaultSystemConfigPath returns the standard system config path.
func DefaultSystemConfigPath() string {
	return "/etc/ffmpeg-gui-quorator/quorator.conf"
}

// DefaultUserConfigPath returns the user-space config path.
func DefaultUserConfigPath() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "ffmpeg-gui-quorator", "quorator.conf")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "ffmpeg-gui-quorator", "quorator.conf")
}

// Clone returns a deep copy of Config so callers never mutate shared defaults.
func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}
	cp := *c
	if c.Discovery.Contenders != nil {
		cp.Discovery.Contenders = make([]string, len(c.Discovery.Contenders))
		copy(cp.Discovery.Contenders, c.Discovery.Contenders)
	}
	return &cp
}

// ListenAddr returns the formatted host:port bind address.
func (c *Config) ListenAddr() string {
	return net.JoinHostPort(strings.TrimSpace(c.RPC.Bind), strconv.Itoa(c.RPC.Port))
}

// Scheme returns "http" when TLS is off, or "https" otherwise.
func (c *Config) Scheme() string {
	if strings.EqualFold(strings.TrimSpace(c.TLS.Mode), TLSOff) {
		return "http"
	}
	return "https"
}

// ParseINI parses an INI stream on top of base (or DefaultSystemConfig if nil).
func ParseINI(r io.Reader, base *Config) (*Config, error) {
	cfg := DefaultSystemConfig()
	if base != nil {
		cfg = base.Clone()
	}

	scanner := bufio.NewScanner(r)
	section := ""
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		eq := strings.IndexRune(line, '=')
		if eq < 0 {
			return nil, fmt.Errorf("config line %d: expected key = value", lineNo)
		}
		key := strings.ToLower(strings.TrimSpace(line[:eq]))
		val := strings.TrimSpace(line[eq+1:])
		val = stripInlineComment(val)

		if err := assignField(cfg, section, key, val, lineNo); err != nil {
			return nil, err
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func stripInlineComment(val string) string {
	if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
		return val[1 : len(val)-1]
	}
	if idx := strings.IndexAny(val, "#;"); idx > 0 && (val[idx-1] == ' ' || val[idx-1] == '\t') {
		return strings.TrimSpace(val[:idx])
	}
	return val
}

func assignField(cfg *Config, section, key, val string, lineNo int) error {
	switch section + "." + key {
	case "witness.name":
		cfg.Witness.Name = val
	case "rpc.bind":
		cfg.RPC.Bind = val
	case "rpc.port":
		p, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("config line %d: invalid rpc.port %q", lineNo, val)
		}
		cfg.RPC.Port = p
	case "tls.mode":
		cfg.TLS.Mode = strings.ToLower(val)
	case "tls.cert_file":
		cfg.TLS.CertFile = val
	case "tls.key_file":
		cfg.TLS.KeyFile = val
	case "storage.data_dir":
		cfg.Storage.DataDir = val
	case "control.socket":
		cfg.Control.Socket = val
	case "logging.level":
		cfg.Logging.Level = strings.ToLower(val)
	case "logging.format":
		cfg.Logging.Format = strings.ToLower(val)
	case "logging.file":
		cfg.Logging.File = val
	case "discovery.beacon_enabled":
		b, err := parseBool(val)
		if err != nil {
			return fmt.Errorf("config line %d: invalid discovery.beacon_enabled %q", lineNo, val)
		}
		cfg.Discovery.BeaconEnabled = b
	case "discovery.beacon_port":
		p, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("config line %d: invalid discovery.beacon_port %q", lineNo, val)
		}
		cfg.Discovery.BeaconPort = p
	case "discovery.beacon_interval_seconds":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("config line %d: invalid discovery.beacon_interval_seconds %q", lineNo, val)
		}
		cfg.Discovery.BeaconIntervalSeconds = n
	case "discovery.contenders":
		cfg.Discovery.Contenders = ParseContenders(val)
	case "desktop.auto_start":
		b, err := parseBool(val)
		if err != nil {
			return fmt.Errorf("config line %d: invalid desktop.auto_start %q", lineNo, val)
		}
		cfg.Desktop.AutoStart = b
	case "desktop.minimize_to_tray":
		b, err := parseBool(val)
		if err != nil {
			return fmt.Errorf("config line %d: invalid desktop.minimize_to_tray %q", lineNo, val)
		}
		cfg.Desktop.MinimizeToTray = b
	case "desktop.language":
		cfg.Desktop.Language = strings.ToLower(val)
	case "desktop.theme":
		cfg.Desktop.Theme = strings.ToLower(val)
	default:
		// Ignore unknown keys gently for forward compatibility.
	}
	return nil
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean %q", s)
	}
}

// Load reads an INI config file on top of base. Missing file is NOT an error if allowMissing is true.
func Load(path string, base *Config, allowMissing bool) (*Config, error) {
	cfg := DefaultSystemConfig()
	if base != nil {
		cfg = base.Clone()
	}
	if strings.TrimSpace(path) == "" {
		return cfg, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && allowMissing {
			return cfg, nil
		}
		return nil, err
	}
	defer f.Close()
	return ParseINI(f, cfg)
}

// ParseContenders splits a comma/whitespace-separated list of contender URLs, trimming trailing slashes.
func ParseContenders(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	})
	seen := make(map[string]struct{}, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		u := strings.TrimRight(strings.TrimSpace(f), "/")
		if u == "" {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	return out
}

// FormatINI renders Config as a clean INI document.
func FormatINI(cfg *Config) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[witness]\nname = %s\n\n", cfg.Witness.Name)
	fmt.Fprintf(&b, "[rpc]\nbind = %s\nport = %d\n\n", cfg.RPC.Bind, cfg.RPC.Port)
	fmt.Fprintf(&b, "[tls]\nmode = %s\ncert_file = %s\nkey_file = %s\n\n", cfg.TLS.Mode, cfg.TLS.CertFile, cfg.TLS.KeyFile)
	fmt.Fprintf(&b, "[storage]\ndata_dir = %s\n\n", cfg.Storage.DataDir)
	fmt.Fprintf(&b, "[control]\nsocket = %s\n\n", cfg.Control.Socket)
	fmt.Fprintf(&b, "[logging]\nlevel = %s\nformat = %s\nfile = %s\n\n", cfg.Logging.Level, cfg.Logging.Format, cfg.Logging.File)
	fmt.Fprintf(&b, "[discovery]\nbeacon_enabled = %t\nbeacon_port = %d\nbeacon_interval_seconds = %d\ncontenders = %s\n\n",
		cfg.Discovery.BeaconEnabled, cfg.Discovery.BeaconPort, cfg.Discovery.BeaconIntervalSeconds, strings.Join(cfg.Discovery.Contenders, ", "))
	fmt.Fprintf(&b, "[desktop]\nauto_start = %t\nminimize_to_tray = %t\nlanguage = %s\ntheme = %s\n",
		cfg.Desktop.AutoStart, cfg.Desktop.MinimizeToTray, cfg.Desktop.Language, cfg.Desktop.Theme)
	return b.String()
}

// Save writes Config atomically with 0640 permissions.
func Save(path string, cfg *Config) error {
	if err := Validate(cfg); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".quorator.conf.*")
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

	if err := tmp.Chmod(0o640); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := io.WriteString(tmp, FormatINI(cfg)); err != nil {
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

// ApplyEnv applies QUORATOR_* environment variable overrides.
func ApplyEnv(cfg *Config) error {
	if v := strings.TrimSpace(os.Getenv("QUORATOR_NAME")); v != "" {
		cfg.Witness.Name = v
	}
	if v := strings.TrimSpace(os.Getenv("QUORATOR_BIND")); v != "" {
		cfg.RPC.Bind = v
	}
	if v := strings.TrimSpace(os.Getenv("QUORATOR_PORT")); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("QUORATOR_PORT invalid: %w", err)
		}
		cfg.RPC.Port = p
	}
	if v := strings.TrimSpace(os.Getenv("QUORATOR_TLS_MODE")); v != "" {
		cfg.TLS.Mode = strings.ToLower(v)
	}
	if v, ok := os.LookupEnv("QUORATOR_TLS_CERT"); ok {
		cfg.TLS.CertFile = strings.TrimSpace(v)
	}
	if v, ok := os.LookupEnv("QUORATOR_TLS_KEY"); ok {
		cfg.TLS.KeyFile = strings.TrimSpace(v)
	}
	if v := strings.TrimSpace(os.Getenv("QUORATOR_DATA_DIR")); v != "" {
		cfg.Storage.DataDir = v
	}
	if v, ok := os.LookupEnv("QUORATOR_CONTROL_SOCKET"); ok {
		cfg.Control.Socket = strings.TrimSpace(v)
	}
	if v := strings.TrimSpace(os.Getenv("QUORATOR_LOG_LEVEL")); v != "" {
		cfg.Logging.Level = strings.ToLower(v)
	}
	if v := strings.TrimSpace(os.Getenv("QUORATOR_LOG_FORMAT")); v != "" {
		cfg.Logging.Format = strings.ToLower(v)
	}
	if v, ok := os.LookupEnv("QUORATOR_LOG_FILE"); ok {
		cfg.Logging.File = strings.TrimSpace(v)
	}
	if v := strings.TrimSpace(os.Getenv("QUORATOR_BEACON_ENABLED")); v != "" {
		b, err := parseBool(v)
		if err != nil {
			return fmt.Errorf("QUORATOR_BEACON_ENABLED invalid: %w", err)
		}
		cfg.Discovery.BeaconEnabled = b
	}
	if v := strings.TrimSpace(os.Getenv("QUORATOR_BEACON_PORT")); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("QUORATOR_BEACON_PORT invalid: %w", err)
		}
		cfg.Discovery.BeaconPort = p
	}
	if v := strings.TrimSpace(os.Getenv("QUORATOR_BEACON_INTERVAL")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("QUORATOR_BEACON_INTERVAL invalid: %w", err)
		}
		cfg.Discovery.BeaconIntervalSeconds = n
	}
	if v, ok := os.LookupEnv("QUORATOR_CONTENDERS"); ok {
		cfg.Discovery.Contenders = ParseContenders(v)
	}
	return nil
}

// Validate checks configuration invariants.
func Validate(cfg *Config) error {
	if cfg == nil {
		return errors.New("config is nil")
	}
	if strings.TrimSpace(cfg.Witness.Name) == "" {
		return errors.New("witness.name cannot be empty")
	}
	if strings.TrimSpace(cfg.RPC.Bind) == "" {
		return errors.New("rpc.bind cannot be empty")
	}
	if cfg.RPC.Port < 1 || cfg.RPC.Port > 65535 {
		return fmt.Errorf("rpc.port %d out of range [1, 65535]", cfg.RPC.Port)
	}
	switch cfg.TLS.Mode {
	case TLSAuto, TLSOff:
	case TLSCustom:
		if strings.TrimSpace(cfg.TLS.CertFile) == "" || strings.TrimSpace(cfg.TLS.KeyFile) == "" {
			return errors.New("tls.mode=custom requires tls.cert_file and tls.key_file")
		}
	default:
		return fmt.Errorf("invalid tls.mode %q (expected auto, custom, or off)", cfg.TLS.Mode)
	}
	if strings.TrimSpace(cfg.Storage.DataDir) == "" {
		return errors.New("storage.data_dir cannot be empty")
	}
	switch cfg.Logging.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("invalid logging.level %q", cfg.Logging.Level)
	}
	switch cfg.Logging.Format {
	case "text", "json":
	default:
		return fmt.Errorf("invalid logging.format %q", cfg.Logging.Format)
	}
	if cfg.Discovery.BeaconPort < 1 || cfg.Discovery.BeaconPort > 65535 {
		return fmt.Errorf("discovery.beacon_port %d out of range [1, 65535]", cfg.Discovery.BeaconPort)
	}
	if cfg.Discovery.BeaconIntervalSeconds < 2 || cfg.Discovery.BeaconIntervalSeconds > 60 {
		return fmt.Errorf("discovery.beacon_interval_seconds %d out of range [2, 60]", cfg.Discovery.BeaconIntervalSeconds)
	}
	for _, cURL := range cfg.Discovery.Contenders {
		trimmed := strings.ToLower(strings.TrimSpace(cURL))
		if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
			return fmt.Errorf("invalid discovery.contenders URL %q (must start with http:// or https://)", cURL)
		}
	}
	return nil
}
