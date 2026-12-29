// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Persistent cross-harness context lifecycle controller (T-0941).
// Stores anchor & compaction state in `s.Meta["context_state"]` so server
// restarts (`relay.go:reattach`), compactions, harness switches, and forks all
// share one consistent, low-bloat (~500-900 B) re-anchoring policy.
package sessions

import (
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const (
	// Rules larger than this threshold are distilled into a compact invariant
	// reminder so per-turn/re-anchor messages stay ~700-1100 B instead of 16 KB.
	compactRulesThresholdBytes = 1800
	periodicAnchorTurnInterval = 6
	periodicAnchorIdleMinutes  = 15
)

// contextStateLocked returns (or initializes) `s.Meta["context_state"]`. Caller holds m.mu.
func contextStateLocked(s *Session) *pyjson.Object {
	if s == nil || s.Meta == nil {
		return pyjson.NewObject()
	}
	if st, ok := s.Meta.Value("context_state").(*pyjson.Object); ok && st != nil {
		return st
	}
	st := pyjson.NewObject(
		"turns_since_anchor", int64(0),
		"compaction_count", int64(0),
		"last_input_tokens", int64(0),
		"consecutive_compliance_nudges", int64(0),
	)
	s.Meta.Set("context_state", st)
	return st
}

// compactRulesText distills verbose (~16 KB) production CoreRules into a compact
// ~800 B invariant block while preserving short (<1800 B) rules verbatim for
// custom rules and deterministic tests.
func compactRulesText(rules, version string) string {
	rules = strings.TrimSpace(rules)
	if rules == "" || len(rules) <= compactRulesThresholdBytes {
		return rules
	}
	var b strings.Builder
	if version != "" {
		b.WriteString("CORE RULES (rules ")
		b.WriteString(version)
		b.WriteString(", compact anchor): they hold for this whole conversation, also after compaction.\n")
	} else {
		b.WriteString("CORE RULES (compact anchor): they hold for this whole conversation, also after compaction.\n")
	}
	b.WriteString("- C1/C7: Read GET /api/agent/v1/context, /setup, /updates (and working-mode-core.md) before first write; check /updates before final reply.\n")
	b.WriteString("- C2/C3/C4: One request = one task unit linked part_of its topic/parent carrying branch: tags; log progress in body (not comments); store results as artifact/experiment units.\n")
	b.WriteString("- C5/P1/P6: Submit plan approval (status=review, review_kind=approval, anchored review_note) before editing code; submit 2+ deliverables in ONE review group (POST /api/agent/v1/reviews); never set a review unit to done yourself.\n")
	b.WriteString("- C10/C12/C13: Put task files in task_folder; ask open questions via Decision units (POST /api/agent/v1/ask), not only in chat; release checkouts and update presence.\n")
	b.WriteString("- Prefer ark_* MCP tools when attached; full rules: GET /api/agent/v1/rules (or ark_rules_read).")
	return b.String()
}

// buildCompactAnchor produces the compact (~500-900 B) event-driven rules anchor
// for any harness. For default-reminder harnesses (Antigravity/Gemini/DSH) it
// shares the exact `ARK RULES REMINDER` header contract.
func (m *Manager) buildCompactAnchor(h *Hooks, s *Session, preset, projectRef *pyjson.Object, actor, reason string) string {
	if h == nil || h.CoreRules == nil || pyjson.Truthy(preset.Value("demo")) {
		return ""
	}
	m.mu.Lock()
	on := true
	if s != nil && s.Meta != nil {
		if v := s.Meta.Value("rules_reminder"); v != nil {
			on = pyjson.Truthy(v)
		}
	}
	m.mu.Unlock()
	if !on {
		return ""
	}
	pid := strOr(projectRef.Value("id"))
	rawRules := strings.TrimSpace(h.CoreRules(pid, actor))
	if rawRules == "" {
		return ""
	}
	version := ""
	if h.CoreRulesVersion != nil {
		version = strings.TrimSpace(h.CoreRulesVersion(pid, actor))
	}
	head := "ARK RULES REMINDER"
	if version != "" {
		head += " (rules " + version + ")"
	}
	head += ", project " + strOr(projectRef.Value("name")) + " (" + pid + "), session " + s.ID
	if reason != "" {
		head += " [re-anchor: " + reason + "]"
	}
	head += ": added by ARK, not typed by the person.  The rules hold for the whole conversation, also after a compaction."
	if anc := m.sessionAncestrySummary(s); anc != "" {
		head += "\n- Goal ancestry: " + anc
	}
	return head + "\n" + compactRulesText(rawRules, version)
}

// recordCompactionLocked records a detected compaction signal and arms a
// post-compaction re-anchor for the next turn on any harness. Caller holds m.mu.
func (m *Manager) recordCompactionLocked(s *Session, sig CompactionSignal) {
	if s == nil || s.Meta == nil {
		return
	}
	st := contextStateLocked(s)
	st.Set("compaction_count", intOr(st.Value("compaction_count"), 0)+1)
	st.Set("last_compaction_at", NowISO())
	st.Set("last_compaction_source", sig.Source)
	st.Set("pending_anchor_reason", "compaction")
	if sig.PostTokens > 0 {
		st.Set("last_input_tokens", sig.PostTokens)
	}
}

// armContextAnchorLocked arms an explicit event-driven re-anchor reason. Caller holds m.mu.
func armContextAnchorLocked(s *Session, reason string) {
	if s == nil || s.Meta == nil || reason == "" {
		return
	}
	st := contextStateLocked(s)
	st.Set("pending_anchor_reason", reason)
}

// observeContextStreamLine runs the harness driver's compaction detector on one
// raw stdout line and updates persistent context_state if compaction occurred.
func (m *Manager) observeContextStreamLine(s *Session, line string) {
	if s == nil || strings.TrimSpace(line) == "" {
		return
	}
	m.mu.Lock()
	platform := strOr(s.Meta.Value("platform"))
	isACP := agyACPStateLocked(s) != nil
	st := contextStateLocked(s)
	prevTokens := intOr(st.Value("last_input_tokens"), 0)
	m.mu.Unlock()

	drv := DriverForMode(platform, isACP)
	if sig, ok := drv.DetectCompaction(line, prevTokens); ok {
		m.mu.Lock()
		m.recordCompactionLocked(s, sig)
		m.saveLocked(s)
		m.mu.Unlock()
		return
	}
	// Track input token high-water mark for token-drop compaction detection.
	if obj, ok := jsonLineObject(line); ok {
		usage := objOr(obj.Value("usage"))
		if usage == nil {
			if msg := objOr(obj.Value("message")); msg != nil {
				usage = objOr(msg.Value("usage"))
			}
		}
		if usage != nil {
			cur := intOr(usage.Value("input_tokens"), 0) + intOr(usage.Value("cache_read_input_tokens"), 0)
			if cur <= 0 {
				cur = intOr(usage.Value("prompt_tokens"), 0)
			}
			if cur > 0 {
				m.mu.Lock()
				contextStateLocked(s).Set("last_input_tokens", cur)
				m.mu.Unlock()
			}
		}
	}
}

// prepareTurnAnchorLocked decides whether to inject a compact rules anchor for
// the upcoming turn, updates context_state counters, and returns the decorated
// prompt text. Caller holds m.mu.
func prepareTurnAnchorLocked(s *Session, platformID string, isACP bool, promptsSent, rulesFrom int, steering bool, reminderText, fallbackPreamble, rulesVersion, text string) (string, bool) {
	drv := DriverForMode(platformID, isACP)
	caps := drv.Capabilities()
	st := contextStateLocked(s)
	on := true
	if v := s.Meta.Value("rules_reminder"); v != nil {
		on = pyjson.Truthy(v)
	}
	reason := strOr(st.Value("pending_anchor_reason"))
	if reason == "" && rulesVersion != "" {
		if prev := strOr(st.Value("last_rules_version")); prev != "" && prev != rulesVersion {
			reason = "rules_changed"
		}
	}
	turnsSince := intOr(st.Value("turns_since_anchor"), 0)
	if reason == "" && !caps.DefaultTurnReminder && promptsSent >= 1 {
		if turnsSince >= periodicAnchorTurnInterval {
			reason = "periodic"
		} else if lastAt := strOr(st.Value("last_anchor_at")); lastAt != "" {
			if ts, err := time.Parse(time.RFC3339, lastAt); err == nil && time.Since(ts) >= periodicAnchorIdleMinutes*time.Minute {
				reason = "idle_refresh"
			}
		}
	}
	out, injected := drv.DecorateTurnInput(TurnContext{
		TurnNumber:       int(intOr(s.Meta.Value("turn"), 1)),
		PromptsSent:      promptsSent,
		RulesFrom:        rulesFrom,
		Steering:         steering,
		PendingReason:    reason,
		ReminderEnabled:  on,
		CompactReminder:  reminderText,
		FallbackPreamble: fallbackPreamble,
	}, text)
	if !steering && pytext.Strip(text) != "" {
		if injected {
			st.Set("turns_since_anchor", int64(0))
			st.Set("last_anchor_at", NowISO())
			st.Delete("pending_anchor_reason")
			if rulesVersion != "" {
				st.Set("last_rules_version", rulesVersion)
			}
		} else {
			st.Set("turns_since_anchor", turnsSince+1)
			if rulesVersion != "" && strOr(st.Value("last_rules_version")) == "" {
				st.Set("last_rules_version", rulesVersion)
			}
		}
	}
	return out, injected
}

// restoreContextAfterReattach rebuilds in-memory rules reminders for relayed
// long-lived processes (Antigravity ACP, DSH stream, etc.) after server restart.
func (m *Manager) restoreContextAfterReattach(s *Session) {
	if s == nil {
		return
	}
	m.mu.Lock()
	platformID := strOr(s.Meta.Value("platform"))
	actor := strOr(s.Meta.Value("owner"))
	isACP := agyACPStateLocked(s) != nil
	isDSH := isDSHStreamLocked(s) || pyjson.Truthy(s.Meta.Value("dsh_stream"))
	m.mu.Unlock()

	if m.TurnHooks == nil {
		return
	}
	h := m.TurnHooks(s)
	if h == nil || h.CoreRules == nil || h.Project == nil {
		return
	}
	projRef, err := h.Project()
	if err != nil || projRef == nil {
		return
	}
	preset := pyjson.NewObject("id", platformID)
	rem := m.buildCompactAnchor(h, s, preset, projRef, actor, "")
	if rem == "" {
		return
	}
	m.mu.Lock()
	if isACP {
		s.agyRulesReminder = rem
	}
	if isDSH {
		s.dsh.rulesReminder = rem
	}
	armContextAnchorLocked(s, "reattach")
	m.saveLocked(s)
	m.mu.Unlock()
}

// needsEventAnchorLocked reports whether a non-DefaultTurnReminder harness
// (such as Claude stream-json or Codex app-server) currently has an armed
// event-driven anchor (compaction, reattach, switch, fork, periodic, or idle).
// Caller holds m.mu.
func needsEventAnchorLocked(s *Session, platformID string, isACP bool) bool {
	if s == nil || s.Meta == nil {
		return false
	}
	if v := s.Meta.Value("rules_reminder"); v != nil && !pyjson.Truthy(v) {
		return false
	}
	st := contextStateLocked(s)
	if strOr(st.Value("pending_anchor_reason")) != "" {
		return true
	}
	drv := DriverForMode(platformID, isACP)
	if drv.Capabilities().DefaultTurnReminder {
		return true
	}
	if intOr(st.Value("turns_since_anchor"), 0) >= periodicAnchorTurnInterval {
		return true
	}
	if lastAt := strOr(st.Value("last_anchor_at")); lastAt != "" {
		if ts, err := time.Parse(time.RFC3339, lastAt); err == nil && time.Since(ts) >= periodicAnchorIdleMinutes*time.Minute {
			return true
		}
	}
	return false
}

// resolveCompactAnchor computes the compact rules anchor and current rules
// version on demand via TurnHooks (safe to call without m.mu held).
func (m *Manager) resolveCompactAnchor(s *Session) (string, string) {
	if m == nil || s == nil || m.TurnHooks == nil {
		return "", ""
	}
	h := m.TurnHooks(s)
	if h == nil || h.CoreRules == nil || h.Project == nil {
		return "", ""
	}
	projRef, err := h.Project()
	if err != nil || projRef == nil {
		return "", ""
	}
	m.mu.Lock()
	platformID := strOr(s.Meta.Value("platform"))
	actor := strOr(s.Meta.Value("owner"))
	if actor == "" {
		actor = strOr(s.Meta.Value("actor"))
	}
	reason := strOr(contextStateLocked(s).Value("pending_anchor_reason"))
	m.mu.Unlock()
	preset := pyjson.NewObject("id", platformID)
	rem := m.buildCompactAnchor(h, s, preset, projRef, actor, reason)
	ver := ""
	if h.CoreRulesVersion != nil {
		ver = strings.TrimSpace(h.CoreRulesVersion(strOr(projRef.Value("id")), actor))
	}
	return rem, ver
}

// resetComplianceNudgesLocked clears the consecutive auto-correction counter
// whenever a real human (non-compliance-correction) message starts a new turn.
// Caller holds m.mu.
func resetComplianceNudgesLocked(s *Session, text string) {
	if s == nil || s.Meta == nil {
		return
	}
	if strings.HasPrefix(strings.TrimSpace(text), complianceCorrectionPrefix) {
		return
	}
	st := contextStateLocked(s)
	if intOr(st.Value("consecutive_compliance_nudges"), 0) != 0 {
		st.Set("consecutive_compliance_nudges", int64(0))
	}
	st.Delete("compliance_recheck_pending")
	if te, ok := s.Meta.Value("turn_end").(*pyjson.Object); ok {
		te.Delete("compliance_escalated")
	}
}

// decorateAgyACPPromptLocked applies unified turn anchoring and resume-fallback
// preamble restoration for Antigravity/Generic ACP prompts. Caller holds m.mu.
func decorateAgyACPPromptLocked(s *Session, st *pyjson.Object, steering bool, text string) string {
	n := intOr(st.Value("prompts_sent"), 0)
	rulesFrom := intOr(st.Value("rules_reminder_from"), 0)
	fallbackPre := ""
	if !steering && pyjson.Truthy(st.Delete("resume_fell_back")) {
		fallbackPre = strOr(st.Delete("fallback_preamble"))
		st.Set("rules_reminder_from", int64(n+1))
	}
	platformID := strOr(s.Meta.Value("platform"))
	if platformID == "" {
		platformID = PlatformAntigravity
	}
	text, _ = prepareTurnAnchorLocked(s, platformID, true, int(n), int(rulesFrom), steering, s.agyRulesReminder, fallbackPre, "", text)
	if !steering {
		st.Set("prompts_sent", int64(n+1))
	}
	return text
}

// markAgyACPResumeFallback records that session/resume failed and fell back to
// session/new so the next prompt receives the full fallback preamble.
func (m *Manager) markAgyACPResumeFallback(s *Session) {
	m.mu.Lock()
	if st := agyACPStateLocked(s); st != nil {
		st.Set("resume_fell_back", true)
	}
	armContextAnchorLocked(s, "resume_fallback")
	m.mu.Unlock()
}

// prepareCodexTurnText resolves any armed event-driven rules anchor and resets
// compliance nudge counters before a Codex app-server turn/start.
func (m *Manager) prepareCodexTurnText(s *Session, text string) (string, *pyjson.Object, error) {
	m.mu.Lock()
	wantAnchor := needsEventAnchorLocked(s, "codex", false)
	m.mu.Unlock()
	var anchorText, anchorVer string
	if wantAnchor {
		anchorText, anchorVer = m.resolveCompactAnchor(s)
	}
	m.mu.Lock()
	st := codexStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return "", nil, serr("not a Codex app-server session", 409, "")
	}
	resetComplianceNudgesLocked(s, text)
	sendText, _ := prepareTurnAnchorLocked(s, "codex", false, int(intOr(s.Meta.Value("turn"), 1)), 1, false, anchorText, "", anchorVer, text)
	return sendText, st, nil
}

// prepareLaunchPromptAndRules computes compact rules and applies unified
// preamble / native-fork identity decoration for non-Claude launches (T-0941).
func prepareLaunchPromptAndRules(h *Hooks, s *Session, presetID string, projectRef *pyjson.Object, actor, preamble, prompt, resumeID, forkID string, firstTurn, freshProvider bool) (string, string) {
	compactRules := ""
	if h != nil && h.CoreRules != nil {
		ver := ""
		if h.CoreRulesVersion != nil {
			ver = strings.TrimSpace(h.CoreRulesVersion(strOr(projectRef.Value("id")), actor))
		}
		compactRules = compactRulesText(h.CoreRules(strOr(projectRef.Value("id")), actor), ver)
	}
	if preamble != "" && presetID != "claude" && prompt != "" {
		if resumeID == "" && forkID == "" && (firstTurn || freshProvider || DriverFor(presetID).Capabilities().SystemChannel != DeliverySystemPromptFile) {
			prompt = preamble + "\n\n---\n\n" + prompt
		} else if forkID != "" {
			forkPatch := DriverFor(presetID).RebuildAfterLifecycleEvent(
				LifecycleEvent{Kind: LifecycleNativeFork},
				ContextBundle{
					SessionID:    s.ID,
					PlatformID:   presetID,
					ProjectID:    strOr(projectRef.Value("id")),
					ProjectName:  strOr(projectRef.Value("name")),
					Preamble:     preamble,
					CompactRules: compactRules,
				},
			)
			if forkPatch.PrependPrompt != "" {
				prompt = forkPatch.PrependPrompt + "\n\n---\n\n" + prompt
			}
		}
	}
	return prompt, compactRules
}

// applyLaunchStartupContext applies the harness driver's startup context patch
// (GEMINI_SYSTEM_MD, DSH ARK_SYSTEM_PROMPT_FILE, Claude memory isolation).
func applyLaunchStartupContext(s *Session, presetID string, projectRef *pyjson.Object, workspace, preamble, compactRules, resumeID, forkID string, codexApp, agyACP bool, argv, env []string) []string {
	patch := DriverForMode(presetID, agyACP).PrepareStartupContext(ContextBundle{
		SessionID:    s.ID,
		PlatformID:   presetID,
		ProjectID:    strOr(projectRef.Value("id")),
		ProjectName:  strOr(projectRef.Value("name")),
		Workspace:    workspace,
		SessionDir:   s.Folder,
		Preamble:     preamble,
		CompactRules: compactRules,
		ResumeID:     resumeID,
		ForkID:       forkID,
		CodexApp:     codexApp,
		IsACP:        agyACP,
	}, argv, env)
	if len(patch.Env) > 0 {
		return patch.Env
	}
	return env
}
