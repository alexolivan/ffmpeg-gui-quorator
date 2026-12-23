// Package discovery implements Quorator Discovery & Announce v1:
// zero-config LAN UDP beacons (port 59990), optional encrypted unicast announcements,
// and a local IP watcher for DHCP resilience.
package discovery

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/config"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/crypto"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/netutil"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
)

const (
	// BeaconApp identifies Quorator witness UDP beacons distinctly from ffmpeg-gui nodes.
	BeaconApp = "ffmpeg-gui-quorator"
	// BeaconProtocolVersion is the Quorator discovery wire version.
	BeaconProtocolVersion = 1
	// AnnouncePath is the encrypted unicast endpoint exposed by ffmpeg-gui contenders.
	AnnouncePath = "/api/peer-federation/v1/witness-announce"
)

// BeaconPayload is the secret-free JSON datagram broadcast over UDP.
type BeaconPayload struct {
	App             string   `json:"app"`
	ProtocolVersion int      `json:"protocol_version"`
	NodeID          string   `json:"node_id"`
	Name            string   `json:"name"`
	Scheme          string   `json:"scheme"`
	Port            int      `json:"port"`
	IPs             []string `json:"ips"`
	TokenIDs        []string `json:"token_ids"`
}

// ContenderResult describes the outcome of a single unicast announce attempt.
type ContenderResult struct {
	URL   string `json:"url"`
	Host  string `json:"host"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// AnnounceReport summarizes the outcome of a manual or automated announcement cycle.
type AnnounceReport struct {
	BeaconSent          bool              `json:"beacon_sent"`
	ContendersAttempted int               `json:"contenders_attempted"`
	ContendersSucceeded int               `json:"contenders_succeeded"`
	LocalIPs            []string          `json:"local_ips"`
	Results             []ContenderResult `json:"results,omitempty"`
	Errors              []string          `json:"errors,omitempty"`
}

// Dependencies provides read-only runtime access to witness identity, tokens, and config.
type Dependencies struct {
	Store       *store.StateStore
	Logger      *slog.Logger
	ConfigFn    func() *config.Config
	DetectIPsFn func() []string
	BcastFn     func() []string
	OnIPChange  func(newIPs []string)
}

// Service manages periodic UDP beacon emission, DISCOVER_QUERY replies, encrypted unicast announcements, and IP drift watching.
type Service struct {
	deps       Dependencies
	httpClient *http.Client

	mu                  sync.Mutex
	running             bool
	cancel              context.CancelFunc
	wg                  sync.WaitGroup
	udpConn             *net.UDPConn
	canRecv             bool
	lastIPs             []string
	lastContenderErrors map[string]string
	reloadCh            chan struct{}
}

// New constructs a discovery Service.
func New(deps Dependencies) *Service {
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if deps.DetectIPsFn == nil {
		deps.DetectIPsFn = netutil.DetectLocalIPs
	}
	if deps.BcastFn == nil {
		deps.BcastFn = netutil.DetectBroadcastAddrs
	}
	return &Service{
		deps:                deps,
		reloadCh:            make(chan struct{}, 1),
		lastContenderErrors: make(map[string]string),
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			},
		},
	}
}

// ContenderErrors returns a snapshot of the last unicast announce error per contender host.
func (s *Service) ContenderErrors() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.lastContenderErrors) == 0 {
		return nil
	}
	out := make(map[string]string, len(s.lastContenderErrors))
	for k, v := range s.lastContenderErrors {
		out[k] = v
	}
	return out
}

// Start launches the beacon broadcaster, optional UDP query responder, and DHCP IP watcher.
func (s *Service) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.running = true
	s.lastIPs = sortedCopy(s.deps.DetectIPsFn())

	cfg := s.deps.ConfigFn()
	s.openUDPSocketLocked(cfg.Discovery.BeaconPort, cfg.Discovery.BeaconEnabled)

	s.wg.Add(1)
	go s.loop(ctx)

	if s.canRecv {
		s.wg.Add(1)
		go s.listenQueries(ctx, s.udpConn)
	}

	s.deps.Logger.Info("discovery service started",
		"beacon_enabled", cfg.Discovery.BeaconEnabled,
		"beacon_port", cfg.Discovery.BeaconPort,
		"contenders", len(cfg.Discovery.Contenders),
	)
	return nil
}

// Stop terminates background goroutines and closes the UDP socket cleanly.
func (s *Service) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	cancel := s.cancel
	conn := s.udpConn
	s.udpConn = nil
	s.canRecv = false
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if conn != nil {
		_ = conn.Close()
	}
	s.wg.Wait()
	s.deps.Logger.Info("discovery service stopped")
}

// NotifyConfigChange triggers an immediate reconfiguration / announcement pass.
func (s *Service) NotifyConfigChange() {
	select {
	case s.reloadCh <- struct{}{}:
	default:
	}
}

// BuildBeaconPayload builds the secret-free UDP beacon payload reflecting current config and active token IDs.
func (s *Service) BuildBeaconPayload() BeaconPayload {
	cfg := s.deps.ConfigFn()
	ips := s.deps.DetectIPsFn()
	active := s.deps.Store.ActiveTokens()
	tokenIDs := make([]string, len(active))
	for i, tok := range active {
		tokenIDs[i] = tok.TokenID
	}
	return BeaconPayload{
		App:             BeaconApp,
		ProtocolVersion: BeaconProtocolVersion,
		NodeID:          s.deps.Store.NodeID(),
		Name:            cfg.Witness.Name,
		Scheme:          cfg.Scheme(),
		Port:            cfg.RPC.Port,
		IPs:             ips,
		TokenIDs:        tokenIDs,
	}
}

// AnnounceNow dispatches an immediate LAN UDP beacon (if enabled) and encrypted unicast announces to configured contenders.
func (s *Service) AnnounceNow() AnnounceReport {
	cfg := s.deps.ConfigFn()
	ips := s.deps.DetectIPsFn()
	report := AnnounceReport{LocalIPs: ips}

	if cfg.Discovery.BeaconEnabled {
		if err := s.sendBeacon(nil, cfg.Discovery.BeaconPort); err != nil {
			report.Errors = append(report.Errors, "beacon: "+err.Error())
		} else {
			report.BeaconSent = true
		}
	}

	if len(cfg.Discovery.Contenders) > 0 {
		attempted, succeeded, results, errs := s.sendUnicastAnnounces(cfg, ips)
		report.ContendersAttempted = attempted
		report.ContendersSucceeded = succeeded
		report.Results = results
		report.Errors = append(report.Errors, errs...)
		if len(errs) > 0 {
			s.deps.Logger.Warn("unicast announce completed with failures",
				"succeeded", succeeded,
				"attempted", attempted,
				"errors", strings.Join(errs, " | "),
			)
		} else {
			s.deps.Logger.Info("unicast announce completed",
				"succeeded", succeeded,
				"attempted", attempted,
			)
		}
	}
	return report
}

func (s *Service) openUDPSocketLocked(port int, beaconEnabled bool) {
	if s.udpConn != nil {
		_ = s.udpConn.Close()
		s.udpConn = nil
		s.canRecv = false
	}
	if !beaconEnabled {
		return
	}
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: port}
	conn, err := net.ListenUDP("udp4", addr)
	if err == nil {
		s.udpConn = conn
		s.canRecv = true
		return
	}
	// Fallback to send-only ephemeral socket when another process on the same host (e.g. ffmpeg-gui) already owns UDP 59990.
	s.deps.Logger.Warn("discovery UDP port busy, falling back to broadcast-only socket", "port", port, "err", err.Error())
	sendConn, sendErr := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if sendErr != nil {
		s.deps.Logger.Warn("failed opening fallback UDP send socket", "err", sendErr.Error())
		return
	}
	s.udpConn = sendConn
	s.canRecv = false
}

func (s *Service) sendBeacon(target *net.UDPAddr, port int) error {
	payload := s.BuildBeaconPayload()
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	s.mu.Lock()
	conn := s.udpConn
	s.mu.Unlock()

	var closeAfter bool
	if conn == nil {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
		if err != nil {
			return err
		}
		conn = c
		closeAfter = true
	}
	if closeAfter {
		defer conn.Close()
	}

	if target != nil {
		_, err := conn.WriteToUDP(raw, target)
		return err
	}

	bcasts := s.deps.BcastFn()
	var lastErr error
	sent := 0
	for _, bcastStr := range bcasts {
		ip := net.ParseIP(bcastStr)
		if ip == nil {
			continue
		}
		if _, err := conn.WriteToUDP(raw, &net.UDPAddr{IP: ip, Port: port}); err != nil {
			lastErr = err
		} else {
			sent++
		}
	}
	if sent == 0 && lastErr != nil {
		return lastErr
	}
	return nil
}

func formatAnnounceError(err error, statusCode int) string {
	if statusCode > 0 {
		return fmt.Sprintf("HTTP %d", statusCode)
	}
	if err == nil {
		return ""
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "context deadline exceeded"), strings.Contains(lower, "timeout"):
		return "timeout (8s)"
	case strings.Contains(lower, "connection refused"):
		return "connection refused"
	case strings.Contains(lower, "no route to host"):
		return "no route to host"
	case strings.Contains(lower, "network is unreachable"):
		return "network unreachable"
	default:
		return msg
	}
}

func (s *Service) sendUnicastAnnounces(cfg *config.Config, ips []string) (attempted, succeeded int, results []ContenderResult, errs []string) {
	tokens := s.deps.Store.ActiveTokens()
	if len(tokens) == 0 {
		return 0, 0, nil, nil
	}

	payload := map[string]any{
		"action":  "HA_WITNESS_ANNOUNCE",
		"node_id": s.deps.Store.NodeID(),
		"name":    cfg.Witness.Name,
		"scheme":  cfg.Scheme(),
		"port":    cfg.RPC.Port,
		"ips":     ips,
	}

	for _, rawBase := range cfg.Discovery.Contenders {
		baseURL := strings.TrimRight(strings.TrimSpace(rawBase), "/")
		if baseURL == "" {
			continue
		}
		attempted++
		host := ""
		if u, err := url.Parse(baseURL); err == nil {
			host = u.Hostname()
		}
		orderedTokens := make([]store.WitnessToken, 0, len(tokens))
		for _, tok := range tokens {
			if host != "" && tok.LastPeerIP != "" && tok.LastPeerIP == host {
				orderedTokens = append(orderedTokens, tok)
			}
		}
		for _, tok := range tokens {
			if host == "" || tok.LastPeerIP == "" || tok.LastPeerIP != host {
				orderedTokens = append(orderedTokens, tok)
			}
		}

		endpoint := baseURL + AnnouncePath
		matched := false
		lastReason := ""
		for _, tok := range orderedTokens {
			pkg, err := crypto.EncryptPayload(payload, tok.SecretKey, time.Now().UTC())
			if err != nil {
				lastReason = formatAnnounceError(err, 0)
				continue
			}
			body, err := json.Marshal(pkg)
			if err != nil {
				lastReason = formatAnnounceError(err, 0)
				continue
			}
			req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
			if err != nil {
				lastReason = formatAnnounceError(err, 0)
				continue
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Peer-Key-ID", tok.TokenID)

			resp, err := s.httpClient.Do(req)
			if err != nil {
				lastReason = formatAnnounceError(err, 0)
				continue
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				succeeded++
				matched = true
				break
			}
			lastReason = formatAnnounceError(nil, resp.StatusCode)
		}

		if matched {
			results = append(results, ContenderResult{URL: baseURL, Host: host, OK: true})
			if host != "" {
				s.mu.Lock()
				delete(s.lastContenderErrors, host)
				s.mu.Unlock()
			}
		} else {
			if lastReason == "" {
				lastReason = "unknown error"
			}
			results = append(results, ContenderResult{URL: baseURL, Host: host, OK: false, Error: lastReason})
			errs = append(errs, fmt.Sprintf("%s (%s)", baseURL, lastReason))
			if host != "" {
				s.mu.Lock()
				s.lastContenderErrors[host] = lastReason
				s.mu.Unlock()
			}
		}
	}
	return attempted, succeeded, results, errs
}

func (s *Service) listenQueries(ctx context.Context, conn *net.UDPConn) {
	defer s.wg.Done()
	buf := make([]byte, 4096)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(1 * time.Second))
		n, remoteAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			if ctx.Err() != nil {
				return
			}
			continue
		}
		if n == 0 {
			continue
		}
		var msg map[string]any
		if json.Unmarshal(buf[:n], &msg) != nil {
			continue
		}
		if cmd, _ := msg["cmd"].(string); cmd == "DISCOVER_QUERY" {
			cfg := s.deps.ConfigFn()
			if cfg.Discovery.BeaconEnabled {
				s.deps.Logger.Debug("replying to DISCOVER_QUERY", "remote", remoteAddr.String())
				_ = s.sendBeacon(remoteAddr, cfg.Discovery.BeaconPort)
			}
		}
	}
}

func (s *Service) loop(ctx context.Context) {
	defer s.wg.Done()
	// Announce immediately on startup so contenders recover quickly after a restart.
	_ = s.AnnounceNow()

	lastBeacon := time.Now()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.reloadCh:
			_ = s.AnnounceNow()
			lastBeacon = time.Now()
		case <-ticker.C:
			cfg := s.deps.ConfigFn()
			curIPs := sortedCopy(s.deps.DetectIPsFn())

			s.mu.Lock()
			ipChanged := !reflect.DeepEqual(curIPs, s.lastIPs)
			if ipChanged {
				s.lastIPs = curIPs
			}
			s.mu.Unlock()

			if ipChanged {
				s.deps.Logger.Info("local IP change detected, re-announcing witness", "ips", curIPs)
				if s.deps.OnIPChange != nil {
					s.deps.OnIPChange(curIPs)
				}
				_ = s.AnnounceNow()
				lastBeacon = time.Now()
				continue
			}

			interval := time.Duration(cfg.Discovery.BeaconIntervalSeconds) * time.Second
			if interval < 2*time.Second {
				interval = 5 * time.Second
			}
			if cfg.Discovery.BeaconEnabled && time.Since(lastBeacon) >= interval {
				_ = s.sendBeacon(nil, cfg.Discovery.BeaconPort)
				lastBeacon = time.Now()
			}
		}
	}
}

func sortedCopy(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	sort.Strings(out)
	return out
}
