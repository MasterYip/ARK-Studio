// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Package heartbeat implements ARK Studio's coalesced coding-session heartbeat
// wake queue (T-0763): short-window burst coalescing keyed by (session_id, unit_uid),
// bounded transient retry (max 2 retries = 3 total attempts), P0-1 checkout lock
// awareness, and synchronous P1-1 USD budget gate integration.
package heartbeat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Wake statuses.
const (
	StatusQueued     = "queued"
	StatusDelivering = "delivering"
	StatusDelivered  = "delivered"
	StatusDeferred   = "deferred"
	StatusDead       = "dead"
	StatusCancelled  = "cancelled"

	// DefaultCoalesceWindow merges burst events for the same (session_id, unit_uid).
	DefaultCoalesceWindow = 15 * time.Second
	// MaxTransientRetries bounds retries after the initial attempt (T-0763: max 2).
	MaxTransientRetries = 2
	// DefaultRetryBackoff is the initial retry delay (doubled on retry 2).
	DefaultRetryBackoff = 15 * time.Second
	// MaxCoalescedEvents caps retained detail strings per merged wake entry.
	MaxCoalescedEvents = 25
	// MaxHistoryEntries caps completed/dead entries retained in memory/disk.
	MaxHistoryEntries = 100
)

// Event describes one burst event merged into a WakeEntry.
type Event struct {
	Source  string    `json:"source"`
	Summary string    `json:"summary"`
	At      time.Time `json:"at"`
}

// WakeRequest is an inbound trigger to wake a coding session.
type WakeRequest struct {
	ProjectID      string
	ScheduleID     string
	SessionID      string
	UnitUID        string
	CoalesceKey    string // optional override; defaults to "<project>:<session>:<unit>"
	Source         string // "schedule" | "nudge" | "webhook" | "manual"
	Summary        string
	Prompt         string
	CoalesceWindow time.Duration // 0 => DefaultCoalesceWindow; negative => immediate (0s)
	Priority       int
}

// WakeEntry is a coalesced wake request managed by Queue.
type WakeEntry struct {
	ID              string    `json:"id"`
	CoalesceKey     string    `json:"coalesce_key"`
	ProjectID       string    `json:"project_id"`
	ScheduleID      string    `json:"schedule_id,omitempty"`
	SessionID       string    `json:"session_id,omitempty"`
	UnitUID         string    `json:"unit_uid,omitempty"`
	Status          string    `json:"status"`
	Priority        int       `json:"priority,omitempty"`
	Prompt          string    `json:"prompt"`
	Events          []Event   `json:"events"`
	CoalescedCount  int       `json:"coalesced_count"`
	Attempts        int       `json:"attempts"`
	MaxRetries      int       `json:"max_retries"`
	FirstAt         time.Time `json:"first_at"`
	LastAt          time.Time `json:"last_at"`
	DeliverAfter    time.Time `json:"deliver_after"`
	LastError       string    `json:"last_error,omitempty"`
	LastDeferReason string    `json:"last_defer_reason,omitempty"`
	DeliveredAt     time.Time `json:"delivered_at,omitempty"`
}

// GateResult communicates whether a wake may proceed right now.
type GateResult struct {
	Allowed  bool
	Defer    bool // true => keep queued and retry after DeferFor without burning a retry
	Drop     bool // true => cancel/skip permanently (e.g. idle or hard-stopped)
	Reason   string
	DeferFor time.Duration
}

// Deps supplies external clock, gates, and delivery callbacks.
type Deps struct {
	Now           func() time.Time
	CheckCheckout func(ctx context.Context, entry WakeEntry) GateResult
	CheckBudget   func(ctx context.Context, entry WakeEntry) GateResult
	Deliver       func(ctx context.Context, entry WakeEntry, mergedPrompt string) error
	PersistPath   string // optional JSON file for crash-safe persistence
	RetryBackoff  time.Duration
}

// DrainStats summarizes one Drain pass.
type DrainStats struct {
	Delivered int
	Deferred  int
	Retried   int
	Dead      int
	Dropped   int
}

// Queue coalesces burst wake triggers by (session_id, unit_uid) and drains them
// through checkout-lock and budget gates with bounded transient retries.
type Queue struct {
	mu      sync.Mutex
	deps    Deps
	seq     int64
	entries map[string]*WakeEntry // id -> entry
	active  map[string]string     // coalesce_key -> id of queued/deferred entry
	history []*WakeEntry
}

// NewQueue constructs a coalesced heartbeat wake queue (loading PersistPath if set).
func NewQueue(deps Deps) *Queue {
	if deps.Now == nil {
		deps.Now = func() time.Time { return time.Now().UTC() }
	}
	if deps.RetryBackoff <= 0 {
		deps.RetryBackoff = DefaultRetryBackoff
	}
	q := &Queue{
		deps:    deps,
		entries: map[string]*WakeEntry{},
		active:  map[string]string{},
	}
	if deps.PersistPath != "" {
		q.loadLocked()
	}
	return q
}

// CoalesceKeyFor computes the canonical burst-coalescing key for (session_id, unit_uid).
func CoalesceKeyFor(projectID, sessionID, unitUID, scheduleID string) string {
	sid := strings.TrimSpace(sessionID)
	uid := strings.TrimSpace(unitUID)
	pid := strings.TrimSpace(projectID)
	if sid != "" || uid != "" {
		return pid + "|" + sid + "|" + uid
	}
	return pid + "|sched:" + strings.TrimSpace(scheduleID)
}

// Enqueue adds req to the queue, coalescing it into any existing pending entry
// for the same (session_id, unit_uid) key. Returns the entry snapshot and whether
// it coalesced into an existing pending entry.
func (q *Queue) Enqueue(req WakeRequest) (WakeEntry, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.deps.Now().UTC()
	key := strings.TrimSpace(req.CoalesceKey)
	if key == "" {
		key = CoalesceKeyFor(req.ProjectID, req.SessionID, req.UnitUID, req.ScheduleID)
	}
	win := req.CoalesceWindow
	if win == 0 {
		win = DefaultCoalesceWindow
	} else if win < 0 {
		win = 0
	}
	ev := Event{
		Source:  strings.TrimSpace(req.Source),
		Summary: strings.TrimSpace(req.Summary),
		At:      now,
	}
	if ev.Summary == "" {
		ev.Summary = strings.TrimSpace(req.Prompt)
	}
	if id, ok := q.active[key]; ok {
		if e := q.entries[id]; e != nil && (e.Status == StatusQueued || e.Status == StatusDeferred) {
			e.CoalescedCount++
			e.LastAt = now
			if len(e.Events) < MaxCoalescedEvents {
				e.Events = append(e.Events, ev)
			}
			if strings.TrimSpace(req.Prompt) != "" && e.Prompt == "" {
				e.Prompt = strings.TrimSpace(req.Prompt)
			}
			if req.Priority > e.Priority {
				e.Priority = req.Priority
			}
			// Extend short coalesce window slightly from first arrival (bounded at 2*win from FirstAt)
			// so sustained bursts coalesce into 1 wake without starving indefinitely.
			nextAfter := now.Add(win)
			maxAfter := e.FirstAt.Add(2 * win)
			if win == 0 {
				e.DeliverAfter = now
			} else if nextAfter.After(maxAfter) {
				e.DeliverAfter = maxAfter
			} else if nextAfter.After(e.DeliverAfter) {
				e.DeliverAfter = nextAfter
			}
			q.saveLocked()
			return cloneEntry(e), true
		}
		delete(q.active, key)
	}
	q.seq++
	id := fmt.Sprintf("wk_%d_%d", now.UnixMilli(), q.seq)
	e := &WakeEntry{
		ID:             id,
		CoalesceKey:    key,
		ProjectID:      strings.TrimSpace(req.ProjectID),
		ScheduleID:     strings.TrimSpace(req.ScheduleID),
		SessionID:      strings.TrimSpace(req.SessionID),
		UnitUID:        strings.TrimSpace(req.UnitUID),
		Status:         StatusQueued,
		Priority:       req.Priority,
		Prompt:         strings.TrimSpace(req.Prompt),
		Events:         []Event{ev},
		CoalescedCount: 1,
		MaxRetries:     MaxTransientRetries,
		FirstAt:        now,
		LastAt:         now,
		DeliverAfter:   now.Add(win),
	}
	q.entries[id] = e
	q.active[key] = id
	q.saveLocked()
	return cloneEntry(e), false
}

// Cancel removes a queued/deferred entry by ID.
func (q *Queue) Cancel(id string) bool {
	return q.CancelInProject("", id)
}

// CancelInProject removes a queued/deferred entry by ID, verifying project ownership when projectID is non-empty.
func (q *Queue) CancelInProject(projectID, id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	e := q.entries[id]
	if e == nil || e.Status == StatusDelivering {
		return false
	}
	if pid := strings.TrimSpace(projectID); pid != "" && e.ProjectID != pid {
		return false
	}
	e.Status = StatusCancelled
	if q.active[e.CoalesceKey] == id {
		delete(q.active, e.CoalesceKey)
	}
	delete(q.entries, id)
	q.appendHistoryLocked(e)
	q.saveLocked()
	return true
}

// StatusOf reports the current or final recorded status of wake entry id.
func (q *Queue) StatusOf(id string) (status string, found bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if e := q.entries[id]; e != nil {
		return e.Status, true
	}
	for i := len(q.history) - 1; i >= 0; i-- {
		if q.history[i].ID == id {
			return q.history[i].Status, true
		}
	}
	return "", false
}

// Pending returns all currently pending (queued/deferred/delivering) entries,
// optionally filtered by projectID.
func (q *Queue) Pending(projectID string) []WakeEntry {
	q.mu.Lock()
	defer q.mu.Unlock()
	pid := strings.TrimSpace(projectID)
	out := make([]WakeEntry, 0, len(q.entries))
	for _, e := range q.entries {
		if pid != "" && e.ProjectID != pid {
			continue
		}
		out = append(out, cloneEntry(e))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		return out[i].FirstAt.Before(out[j].FirstAt)
	})
	return out
}

// History returns recent completed/dead/cancelled entries (newest first).
func (q *Queue) History(projectID string, limit int) []WakeEntry {
	q.mu.Lock()
	defer q.mu.Unlock()
	if limit <= 0 {
		limit = 20
	}
	pid := strings.TrimSpace(projectID)
	out := make([]WakeEntry, 0, limit)
	for i := len(q.history) - 1; i >= 0 && len(out) < limit; i-- {
		if pid != "" && q.history[i].ProjectID != pid {
			continue
		}
		out = append(out, cloneEntry(q.history[i]))
	}
	return out
}

// ComposePrompt formats a single merged wake payload summarizing all coalesced events.
func ComposePrompt(e WakeEntry) string {
	var b strings.Builder
	if e.CoalescedCount > 1 {
		fmt.Fprintf(&b, "[ARK Coalesced Heartbeat · %d events merged", e.CoalescedCount)
		if e.UnitUID != "" {
			fmt.Fprintf(&b, " · unit %s", e.UnitUID)
		}
		b.WriteString("]\n")
		for i, ev := range e.Events {
			if i >= 10 {
				fmt.Fprintf(&b, "- ... and %d more coalesced event(s)\n", e.CoalescedCount-i)
				break
			}
			src := ev.Source
			if src == "" {
				src = "event"
			}
			fmt.Fprintf(&b, "- (%s) %s\n", src, ev.Summary)
		}
		if e.Prompt != "" {
			b.WriteString("\nInstructions:\n")
			b.WriteString(e.Prompt)
		}
		return strings.TrimSpace(b.String())
	}
	if e.Prompt != "" {
		return e.Prompt
	}
	if len(e.Events) > 0 {
		return e.Events[0].Summary
	}
	return "ARK heartbeat wake"
}

// Drain evaluates and dispatches all ready wake entries as of now.
func (q *Queue) Drain(ctx context.Context) DrainStats {
	var stats DrainStats
	ready := q.claimReady()
	for _, snap := range ready {
		if q.deps.CheckCheckout != nil {
			res := q.deps.CheckCheckout(ctx, snap)
			if !res.Allowed {
				q.handleGateStop(snap.ID, res, &stats)
				continue
			}
		}
		if q.deps.CheckBudget != nil {
			res := q.deps.CheckBudget(ctx, snap)
			if !res.Allowed {
				q.handleGateStop(snap.ID, res, &stats)
				continue
			}
		}
		merged := ComposePrompt(snap)
		var deliverErr error
		if q.deps.Deliver != nil {
			deliverErr = q.deps.Deliver(ctx, snap, merged)
		} else {
			deliverErr = errors.New("no heartbeat deliver callback configured")
		}
		q.finishDelivery(snap.ID, deliverErr, &stats)
	}
	return stats
}

func (q *Queue) claimReady() []WakeEntry {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.deps.Now().UTC()
	var cands []*WakeEntry
	for _, e := range q.entries {
		if (e.Status == StatusQueued || e.Status == StatusDeferred) && !e.DeliverAfter.After(now) {
			cands = append(cands, e)
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].Priority != cands[j].Priority {
			return cands[i].Priority > cands[j].Priority
		}
		return cands[i].FirstAt.Before(cands[j].FirstAt)
	})
	out := make([]WakeEntry, 0, len(cands))
	for _, e := range cands {
		e.Status = StatusDelivering
		if q.active[e.CoalesceKey] == e.ID {
			delete(q.active, e.CoalesceKey)
		}
		out = append(out, cloneEntry(e))
	}
	if len(out) > 0 {
		q.saveLocked()
	}
	return out
}

func (q *Queue) handleGateStop(id string, res GateResult, stats *DrainStats) {
	q.mu.Lock()
	defer q.mu.Unlock()
	e := q.entries[id]
	if e == nil {
		return
	}
	now := q.deps.Now().UTC()
	if res.Drop || !res.Defer {
		e.Status = StatusCancelled
		e.LastDeferReason = res.Reason
		delete(q.entries, id)
		q.appendHistoryLocked(e)
		stats.Dropped++
	} else {
		deferFor := res.DeferFor
		if deferFor <= 0 {
			deferFor = 30 * time.Second
		}
		e.Status = StatusDeferred
		e.LastDeferReason = res.Reason
		e.DeliverAfter = now.Add(deferFor)
		if _, hasNewer := q.active[e.CoalesceKey]; !hasNewer {
			q.active[e.CoalesceKey] = e.ID
		}
		stats.Deferred++
	}
	q.saveLocked()
}

func (q *Queue) finishDelivery(id string, deliverErr error, stats *DrainStats) {
	q.mu.Lock()
	defer q.mu.Unlock()
	e := q.entries[id]
	if e == nil {
		return
	}
	now := q.deps.Now().UTC()
	e.Attempts++
	if deliverErr == nil {
		e.Status = StatusDelivered
		e.DeliveredAt = now
		e.LastError = ""
		delete(q.entries, id)
		q.appendHistoryLocked(e)
		stats.Delivered++
		q.saveLocked()
		return
	}
	e.LastError = deliverErr.Error()
	// Bounded transient retry: initial attempt (Attempts==1) + MaxRetries (default 2) => max 3 attempts total.
	if e.Attempts <= e.MaxRetries {
		backoff := q.deps.RetryBackoff * time.Duration(1<<(e.Attempts-1))
		e.Status = StatusDeferred
		e.DeliverAfter = now.Add(backoff)
		if _, hasNewer := q.active[e.CoalesceKey]; !hasNewer {
			q.active[e.CoalesceKey] = e.ID
		}
		stats.Retried++
	} else {
		e.Status = StatusDead
		delete(q.entries, id)
		q.appendHistoryLocked(e)
		stats.Dead++
	}
	q.saveLocked()
}

func (q *Queue) appendHistoryLocked(e *WakeEntry) {
	q.history = append(q.history, e)
	if len(q.history) > MaxHistoryEntries {
		q.history = q.history[len(q.history)-MaxHistoryEntries:]
	}
}

func cloneEntry(e *WakeEntry) WakeEntry {
	cp := *e
	if len(e.Events) > 0 {
		cp.Events = make([]Event, len(e.Events))
		copy(cp.Events, e.Events)
	}
	return cp
}

type diskState struct {
	Entries []*WakeEntry `json:"entries"`
	History []*WakeEntry `json:"history"`
}

func (q *Queue) saveLocked() {
	if q.deps.PersistPath == "" {
		return
	}
	entries := make([]*WakeEntry, 0, len(q.entries))
	for _, e := range q.entries {
		entries = append(entries, e)
	}
	raw, err := json.MarshalIndent(diskState{Entries: entries, History: q.history}, "", " ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(q.deps.PersistPath), 0o755); err != nil {
		return
	}
	tmp := q.deps.PersistPath + ".tmp"
	if os.WriteFile(tmp, raw, 0o644) == nil {
		_ = os.Rename(tmp, q.deps.PersistPath)
	}
}

func (q *Queue) loadLocked() {
	raw, err := os.ReadFile(q.deps.PersistPath)
	if err != nil {
		return
	}
	var ds diskState
	if err := json.Unmarshal(raw, &ds); err != nil {
		return
	}
	for _, e := range ds.Entries {
		if e == nil || e.ID == "" {
			continue
		}
		// Crash recovery: any entry left in "delivering" returns to "queued".
		if e.Status == StatusDelivering {
			e.Status = StatusQueued
		}
		q.entries[e.ID] = e
		if e.Status == StatusQueued || e.Status == StatusDeferred {
			q.active[e.CoalesceKey] = e.ID
		}
	}
	q.history = ds.History
}
