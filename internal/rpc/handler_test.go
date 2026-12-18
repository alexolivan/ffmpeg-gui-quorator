package rpc

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/crypto"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/election"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
)

func setupRPCTest(t *testing.T) (*httptest.Server, *store.StateStore, string, string) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}
	view, joinTok, err := st.CreateToken("node-a", "http://127.0.0.1:9443", "Quorator-Test")
	if err != nil {
		t.Fatalf("CreateToken failed: %v", err)
	}
	parsed, err := crypto.ParseJoinToken(joinTok)
	if err != nil {
		t.Fatalf("ParseJoinToken failed: %v", err)
	}

	ls := election.NewLeaseStore(nil)
	h := NewHandler(Dependencies{
		WitnessName: func() string { return "Quorator-Test" },
		Store:       st,
		Leases:      ls,
		StartedAt:   time.Now().Add(-15 * time.Second),
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, st, view.TokenID, parsed.SecretKey
}

func callEncryptedRPC(t *testing.T, url, tokenID, secret string, payload map[string]any) (int, map[string]any) {
	t.Helper()
	pkg, err := crypto.EncryptPayload(payload, secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("EncryptPayload failed: %v", err)
	}
	raw, _ := json.Marshal(pkg)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Peer-Key-ID", tokenID)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("HTTP Do failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errBody map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&errBody)
		return resp.StatusCode, errBody
	}
	var encResp crypto.EncryptedPackage
	if err := json.NewDecoder(resp.Body).Decode(&encResp); err != nil {
		t.Fatalf("decode encrypted resp failed: %v", err)
	}
	dec, err := crypto.DecryptPayload(&encResp, secret, time.Now().UTC(), crypto.DefaultMaxSkew)
	if err != nil {
		t.Fatalf("DecryptPayload resp failed: %v", err)
	}
	return resp.StatusCode, dec
}

func TestRPCRoutesActionsAndAuthIsolation(t *testing.T) {
	srv, st, tokenID, secret := setupRPCTest(t)

	// /healthz
	hzResp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("healthz GET failed: %v", err)
	}
	defer hzResp.Body.Close()
	if hzResp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", hzResp.StatusCode)
	}

	// PING on primary route and legacy alias
	for _, path := range []string{"/api/peer-federation/v1/rpc", "/api/peers/rpc"} {
		code, res := callEncryptedRPC(t, srv.URL+path, tokenID, secret, map[string]any{"action": "PING"})
		if code != http.StatusOK || res["node_role"] != "voter_only" || res["ha_node_id"] != st.NodeID() {
			t.Fatalf("unexpected PING response on %s: code=%d res=%+v", path, code, res)
		}
	}

	// HA_ELECTION_VOTE acquire & contention
	code, v1 := callEncryptedRPC(t, srv.URL+"/api/peer-federation/v1/rpc", tokenID, secret, map[string]any{
		"action":            "HA_ELECTION_VOTE",
		"trigger_key":       "studio_tx",
		"candidate_node_id": "node-1",
		"candidate_weight":  150,
		"epoch":             1,
		"lease_ttl_seconds": 10,
	})
	if code != http.StatusOK || v1["vote_granted"] != true || v1["reason"] != "LEASE_ACQUIRED" {
		t.Fatalf("unexpected vote1: code=%d res=%+v", code, v1)
	}

	code, v2 := callEncryptedRPC(t, srv.URL+"/api/peer-federation/v1/rpc", tokenID, secret, map[string]any{
		"action":            "HA_ELECTION_VOTE",
		"trigger_key":       "studio_tx",
		"candidate_node_id": "node-2",
		"candidate_weight":  200,
		"epoch":             1,
		"lease_ttl_seconds": 10,
	})
	if code != http.StatusOK || v2["vote_granted"] != false || v2["reason"] != "LEASE_HELD_BY_OTHER" {
		t.Fatalf("unexpected vote2: code=%d res=%+v", code, v2)
	}

	// HA_ELECTION_STATUS
	code, stRes := callEncryptedRPC(t, srv.URL+"/api/peer-federation/v1/rpc", tokenID, secret, map[string]any{
		"action": "HA_ELECTION_STATUS",
	})
	if code != http.StatusOK || stRes["voter_role"] != "voter_only" {
		t.Fatalf("unexpected status: code=%d res=%+v", code, stRes)
	}

	// HA_ELECTION_STEPDOWN
	code, sdRes := callEncryptedRPC(t, srv.URL+"/api/peer-federation/v1/rpc", tokenID, secret, map[string]any{
		"action":      "HA_ELECTION_STEPDOWN",
		"trigger_key": "studio_tx",
		"node_id":     "node-1",
		"reason":      "manual",
	})
	if code != http.StatusOK || sdRes["released"] != true {
		t.Fatalf("unexpected stepdown: code=%d res=%+v", code, sdRes)
	}

	// Forbidden action -> 403
	for _, forbidden := range []string{"HA_SYNC_PUSH", "DISCOVER_SERVICES", "HA_SSL_SYNC", "HA_BUILD_SYNC"} {
		code, errRes := callEncryptedRPC(t, srv.URL+"/api/peer-federation/v1/rpc", tokenID, secret, map[string]any{
			"action": forbidden,
		})
		if code != http.StatusForbidden {
			t.Fatalf("expected 403 for %s, got %d (%+v)", forbidden, code, errRes)
		}
	}

	// Missing header -> 400
	badReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/peer-federation/v1/rpc", strings.NewReader("{}"))
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("Do failed: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing header, got %d", badResp.StatusCode)
	}

	// Suspend token -> 401
	if _, err := st.SetStatus(tokenID, store.StatusSuspended); err != nil {
		t.Fatalf("SetStatus failed: %v", err)
	}
	code, _ = callEncryptedRPC(t, srv.URL+"/api/peer-federation/v1/rpc", tokenID, secret, map[string]any{"action": "PING"})
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for suspended token, got %d", code)
	}
}
