package control

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/election"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
)

type fakeBackend struct {
	st *store.StateStore
	ls *election.LeaseStore
}

func (f *fakeBackend) Status() StatusResponse {
	st := f.ls.GetStatus(f.st.NodeID(), "voter_only")
	tot, act := f.st.Counts()
	return StatusResponse{
		Name:         "TestWitness",
		NodeID:       f.st.NodeID(),
		Version:      "0.1.0",
		Running:      true,
		ListenAddr:   "0.0.0.0:9443",
		Scheme:       "https",
		TLSMode:      "auto",
		TokensTotal:  tot,
		TokensActive: act,
		Leases:       election.SortedLeases(st.Leases),
		RecentEvents: st.RecentEvents,
	}
}

func (f *fakeBackend) Events(limit int) []election.VoterEvent {
	evs := f.ls.GetStatus(f.st.NodeID(), "voter_only").RecentEvents
	if limit > 0 && len(evs) > limit {
		return evs[:limit]
	}
	return evs
}

func (f *fakeBackend) SuggestedEndpoints() EndpointsResponse {
	return EndpointsResponse{LocalIPs: []string{"127.0.0.1"}, Endpoints: []string{"https://127.0.0.1:9443"}}
}

func (f *fakeBackend) ListTokens() []store.TokenView { return f.st.ListTokens() }

func (f *fakeBackend) CreateToken(alias, endpoint string) (store.TokenView, string, error) {
	return f.st.CreateToken(alias, endpoint, "TestWitness")
}

func (f *fakeBackend) SetTokenStatus(tokenID, status string) (store.TokenView, error) {
	return f.st.SetStatus(tokenID, status)
}

func (f *fakeBackend) DeleteToken(tokenID string) error { return f.st.DeleteToken(tokenID) }

func (f *fakeBackend) ForceReleaseLease(triggerKey string) (bool, *election.LeaseSnapshot) {
	return f.ls.ForceRelease(triggerKey)
}

func (f *fakeBackend) ReloadFromDisk() (ReloadResponse, error) {
	return ReloadResponse{Status: "reloaded", TLSMode: "auto", Listen: "0.0.0.0:9443"}, nil
}

func (f *fakeBackend) AnnounceNow() AnnounceResponse {
	return AnnounceResponse{BeaconSent: true, LocalIPs: []string{"127.0.0.1"}}
}

func TestUnixControlSocketEndToEnd(t *testing.T) {
	dir := t.TempDir()
	sockPath := filepath.Join(dir, "ctl.sock")

	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}
	ls := election.NewLeaseStore(nil)
	ls.HandleVote(election.VoteRequest{TriggerKey: "tx", CandidateNodeID: "n1", LeaseTTLSeconds: 10}, st.NodeID(), "voter_only")

	srv := NewServer(sockPath, &fakeBackend{st: st, ls: ls})
	if err := srv.Start(); err != nil {
		t.Fatalf("Server.Start failed: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close(context.Background()) })

	info, err := os.Stat(sockPath)
	if err != nil {
		t.Fatalf("Stat socket failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o660 {
		t.Fatalf("socket mode = %o, want 0660", perm)
	}

	client := NewClient(sockPath)
	ctx := context.Background()

	created, err := client.CreateToken(ctx, "Node-A", "https://10.0.0.10:9443")
	if err != nil {
		t.Fatalf("CreateToken failed: %v", err)
	}
	status, err := client.Status(ctx)
	if err != nil || status.TokensActive != 1 || len(status.Leases) != 1 {
		t.Fatalf("unexpected status: err=%v status=%+v", err, status)
	}

	if _, err := client.SetTokenStatus(ctx, created.Token.TokenID, store.StatusSuspended); err != nil {
		t.Fatalf("SetTokenStatus failed: %v", err)
	}
	rel, err := client.ReleaseLease(ctx, "tx")
	if err != nil || !rel.Released {
		t.Fatalf("ReleaseLease failed: err=%v rel=%+v", err, rel)
	}
	if err := client.DeleteToken(ctx, created.Token.TokenID); err != nil {
		t.Fatalf("DeleteToken failed: %v", err)
	}
	if _, err := client.Reload(ctx); err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
}
