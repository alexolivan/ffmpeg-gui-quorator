// Package control implements the local Unix Domain Socket HTTP/JSON control API between CLI and daemon.
package control

import (
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/discovery"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/election"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
)

// StatusResponse summarizes live witness status, active leases, and token counts.
type StatusResponse struct {
	Name          string                   `json:"name"`
	NodeID        string                   `json:"node_id"`
	Version       string                   `json:"version"`
	Running       bool                     `json:"running"`
	ListenAddr    string                   `json:"listen_addr"`
	Scheme        string                   `json:"scheme"`
	TLSMode       string                   `json:"tls_mode"`
	DataDir       string                   `json:"data_dir"`
	UptimeSeconds int64                    `json:"uptime_seconds"`
	TokensTotal   int                      `json:"tokens_total"`
	TokensActive  int                      `json:"tokens_active"`
	BeaconEnabled bool                     `json:"beacon_enabled"`
	BeaconPort    int                      `json:"beacon_port"`
	Contenders      []string                 `json:"contenders"`
	ContenderErrors map[string]string        `json:"contender_errors,omitempty"`
	LocalIPs        []string                 `json:"local_ips"`
	Leases        []election.LeaseSnapshot `json:"leases"`
	RecentEvents  []election.VoterEvent    `json:"recent_events"`
}

// AnnounceResponse reports a manual discovery announcement result.
type AnnounceResponse = discovery.AnnounceReport

// CreateTokenRequest holds parameters for issuing a new Join Token.
type CreateTokenRequest struct {
	Alias    string `json:"alias"`
	Endpoint string `json:"endpoint"`
}

// CreateTokenResponse returns the created token metadata and FGPEER- Join Token string.
type CreateTokenResponse struct {
	Token     store.TokenView `json:"token"`
	JoinToken string          `json:"join_token"`
}

// SetTokenStatusRequest changes a token's status (active|suspended|revoked).
type SetTokenStatusRequest struct {
	Status string `json:"status"`
}

// ReleaseLeaseResponse reports the outcome of a manual lease release.
type ReleaseLeaseResponse struct {
	TriggerKey string                  `json:"trigger_key"`
	Released   bool                    `json:"released"`
	Previous   *election.LeaseSnapshot `json:"previous,omitempty"`
}

// ReloadResponse reports a hot configuration/TLS reload result.
type ReloadResponse struct {
	Status  string `json:"status"`
	TLSMode string `json:"tls_mode"`
	Listen  string `json:"listen_addr"`
}

// EndpointsResponse returns detected local LAN IPs and suggested endpoints.
type EndpointsResponse struct {
	LocalIPs  []string `json:"local_ips"`
	Endpoints []string `json:"endpoints"`
}
