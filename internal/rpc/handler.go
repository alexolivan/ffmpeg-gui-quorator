// Package rpc implements the encrypted Quorator v1 HTTP/HTTPS Peer Federation RPC server.
package rpc

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/crypto"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/election"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/version"
)

const (
	maxRPCPayloadBytes  = 64 * 1024
	sharedWarnCooldown  = 60 * time.Second
)

// Dependencies provides the core subsystems required by the RPC handler.
type Dependencies struct {
	WitnessName func() string
	Store       *store.StateStore
	Leases      *election.LeaseStore
	Logger      *slog.Logger
	StartedAt   time.Time
	NowFn       func() time.Time
}

// NewHandler creates the HTTP mux serving /api/peer-federation/v1/rpc, /api/peers/rpc, and /healthz.
func NewHandler(deps Dependencies) http.Handler {
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if deps.NowFn == nil {
		deps.NowFn = time.Now
	}
	if deps.StartedAt.IsZero() {
		deps.StartedAt = deps.NowFn()
	}

	h := &handler{
		deps:           deps,
		lastSharedWarn: make(map[string]time.Time),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/peer-federation/v1/rpc", h.handleRPC)
	mux.HandleFunc("/api/peers/rpc", h.handleRPC)
	mux.HandleFunc("/healthz", h.handleHealthz)
	return mux
}

type handler struct {
	deps           Dependencies
	warnMu         sync.Mutex
	lastSharedWarn map[string]time.Time
}

func (h *handler) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeDetailError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	uptime := int64(h.deps.NowFn().Sub(h.deps.StartedAt).Seconds())
	if uptime < 0 {
		uptime = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"role":           crypto.RoleVoterOnly,
		"version":        version.Version,
		"uptime_seconds": uptime,
	})
}

func (h *handler) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeDetailError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	tokenID := strings.TrimSpace(r.Header.Get("X-Peer-Key-ID"))
	if tokenID == "" {
		writeDetailError(w, http.StatusBadRequest, "Missing X-Peer-Key-ID header")
		return
	}

	remoteIP := extractRemoteIP(r.RemoteAddr)
	tok, err := h.deps.Store.LookupActive(tokenID)
	if err != nil {
		if errors.Is(err, store.ErrTokenNotFound) {
			h.deps.Logger.Warn("rejected unknown peer token", "token_id", tokenID, "remote_ip", remoteIP)
			writeDetailError(w, http.StatusUnauthorized, "Invalid or unknown Peer Token ID")
			return
		}
		h.deps.Logger.Warn("rejected inactive peer token", "token_id", tokenID, "status", tok.Status, "remote_ip", remoteIP)
		writeDetailError(w, http.StatusUnauthorized, "Peer Token is "+tok.Status)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRPCPayloadBytes)
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeDetailError(w, http.StatusRequestEntityTooLarge, "Payload too large")
			return
		}
		writeDetailError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	var pkg crypto.EncryptedPackage
	if err := json.Unmarshal(bodyBytes, &pkg); err != nil {
		writeDetailError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if pkg.Nonce == "" || pkg.Ciphertext == "" {
		writeDetailError(w, http.StatusUnauthorized, "Decryption / Authentication failed: missing nonce or ciphertext")
		return
	}

	now := h.deps.NowFn()
	reqPayload, err := crypto.DecryptPayload(&pkg, tok.SecretKey, now, crypto.DefaultMaxSkew)
	if err != nil {
		h.deps.Logger.Warn("peer RPC decryption/auth failure", "token_id", tokenID, "remote_ip", remoteIP, "err", err.Error())
		writeDetailError(w, http.StatusUnauthorized, "Decryption / Authentication failed: "+err.Error())
		return
	}

	action, _ := reqPayload["action"].(string)
	candidateID := firstString(reqPayload["candidate_node_id"], reqPayload["node_id"])
	if sharedPeers := h.deps.Store.RecordUsage(tokenID, remoteIP, candidateID); len(sharedPeers) >= 2 {
		h.warnSharedToken(tokenID, sharedPeers, now)
	}

	nodeID := h.deps.Store.NodeID()
	var resPayload map[string]any

	switch action {
	case "PING":
		uptime := int64(now.Sub(h.deps.StartedAt).Seconds())
		if uptime < 0 {
			uptime = 0
		}
		witnessName := "Quorator-Witness"
		if h.deps.WitnessName != nil {
			witnessName = h.deps.WitnessName()
		}
		h.deps.Logger.Debug("handled PING RPC", "token_id", tokenID, "remote_ip", remoteIP)
		resPayload = map[string]any{
			"status":           "OK",
			"protocol_version": 2,
			"ha_node_id":       nodeID,
			"ha_weight":        1,
			"node_role":        crypto.RoleVoterOnly,
			"uptime_seconds":   uptime,
			"name":             witnessName,
			"version":          version.Version,
		}

	case "HA_ELECTION_VOTE":
		voteReq := parseVoteRequest(reqPayload)
		if alias := strings.TrimSpace(tok.Alias); alias != "" {
			voteReq.CandidateName = alias
		} else {
			voteReq.CandidateName = firstString(reqPayload["candidate_name"])
		}
		voteResp := h.deps.Leases.HandleVote(voteReq, nodeID, crypto.RoleVoterOnly)
		if voteResp.Reason == "LEASE_RENEWED" {
			h.deps.Logger.Debug("lease renewed", "trigger_key", voteResp.TriggerKey, "leader", voteResp.LeaderNodeID, "epoch", voteResp.Epoch, "step_down_rec", voteResp.StepDownRecommended)
		} else if voteResp.Reason == "LEASE_HELD_BY_OTHER" {
			h.deps.Logger.Debug("vote denied (lease held)", "trigger_key", voteResp.TriggerKey, "candidate", voteReq.CandidateNodeID, "holder", voteResp.LeaderNodeID)
		} else if voteResp.Reason == "LEASE_ACQUIRED" {
			h.deps.Logger.Info("lease acquired", "trigger_key", voteResp.TriggerKey, "leader", voteResp.LeaderNodeID, "weight", voteResp.LeaderWeight, "epoch", voteResp.Epoch, "remote_ip", remoteIP)
		}
		resPayload, err = structToMap(voteResp)
		if err != nil {
			writeDetailError(w, http.StatusInternalServerError, "Internal serialization error")
			return
		}

	case "HA_ELECTION_STEPDOWN":
		sdAlias := strings.TrimSpace(tok.Alias)
		if sdAlias == "" {
			sdAlias = firstString(reqPayload["node_name"])
		}
		sdReq := election.StepDownRequest{
			TriggerKey: firstString(reqPayload["trigger_key"]),
			NodeID:     firstString(reqPayload["node_id"]),
			NodeName:   sdAlias,
			Epoch:      asInt(reqPayload["epoch"], 0),
			Reason:     firstString(reqPayload["reason"]),
		}
		sdResp := h.deps.Leases.HandleStepDown(sdReq)
		if sdResp.Released {
			h.deps.Logger.Info("lease released by stepdown", "trigger_key", sdReq.TriggerKey, "node_id", sdReq.NodeID, "reason", sdReq.Reason, "remote_ip", remoteIP)
		}
		resPayload, err = structToMap(sdResp)
		if err != nil {
			writeDetailError(w, http.StatusInternalServerError, "Internal serialization error")
			return
		}

	case "HA_ELECTION_STATUS":
		stResp := h.deps.Leases.GetStatus(nodeID, crypto.RoleVoterOnly)
		h.deps.Logger.Debug("handled HA_ELECTION_STATUS RPC", "token_id", tokenID, "remote_ip", remoteIP)
		resPayload, err = structToMap(stResp)
		if err != nil {
			writeDetailError(w, http.StatusInternalServerError, "Internal serialization error")
			return
		}

	default:
		h.deps.Logger.Warn("blocked forbidden action for voter_only role", "action", action, "token_id", tokenID, "remote_ip", remoteIP)
		writeDetailError(w, http.StatusForbidden, "Action not allowed for voter_only peer role")
		return
	}

	encResp, err := crypto.EncryptPayload(resPayload, tok.SecretKey, h.deps.NowFn())
	if err != nil {
		writeDetailError(w, http.StatusInternalServerError, "Failed encrypting response")
		return
	}
	writeJSON(w, http.StatusOK, encResp)
}

func (h *handler) warnSharedToken(tokenID string, sharedPeers []string, now time.Time) {
	h.warnMu.Lock()
	last := h.lastSharedWarn[tokenID]
	if !last.IsZero() && now.Sub(last) < sharedWarnCooldown {
		h.warnMu.Unlock()
		return
	}
	h.lastSharedWarn[tokenID] = now
	h.warnMu.Unlock()
	h.deps.Logger.Warn(
		"witness token used simultaneously by multiple peers; issue one dedicated token per ffmpeg-gui node",
		"token_id", tokenID,
		"peers", sharedPeers,
	)
}

func parseVoteRequest(m map[string]any) election.VoteRequest {
	return election.VoteRequest{
		TriggerKey:      firstString(m["trigger_key"]),
		CandidateNodeID: firstString(m["candidate_node_id"]),
		CandidateWeight: asInt(m["candidate_weight"], 100),
		CandidateState:  firstString(m["candidate_state"]),
		Epoch:           asInt(m["epoch"], 1),
		LeaseTTLSeconds: asFloat(m["lease_ttl_seconds"], 10.0),
		Preempt:         asBool(m["preempt"]),
	}
}

func structToMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeDetailError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func extractRemoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(remoteAddr)
}

func firstString(vals ...any) string {
	for _, v := range vals {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func asInt(v any, def int) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	default:
		return def
	}
}

func asFloat(v any, def float64) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return def
	}
}

func asBool(v any) bool {
	b, ok := v.(bool)
	return ok && b
}
