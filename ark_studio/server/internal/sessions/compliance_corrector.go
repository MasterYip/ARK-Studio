// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Bounded closed-loop compliance corrector (T-0941).
// When TurnInspector classifies a finished full-access main turn as waiting
// solely due to an ARK rule drift (unpushed_question, unpushed_review, or
// announcement_only), ComplianceCorrector injects one concise (~150 token)
// corrective prompt so the session self-heals into ARK's workflow instead of
// stalling in chat. Strictly bounded by 1 nudge/turn, 2 consecutive nudges max,
// budget checks, no pending user steer, and zero interference with legitimate
// external blockers.
package sessions

import (
	"log"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

const (
	complianceCorrectionPrefix = "ARK COMPLIANCE CORRECTION"
	maxConsecutiveCompliance   = 2
)

func normalizeViolationKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "unpushed_question":
		return "unpushed_question"
	case "unpushed_review":
		return "unpushed_review"
	case "announcement_only":
		return "announcement_only"
	case "legitimate_blocker":
		return "legitimate_blocker"
	default:
		return ""
	}
}

func isCorrectableViolation(kind string) bool {
	switch normalizeViolationKind(kind) {
	case "unpushed_question", "unpushed_review", "announcement_only":
		return true
	default:
		return false
	}
}

func buildCompliancePrompt(kind, reason string, questions []string) string {
	kind = normalizeViolationKind(kind)
	var b strings.Builder
	b.WriteString(complianceCorrectionPrefix)
	b.WriteString(" (added by ARK, not typed by the person; violation=")
	b.WriteString(kind)
	b.WriteString("):\n")
	if reason != "" {
		b.WriteString("Turn inspection detected: ")
		b.WriteString(limit(reason, 200))
		b.WriteString("\n")
	}
	switch kind {
	case "unpushed_question":
		b.WriteString("Do not leave open questions only in chat. Push them to ARK Home Needs-you via `ark_ask` (or `POST $ARK_URL/api/agent/v1/ask`) with 2-4 clear options and a recommendation, linked `part_of` your active task/topic carrying its `branch:` tags, then wait for the ARK decision.")
	case "unpushed_review":
		b.WriteString("Do not ask for plan approval or deliverable acceptance only in chat. Record/update your ARK task & deliverables and submit them for review via `ark_review_submit` (or `POST $ARK_URL/api/agent/v1/reviews` for 2+ units / `POST $ARK_URL/api/agent/v1/units/<UID>` with `status: \"review\"`, `review_kind`, and an anchored `review_note`).")
	case "announcement_only":
		b.WriteString("Do not stop after merely announcing next steps or asking unnecessary chat permission. Either execute the already-approved work directly and verify it, OR if plan approval / a design decision is genuinely required, formally push it to ARK (`ark_review_submit` / `ark_ask`).")
	}
	if len(questions) > 0 {
		b.WriteString("\nUncovered item(s): ")
		maxQ := min(len(questions), 2)
		for i := 0; i < maxQ; i++ {
			if i > 0 {
				b.WriteString(" | ")
			}
			b.WriteString(limit(strings.TrimSpace(questions[i]), 120))
		}
	}
	return b.String()
}

func hasQueuedSteerLocked(s *Session) bool {
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if strOr(e.Value("status")) == "queued" {
			return true
		}
	}
	return false
}

// maybeAutoCorrectCompliance evaluates all safety/anti-loop guardrails and, if
// eligible, injects one bounded corrective prompt into the session.
func (m *Manager) maybeAutoCorrectCompliance(s *Session, in TurnInspectInput, turnAt string, res *TurnInspectResult) bool {
	if m == nil || s == nil || res == nil {
		return false
	}
	kind := normalizeViolationKind(res.ViolationKind)
	if !isCorrectableViolation(kind) {
		return false
	}

	m.mu.Lock()
	cur := m.sessions[in.SessionID]
	if cur == nil || cur != s || !isMainSessionMeta(cur.Meta) || isManuallyStoppedMeta(cur.Meta) {
		m.mu.Unlock()
		return false
	}
	// Opt-out guard: default enabled unless explicitly set to false.
	if v := cur.Meta.Value("compliance_auto_correct"); v != nil && !pyjson.Truthy(v) {
		m.mu.Unlock()
		return false
	}
	// Access mode guard: never auto-correct read-only / plan-only sessions.
	if strOr(cur.Meta.Value("access_mode")) != "full_access" {
		m.mu.Unlock()
		return false
	}
	// Setup / device-setup modes are excluded.
	mode := strings.ToLower(strOr(cur.Meta.Value("mode")))
	if mode == "setup" || mode == "device_setup" {
		m.mu.Unlock()
		return false
	}
	// Never race with pending user steers or queued follow-ups; remember to
	// re-check once steers drain instead of silently dropping the violation.
	if hasPendingUserSteerLocked(cur) || hasQueuedSteerLocked(cur) {
		st := contextStateLocked(cur)
		st.Set("compliance_recheck_pending", true)
		m.saveLocked(cur)
		m.mu.Unlock()
		return false
	}
	te, ok := cur.Meta.Value("turn_end").(*pyjson.Object)
	if !ok || strOr(te.Value("at")) != turnAt || strOr(te.Value("outcome")) != "waiting" {
		m.mu.Unlock()
		return false
	}
	st := contextStateLocked(cur)
	if strOr(st.Value("last_corrected_turn_at")) == turnAt {
		m.mu.Unlock()
		return false
	}
	consec := intOr(st.Value("consecutive_compliance_nudges"), 0)
	if consec >= maxConsecutiveCompliance {
		te.Set("compliance_escalated", true)
		m.saveLocked(cur)
		m.mu.Unlock()
		return false
	}
	activeWaiting := pyjson.Truthy(cur.Meta.Value("stream_input")) && cur.Meta.Value("turn_state") == "waiting"
	deliverHook := m.ComplianceDeliver
	coveredCheck := m.ComplianceCoveredCheck
	turnHooks := m.TurnHooks
	projectID := in.ProjectID
	if projectID == "" {
		projectID = strOr(objOr(cur.Meta.Value("project")).Value("id"))
	}
	lastAnswer := in.LastAnswerText
	m.mu.Unlock()

	if deliverHook == nil && turnHooks == nil {
		return false
	}
	if err := m.checkPreTurnBudget(s, "", "compliance_correct"); err != nil {
		return false
	}
	if coveredCheck != nil && coveredCheck(in.SessionID, projectID, kind, turnAt, lastAnswer, res.Questions) {
		log.Printf("compliance corrector %s (%s): suppressed (already covered in ARK)", in.SessionID, kind)
		return false
	}

	prompt := buildCompliancePrompt(kind, res.Reason, res.Questions)

	// Claim this turn's correction slot atomically before delivery.
	m.mu.Lock()
	st = contextStateLocked(cur)
	if strOr(st.Value("last_corrected_turn_at")) == turnAt || intOr(st.Value("consecutive_compliance_nudges"), 0) >= maxConsecutiveCompliance {
		m.mu.Unlock()
		return false
	}
	st.Set("last_corrected_turn_at", turnAt)
	st.Set("consecutive_compliance_nudges", consec+1)
	st.Set("last_compliance_violation", kind)
	st.Delete("compliance_recheck_pending")
	if te2, ok2 := cur.Meta.Value("turn_end").(*pyjson.Object); ok2 && strOr(te2.Value("at")) == turnAt {
		te2.Set("auto_correcting", true)
		te2.Delete("compliance_escalated")
	}
	m.saveLocked(cur)
	m.mu.Unlock()

	var err error
	if deliverHook != nil {
		err = deliverHook(s, prompt)
	} else {
		h := turnHooks(s)
		if h == nil {
			err = serr("no turn hooks for compliance delivery", 503, "")
		} else if activeWaiting && m.IsActive(s) {
			_, err = m.SendInjection(h, s.ID, prompt)
		} else if !m.IsActive(s) && m.Resumable(s) {
			_, err = m.ContinueSession(h, s.ID, prompt, ContinueOptions{Resume: true})
		} else {
			return false
		}
	}
	if err != nil {
		log.Printf("compliance corrector %s (%s): delivery skipped/failed: %v", s.ID, kind, err)
		m.mu.Lock()
		if te2, ok2 := cur.Meta.Value("turn_end").(*pyjson.Object); ok2 && strOr(te2.Value("at")) == turnAt {
			te2.Delete("auto_correcting")
			m.saveLocked(cur)
		}
		m.mu.Unlock()
		return false
	}
	return true
}

// SetComplianceAutoCorrect toggles per-session compliance auto-correction
// (default enabled when unset).
func (m *Manager) SetComplianceAutoCorrect(id string, enabled bool) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	s.Meta.Set("compliance_auto_correct", enabled)
	s.Meta.Set("last_activity_at", NowISO())
	m.saveLocked(s)
	pub := m.publicLocked(s, true)
	m.mu.Unlock()
	go m.notify(s, EventSessionRenamed)
	return pub, nil
}

// consumeComplianceRecheck runs a deferred compliance check once pending user
// steers and queued follow-ups have drained. It clears compliance_recheck_pending
// up front so it can never loop.
func (m *Manager) consumeComplianceRecheck(s *Session) bool {
	if m == nil || s == nil {
		return false
	}
	m.mu.Lock()
	if m.isActiveLocked(s) || hasPendingUserSteerLocked(s) || hasQueuedSteerLocked(s) || isManuallyStoppedMeta(s.Meta) {
		m.mu.Unlock()
		return false
	}
	st := contextStateLocked(s)
	if !pyjson.Truthy(st.Value("compliance_recheck_pending")) {
		m.mu.Unlock()
		return false
	}
	st.Delete("compliance_recheck_pending")
	te, ok := s.Meta.Value("turn_end").(*pyjson.Object)
	var turnAt, vk, reason, outcome, by string
	var qs []string
	if ok {
		turnAt = strOr(te.Value("at"))
		vk = strOr(te.Value("violation_kind"))
		reason = strOr(te.Value("reason"))
		outcome = strOr(te.Value("outcome"))
		by = strOr(te.Value("inspected_by"))
		qs = stringsOf(te.Value("questions"))
	}
	m.saveLocked(s)
	m.mu.Unlock()

	if !ok || by != "assistant" || outcome != "waiting" || !isCorrectableViolation(vk) {
		return false
	}
	in := TurnInspectInput{
		SessionID:      s.ID,
		LastAnswerText: m.lastAssistantText(s.ID),
	}
	res := &TurnInspectResult{
		Outcome:       "waiting",
		ViolationKind: vk,
		Reason:        reason,
		Questions:     qs,
		InspectedBy:   "assistant",
	}
	return m.maybeAutoCorrectCompliance(s, in, turnAt, res)
}
