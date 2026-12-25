// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package sessionnudge

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// BurstCoalesceWindow is the default short window over which burst events for
// the same (session_id, unit_uid) coalesce into a single wake payload (T-0763).
const (
	DefaultBurstWindow = 10 * time.Second
	MaxTransientRetry  = 2
	DefaultRetryDelay  = 30 * time.Second
)

// CoalesceKey uniquely identifies a burst-coalescing bucket by (session_id, unit_uid).
type CoalesceKey struct {
	SessionID string
	UnitUID   string
}

// BurstEvent is one event enqueued for a coding session on a specific unit.
type BurstEvent struct {
	SessionID string
	ProjectID string
	UnitUID   string
	Kind      string
	Summary   string
	Item      *pyjson.Object
	At        time.Time
}

// CoalescedBatch is the single merged wake payload flushed for one (session_id, unit_uid).
type CoalescedBatch struct {
	Key       CoalesceKey
	ProjectID string
	Events    []BurstEvent
	FirstAt   time.Time
	LastAt    time.Time
	Attempts  int
	NextRetry time.Time
	LastError string
}

// Coalescer buffers short-window burst events keyed by (session_id, unit_uid)
// so e.g. 5 rapid comments/updates coalesce into 1 wake payload, with bounded
// transient retry (max 2 retries = 3 attempts total).
type Coalescer struct {
	mu         sync.Mutex
	Window     time.Duration
	MaxRetries int
	RetryDelay time.Duration
	Now        func() time.Time
	pending    map[CoalesceKey]*CoalescedBatch
	dropped    int
}

// NewCoalescer creates a burst coalescer with safe defaults.
func NewCoalescer(window time.Duration) *Coalescer {
	if window <= 0 {
		window = DefaultBurstWindow
	}
	return &Coalescer{
		Window:     window,
		MaxRetries: MaxTransientRetry,
		RetryDelay: DefaultRetryDelay,
		Now:        func() time.Time { return time.Now().UTC() },
		pending:    map[CoalesceKey]*CoalescedBatch{},
	}
}

// Add appends one event to the (session_id, unit_uid) bucket, returning the
// current merged count for that key.
func (c *Coalescer) Add(ev BurstEvent) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = map[CoalesceKey]*CoalescedBatch{}
	}
	now := ev.At
	if now.IsZero() {
		now = c.now()
	}
	key := CoalesceKey{
		SessionID: strings.TrimSpace(ev.SessionID),
		UnitUID:   strings.TrimSpace(ev.UnitUID),
	}
	b := c.pending[key]
	if b == nil {
		b = &CoalescedBatch{
			Key:       key,
			ProjectID: strings.TrimSpace(ev.ProjectID),
			FirstAt:   now,
			LastAt:    now,
		}
		c.pending[key] = b
	}
	b.Events = append(b.Events, ev)
	b.LastAt = now
	if b.ProjectID == "" {
		b.ProjectID = strings.TrimSpace(ev.ProjectID)
	}
	return len(b.Events)
}

// FlushReady pops all buckets whose short coalesce window has elapsed (or whose
// bounded retry backoff is ready).
func (c *Coalescer) FlushReady() []CoalescedBatch {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	win := c.Window
	if win <= 0 {
		win = DefaultBurstWindow
	}
	var out []CoalescedBatch
	for k, b := range c.pending {
		if !b.NextRetry.IsZero() {
			if now.Before(b.NextRetry) {
				continue
			}
		} else if now.Sub(b.FirstAt) < win {
			continue
		}
		cp := *b
		cp.Events = append([]BurstEvent(nil), b.Events...)
		out = append(out, cp)
		delete(c.pending, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FirstAt.Before(out[j].FirstAt) })
	return out
}

// RecordFailure re-queues a failed batch up to MaxRetries (default 2) with
// exponential backoff; once exhausted, the batch is dropped and returns false.
func (c *Coalescer) RecordFailure(batch CoalescedBatch, err error) (requeued bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	maxRetries := c.MaxRetries
	if maxRetries <= 0 {
		maxRetries = MaxTransientRetry
	}
	batch.Attempts++
	if err != nil {
		batch.LastError = err.Error()
	}
	if batch.Attempts > maxRetries {
		c.dropped++
		return false
	}
	delay := c.RetryDelay
	if delay <= 0 {
		delay = DefaultRetryDelay
	}
	batch.NextRetry = c.now().Add(delay * time.Duration(1<<(batch.Attempts-1)))
	if existing := c.pending[batch.Key]; existing != nil {
		// Merge any newly arrived events while in-flight.
		batch.Events = append(batch.Events, existing.Events...)
		if existing.LastAt.After(batch.LastAt) {
			batch.LastAt = existing.LastAt
		}
	}
	cp := batch
	c.pending[batch.Key] = &cp
	return true
}

// PendingCount returns how many (session_id, unit_uid) buckets are buffered.
func (c *Coalescer) PendingCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}

// DroppedCount returns how many batches exhausted bounded retries.
func (c *Coalescer) DroppedCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dropped
}

// FormatBatch renders one coalesced wake message for a (session_id, unit_uid) burst.
func FormatBatch(b CoalescedBatch) string {
	var sb strings.Builder
	unit := b.Key.UnitUID
	if unit == "" {
		unit = "(general)"
	}
	fmt.Fprintf(&sb, "ARK COALESCED WAKE for session %s on %s (%d event(s) merged):\n",
		b.Key.SessionID, unit, len(b.Events))
	for i, ev := range b.Events {
		if i >= maxListed {
			fmt.Fprintf(&sb, "- and %d more coalesced event(s)\n", len(b.Events)-maxListed)
			break
		}
		line := strings.TrimSpace(ev.Summary)
		if line == "" && ev.Item != nil {
			line = pyjson.Str(ev.Item.Value("summary"))
		}
		if line == "" {
			line = ev.Kind
		}
		fmt.Fprintf(&sb, "- %s\n", line)
	}
	sb.WriteString("Read GET /api/agent/v1/updates and handle these coalesced updates in one pass.")
	return sb.String()
}

func (c *Coalescer) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

// retryState bounds Nudger.Tick transient Send errors per session (max 2 retries
// before cooling down until new activity arrives or retry window resets).
type retryState struct {
	failures  int
	lastAfter int64
	coolUntil time.Time
}
