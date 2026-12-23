package election

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestExclusiveLeasePreemptStepDownAndExpiry(t *testing.T) {
	now := time.Unix(1766049000, 0).UTC()
	var clockMu sync.Mutex
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	store := NewLeaseStore(clock)

	// 1. node-b acquires lease
	r1 := store.HandleVote(VoteRequest{
		TriggerKey:      "tx1",
		CandidateNodeID: "node-b",
		CandidateWeight: 100,
		Epoch:           1,
		LeaseTTLSeconds: 10,
	}, "witness-1", "voter_only")
	if !r1.VoteGranted || r1.Reason != "LEASE_ACQUIRED" {
		t.Fatalf("expected LEASE_ACQUIRED, got %+v", r1)
	}

	// 2. Higher-weight contender MUST NOT split-brain while lease is valid
	advance(2 * time.Second)
	r2 := store.HandleVote(VoteRequest{
		TriggerKey:      "tx1",
		CandidateNodeID: "node-a",
		CandidateWeight: 200,
		Epoch:           1,
		LeaseTTLSeconds: 10,
	}, "witness-1", "voter_only")
	if r2.VoteGranted || r2.Reason != "LEASE_HELD_BY_OTHER" || r2.LeaderNodeID != "node-b" {
		t.Fatalf("expected LEASE_HELD_BY_OTHER by node-b, got %+v", r2)
	}

	// 3. Renew with preempt=false keeps step_down_recommended=false
	advance(1 * time.Second)
	r3 := store.HandleVote(VoteRequest{
		TriggerKey:      "tx1",
		CandidateNodeID: "node-b",
		CandidateWeight: 100,
		Epoch:           1,
		LeaseTTLSeconds: 10,
		Preempt:         false,
	}, "witness-1", "voter_only")
	if !r3.VoteGranted || r3.Reason != "LEASE_RENEWED" || r3.StepDownRecommended {
		t.Fatalf("expected LEASE_RENEWED without preempt, got %+v", r3)
	}

	// 4. Renew with preempt=true recommends graceful step-down
	advance(1 * time.Second)
	r4 := store.HandleVote(VoteRequest{
		TriggerKey:      "tx1",
		CandidateNodeID: "node-b",
		CandidateWeight: 100,
		Epoch:           1,
		LeaseTTLSeconds: 10,
		Preempt:         true,
	}, "witness-1", "voter_only")
	if !r4.VoteGranted || !r4.StepDownRecommended {
		t.Fatalf("expected step_down_recommended=true, got %+v", r4)
	}

	// 5. Wrong node step-down ignored; leader step-down releases immediately
	sdWrong := store.HandleStepDown(StepDownRequest{TriggerKey: "tx1", NodeID: "node-a"})
	if sdWrong.Released {
		t.Fatal("wrong node stepdown must not release lease")
	}
	sdOK := store.HandleStepDown(StepDownRequest{TriggerKey: "tx1", NodeID: "node-b"})
	if !sdOK.Released {
		t.Fatal("leader stepdown must release lease")
	}

	// 6. node-a acquires immediately without waiting TTL
	r5 := store.HandleVote(VoteRequest{
		TriggerKey:      "tx1",
		CandidateNodeID: "node-a",
		CandidateWeight: 200,
		Epoch:           2,
		LeaseTTLSeconds: 10,
	}, "witness-1", "voter_only")
	if !r5.VoteGranted || r5.Reason != "LEASE_ACQUIRED" {
		t.Fatalf("expected immediate LEASE_ACQUIRED for node-a, got %+v", r5)
	}

	// 7. Monotonic TTL expiry allows acquisition after 10s
	advance(10 * time.Second)
	r6 := store.HandleVote(VoteRequest{
		TriggerKey:      "tx1",
		CandidateNodeID: "node-b",
		CandidateWeight: 100,
		Epoch:           3,
		LeaseTTLSeconds: 10,
	}, "witness-1", "voter_only")
	if !r6.VoteGranted || r6.Reason != "LEASE_ACQUIRED" {
		t.Fatalf("expected LEASE_ACQUIRED after expiry, got %+v", r6)
	}

	// 8. Manual force release
	released, snap := store.ForceRelease("tx1")
	if !released || snap == nil || snap.LeaderNodeID != "node-b" {
		t.Fatalf("expected manual release of node-b, got released=%v snap=%+v", released, snap)
	}
}

func TestRingBufferCapAndConcurrency(t *testing.T) {
	store := NewLeaseStore(nil)
	for i := 0; i < 65; i++ {
		key := fmt.Sprintf("trig-%02d", i)
		store.HandleVote(VoteRequest{
			TriggerKey:      key,
			CandidateNodeID: "node-1",
			LeaseTTLSeconds: 10,
		}, "w1", "voter_only")
	}
	st := store.GetStatus("w1", "voter_only")
	if len(st.RecentEvents) != maxEventHistory {
		t.Fatalf("len(RecentEvents) = %d, want %d", len(st.RecentEvents), maxEventHistory)
	}
	if st.RecentEvents[0].TriggerKey != "trig-64" {
		t.Fatalf("newest event = %q, want trig-64", st.RecentEvents[0].TriggerKey)
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := fmt.Sprintf("cand-%d", idx)
			for j := 0; j < 40; j++ {
				store.HandleVote(VoteRequest{
					TriggerKey:      "race-trig",
					CandidateNodeID: id,
					CandidateWeight: 100 + idx,
					LeaseTTLSeconds: 6,
					Preempt:         true,
				}, "w1", "voter_only")
				_ = store.GetStatus("w1", "voter_only")
			}
		}(g)
	}
	wg.Wait()
}

func TestLeaderAndEventAliasPreserved(t *testing.T) {
	now := time.Unix(1766049500, 0).UTC()
	store := NewLeaseStore(func() time.Time { return now })

	store.HandleVote(VoteRequest{
		TriggerKey:      "lab_election",
		CandidateNodeID: "11111111-2222-3333-4444-555555555555",
		CandidateName:   "test1",
		LeaseTTLSeconds: 10,
	}, "w1", "voter_only")

	st := store.GetStatus("w1", "voter_only")
	lease := st.Leases["lab_election"]
	if lease.LeaderAlias != "test1" {
		t.Fatalf("expected LeaderAlias=test1, got %q", lease.LeaderAlias)
	}
	if len(st.RecentEvents) == 0 || st.RecentEvents[0].NodeAlias != "test1" {
		t.Fatalf("expected acquired event NodeAlias=test1, got %+v", st.RecentEvents)
	}

	// Stepdown preserves alias in event
	sd := store.HandleStepDown(StepDownRequest{
		TriggerKey: "lab_election",
		NodeID:     "11111111-2222-3333-4444-555555555555",
	})
	if !sd.Released {
		t.Fatal("expected stepdown release")
	}
	st = store.GetStatus("w1", "voter_only")
	if st.RecentEvents[0].Event != "LEASE_STEPDOWN" || st.RecentEvents[0].NodeAlias != "test1" {
		t.Fatalf("expected LEASE_STEPDOWN with alias test1, got %+v", st.RecentEvents[0])
	}

	// Manual release preserves alias
	store.HandleVote(VoteRequest{
		TriggerKey:      "lab_election",
		CandidateNodeID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
		CandidateName:   "test5",
		LeaseTTLSeconds: 10,
	}, "w1", "voter_only")
	rel, snap := store.ForceRelease("lab_election")
	if !rel || snap == nil || snap.LeaderAlias != "test5" {
		t.Fatalf("expected ForceRelease alias test5, got rel=%v snap=%+v", rel, snap)
	}
	st = store.GetStatus("w1", "voter_only")
	if st.RecentEvents[0].Event != "LEASE_MANUAL_RELEASE" || st.RecentEvents[0].NodeAlias != "test5" {
		t.Fatalf("expected LEASE_MANUAL_RELEASE with alias test5, got %+v", st.RecentEvents[0])
	}
}
