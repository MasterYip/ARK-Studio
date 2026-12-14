// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

// Go-only Assistant stream control, attach & Tier 2 proposal routes (T-0397 / T-0415 / T-0582).
const (
	ChatStopPath        = "/api/chat/stop"
	ChatSteerPath       = "/api/chat/steer"
	ChatAttachPath      = "/api/chat/stream"
	ChatProposalsPrefix = "/api/chat/proposals/"
)

// ActiveRun represents one live detached /api/chat/stream turn owned by Actor.
// It keeps executing when HTTP clients disconnect so leaving the Assistant panel
// or switching tabs never interrupts the model turn; only explicit Stop or
// server shutdown cancels it (T-0415).
type ActiveRun struct {
	ID        string
	ProjectID string
	Actor     string
	StartedAt string
	cancel    context.CancelFunc

	mu       sync.Mutex
	steers   []chat.SteerInput
	events   []*pyjson.Object
	subs     map[int]chan *pyjson.Object
	nextSub  int
	stopping bool
	closed   bool
}

// PushSteer appends a mid-turn user instruction (with optional attachments).
// Returns false if the run has ended.
func (r *ActiveRun) PushSteer(in chat.SteerInput) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.steers = append(r.steers, in)
	return true
}

// Publish records an event in the replay buffer (coalescing consecutive text
// deltas) and fans it out to all attached stream subscribers.
func (r *ActiveRun) Publish(event *pyjson.Object) {
	if r == nil || event == nil {
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	evType := pyjson.Str(event.Value("type"))
	if (evType == "content" || evType == "reasoning") && len(r.events) > 0 {
		last := r.events[len(r.events)-1]
		if pyjson.Str(last.Value("type")) == evType {
			last.Set("text", pyjson.Str(last.Value("text"))+pyjson.Str(event.Value("text")))
		} else {
			r.events = append(r.events, event.Copy())
		}
	} else if evType != "ping" {
		r.events = append(r.events, event.Copy())
	}
	for _, ch := range r.subs {
		select {
		case ch <- event.Copy():
		default:
			// Slow subscriber: drop delta; client will reconcile on done/reload.
		}
	}
	r.mu.Unlock()
}

// Emit is an alias for Publish so existing callers stay compatible.
func (r *ActiveRun) Emit(event *pyjson.Object) { r.Publish(event) }

// Subscribe atomically snapshots the replay buffer and registers a live channel.
func (r *ActiveRun) Subscribe() (replay []*pyjson.Object, ch <-chan *pyjson.Object, unsub func(), closed bool) {
	if r == nil {
		return nil, nil, func() {}, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	replay = make([]*pyjson.Object, len(r.events))
	for i, ev := range r.events {
		replay[i] = ev.Copy()
	}
	if r.closed {
		return replay, nil, func() {}, true
	}
	if r.subs == nil {
		r.subs = map[int]chan *pyjson.Object{}
	}
	id := r.nextSub
	r.nextSub++
	sub := make(chan *pyjson.Object, 256)
	r.subs[id] = sub
	unsub = func() {
		r.mu.Lock()
		if existing, ok := r.subs[id]; ok {
			delete(r.subs, id)
			close(existing)
		}
		r.mu.Unlock()
	}
	return replay, sub, unsub, false
}

// Summary returns lightweight metadata for GET /api/chat active_run discovery.
func (r *ActiveRun) Summary() *pyjson.Object {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	return pyjson.NewObject(
		"stream_id", r.ID,
		"project_id", r.ProjectID,
		"started_at", r.StartedAt,
		"stopping", r.stopping,
	)
}

// HasSteer reports whether any mid-turn user instructions are queued.
func (r *ActiveRun) HasSteer() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.steers) > 0
}

// DrainSteers removes and returns all queued mid-turn user instructions.
func (r *ActiveRun) DrainSteers() []chat.SteerInput {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.steers) == 0 {
		return nil
	}
	out := make([]chat.SteerInput, len(r.steers))
	copy(out, r.steers)
	r.steers = nil
	return out
}

// RunRegistry tracks live Assistant streaming runs per user for Detached execution,
// Reattach, Stop & Steer (T-0397 / T-0415).
type RunRegistry struct {
	mu     sync.Mutex
	byID   map[string]*ActiveRun
	byUser map[string]*ActiveRun // key: normalized actor (one unified session per user)
	wg     sync.WaitGroup
}

// NewRunRegistry allocates an empty registry for active Assistant runs.
func NewRunRegistry() *RunRegistry {
	return &RunRegistry{
		byID:   map[string]*ActiveRun{},
		byUser: map[string]*ActiveRun{},
	}
}

func runActorKey(actor string) string {
	return strings.TrimSpace(actor)
}

func newStreamID() string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return "cs_" + hex.EncodeToString(buf[:])
}

// StartDetached registers a detached streaming run owned by actor (independent
// of HTTP request cancellation) and returns its cancellable context.
// Runs have no artificial wall-clock duration cap; only explicit Stop or server
// shutdown cancels them.
func (reg *RunRegistry) StartDetached(projectID, actor string) (*ActiveRun, context.Context) {
	ctx, cancel := context.WithCancel(context.Background())
	run := &ActiveRun{
		ID:        newStreamID(),
		ProjectID: projectID,
		Actor:     runActorKey(actor),
		StartedAt: clock.UTCNow(),
		cancel:    cancel,
		subs:      map[int]chan *pyjson.Object{},
	}
	if reg != nil {
		reg.wg.Add(1)
		reg.mu.Lock()
		reg.byID[run.ID] = run
		reg.byUser[run.Actor] = run
		reg.mu.Unlock()
	}
	return run, ctx
}

// Finish unregisters a streaming run, closes all subscriber channels, and
// releases its context resources.
func (reg *RunRegistry) Finish(run *ActiveRun) {
	if run == nil {
		return
	}
	run.mu.Lock()
	alreadyClosed := run.closed
	run.closed = true
	for id, ch := range run.subs {
		delete(run.subs, id)
		close(ch)
	}
	run.mu.Unlock()
	if reg != nil {
		reg.mu.Lock()
		delete(reg.byID, run.ID)
		if reg.byUser[run.Actor] == run {
			delete(reg.byUser, run.Actor)
		}
		reg.mu.Unlock()
		if !alreadyClosed {
			reg.wg.Done()
		}
	}
	if run.cancel != nil {
		run.cancel()
	}
}

func (reg *RunRegistry) lookupLocked(actor, streamID string) *ActiveRun {
	if reg == nil {
		return nil
	}
	key := runActorKey(actor)
	id := strings.TrimSpace(streamID)
	if id != "" {
		run := reg.byID[id]
		if run != nil && run.Actor == key {
			return run
		}
		return nil
	}
	return reg.byUser[key]
}

// Active returns the caller's currently running ActiveRun (if any).
func (reg *RunRegistry) Active(actor, streamID string) *ActiveRun {
	if reg == nil {
		return nil
	}
	reg.mu.Lock()
	run := reg.lookupLocked(actor, streamID)
	reg.mu.Unlock()
	return run
}

// Stop cancels the caller's active streaming run.
func (reg *RunRegistry) Stop(actor, streamID string) bool {
	if reg == nil {
		return false
	}
	reg.mu.Lock()
	run := reg.lookupLocked(actor, streamID)
	reg.mu.Unlock()
	if run == nil {
		return false
	}
	run.mu.Lock()
	run.stopping = true
	run.mu.Unlock()
	run.Publish(pyjson.NewObject("type", "status", "phase", "stopping"))
	run.cancel()
	return true
}

// Steer enqueues a mid-turn follow-up message (with optional attachments) on the
// caller's active run.
func (reg *RunRegistry) Steer(actor, streamID string, in chat.SteerInput) (*ActiveRun, bool) {
	if reg == nil {
		return nil, false
	}
	reg.mu.Lock()
	run := reg.lookupLocked(actor, streamID)
	reg.mu.Unlock()
	if run == nil || !run.PushSteer(in) {
		return nil, false
	}
	return run, true
}

// Close cancels all active detached runs and waits briefly for them to settle
// (used on server shutdown so background goroutines never outlive DB handles).
func (reg *RunRegistry) Close() {
	if reg == nil {
		return
	}
	reg.mu.Lock()
	runs := make([]*ActiveRun, 0, len(reg.byID))
	for _, r := range reg.byID {
		runs = append(runs, r)
	}
	reg.mu.Unlock()
	for _, r := range runs {
		if r.cancel != nil {
			r.cancel()
		}
	}
	done := make(chan struct{})
	go func() {
		reg.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}
