// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package sessions

// Synchronous pre-turn hard USD budget circuit breaker & real-time usage tap (T-0761).
//
// Hooks are attached to *Manager via package-level sync.Map registries (matching
// steerHoldResolvers in steer_turn.go) so sessions.go stays strictly at its
// 800-line arch-ratchet cap while every turn-starting chokepoint (spawn,
// ContinueSession, SendInput, live Steer, SendSteerNow, stream auto-drain) is
// synchronously gated BEFORE any child process or prompt executes.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// PreTurnRequest carries the metadata needed to evaluate USD budget policies
// synchronously right before starting/continuing/steering a coding session turn.
type PreTurnRequest struct {
	SessionID string
	ProjectID string
	UnitUID   string
	AccountID string
	Platform  string
	Model     string
	Actor     string
	Action    string // spawn | continue | input | steer | send_now | stream_turn
}

// PreTurnDenied describes a synchronous hard budget refusal.
type PreTurnDenied struct {
	Scope       string
	ScopeID     string
	SpentUSD    float64
	LimitUSD    float64
	DecisionUID string
	Message     string
}

// UsageReport carries one reported token + optional native USD cost record
// observed directly from a session's stdout stream.
type UsageReport struct {
	EventKey      string
	SessionID     string
	ProjectID     string
	UnitUID       string
	AccountID     string
	Platform      string
	Model         string
	InputTokens   int64
	OutputTokens  int64
	CacheRead     int64
	CacheWrite    int64
	NativeCostUSD *float64
	At            time.Time
}

// PreTurnGateFunc returns a non-nil *PreTurnDenied to synchronously block a turn.
type PreTurnGateFunc func(req PreTurnRequest) *PreTurnDenied

// UsageSinkFunc records one real-time reported usage event into the USD cost ledger.
type UsageSinkFunc func(rep UsageReport)

var (
	preTurnGates sync.Map // *Manager -> PreTurnGateFunc
	usageSinks   sync.Map // *Manager -> UsageSinkFunc
)

// SetPreTurnGate registers the server's synchronous USD budget circuit breaker on m.
func SetPreTurnGate(m *Manager, fn PreTurnGateFunc) {
	if m == nil {
		return
	}
	if fn == nil {
		preTurnGates.Delete(m)
		return
	}
	preTurnGates.Store(m, fn)
}

// SetUsageSink registers the server's real-time USD cost ledger sink on m.
func SetUsageSink(m *Manager, fn UsageSinkFunc) {
	if m == nil {
		return
	}
	if fn == nil {
		usageSinks.Delete(m)
		return
	}
	usageSinks.Store(m, fn)
}

func (m *Manager) preTurnGate() PreTurnGateFunc {
	if m == nil {
		return nil
	}
	v, ok := preTurnGates.Load(m)
	if !ok {
		return nil
	}
	fn, _ := v.(PreTurnGateFunc)
	return fn
}

func (m *Manager) usageSink() UsageSinkFunc {
	if m == nil {
		return nil
	}
	v, ok := usageSinks.Load(m)
	if !ok {
		return nil
	}
	fn, _ := v.(UsageSinkFunc)
	return fn
}

func isBudgetPausedMeta(meta *pyjson.Object) bool {
	if meta == nil {
		return false
	}
	bp, _ := meta.Value("budget_pause").(*pyjson.Object)
	return bp != nil && pyjson.Truthy(bp.Value("paused"))
}

// IsBudgetPaused reports whether session s is currently paused by a hard USD budget limit.
func (m *Manager) IsBudgetPaused(s *Session) bool {
	if m == nil || s == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return isBudgetPausedMeta(s.Meta)
}

// PauseForBudget marks session s as paused due to a hard USD budget limit and
// links the open Needs-You budget_override decision UID so checkout locks and
// MyBoard cards surface the pending human approval cleanly.
func (m *Manager) PauseForBudget(s *Session, d *PreTurnDenied) {
	if m == nil || s == nil || d == nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	bp := pyjson.NewObject(
		"paused", true,
		"scope", d.Scope,
		"scope_id", d.ScopeID,
		"spent_usd", d.SpentUSD,
		"limit_usd", d.LimitUSD,
		"decision_uid", d.DecisionUID,
		"reason", d.Message,
		"paused_at", now,
	)
	m.mu.Lock()
	s.Meta.Set("budget_pause", bp)
	if s.proc == nil {
		if st := strOr(s.Meta.Value("status")); st == "" || st == "starting" || st == "running" {
			s.Meta.Set("status", "stopped").Set("ended_at", now)
		}
	}
	te := pyjson.NewObject("outcome", "waiting", "at", now, "reason", "budget_limit_reached")
	if d.DecisionUID != "" {
		te.Set("decisions", []any{d.DecisionUID})
	}
	s.Meta.Set("turn_end", te)
	m.saveLocked(s)
	m.mu.Unlock()
	msg := d.Message
	if msg == "" {
		msg = fmt.Sprintf("Paused by USD hard budget limit ($%.4f / $%.4f). Awaiting Needs-You override %s.",
			d.SpentUSD, d.LimitUSD, d.DecisionUID)
	}
	m.appendEvent(s, "stdout", msg, "system")
	m.notify(s, EventSessionUpdated)
}

// ClearBudgetPause unlocks a budget-paused session after human override approval.
func (m *Manager) ClearBudgetPause(id, note string) bool {
	if m == nil || strings.TrimSpace(id) == "" {
		return false
	}
	s, err := m.Get(id)
	if err != nil || s == nil {
		return false
	}
	m.mu.Lock()
	wasPaused := isBudgetPausedMeta(s.Meta)
	s.Meta.Delete("budget_pause")
	m.saveLocked(s)
	m.mu.Unlock()
	if wasPaused {
		if strings.TrimSpace(note) != "" {
			m.appendEvent(s, "stdout", strings.TrimSpace(note), "system")
		}
		m.notify(s, EventSessionUpdated)
	}
	return wasPaused
}

// ResumeAfterBudgetOverride clears the budget pause on session id and kicks any
// queued steer/turn asynchronously if the session is idle/stopped.
func (m *Manager) ResumeAfterBudgetOverride(id, note string) bool {
	cleared := m.ClearBudgetPause(id, note)
	if !cleared {
		return false
	}
	s, err := m.Get(id)
	if err != nil || s == nil {
		return true
	}
	go m.runQueuedTurn(s)
	return true
}

func (m *Manager) buildPreTurnReq(s *Session, actor, action string) PreTurnRequest {
	req := PreTurnRequest{Actor: strings.TrimSpace(actor), Action: action}
	if s == nil {
		return req
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	req.SessionID = s.ID
	if proj, ok := s.Meta.Value("project").(*pyjson.Object); ok && proj != nil {
		req.ProjectID = strOr(proj.Value("id"))
	}
	req.UnitUID = strOr(s.Meta.Value("task_ref"))
	req.AccountID = strOr(s.Meta.Value("model_account"))
	req.Platform = strOr(s.Meta.Value("platform"))
	req.Model = strOr(s.Meta.Value("model"))
	if req.Actor == "" {
		req.Actor = strOr(s.Meta.Value("actor"))
	}
	return req
}

// checkPreTurnBudget synchronously enforces the hard USD budget circuit breaker
// BEFORE any turn starts, continues, steers, or drains from the queue.
func (m *Manager) checkPreTurnBudget(s *Session, actor, action string) error {
	gate := m.preTurnGate()
	if gate == nil || s == nil {
		return nil
	}
	req := m.buildPreTurnReq(s, actor, action)
	denied := gate(req)
	if denied == nil {
		return nil
	}
	m.PauseForBudget(s, denied)
	msg := denied.Message
	if msg == "" {
		msg = fmt.Sprintf("USD hard budget limit reached ($%.4f / $%.4f)", denied.SpentUSD, denied.LimitUSD)
		if denied.DecisionUID != "" {
			msg += fmt.Sprintf(" — approve %s in Needs You to resume", denied.DecisionUID)
		}
	}
	return serr(msg, 402, "BUDGET_EXCEEDED")
}

// observeStreamUsage extracts reported token usage & optional native USD cost
// from a live stdout line and sends it synchronously to the registered UsageSink.
func (m *Manager) observeStreamUsage(s *Session, rawLine string) {
	sink := m.usageSink()
	if sink == nil || s == nil {
		return
	}
	text := pytext.Strip(cleanLine(rawLine))
	if text == "" || text[0] != '{' {
		return
	}
	obj, ok := jsonLineObject(text)
	if !ok || obj == nil {
		return
	}
	ev := pytext.Lower(pytext.Strip(strOr(obj.Value("event"))))
	etype := pytext.Lower(pytext.Strip(strOr(obj.Value("type"))))
	var u *pyjson.Object
	var nativeCost *float64
	var lineModel string

	switch {
	case ev == "result":
		if res, ok := obj.Value("result").(*pyjson.Object); ok && res != nil {
			if ru, ok := res.Value("usage").(*pyjson.Object); ok && ru != nil {
				u = agyUsage(ru)
			}
			lineModel = strOr(res.Value("model"))
		}
	case etype == "result":
		if stats, ok := obj.Value("stats").(*pyjson.Object); ok && stats != nil {
			u = geminiUsage(stats)
		} else {
			u = usageNumbers(obj)
		}
		nativeCost = floatPtr(obj.Value("total_cost_usd"))
		if nativeCost == nil {
			nativeCost = floatPtr(obj.Value("cost_usd"))
		}
		lineModel = strOr(obj.Value("model"))
	case etype == "turn.completed" || usageTypes[etype] || (etype == "" && obj.Has("usage")):
		u = usageNumbers(obj)
		nativeCost = floatPtr(obj.Value("total_cost_usd"))
		if nativeCost == nil {
			nativeCost = floatPtr(obj.Value("cost_usd"))
		}
		lineModel = strOr(obj.Value("model"))
	case etype == "step_finish" && obj.Has("sessionID"):
		if part, ok := obj.Value("part").(*pyjson.Object); ok && part != nil {
			u = opencodeUsage(part)
			nativeCost = floatPtr(part.Value("cost"))
			lineModel = strOr(part.Value("model"))
		}
	case etype == "status" && pytext.Lower(pytext.Strip(strOr(obj.Value("phase")))) == "step_end":
		if du, ok := obj.Value("usage").(*pyjson.Object); ok && du != nil {
			u = dshUsage(du)
		}
		lineModel = strOr(obj.Value("model"))
	default:
		return
	}
	if (u == nil || u.Len() == 0) && nativeCost == nil {
		return
	}
	var inTok, outTok, cacheRead, cacheWrite int64
	if u != nil {
		inTok, _ = pyIntValue(u.Value("input_tokens"))
		outTok, _ = pyIntValue(u.Value("output_tokens"))
		cacheRead, _ = pyIntValue(u.Value("cache_read_input_tokens"))
		if cacheRead == 0 {
			cacheRead, _ = pyIntValue(u.Value("cached_input_tokens"))
		}
		cacheWrite, _ = pyIntValue(u.Value("cache_creation_input_tokens"))
		if cacheWrite == 0 {
			cacheWrite, _ = pyIntValue(u.Value("cache_write_input_tokens"))
		}
	}
	if inTok <= 0 && outTok <= 0 && cacheRead <= 0 && cacheWrite <= 0 && (nativeCost == nil || *nativeCost <= 0) {
		return
	}
	m.mu.Lock()
	projID := ""
	if proj, ok := s.Meta.Value("project").(*pyjson.Object); ok && proj != nil {
		projID = strOr(proj.Value("id"))
	}
	unitUID := strOr(s.Meta.Value("task_ref"))
	acctID := strOr(s.Meta.Value("model_account"))
	plat := strOr(s.Meta.Value("platform"))
	model := lineModel
	if model == "" {
		model = strOr(s.Meta.Value("model"))
	}
	var lineCount int64
	if cnt, ok := s.Meta.Value("counts").(*pyjson.Object); ok && cnt != nil {
		lineCount, _ = pyIntValue(cnt.Value("lines"))
	}
	m.mu.Unlock()
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%s", s.ID, lineCount, text)))
	sink(UsageReport{
		EventKey:      "live:" + s.ID + ":" + hex.EncodeToString(sum[:12]),
		SessionID:     s.ID,
		ProjectID:     projID,
		UnitUID:       unitUID,
		AccountID:     acctID,
		Platform:      plat,
		Model:         model,
		InputTokens:   inTok,
		OutputTokens:  outTok,
		CacheRead:     cacheRead,
		CacheWrite:    cacheWrite,
		NativeCostUSD: nativeCost,
		At:            time.Now().UTC(),
	})
}

func floatPtr(v any) *float64 {
	switch x := v.(type) {
	case float64:
		if x >= 0 {
			cp := x
			return &cp
		}
	case int64:
		if x >= 0 {
			cp := float64(x)
			return &cp
		}
	case int:
		if x >= 0 {
			cp := float64(x)
			return &cp
		}
	}
	return nil
}
