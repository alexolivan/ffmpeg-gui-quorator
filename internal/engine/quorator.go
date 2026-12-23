// Package engine orchestrates the RPC listener, StateStore, LeaseStore, TLS, logging, and optional control socket.
package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/config"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/control"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/crypto"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/discovery"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/election"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/netutil"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/rpc"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/tlsutil"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/version"
)

// Options configures Engine creation.
type Options struct {
	EnableControlSocket bool
	BaseDefaults        *config.Config
}

// Quorator is the unified runtime engine shared by the headless daemon and desktop app.
type Quorator struct {
	mu         sync.RWMutex
	cfg        *config.Config
	configPath string
	opts       Options

	store   *store.StateStore
	leases  *election.LeaseStore
	logger  *slog.Logger
	logFile *os.File

	startedAt time.Time
	running   bool
	rpcServer *http.Server
	rpcLn     net.Listener
	activeTLS atomic.Pointer[tls.Certificate]
	ctlServer *control.Server
	discSvc   *discovery.Service

	subMu sync.RWMutex
	subs  map[int]func()
	subID int
}

// New initializes a Quorator engine from cfg (validating config and opening StateStore).
func New(cfg *config.Config, configPath string, opts Options) (*Quorator, error) {
	if err := config.Validate(cfg); err != nil {
		return nil, err
	}
	st, err := store.Open(cfg.Storage.DataDir)
	if err != nil {
		return nil, err
	}
	logger, logFile, err := buildLogger(cfg.Logging)
	if err != nil {
		return nil, err
	}

	ls := election.NewLeaseStore(nil)
	q := &Quorator{
		cfg:        cfg.Clone(),
		configPath: configPath,
		opts:       opts,
		store:      st,
		leases:     ls,
		logger:     logger,
		logFile:    logFile,
		startedAt:  time.Now(),
		subs:       make(map[int]func()),
	}
	ls.SetEventCallback(func(_ election.VoterEvent) {
		q.notifySubscribers()
	})
	q.discSvc = discovery.New(discovery.Dependencies{
		Store:    st,
		Logger:   logger,
		ConfigFn: q.ConfigSnapshot,
		OnIPChange: func(newIPs []string) {
			cfgNow := q.ConfigSnapshot()
			if cfgNow.TLS.Mode == config.TLSAuto && !tlsutil.CertCoversIPs(cfgNow.Storage.DataDir, newIPs) {
				if err := q.RegenerateTLS(); err != nil {
					q.logger.Warn("failed regenerating auto TLS cert after IP change", "err", err)
				}
			}
			go q.notifySubscribers()
		},
	})
	return q, nil
}

// Subscribe registers a listener notified whenever leases or tokens change.
func (q *Quorator) Subscribe(fn func()) func() {
	q.subMu.Lock()
	q.subID++
	id := q.subID
	q.subs[id] = fn
	q.subMu.Unlock()
	return func() {
		q.subMu.Lock()
		delete(q.subs, id)
		q.subMu.Unlock()
	}
}

func (q *Quorator) notifySubscribers() {
	q.subMu.RLock()
	fns := make([]func(), 0, len(q.subs))
	for _, fn := range q.subs {
		fns = append(fns, fn)
	}
	q.subMu.RUnlock()
	for _, fn := range fns {
		fn()
	}
}

// StartControlSocket launches the Unix Domain Socket control server if configured.
func (q *Quorator) StartControlSocket() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.opts.EnableControlSocket || strings.TrimSpace(q.cfg.Control.Socket) == "" {
		return nil
	}
	if q.ctlServer != nil {
		return nil
	}
	srv := control.NewServer(q.cfg.Control.Socket, q)
	if err := srv.Start(); err != nil {
		return err
	}
	q.ctlServer = srv
	q.logger.Info("control socket listening", "socket", q.cfg.Control.Socket)
	return nil
}

// StartRPC starts the HTTP/HTTPS RPC listener and discovery service.
func (q *Quorator) StartRPC() error {
	q.mu.Lock()
	err := q.startRPCLocked()
	disc := q.discSvc
	q.mu.Unlock()
	if err != nil {
		return err
	}
	if disc != nil {
		_ = disc.Start()
	}
	go q.notifySubscribers()
	return nil
}

func (q *Quorator) startRPCLocked() error {
	if q.running {
		return nil
	}
	cfg := q.cfg.Clone()

	var tlsCfg *tls.Config
	if cfg.TLS.Mode != config.TLSOff {
		built, err := tlsutil.BuildTLSConfig(cfg.TLS, cfg.Storage.DataDir, netutil.DetectLocalIPs())
		if err != nil {
			return err
		}
		if len(built.Certificates) > 0 {
			certCopy := built.Certificates[0]
			q.activeTLS.Store(&certCopy)
		}
		tlsCfg = &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetCertificate: func(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
				if c := q.activeTLS.Load(); c != nil {
					return c, nil
				}
				return nil, errors.New("no TLS certificate loaded")
			},
		}
	} else {
		q.activeTLS.Store(nil)
	}

	rawLn, err := net.Listen("tcp", cfg.ListenAddr())
	if err != nil {
		return err
	}
	ln := rawLn
	if tlsCfg != nil {
		ln = tls.NewListener(rawLn, tlsCfg)
	}

	rpcHandler := rpc.NewHandler(rpc.Dependencies{
		WitnessName: func() string {
			q.mu.RLock()
			defer q.mu.RUnlock()
			return q.cfg.Witness.Name
		},
		Store:     q.store,
		Leases:    q.leases,
		Logger:    q.logger,
		StartedAt: q.startedAt,
	})

	srv := &http.Server{
		Handler:           rpcHandler,
		ErrorLog:          slog.NewLogLogger(q.logger.Handler(), slog.LevelDebug),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	q.rpcLn = ln
	q.rpcServer = srv
	q.running = true
	q.startedAt = time.Now()

	go func(s *http.Server, l net.Listener) {
		err := s.Serve(l)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			q.logger.Error("RPC listener exited unexpectedly", "err", err)
		}
	}(srv, ln)

	q.logger.Info("RPC listener started",
		"listen", cfg.ListenAddr(),
		"scheme", cfg.Scheme(),
		"tls_mode", cfg.TLS.Mode,
		"node_id", q.store.NodeID(),
	)
	return nil
}

// StopRPC stops the HTTP/HTTPS RPC listener and discovery service while keeping RAM leases/state intact.
func (q *Quorator) StopRPC(ctx context.Context) error {
	q.mu.Lock()
	disc := q.discSvc
	q.mu.Unlock()
	if disc != nil {
		disc.Stop()
	}

	q.mu.Lock()
	err := q.stopRPCLocked(ctx)
	q.mu.Unlock()
	go q.notifySubscribers()
	return err
}

func (q *Quorator) stopRPCLocked(ctx context.Context) error {
	if !q.running || q.rpcServer == nil {
		q.running = false
		return nil
	}
	srv := q.rpcServer
	q.rpcServer = nil
	q.rpcLn = nil
	q.running = false
	err := srv.Shutdown(ctx)
	q.logger.Info("RPC listener stopped")
	return err
}

// Shutdown cleanly stops discovery, the RPC listener, control socket, and log file handle.
func (q *Quorator) Shutdown(ctx context.Context) error {
	q.mu.Lock()
	disc := q.discSvc
	q.mu.Unlock()
	if disc != nil {
		disc.Stop()
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	errRPC := q.stopRPCLocked(ctx)
	var errCtl error
	if q.ctlServer != nil {
		errCtl = q.ctlServer.Close(ctx)
		q.ctlServer = nil
	}
	if q.logFile != nil {
		_ = q.logFile.Close()
		q.logFile = nil
	}
	if errRPC != nil {
		return errRPC
	}
	return errCtl
}

// ReloadFromDisk reloads quorator.conf and TLS certificates without losing RAM leases.
func (q *Quorator) ReloadFromDisk() (control.ReloadResponse, error) {
	q.mu.RLock()
	path := q.configPath
	base := q.opts.BaseDefaults
	if base == nil {
		base = q.cfg.Clone()
	}
	q.mu.RUnlock()

	if strings.TrimSpace(path) == "" {
		return control.ReloadResponse{}, errors.New("no config path configured for reload")
	}
	loaded, err := config.Load(path, base, false)
	if err != nil {
		return control.ReloadResponse{}, err
	}
	if err := config.ApplyEnv(loaded); err != nil {
		return control.ReloadResponse{}, err
	}
	return q.ApplyConfig(loaded)
}

// ApplyConfig validates and applies newCfg on the running engine, preserving active leases in RAM.
func (q *Quorator) ApplyConfig(newCfg *config.Config) (control.ReloadResponse, error) {
	if err := config.Validate(newCfg); err != nil {
		return control.ReloadResponse{}, err
	}

	q.mu.Lock()
	oldCfg := q.cfg
	wasRunning := q.running
	needsRestart := wasRunning && (oldCfg.ListenAddr() != newCfg.ListenAddr() ||
		oldCfg.TLS.Mode != newCfg.TLS.Mode ||
		oldCfg.TLS.CertFile != newCfg.TLS.CertFile ||
		oldCfg.TLS.KeyFile != newCfg.TLS.KeyFile)
	discRestart := wasRunning && (oldCfg.Discovery.BeaconEnabled != newCfg.Discovery.BeaconEnabled ||
		oldCfg.Discovery.BeaconPort != newCfg.Discovery.BeaconPort)

	if newCfg.Logging != oldCfg.Logging {
		newLogger, newFile, err := buildLogger(newCfg.Logging)
		if err != nil {
			q.mu.Unlock()
			return control.ReloadResponse{}, err
		}
		if q.logFile != nil {
			_ = q.logFile.Close()
		}
		q.logger = newLogger
		q.logFile = newFile
	}

	if newCfg.TLS.Mode != config.TLSOff && !needsRestart {
		built, err := tlsutil.BuildTLSConfig(newCfg.TLS, newCfg.Storage.DataDir, netutil.DetectLocalIPs())
		if err != nil {
			q.mu.Unlock()
			return control.ReloadResponse{}, err
		}
		if len(built.Certificates) > 0 {
			certCopy := built.Certificates[0]
			q.activeTLS.Store(&certCopy)
		}
	}

	q.cfg = newCfg.Clone()
	disc := q.discSvc
	logger := q.logger
	listenAddr := q.cfg.ListenAddr()
	tlsMode := q.cfg.TLS.Mode

	if needsRestart {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = q.stopRPCLocked(ctx)
		cancel()
		if err := q.startRPCLocked(); err != nil {
			q.mu.Unlock()
			return control.ReloadResponse{}, err
		}
	}
	q.mu.Unlock()

	if disc != nil {
		if needsRestart || discRestart {
			disc.Stop()
			_ = disc.Start()
		} else if wasRunning {
			disc.NotifyConfigChange()
		}
	}

	logger.Info("configuration reloaded", "listen", listenAddr, "tls_mode", tlsMode)
	go q.notifySubscribers()

	return control.ReloadResponse{
		Status:  "reloaded",
		TLSMode: tlsMode,
		Listen:  listenAddr,
	}, nil
}

// RegenerateTLS generates a new self-signed ECDSA certificate and hot-swaps it if running.
func (q *Quorator) RegenerateTLS() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	built, err := tlsutil.RegenerateSelfSigned(q.cfg.Storage.DataDir, netutil.DetectLocalIPs())
	if err != nil {
		return err
	}
	if len(built.Certificates) > 0 {
		certCopy := built.Certificates[0]
		q.activeTLS.Store(&certCopy)
	}
	q.logger.Info("regenerated self-signed TLS certificate")
	return nil
}

// ConfigSnapshot returns a safe copy of the current configuration.
func (q *Quorator) ConfigSnapshot() *config.Config {
	q.mu.RLock()
	defer q.mu.RUnlock()
	return q.cfg.Clone()
}

// Status returns the full live status snapshot.
func (q *Quorator) Status() control.StatusResponse {
	q.mu.RLock()
	cfg := q.cfg.Clone()
	running := q.running
	started := q.startedAt
	q.mu.RUnlock()

	nodeID := q.store.NodeID()
	st := q.leases.GetStatus(nodeID, crypto.RoleVoterOnly)
	tot, act := q.store.Counts()

	var uptime int64
	if running {
		uptime = int64(time.Since(started).Seconds())
		if uptime < 0 {
			uptime = 0
		}
	}

	var contenderErrs map[string]string
	if q.discSvc != nil {
		contenderErrs = q.discSvc.ContenderErrors()
	}
	return control.StatusResponse{
		Name:            cfg.Witness.Name,
		NodeID:          nodeID,
		Version:         version.Version,
		Running:         running,
		ListenAddr:      cfg.ListenAddr(),
		Scheme:          cfg.Scheme(),
		TLSMode:         cfg.TLS.Mode,
		DataDir:         cfg.Storage.DataDir,
		UptimeSeconds:   uptime,
		TokensTotal:     tot,
		TokensActive:    act,
		BeaconEnabled:   cfg.Discovery.BeaconEnabled,
		BeaconPort:      cfg.Discovery.BeaconPort,
		Contenders:      cfg.Discovery.Contenders,
		ContenderErrors: contenderErrs,
		LocalIPs:        netutil.DetectLocalIPs(),
		Leases:          election.SortedLeases(st.Leases),
		RecentEvents:    st.RecentEvents,
	}
}

// AnnounceNow triggers an immediate LAN UDP beacon and encrypted unicast announcement.
func (q *Quorator) AnnounceNow() control.AnnounceResponse {
	if q.discSvc == nil {
		return control.AnnounceResponse{LocalIPs: netutil.DetectLocalIPs()}
	}
	return q.discSvc.AnnounceNow()
}

// Events returns up to limit recent lease transitions.
func (q *Quorator) Events(limit int) []election.VoterEvent {
	evs := q.leases.GetStatus(q.store.NodeID(), crypto.RoleVoterOnly).RecentEvents
	if limit > 0 && len(evs) > limit {
		return evs[:limit]
	}
	return evs
}

// SuggestedEndpoints returns detected local IPs and suggested RPC endpoint URLs.
func (q *Quorator) SuggestedEndpoints() control.EndpointsResponse {
	q.mu.RLock()
	scheme := q.cfg.Scheme()
	port := q.cfg.RPC.Port
	q.mu.RUnlock()
	return control.EndpointsResponse{
		LocalIPs:  netutil.DetectLocalIPs(),
		Endpoints: netutil.SuggestedEndpoints(scheme, port),
	}
}

// ListTokens returns sanitized token records.
func (q *Quorator) ListTokens() []store.TokenView {
	return q.store.ListTokens()
}

// CreateToken issues a new witness Join Token using the configured witness name.
func (q *Quorator) CreateToken(alias, endpoint string) (store.TokenView, string, error) {
	q.mu.RLock()
	witnessName := q.cfg.Witness.Name
	scheme := q.cfg.Scheme()
	port := q.cfg.RPC.Port
	q.mu.RUnlock()

	if strings.TrimSpace(endpoint) == "" {
		suggested := netutil.SuggestedEndpoints(scheme, port)
		if len(suggested) > 0 {
			endpoint = suggested[0]
		}
	}

	view, joinTok, err := q.store.CreateToken(alias, endpoint, witnessName)
	if err == nil {
		q.logger.Info("issued witness token", "token_id", view.TokenID, "alias", view.Alias, "endpoint", view.Endpoint)
		go q.notifySubscribers()
	}
	return view, joinTok, err
}

// SetTokenStatus transitions a token's status.
func (q *Quorator) SetTokenStatus(tokenID, status string) (store.TokenView, error) {
	view, err := q.store.SetStatus(tokenID, status)
	if err == nil {
		q.logger.Info("updated token status", "token_id", view.TokenID, "status", view.Status)
		go q.notifySubscribers()
	}
	return view, err
}

// DeleteToken permanently removes a token.
func (q *Quorator) DeleteToken(tokenID string) error {
	err := q.store.DeleteToken(tokenID)
	if err == nil {
		q.logger.Info("deleted token", "token_id", tokenID)
		go q.notifySubscribers()
	}
	return err
}

// ForceReleaseLease releases an active lease manually.
func (q *Quorator) ForceReleaseLease(triggerKey string) (bool, *election.LeaseSnapshot) {
	released, prev := q.leases.ForceRelease(triggerKey)
	if released {
		q.logger.Warn("manually released active lease", "trigger_key", triggerKey)
	}
	return released, prev
}

func buildLogger(lcfg config.LoggingConfig) (*slog.Logger, *os.File, error) {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(lcfg.Level)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}

	var out io.Writer = os.Stderr
	var opened *os.File
	if path := strings.TrimSpace(lcfg.File); path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return nil, nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			return nil, nil, err
		}
		out = f
		opened = f
	}

	opts := &slog.HandlerOptions{Level: lvl}
	var handler slog.Handler
	if strings.EqualFold(strings.TrimSpace(lcfg.Format), "json") {
		handler = slog.NewJSONHandler(out, opts)
	} else {
		handler = slog.NewTextHandler(out, opts)
	}
	return slog.New(handler), opened, nil
}
