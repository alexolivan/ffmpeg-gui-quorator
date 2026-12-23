// Package store manages atomic 0600 JSON persistence for witness UUID and issued peer tokens.
package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/crypto"
)

// Token lifecycle states matching ffmpeg-gui PeerInboundKey.
const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
	StatusRevoked   = "revoked"

	sharedPeerWindow = 90 * time.Second
)

// Sentinel errors returned by StateStore operations.
var (
	ErrTokenNotFound = errors.New("token not found")
	ErrTokenInactive = errors.New("token is not active")
	ErrInvalidStatus = errors.New("invalid token status")
)

// WitnessToken stores secret and metadata for a single issued peer key.
type WitnessToken struct {
	TokenID         string `json:"token_id"`
	Alias           string `json:"alias"`
	Endpoint        string `json:"endpoint"`
	SecretKey       string `json:"secret_key"`
	Status          string `json:"status"`
	CreatedAt       string `json:"created_at"`
	LastUsedAt      string   `json:"last_used_at,omitempty"`
	LastPeerIP      string   `json:"last_peer_ip,omitempty"`
	LastCandidateID string   `json:"last_candidate_id,omitempty"`
	SharedPeers     []string `json:"shared_peers,omitempty"`
}

// TokenView is the sanitized public representation of a WitnessToken (never exposes SecretKey).
type TokenView struct {
	TokenID         string `json:"token_id"`
	Alias           string `json:"alias"`
	Endpoint        string `json:"endpoint"`
	Status          string `json:"status"`
	CreatedAt       string `json:"created_at"`
	LastUsedAt      string   `json:"last_used_at,omitempty"`
	LastPeerIP      string   `json:"last_peer_ip,omitempty"`
	LastCandidateID string   `json:"last_candidate_id,omitempty"`
	SharedPeers     []string `json:"shared_peers,omitempty"`
}

type persistedState struct {
	NodeID string         `json:"node_id"`
	Tokens []WitnessToken `json:"tokens"`
}

// StateStore persists witness identity and authorized peer tokens atomically to state.json.
type StateStore struct {
	mu           sync.RWMutex
	filePath     string
	state        persistedState
	lastDiskSync map[string]time.Time
	recentPeers  map[string]map[string]time.Time
	nowFn        func() time.Time
}

// Open loads <dataDir>/state.json or initializes it with a new persistent UUIDv4.
func Open(dataDir string) (*StateStore, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("data_dir cannot be empty")
	}
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "state.json")
	s := &StateStore{
		filePath:     path,
		lastDiskSync: make(map[string]time.Time),
		recentPeers:  make(map[string]map[string]time.Time),
		nowFn:        time.Now,
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		id, err := newUUIDv4()
		if err != nil {
			return nil, err
		}
		s.state = persistedState{
			NodeID: id,
			Tokens: []WitnessToken{},
		}
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
		return s, nil
	}

	if err := json.Unmarshal(raw, &s.state); err != nil {
		return nil, fmt.Errorf("corrupt state file %s: %w", path, err)
	}
	dirty := false
	if strings.TrimSpace(s.state.NodeID) == "" {
		id, err := newUUIDv4()
		if err != nil {
			return nil, err
		}
		s.state.NodeID = id
		dirty = true
	}
	if s.state.Tokens == nil {
		s.state.Tokens = []WitnessToken{}
	}
	if dirty {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// NodeID returns the persistent witness UUID.
func (s *StateStore) NodeID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.NodeID
}

// CreateToken generates a new keypair, persists it atomically, and returns sanitized metadata plus the FGPEER- token.
func (s *StateStore) CreateToken(alias, endpoint, witnessName string) (TokenView, string, error) {
	cleanAlias := strings.TrimSpace(alias)
	if cleanAlias == "" {
		cleanAlias = "Cluster-Peer"
	}
	cleanEndpoint := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if cleanEndpoint == "" {
		return TokenView{}, "", errors.New("endpoint cannot be empty")
	}

	tokenID, secretKey, err := crypto.GenerateKeypair()
	if err != nil {
		return TokenView{}, "", err
	}
	joinToken, err := crypto.CreateJoinToken(witnessName, cleanEndpoint, tokenID, secretKey, crypto.RoleVoterOnly)
	if err != nil {
		return TokenView{}, "", err
	}

	rec := WitnessToken{
		TokenID:   tokenID,
		Alias:     cleanAlias,
		Endpoint:  cleanEndpoint,
		SecretKey: secretKey,
		Status:    StatusActive,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Tokens = append(s.state.Tokens, rec)
	if err := s.saveLocked(); err != nil {
		s.state.Tokens = s.state.Tokens[:len(s.state.Tokens)-1]
		return TokenView{}, "", err
	}
	return toView(rec), joinToken, nil
}

// ListTokens returns sanitized copies of all registered tokens.
func (s *StateStore) ListTokens() []TokenView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := s.nowUTC()
	out := make([]TokenView, len(s.state.Tokens))
	for i, tok := range s.state.Tokens {
		view := toView(tok)
		view.SharedPeers = s.sharedPeersRLocked(tok.TokenID, now)
		out[i] = view
	}
	return out
}

// ActiveTokens returns copies of all active WitnessTokens (internal use only, e.g. encrypted unicast announce).
func (s *StateStore) ActiveTokens() []WitnessToken {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []WitnessToken
	for _, tok := range s.state.Tokens {
		if tok.Status == StatusActive {
			out = append(out, tok)
		}
	}
	return out
}

// Counts returns total and active token counts.
func (s *StateStore) Counts() (total int, active int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	total = len(s.state.Tokens)
	for _, tok := range s.state.Tokens {
		if tok.Status == StatusActive {
			active++
		}
	}
	return total, active
}

// LookupActive retrieves an active WitnessToken for RPC verification.
func (s *StateStore) LookupActive(tokenID string) (WitnessToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, tok := range s.state.Tokens {
		if tok.TokenID == tokenID {
			if tok.Status != StatusActive {
				return tok, fmt.Errorf("%w: %s", ErrTokenInactive, tok.Status)
			}
			return tok, nil
		}
	}
	return WitnessToken{}, ErrTokenNotFound
}

// SetStatus transitions a token to active, suspended, or revoked.
func (s *StateStore) SetStatus(tokenID, status string) (TokenView, error) {
	norm := strings.ToLower(strings.TrimSpace(status))
	switch norm {
	case StatusActive, StatusSuspended, StatusRevoked:
	default:
		return TokenView{}, fmt.Errorf("%w: %q", ErrInvalidStatus, status)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Tokens {
		if s.state.Tokens[i].TokenID == tokenID {
			prev := s.state.Tokens[i].Status
			s.state.Tokens[i].Status = norm
			if err := s.saveLocked(); err != nil {
				s.state.Tokens[i].Status = prev
				return TokenView{}, err
			}
			return toView(s.state.Tokens[i]), nil
		}
	}
	return TokenView{}, ErrTokenNotFound
}

// DeleteToken removes a token from the store.
func (s *StateStore) DeleteToken(tokenID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.state.Tokens {
		if s.state.Tokens[i].TokenID == tokenID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrTokenNotFound
	}
	orig := s.state.Tokens[idx]
	s.state.Tokens = append(s.state.Tokens[:idx], s.state.Tokens[idx+1:]...)
	if err := s.saveLocked(); err != nil {
		// Restore on failure
		restored := make([]WitnessToken, 0, len(s.state.Tokens)+1)
		restored = append(restored, s.state.Tokens[:idx]...)
		restored = append(restored, orig)
		restored = append(restored, s.state.Tokens[idx:]...)
		s.state.Tokens = restored
		return err
	}
	delete(s.lastDiskSync, tokenID)
	delete(s.recentPeers, tokenID)
	return nil
}

// RecordUsage updates last_used_at, last_peer_ip, and last_candidate_id in RAM, persists periodically,
// and returns a sorted list of peer IPs if two or more distinct peers used this token within sharedPeerWindow.
func (s *StateStore) RecordUsage(tokenID, peerIP, candidateID string) []string {
	now := s.nowUTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Tokens {
		if s.state.Tokens[i].TokenID != tokenID {
			continue
		}
		tok := &s.state.Tokens[i]
		metadataChanged := (peerIP != "" && tok.LastPeerIP != peerIP) || (candidateID != "" && tok.LastCandidateID != candidateID)
		tok.LastUsedAt = now.Format(time.RFC3339)
		if peerIP != "" {
			tok.LastPeerIP = peerIP
			seen := s.recentPeers[tokenID]
			if seen == nil {
				seen = make(map[string]time.Time)
				s.recentPeers[tokenID] = seen
			}
			seen[peerIP] = now
			for ip, ts := range seen {
				if now.Sub(ts) > sharedPeerWindow {
					delete(seen, ip)
				}
			}
		}
		if candidateID != "" {
			tok.LastCandidateID = candidateID
		}
		// Flush to disk immediately on first use or identity/IP change, otherwise throttle to every 30s to avoid SD/disk wear.
		lastFlush := s.lastDiskSync[tokenID]
		if metadataChanged || lastFlush.IsZero() || now.Sub(lastFlush) >= 30*time.Second {
			if err := s.saveLocked(); err == nil {
				s.lastDiskSync[tokenID] = now
			}
		}
		return s.sharedPeersRLocked(tokenID, now)
	}
	return nil
}

func (s *StateStore) nowUTC() time.Time {
	if s.nowFn != nil {
		return s.nowFn().UTC()
	}
	return time.Now().UTC()
}

// sharedPeersRLocked returns sorted active peer IPs when >= 2 peers used tokenID within sharedPeerWindow.
// Safe to call under either RLock or Lock because it never mutates s.recentPeers.
func (s *StateStore) sharedPeersRLocked(tokenID string, now time.Time) []string {
	seen := s.recentPeers[tokenID]
	if len(seen) < 2 {
		return nil
	}
	var active []string
	for ip, ts := range seen {
		if now.Sub(ts) <= sharedPeerWindow {
			active = append(active, ip)
		}
	}
	if len(active) < 2 {
		return nil
	}
	sort.Strings(active)
	return active
}

func (s *StateStore) saveLocked() error {
	dir := filepath.Dir(s.filePath)
	raw, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(dir, ".state.json.*")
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

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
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
	if err := os.Rename(tmpPath, s.filePath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func toView(tok WitnessToken) TokenView {
	return TokenView{
		TokenID:         tok.TokenID,
		Alias:           tok.Alias,
		Endpoint:        tok.Endpoint,
		Status:          tok.Status,
		CreatedAt:       tok.CreatedAt,
		LastUsedAt:      tok.LastUsedAt,
		LastPeerIP:      tok.LastPeerIP,
		LastCandidateID: tok.LastCandidateID,
	}
}

func newUUIDv4() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
