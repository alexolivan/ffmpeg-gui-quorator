package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/config"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/control"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/election"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/engine"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/tray"
)

// DesktopSnapshot is the complete state sent to the Wails frontend.
type DesktopSnapshot struct {
	Status    control.StatusResponse   `json:"status"`
	Tokens    []store.TokenView        `json:"tokens"`
	Events    []election.VoterEvent    `json:"events"`
	Endpoints control.EndpointsResponse `json:"endpoints"`
	Settings  DesktopSettingsDTO       `json:"settings"`
}

// DesktopSettingsDTO mirrors editable quorator.conf settings for the Settings view.
type DesktopSettingsDTO struct {
	WitnessName           string   `json:"witness_name"`
	Bind                  string   `json:"bind"`
	Port                  int      `json:"port"`
	TLSMode               string   `json:"tls_mode"`
	CertFile              string   `json:"cert_file"`
	KeyFile               string   `json:"key_file"`
	DataDir               string   `json:"data_dir"`
	AutoStart             bool     `json:"auto_start"`
	MinimizeToTray        bool     `json:"minimize_to_tray"`
	Language              string   `json:"language"`
	Theme                 string   `json:"theme"`
	BeaconEnabled         bool     `json:"beacon_enabled"`
	BeaconPort            int      `json:"beacon_port"`
	BeaconIntervalSeconds int      `json:"beacon_interval_seconds"`
	Contenders            []string `json:"contenders"`
}

// GenerateTokenResult is returned to the UI when issuing a new Join Token.
type GenerateTokenResult struct {
	Token     store.TokenView `json:"token"`
	JoinToken string          `json:"join_token"`
}

// App exposes Wails bindings over internal/engine.Quorator.
type App struct {
	ctx        context.Context
	eng        *engine.Quorator
	configPath string
	trayMgr    *tray.Manager
	unsub      func()
	stopTick   chan struct{}
	quitting   atomic.Bool
	visMu      sync.Mutex
	hidden     bool
	initMu     sync.RWMutex
	initErr    error
	iconPNG    []byte
}

// NewApp constructs an App struct ready for Wails binding inspection without touching the filesystem.
func NewApp() *App {
	return &App{}
}

// SetIcon supplies the embedded PNG application icon used by the system tray.
func (a *App) SetIcon(png []byte) {
	a.iconPNG = png
}

func (a *App) initEngine() error {
	a.initMu.Lock()
	defer a.initMu.Unlock()
	if a.eng != nil {
		return nil
	}

	confPath := config.DefaultUserConfigPath()
	base := config.DefaultDesktopConfig()
	cfg, err := config.Load(confPath, base, true)
	if err != nil {
		a.initErr = err
		return err
	}
	if _, err := os.Stat(confPath); os.IsNotExist(err) {
		_ = config.Save(confPath, cfg)
	}

	eng, err := engine.New(cfg, confPath, engine.Options{
		EnableControlSocket: false,
		BaseDefaults:        base,
	})
	if err != nil {
		a.initErr = err
		return err
	}
	a.eng = eng
	a.configPath = confPath
	a.initErr = nil
	return nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if err := a.initEngine(); err != nil {
		wailsRuntime.LogErrorf(ctx, "Failed initializing quorator desktop: %v", err)
		return
	}

	a.trayMgr = tray.NewManager(tray.Callbacks{
		OnShowHide: a.ToggleWindowVisibility,
		OnQuit:     a.QuitApplication,
		IconPNG:    a.iconPNG,
	})
	if a.trayMgr.IsReady() {
		wailsRuntime.LogInfof(ctx, "System tray initialized")
	} else {
		wailsRuntime.LogWarningf(ctx, "System tray unavailable; closing the window will exit the application")
	}

	a.unsub = a.eng.Subscribe(func() {
		a.emitSnapshot()
	})

	if a.eng.ConfigSnapshot().Desktop.AutoStart {
		if err := a.eng.StartRPC(); err != nil {
			wailsRuntime.LogErrorf(ctx, "Failed starting RPC listener: %v", err)
		}
	}

	a.stopTick = make(chan struct{})
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				a.emitSnapshot()
			case <-a.stopTick:
				return
			}
		}
	}()
	a.emitSnapshot()
}

func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	if a.quitting.Load() || a.eng == nil {
		return false
	}
	if a.eng.ConfigSnapshot().Desktop.MinimizeToTray && a.trayMgr != nil && a.trayMgr.IsReady() {
		a.visMu.Lock()
		a.hidden = true
		a.visMu.Unlock()
		wailsRuntime.WindowHide(ctx)
		return true
	}
	return false
}

func (a *App) shutdown(ctx context.Context) {
	if a.stopTick != nil {
		close(a.stopTick)
		a.stopTick = nil
	}
	if a.unsub != nil {
		a.unsub()
		a.unsub = nil
	}
	if a.eng != nil {
		sdCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		_ = a.eng.Shutdown(sdCtx)
		cancel()
	}
	if a.trayMgr != nil {
		a.trayMgr.Quit()
	}
}

// ToggleWindowVisibility shows or hides the desktop window from the system tray.
func (a *App) ToggleWindowVisibility() {
	if a.ctx == nil {
		return
	}
	a.visMu.Lock()
	hidden := a.hidden
	a.hidden = !hidden
	a.visMu.Unlock()
	if hidden {
		wailsRuntime.WindowShow(a.ctx)
		wailsRuntime.WindowUnminimise(a.ctx)
	} else {
		wailsRuntime.WindowHide(a.ctx)
	}
}

// QuitApplication forces full exit even when minimize_to_tray is enabled.
func (a *App) QuitApplication() {
	a.quitting.Store(true)
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

// GetSnapshot returns the current state snapshot to the frontend.
func (a *App) GetSnapshot() (DesktopSnapshot, error) {
	if a.eng == nil {
		a.initMu.RLock()
		err := a.initErr
		a.initMu.RUnlock()
		if err != nil {
			return DesktopSnapshot{}, err
		}
		return DesktopSnapshot{}, fmt.Errorf("quorator engine is not initialized")
	}
	st := a.eng.Status()
	cfg := a.eng.ConfigSnapshot()
	return DesktopSnapshot{
		Status:    st,
		Tokens:    a.eng.ListTokens(),
		Events:    a.eng.Events(50),
		Endpoints: a.eng.SuggestedEndpoints(),
		Settings: DesktopSettingsDTO{
			WitnessName:           cfg.Witness.Name,
			Bind:                  cfg.RPC.Bind,
			Port:                  cfg.RPC.Port,
			TLSMode:               cfg.TLS.Mode,
			CertFile:              cfg.TLS.CertFile,
			KeyFile:               cfg.TLS.KeyFile,
			DataDir:               cfg.Storage.DataDir,
			AutoStart:             cfg.Desktop.AutoStart,
			MinimizeToTray:        cfg.Desktop.MinimizeToTray,
			Language:              cfg.Desktop.Language,
			Theme:                 cfg.Desktop.Theme,
			BeaconEnabled:         cfg.Discovery.BeaconEnabled,
			BeaconPort:            cfg.Discovery.BeaconPort,
			BeaconIntervalSeconds: cfg.Discovery.BeaconIntervalSeconds,
			Contenders:            cfg.Discovery.Contenders,
		},
	}, nil
}

// StartListener starts the RPC listener.
func (a *App) StartListener() error {
	return a.eng.StartRPC()
}

// StopListener stops the RPC listener without dropping RAM leases unless exited.
func (a *App) StopListener() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return a.eng.StopRPC(ctx)
}

// GenerateToken creates a new FGPEER- Join Token.
func (a *App) GenerateToken(alias, endpoint string) (GenerateTokenResult, error) {
	tok, join, err := a.eng.CreateToken(alias, endpoint)
	if err != nil {
		return GenerateTokenResult{}, err
	}
	return GenerateTokenResult{Token: tok, JoinToken: join}, nil
}

// SetTokenStatus transitions a token between active, suspended, and revoked.
func (a *App) SetTokenStatus(tokenID, status string) error {
	_, err := a.eng.SetTokenStatus(tokenID, status)
	return err
}

// DeleteToken removes a token permanently.
func (a *App) DeleteToken(tokenID string) error {
	return a.eng.DeleteToken(tokenID)
}

// ForceReleaseLease manually releases an active lease by trigger key.
func (a *App) ForceReleaseLease(triggerKey string) (bool, error) {
	ok, _ := a.eng.ForceReleaseLease(triggerKey)
	return ok, nil
}

// SaveSettings validates, persists quorator.conf, and hot-applies settings.
func (a *App) SaveSettings(req DesktopSettingsDTO) error {
	next := a.eng.ConfigSnapshot()
	next.Witness.Name = req.WitnessName
	next.RPC.Bind = req.Bind
	next.RPC.Port = req.Port
	next.TLS.Mode = req.TLSMode
	next.TLS.CertFile = req.CertFile
	next.TLS.KeyFile = req.KeyFile
	next.Desktop.AutoStart = req.AutoStart
	next.Desktop.MinimizeToTray = req.MinimizeToTray
	if req.Language != "" {
		next.Desktop.Language = req.Language
	}
	if req.Theme != "" {
		next.Desktop.Theme = req.Theme
	}
	next.Discovery.BeaconEnabled = req.BeaconEnabled
	if req.BeaconPort > 0 {
		next.Discovery.BeaconPort = req.BeaconPort
	}
	if req.BeaconIntervalSeconds > 0 {
		next.Discovery.BeaconIntervalSeconds = req.BeaconIntervalSeconds
	}
	next.Discovery.Contenders = req.Contenders
	if err := config.Validate(next); err != nil {
		return err
	}
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	_, err := a.eng.ApplyConfig(next)
	return err
}

// AnnounceNow triggers an immediate LAN UDP beacon and encrypted unicast announcement.
func (a *App) AnnounceNow() (control.AnnounceResponse, error) {
	if a.eng == nil {
		return control.AnnounceResponse{}, fmt.Errorf("quorator engine is not initialized")
	}
	return a.eng.AnnounceNow(), nil
}

// RegenerateTLSCert creates a new self-signed certificate and swaps it live.
func (a *App) RegenerateTLSCert() error {
	return a.eng.RegenerateTLS()
}

// ListLocalIPs returns active local LAN IPv4 addresses.
func (a *App) ListLocalIPs() []string {
	return a.eng.SuggestedEndpoints().LocalIPs
}

func (a *App) emitSnapshot() {
	snap, err := a.GetSnapshot()
	if err != nil {
		return
	}
	if a.trayMgr != nil {
		if snap.Status.Running {
			a.trayMgr.UpdateStatus(fmt.Sprintf("Listening %s://%s (%d leases)", snap.Status.Scheme, snap.Status.ListenAddr, len(snap.Status.Leases)))
		} else {
			a.trayMgr.UpdateStatus("Stopped")
		}
	}
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "quorator:state", snap)
	}
}
