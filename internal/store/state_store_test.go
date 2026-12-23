package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/crypto"
)

func TestStateStorePersistenceAndTokenLifecycle(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	nodeID := st.NodeID()
	if len(nodeID) != 36 {
		t.Fatalf("unexpected NodeID: %q", nodeID)
	}

	info, err := os.Stat(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("state.json mode = %o, want 0600", perm)
	}

	view, joinTok, err := st.CreateToken("Test1", "https://10.0.0.50:9443", "Quorator-1")
	if err != nil {
		t.Fatalf("CreateToken failed: %v", err)
	}
	parsed, err := crypto.ParseJoinToken(joinTok)
	if err != nil {
		t.Fatalf("ParseJoinToken failed: %v", err)
	}
	if parsed.TokenID != view.TokenID || parsed.Role != crypto.RoleVoterOnly {
		t.Fatalf("mismatch between view and parsed token: %+v / %+v", view, parsed)
	}

	st.RecordUsage(view.TokenID, "10.0.0.10", "node-uuid-1")

	// Reopen store and verify UUID & token survived
	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	if st2.NodeID() != nodeID {
		t.Fatalf("NodeID changed across reopen: %q vs %q", st2.NodeID(), nodeID)
	}
	tokens := st2.ListTokens()
	if len(tokens) != 1 || tokens[0].LastPeerIP != "10.0.0.10" || tokens[0].LastCandidateID != "node-uuid-1" {
		t.Fatalf("unexpected reopened tokens: %+v", tokens)
	}

	// Suspend -> lookup fails with ErrTokenInactive
	if _, err := st2.SetStatus(view.TokenID, StatusSuspended); err != nil {
		t.Fatalf("SetStatus suspend failed: %v", err)
	}
	if _, err := st2.LookupActive(view.TokenID); !errors.Is(err, ErrTokenInactive) {
		t.Fatalf("expected ErrTokenInactive, got %v", err)
	}

	// Activate -> lookup succeeds
	if _, err := st2.SetStatus(view.TokenID, StatusActive); err != nil {
		t.Fatalf("SetStatus active failed: %v", err)
	}
	if _, err := st2.LookupActive(view.TokenID); err != nil {
		t.Fatalf("expected active lookup success, got %v", err)
	}

	// Delete -> ErrTokenNotFound
	if err := st2.DeleteToken(view.TokenID); err != nil {
		t.Fatalf("DeleteToken failed: %v", err)
	}
	if _, err := st2.LookupActive(view.TokenID); !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("expected ErrTokenNotFound, got %v", err)
	}
}

func TestRecordUsageSharedPeersDetection(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	st.nowFn = func() time.Time { return now }

	view, _, err := st.CreateToken("test1", "https://10.0.0.50:9443", "Quorator-1")
	if err != nil {
		t.Fatalf("CreateToken failed: %v", err)
	}

	if got := st.RecordUsage(view.TokenID, "10.0.0.12", "node-1"); got != nil {
		t.Fatalf("single peer should not flag shared_peers, got %v", got)
	}

	// Second distinct IP within 90s window triggers sorted SharedPeers list.
	now = now.Add(30 * time.Second)
	want := []string{"10.0.0.11", "10.0.0.12"}
	if got := st.RecordUsage(view.TokenID, "10.0.0.11", "node-2"); !reflect.DeepEqual(got, want) {
		t.Fatalf("RecordUsage shared peers = %v, want %v", got, want)
	}
	tokens := st.ListTokens()
	if len(tokens) != 1 || !reflect.DeepEqual(tokens[0].SharedPeers, want) {
		t.Fatalf("ListTokens shared peers = %+v, want %v", tokens, want)
	}

	// Advance past 90s window: DHCP IP change does not stay flagged.
	now = now.Add(91 * time.Second)
	if tokens = st.ListTokens(); len(tokens[0].SharedPeers) != 0 {
		t.Fatalf("expected expired shared peers after window, got %v", tokens[0].SharedPeers)
	}
	if got := st.RecordUsage(view.TokenID, "10.0.0.15", "node-1"); got != nil {
		t.Fatalf("expected no shared peers after window expiry, got %v", got)
	}
}
