// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

// Tier 2 Assistant confirmation proposal store (T-0582 / D-0384).
//
// High-impact, destructive, compute, and governance API calls requested by the
// Assistant are NEVER executed silently. Instead they are staged here as
// single-use, TTL-bounded, owner-bound proposals. Only the owning user can
// inspect, confirm, or cancel a proposal, and confirming re-dispatches the
// staged call through the caller's live HTTP request context so revoked
// permissions are enforced at confirmation time.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

const (
	// ProposalDefaultTTL is the default validity window for a pending Tier 2 proposal.
	ProposalDefaultTTL = 15 * time.Minute

	proposalRetainWindow = 2 * time.Hour
	proposalMaxEntries   = 4096

	ProposalStatusPending   = "pending"
	ProposalStatusExecuted  = "executed"
	ProposalStatusCancelled = "cancelled"
	ProposalStatusExpired   = "expired"
	proposalStatusExecuting = "executing"

	ProposalKindAPI   = "api"
	ProposalKindShell = "shell"
)

var (
	ErrProposalNotFound   = errors.New("action proposal not found")
	ErrProposalForbidden  = errors.New("you do not own this action proposal")
	ErrProposalExpired    = errors.New("action proposal has expired")
	ErrProposalNotPending = errors.New("action proposal is no longer pending")
)

// ActionProposal is one staged Tier 2 API call awaiting user confirmation.
type ActionProposal struct {
	ID            string
	Kind          string // "" / "api" for HTTP API proposals; "shell" for run_shell_command proposals
	User          string // owning account username (or "local" in no-auth mode)
	Project       string // resolved target project id (may be empty for cross-project endpoints)
	ProjectName   string
	Method        string
	Path          string
	Query         map[string]string
	Body          *pyjson.Object
	Preview       *pyjson.Object // redacted preview for UI cards & LLM responses
	Summary       string
	Tier          int
	Status        string
	CreatedAt     time.Time
	ExpiresAt     time.Time
	ResolvedAt    time.Time
	ResultStatus  int
	ResultSummary string
	Result        *pyjson.Object
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func clonePyObj(o *pyjson.Object) *pyjson.Object {
	if o == nil {
		return nil
	}
	raw := pyjson.Dumps(o)
	if len(raw) == 0 {
		return pyjson.NewObject()
	}
	v, err := pyjson.Loads(string(raw))
	if err != nil {
		return o.Copy()
	}
	if cp, ok := v.(*pyjson.Object); ok {
		return cp
	}
	return o.Copy()
}

func (p *ActionProposal) clone() *ActionProposal {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Query = cloneStringMap(p.Query)
	cp.Body = clonePyObj(p.Body)
	cp.Preview = clonePyObj(p.Preview)
	cp.Result = clonePyObj(p.Result)
	return &cp
}

// CardObject returns the canonical JSON representation emitted in SSE
// action_proposal events, persisted in chat message metadata, and returned by
// /api/chat/proposals/{id} endpoints.
func (p *ActionProposal) CardObject() *pyjson.Object {
	if p == nil {
		return nil
	}
	status := p.Status
	if status == proposalStatusExecuting {
		status = ProposalStatusPending
	}
	tier := p.Tier
	if tier == 0 {
		tier = 2
	}
	obj := pyjson.NewObject(
		"proposal_id", p.ID,
		"id", p.ID,
		"tier", int64(tier),
		"status", status,
		"summary", p.Summary,
		"method", p.Method,
		"path", p.Path,
		"project", p.Project,
		"created_at", p.CreatedAt.UTC().Format(time.RFC3339),
		"expires_at", p.ExpiresAt.UTC().Format(time.RFC3339),
	)
	if p.Kind != "" {
		obj.Set("kind", p.Kind)
	}
	if p.ProjectName != "" {
		obj.Set("project_name", p.ProjectName)
	}
	if len(p.Query) > 0 {
		keys := make([]string, 0, len(p.Query))
		for k := range p.Query {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		qObj := pyjson.NewObject()
		for _, k := range keys {
			qObj.Set(k, p.Query[k])
		}
		obj.Set("query", qObj)
	}
	if p.Preview != nil {
		obj.Set("preview", clonePyObj(p.Preview))
	} else {
		obj.Set("preview", pyjson.NewObject())
	}
	if !p.ResolvedAt.IsZero() {
		obj.Set("resolved_at", p.ResolvedAt.UTC().Format(time.RFC3339))
	}
	if p.ResultStatus > 0 {
		obj.Set("result_status", int64(p.ResultStatus))
	}
	if p.ResultSummary != "" {
		obj.Set("result_summary", p.ResultSummary)
	}
	return obj
}

// ToolResultObject returns the structured tool output returned to the LLM
// when a Tier 2 call is staged without executing.
func (p *ActionProposal) ToolResultObject() *pyjson.Object {
	out := p.CardObject()
	out.Set("ok", false)
	out.Set("requires_confirmation", true)
	return out
}

// ProposalStore manages in-memory Tier 2 proposals with TTL expiry and
// single-use atomic state transitions.
type ProposalStore struct {
	mu    sync.Mutex
	items map[string]*ActionProposal
	TTL   time.Duration
	Now   func() time.Time
}

// NewProposalStore creates an empty ProposalStore with ProposalDefaultTTL.
func NewProposalStore() *ProposalStore {
	return &ProposalStore{
		items: map[string]*ActionProposal{},
		TTL:   ProposalDefaultTTL,
		Now:   func() time.Time { return clock.Now().UTC() },
	}
}

func (s *ProposalStore) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now().UTC()
	}
	return clock.Now().UTC()
}

func (s *ProposalStore) ttl() time.Duration {
	if s != nil && s.TTL > 0 {
		return s.TTL
	}
	return ProposalDefaultTTL
}

func newProposalID() string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return "ap_" + hex.EncodeToString(buf[:])
}

func proposalOwnerMatch(owner, caller string) bool {
	return strings.EqualFold(strings.TrimSpace(owner), strings.TrimSpace(caller))
}

func (s *ProposalStore) pruneLocked(now time.Time) {
	cutoff := now.Add(-proposalRetainWindow)
	for id, p := range s.items {
		if p.Status == ProposalStatusPending && !now.Before(p.ExpiresAt) {
			p.Status = ProposalStatusExpired
			p.ResolvedAt = p.ExpiresAt
		}
		if p.Status != ProposalStatusPending && p.Status != proposalStatusExecuting {
			ref := p.ResolvedAt
			if ref.IsZero() {
				ref = p.ExpiresAt
			}
			if ref.Before(cutoff) {
				delete(s.items, id)
			}
		}
	}
	if len(s.items) <= proposalMaxEntries {
		return
	}
	type pair struct {
		id string
		at time.Time
	}
	all := make([]pair, 0, len(s.items))
	for id, p := range s.items {
		all = append(all, pair{id: id, at: p.CreatedAt})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	drop := len(all) - proposalMaxEntries
	for i := 0; i < drop; i++ {
		if cur := s.items[all[i].id]; cur != nil && cur.Status != proposalStatusExecuting {
			delete(s.items, all[i].id)
		}
	}
}

// Create stores a new pending proposal and returns a copy.
func (s *ProposalStore) Create(in ActionProposal) *ActionProposal {
	now := s.now()
	p := &ActionProposal{
		ID:          newProposalID(),
		Kind:        strings.TrimSpace(in.Kind),
		User:        strings.TrimSpace(in.User),
		Project:     strings.TrimSpace(in.Project),
		ProjectName: strings.TrimSpace(in.ProjectName),
		Method:      strings.ToUpper(strings.TrimSpace(in.Method)),
		Path:        strings.TrimSpace(in.Path),
		Query:       cloneStringMap(in.Query),
		Body:        clonePyObj(in.Body),
		Preview:     clonePyObj(in.Preview),
		Summary:     strings.TrimSpace(in.Summary),
		Tier:        2,
		Status:      ProposalStatusPending,
		CreatedAt:   now,
		ExpiresAt:   now.Add(s.ttl()),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = map[string]*ActionProposal{}
	}
	s.pruneLocked(now)
	s.items[p.ID] = p
	return p.clone()
}

// Get returns the proposal if it exists and belongs to caller.
func (s *ProposalStore) Get(id, caller string) (*ActionProposal, error) {
	if s == nil {
		return nil, ErrProposalNotFound
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.items[strings.TrimSpace(id)]
	if p == nil {
		return nil, ErrProposalNotFound
	}
	if !proposalOwnerMatch(p.User, caller) {
		return nil, ErrProposalForbidden
	}
	if p.Status == ProposalStatusPending && !now.Before(p.ExpiresAt) {
		p.Status = ProposalStatusExpired
		p.ResolvedAt = p.ExpiresAt
	}
	return p.clone(), nil
}

// SnapshotStatus returns the caller-owned proposal's current snapshot if present.
func (s *ProposalStore) SnapshotStatus(id, caller string) (*ActionProposal, bool) {
	p, err := s.Get(id, caller)
	if err != nil {
		return nil, false
	}
	return p, true
}

// BeginExecute atomically transitions a caller-owned pending proposal into
// executing state so concurrent confirm requests can never double-execute.
func (s *ProposalStore) BeginExecute(id, caller string) (*ActionProposal, error) {
	if s == nil {
		return nil, ErrProposalNotFound
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.items[strings.TrimSpace(id)]
	if p == nil {
		return nil, ErrProposalNotFound
	}
	if !proposalOwnerMatch(p.User, caller) {
		return nil, ErrProposalForbidden
	}
	if p.Status == ProposalStatusPending && !now.Before(p.ExpiresAt) {
		p.Status = ProposalStatusExpired
		p.ResolvedAt = p.ExpiresAt
		return nil, ErrProposalExpired
	}
	if p.Status == ProposalStatusExpired {
		return nil, ErrProposalExpired
	}
	if p.Status != ProposalStatusPending {
		return nil, ErrProposalNotPending
	}
	p.Status = proposalStatusExecuting
	return p.clone(), nil
}

// CompleteExecute finalizes an in-flight execution as executed (single-use).
func (s *ProposalStore) CompleteExecute(id string, resultStatus int, result *pyjson.Object, summary string) (*ActionProposal, error) {
	if s == nil {
		return nil, ErrProposalNotFound
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.items[strings.TrimSpace(id)]
	if p == nil {
		return nil, ErrProposalNotFound
	}
	p.Status = ProposalStatusExecuted
	p.ResolvedAt = now
	p.ResultStatus = resultStatus
	p.ResultSummary = strings.TrimSpace(summary)
	p.Result = clonePyObj(result)
	return p.clone(), nil
}

// AbortExecute reverts an executing proposal back to pending (e.g. when live
// authorization failed with 401/403 so the action did not execute).
func (s *ProposalStore) AbortExecute(id string) {
	if s == nil {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.items[strings.TrimSpace(id)]
	if p == nil || p.Status != proposalStatusExecuting {
		return
	}
	if !now.Before(p.ExpiresAt) {
		p.Status = ProposalStatusExpired
		p.ResolvedAt = p.ExpiresAt
		return
	}
	p.Status = ProposalStatusPending
}

// Cancel transitions a caller-owned pending proposal to cancelled.
func (s *ProposalStore) Cancel(id, caller string) (*ActionProposal, error) {
	if s == nil {
		return nil, ErrProposalNotFound
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.items[strings.TrimSpace(id)]
	if p == nil {
		return nil, ErrProposalNotFound
	}
	if !proposalOwnerMatch(p.User, caller) {
		return nil, ErrProposalForbidden
	}
	if p.Status == ProposalStatusPending && !now.Before(p.ExpiresAt) {
		p.Status = ProposalStatusExpired
		p.ResolvedAt = p.ExpiresAt
		return nil, ErrProposalExpired
	}
	if p.Status == ProposalStatusExpired {
		return nil, ErrProposalExpired
	}
	if p.Status != ProposalStatusPending {
		return nil, ErrProposalNotPending
	}
	p.Status = ProposalStatusCancelled
	p.ResolvedAt = now
	return p.clone(), nil
}
