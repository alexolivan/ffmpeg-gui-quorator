// Package election implements the monotonic-clock exclusive quorum lease store matching ffmpeg-gui HAElectionCoordinator.
package election

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxEventHistory = 50

// VoteRequest mirrors HA_ELECTION_VOTE RPC fields.
type VoteRequest struct {
	TriggerKey      string  `json:"trigger_key"`
	CandidateNodeID string  `json:"candidate_node_id"`
	CandidateName   string  `json:"candidate_name,omitempty"`
	CandidateWeight int     `json:"candidate_weight"`
	CandidateState  string  `json:"candidate_state,omitempty"`
	Epoch           int     `json:"epoch"`
	LeaseTTLSeconds float64 `json:"lease_ttl_seconds"`
	Preempt         bool    `json:"preempt"`
}

// VoteResponse mirrors HA_ELECTION_VOTE RPC response fields.
type VoteResponse struct {
	Status                string  `json:"status"`
	TriggerKey            string  `json:"trigger_key"`
	VoteGranted           bool    `json:"vote_granted"`
	LeaderNodeID          string  `json:"leader_node_id,omitempty"`
	LeaderWeight          int     `json:"leader_weight,omitempty"`
	Epoch                 int     `json:"epoch,omitempty"`
	LeaseRemainingSeconds float64 `json:"lease_remaining_seconds"`
	StepDownRecommended   bool    `json:"step_down_recommended"`
	VoterNodeID           string  `json:"voter_node_id"`
	VoterRole             string  `json:"voter_role"`
	Reason                string  `json:"reason"`
}

// StepDownRequest mirrors HA_ELECTION_STEPDOWN RPC fields.
type StepDownRequest struct {
	TriggerKey string `json:"trigger_key"`
	NodeID     string `json:"node_id"`
	NodeName   string `json:"node_name,omitempty"`
	Epoch      int    `json:"epoch,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// StepDownResponse mirrors HA_ELECTION_STEPDOWN RPC response fields.
type StepDownResponse struct {
	Status     string `json:"status"`
	TriggerKey string `json:"trigger_key,omitempty"`
	Released   bool   `json:"released"`
	Detail     string `json:"detail,omitempty"`
}

// LeaseSnapshot is an immutable external view of an active voter lease.
type LeaseSnapshot struct {
	TriggerKey            string  `json:"trigger_key"`
	LeaderNodeID          string  `json:"leader_node_id"`
	LeaderAlias           string  `json:"leader_alias,omitempty"`
	LeaderWeight          int     `json:"leader_weight"`
	Epoch                 int     `json:"epoch"`
	TTLSeconds            float64 `json:"ttl_seconds"`
	LeaseRemainingSeconds float64 `json:"lease_remaining_seconds"`
}

// VoterEvent records a real lease transition in the ring buffer.
type VoterEvent struct {
	Timestamp  string `json:"timestamp"`
	Event      string `json:"event"`
	TriggerKey string `json:"trigger_key"`
	NodeID     string `json:"node_id,omitempty"`
	NodeAlias  string `json:"node_alias,omitempty"`
	Epoch      int    `json:"epoch"`
}

// VoterStatusResponse mirrors HA_ELECTION_STATUS RPC response fields.
type VoterStatusResponse struct {
	Status       string                   `json:"status"`
	VoterNodeID  string                   `json:"voter_node_id"`
	VoterRole    string                   `json:"voter_role"`
	Leases       map[string]LeaseSnapshot `json:"leases"`
	RecentEvents []VoterEvent             `json:"recent_events"`
}

type voterLease struct {
	triggerKey             string
	leaderNodeID           string
	leaderAlias            string
	leaderWeight           int
	epoch                  int
	grantedAt              time.Time
	ttl                    time.Duration
	lastSeenSuperiorAt     time.Time
	lastSeenSuperiorNodeID string
	lastSeenSuperiorWeight int
}

// LeaseStore is a thread-safe, monotonic-clock exclusive lease store.
type LeaseStore struct {
	mu      sync.RWMutex
	nowFn   func() time.Time
	leases  map[string]*voterLease
	events  []VoterEvent
	onEvent func(VoterEvent)
}

// NewLeaseStore constructs a LeaseStore using time.Now (which carries a monotonic reading in Go).
func NewLeaseStore(nowFn func() time.Time) *LeaseStore {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &LeaseStore{
		nowFn:  nowFn,
		leases: make(map[string]*voterLease),
		events: make([]VoterEvent, 0, maxEventHistory),
	}
}

// SetEventCallback registers an optional callback invoked outside the lock on lease transitions.
func (s *LeaseStore) SetEventCallback(fn func(VoterEvent)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onEvent = fn
}

// HandleVote evaluates an inbound HA_ELECTION_VOTE RPC against exclusive RAM lease state.
func (s *LeaseStore) HandleVote(req VoteRequest, localNodeID, localRole string) VoteResponse {
	now := s.nowFn()
	triggerKey := strings.TrimSpace(req.TriggerKey)
	candID := strings.TrimSpace(req.CandidateNodeID)
	candWeight := req.CandidateWeight
	if candWeight < 1 {
		candWeight = 100
	}
	epoch := req.Epoch
	if epoch < 1 {
		epoch = 1
	}
	ttlSec := req.LeaseTTLSeconds
	if ttlSec <= 0 {
		ttlSec = 10.0
	}
	if ttlSec < 3.0 {
		ttlSec = 3.0
	} else if ttlSec > 120.0 {
		ttlSec = 120.0
	}
	ttl := time.Duration(ttlSec * float64(time.Second))

	if triggerKey == "" || candID == "" {
		return VoteResponse{
			Status:      "ERROR",
			TriggerKey:  triggerKey,
			VoteGranted: false,
			Reason:      "MISSING_CANDIDATE_OR_TRIGGER",
			VoterNodeID: localNodeID,
			VoterRole:   localRole,
		}
	}

	s.mu.Lock()
	emitted := s.pruneExpiredLocked(now)
	lease, exists := s.leases[triggerKey]

	var resp VoteResponse
	if !exists {
		candAlias := strings.TrimSpace(req.CandidateName)
		s.leases[triggerKey] = &voterLease{
			triggerKey:   triggerKey,
			leaderNodeID: candID,
			leaderAlias:  candAlias,
			leaderWeight: candWeight,
			epoch:        epoch,
			grantedAt:    now,
			ttl:          ttl,
		}
		ev := s.recordEventLocked(now, "LEASE_ACQUIRED", triggerKey, candID, candAlias, epoch)
		emitted = append(emitted, ev)
		resp = VoteResponse{
			Status:                "OK",
			TriggerKey:            triggerKey,
			VoteGranted:           true,
			LeaderNodeID:          candID,
			LeaderWeight:          candWeight,
			Epoch:                 epoch,
			LeaseRemainingSeconds: round2(ttlSec),
			StepDownRecommended:   false,
			VoterNodeID:           localNodeID,
			VoterRole:             localRole,
			Reason:                "LEASE_ACQUIRED",
		}
	} else if lease.leaderNodeID == candID {
		lease.grantedAt = now
		lease.ttl = ttl
		lease.leaderWeight = candWeight
		if candAlias := strings.TrimSpace(req.CandidateName); candAlias != "" {
			lease.leaderAlias = candAlias
		}
		if epoch > lease.epoch {
			lease.epoch = epoch
		}
		supFresh := lease.lastSeenSuperiorNodeID != "" &&
			!lease.lastSeenSuperiorAt.IsZero() &&
			now.Sub(lease.lastSeenSuperiorAt) <= lease.ttl
		stepDownRec := req.Preempt &&
			supFresh &&
			outranks(lease.lastSeenSuperiorWeight, lease.lastSeenSuperiorNodeID, lease.leaderWeight, lease.leaderNodeID)

		resp = VoteResponse{
			Status:                "OK",
			TriggerKey:            triggerKey,
			VoteGranted:           true,
			LeaderNodeID:          lease.leaderNodeID,
			LeaderWeight:          lease.leaderWeight,
			Epoch:                 lease.epoch,
			LeaseRemainingSeconds: round2(ttlSec),
			StepDownRecommended:   stepDownRec,
			VoterNodeID:           localNodeID,
			VoterRole:             localRole,
			Reason:                "LEASE_RENEWED",
		}
	} else {
		if outranks(candWeight, candID, lease.leaderWeight, lease.leaderNodeID) {
			lease.lastSeenSuperiorAt = now
			lease.lastSeenSuperiorNodeID = candID
			lease.lastSeenSuperiorWeight = candWeight
		}
		rem := math.Max(0.0, (lease.ttl - now.Sub(lease.grantedAt)).Seconds())
		resp = VoteResponse{
			Status:                "OK",
			TriggerKey:            triggerKey,
			VoteGranted:           false,
			LeaderNodeID:          lease.leaderNodeID,
			LeaderWeight:          lease.leaderWeight,
			Epoch:                 lease.epoch,
			LeaseRemainingSeconds: round2(rem),
			StepDownRecommended:   false,
			VoterNodeID:           localNodeID,
			VoterRole:             localRole,
			Reason:                "LEASE_HELD_BY_OTHER",
		}
	}
	cb := s.onEvent
	s.mu.Unlock()

	notifyEvents(cb, emitted)
	return resp
}

// HandleStepDown releases an active lease cleanly when the current leader steps down.
func (s *LeaseStore) HandleStepDown(req StepDownRequest) StepDownResponse {
	now := s.nowFn()
	triggerKey := strings.TrimSpace(req.TriggerKey)
	nodeID := strings.TrimSpace(req.NodeID)
	if triggerKey == "" || nodeID == "" {
		return StepDownResponse{
			Status:   "ERROR",
			Released: false,
			Detail:   "Missing trigger_key or node_id",
		}
	}

	s.mu.Lock()
	emitted := s.pruneExpiredLocked(now)
	lease, exists := s.leases[triggerKey]
	released := false
	if exists && lease.leaderNodeID == nodeID {
		alias := lease.leaderAlias
		if reqAlias := strings.TrimSpace(req.NodeName); reqAlias != "" {
			alias = reqAlias
		}
		delete(s.leases, triggerKey)
		emitted = append(emitted, s.recordEventLocked(now, "LEASE_STEPDOWN", triggerKey, nodeID, alias, lease.epoch))
		released = true
	}
	cb := s.onEvent
	s.mu.Unlock()

	notifyEvents(cb, emitted)
	return StepDownResponse{
		Status:     "OK",
		TriggerKey: triggerKey,
		Released:   released,
	}
}

// ForceRelease manually releases an active lease for emergency recovery.
func (s *LeaseStore) ForceRelease(triggerKey string) (bool, *LeaseSnapshot) {
	now := s.nowFn()
	key := strings.TrimSpace(triggerKey)
	if key == "" {
		return false, nil
	}

	s.mu.Lock()
	emitted := s.pruneExpiredLocked(now)
	lease, exists := s.leases[key]
	var snap *LeaseSnapshot
	released := false
	if exists {
		rem := math.Max(0.0, (lease.ttl - now.Sub(lease.grantedAt)).Seconds())
		sCopy := LeaseSnapshot{
			TriggerKey:            lease.triggerKey,
			LeaderNodeID:          lease.leaderNodeID,
			LeaderAlias:           lease.leaderAlias,
			LeaderWeight:          lease.leaderWeight,
			Epoch:                 lease.epoch,
			TTLSeconds:            round2(lease.ttl.Seconds()),
			LeaseRemainingSeconds: round2(rem),
		}
		snap = &sCopy
		delete(s.leases, key)
		emitted = append(emitted, s.recordEventLocked(now, "LEASE_MANUAL_RELEASE", key, lease.leaderNodeID, lease.leaderAlias, lease.epoch))
		released = true
	}
	cb := s.onEvent
	s.mu.Unlock()

	notifyEvents(cb, emitted)
	return released, snap
}

// GetStatus returns a snapshot of all active leases and up to 50 recent transitions.
func (s *LeaseStore) GetStatus(localNodeID, localRole string) VoterStatusResponse {
	now := s.nowFn()

	s.mu.Lock()
	emitted := s.pruneExpiredLocked(now)
	leasesOut := make(map[string]LeaseSnapshot, len(s.leases))
	for k, lease := range s.leases {
		rem := math.Max(0.0, (lease.ttl - now.Sub(lease.grantedAt)).Seconds())
		leasesOut[k] = LeaseSnapshot{
			TriggerKey:            k,
			LeaderNodeID:          lease.leaderNodeID,
			LeaderAlias:           lease.leaderAlias,
			LeaderWeight:          lease.leaderWeight,
			Epoch:                 lease.epoch,
			TTLSeconds:            round2(lease.ttl.Seconds()),
			LeaseRemainingSeconds: round2(rem),
		}
	}
	eventsCopy := make([]VoterEvent, len(s.events))
	copy(eventsCopy, s.events)
	cb := s.onEvent
	s.mu.Unlock()

	notifyEvents(cb, emitted)
	return VoterStatusResponse{
		Status:       "OK",
		VoterNodeID:  localNodeID,
		VoterRole:    localRole,
		Leases:       leasesOut,
		RecentEvents: eventsCopy,
	}
}

// SortedLeases returns active leases deterministically ordered by trigger_key.
func SortedLeases(m map[string]LeaseSnapshot) []LeaseSnapshot {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]LeaseSnapshot, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

func (s *LeaseStore) pruneExpiredLocked(now time.Time) []VoterEvent {
	var expiredKeys []string
	for k, lease := range s.leases {
		if now.Sub(lease.grantedAt) >= lease.ttl {
			expiredKeys = append(expiredKeys, k)
		}
	}
	if len(expiredKeys) == 0 {
		return nil
	}
	sort.Strings(expiredKeys)
	out := make([]VoterEvent, 0, len(expiredKeys))
	for _, k := range expiredKeys {
		lease := s.leases[k]
		delete(s.leases, k)
		out = append(out, s.recordEventLocked(now, "LEASE_EXPIRED", k, lease.leaderNodeID, lease.leaderAlias, lease.epoch))
	}
	return out
}

func (s *LeaseStore) recordEventLocked(now time.Time, event, triggerKey, nodeID, nodeAlias string, epoch int) VoterEvent {
	ev := VoterEvent{
		Timestamp:  now.UTC().Format(time.RFC3339Nano),
		Event:      event,
		TriggerKey: triggerKey,
		NodeID:     nodeID,
		NodeAlias:  nodeAlias,
		Epoch:      epoch,
	}
	if len(s.events) >= maxEventHistory {
		copy(s.events[1:], s.events[:maxEventHistory-1])
		s.events[0] = ev
	} else {
		s.events = append([]VoterEvent{ev}, s.events...)
	}
	return ev
}

func notifyEvents(cb func(VoterEvent), events []VoterEvent) {
	if cb == nil || len(events) == 0 {
		return
	}
	for _, ev := range events {
		cb(ev)
	}
}

func outranks(wA int, idA string, wB int, idB string) bool {
	if wA != wB {
		return wA > wB
	}
	return idA > idB
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
