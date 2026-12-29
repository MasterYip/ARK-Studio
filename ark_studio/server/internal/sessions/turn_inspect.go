// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const (
	turnInspectAnswerRunes = 10000
	turnInspectUserRunes   = 600
	turnInspectTimeout     = 70 * time.Second
	turnInspectMaxConc     = 2
	turnInspectCooldown    = 10 * time.Minute
)

// PendingHomeItem summarizes an open or recently-handled Needs-you card
// (review unit, review group, or decision) for the session's project.
type PendingHomeItem struct {
	Ref        string // e.g. "T-0475", "RG-84", "D-0268"
	Kind       string // "review" | "review_group" | "auto_group" | "decision"
	ReviewKind string // "approval" | "acceptance" | ""
	Title      string
	Since      string
	BySession  bool   // true when submitted/opened by this session
	Outcome    string // optional for RecentHandledItems: e.g. "accepted", "sent-back", "done", "closed"
	By         string // optional actor who accepted/decided/closed
}

// TurnInspectInput is the compact context passed to Manager.TurnInspector after
// a main conversation turn ends cleanly.
type TurnInspectInput struct {
	SessionID          string
	ProjectID          string
	Owner              string
	Title              string
	TaskRef            string
	AccessMode         string
	TurnAt             string
	LastUserText       string
	LastAnswerText     string
	TextHash           string
	RegexFallback      *Waiting
	PendingHomeItems   []PendingHomeItem
	RecentHandledItems []PendingHomeItem
	EditedCodeFiles    []string
}

// TurnInspectResult is the semantic verdict returned by Manager.TurnInspector.
// Outcome is normalized to "done", "waiting", or "error".
type TurnInspectResult struct {
	Outcome       string   // "done" | "waiting" | "error"
	Detail        string   // optional semantic detail, e.g. "blocked"
	ViolationKind string   // optional: "unpushed_question" | "unpushed_review" | "announcement_only" | "legitimate_blocker"
	RuleWarning   string   // optional Wave 2 warning badge, e.g. "edit_without_approval"
	Reason        string   // short one-line explanation
	Questions     []string // up to waitMaxItems concise questions for the person
	Decisions     []string // any D-xxxx decision uids named
	InspectedBy   string   // "assistant" (defaults to "assistant" when empty)
}

func isMainSessionMeta(meta *pyjson.Object) bool {
	if meta == nil {
		return false
	}
	return strOr(meta.Value("parent_id")) == "" || strOr(meta.Value("relation")) != ""
}

func turnTextHash(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:8])
}

func tailRunes(text string, maxRunes int) string {
	text = strings.TrimSpace(text)
	if maxRunes <= 0 || utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	r := []rune(text)
	return string(r[len(r)-maxRunes:])
}

func headRunes(text string, maxRunes int) string {
	text = strings.TrimSpace(text)
	if maxRunes <= 0 || utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	r := []rune(text)
	return string(r[:maxRunes])
}

func (m *Manager) inspectSemaphore() chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inspectSem == nil {
		m.inspectSem = make(chan struct{}, turnInspectMaxConc)
	}
	return m.inspectSem
}

// scheduleTurnInspectLocked schedules an asynchronous Assistant API inspection
// of a finished main conversation turn (caller holds m.mu). Returns true when a
// background inspection goroutine was started.
func (m *Manager) scheduleTurnInspectLocked(s *Session, lastText, turnAt string, fallback *Waiting) bool {
	if m == nil || s == nil || m.TurnInspector == nil || !isMainSessionMeta(s.Meta) {
		return false
	}
	if isManuallyStoppedMeta(s.Meta) {
		return false
	}
	answer := tailRunes(lastText, turnInspectAnswerRunes)
	if answer == "" {
		return false
	}
	hash := turnTextHash(lastText)
	if te, ok := s.Meta.Value("turn_end").(*pyjson.Object); ok {
		if strOr(te.Value("inspected_by")) == "assistant" && strOr(te.Value("text_hash")) == hash {
			return false
		}
	}
	if m.inspecting == nil {
		m.inspecting = map[string]string{}
	}
	if m.inspecting[s.ID] == hash {
		return false
	}
	if m.inspectCooldown != nil {
		if lastTry, ok := m.inspectCooldown[s.ID+":"+hash]; ok && time.Since(lastTry) < turnInspectCooldown {
			return false
		}
	}
	m.inspecting[s.ID] = hash

	in := TurnInspectInput{
		SessionID:      s.ID,
		ProjectID:      strOr(objOr(s.Meta.Value("project")).Value("id")),
		Owner:          strOr(s.Meta.Value("actor")),
		Title:          strOr(s.Meta.Value("title")),
		TaskRef:        strOr(s.Meta.Value("task_ref")),
		AccessMode:     strOr(s.Meta.Value("access_mode")),
		TurnAt:         turnAt,
		LastUserText:   headRunes(strOr(s.Meta.Value("prompt")), turnInspectUserRunes),
		LastAnswerText: answer,
		TextHash:       hash,
		RegexFallback:  fallback,
	}
	inspector := m.TurnInspector
	go m.runTurnInspect(s, in, turnAt, inspector)
	return true
}

func (m *Manager) runTurnInspect(s *Session, in TurnInspectInput, turnAt string, inspector func(context.Context, TurnInspectInput) (*TurnInspectResult, error)) {
	sem := m.inspectSemaphore()
	sem <- struct{}{}
	defer func() {
		<-sem
		m.mu.Lock()
		if m.inspecting != nil && m.inspecting[in.SessionID] == in.TextHash {
			delete(m.inspecting, in.SessionID)
		}
		m.mu.Unlock()
	}()

	// Enrich with the newest user message and edited source files from the transcript.
	if latestUser := m.lastUserText(in.SessionID); latestUser != "" {
		in.LastUserText = headRunes(latestUser, turnInspectUserRunes)
	}
	if in.AccessMode == "full_access" && len(in.EditedCodeFiles) == 0 {
		in.EditedCodeFiles = DetectTurnCodeEdits(s)
	}

	ctx, cancel := context.WithTimeout(context.Background(), turnInspectTimeout)
	defer cancel()
	res, err := inspector(ctx, in)
	if err != nil || res == nil {
		if err != nil {
			log.Printf("session turn inspect %s: fallback to regex (%v)", in.SessionID, err)
		}
		m.mu.Lock()
		if m.inspectCooldown == nil {
			m.inspectCooldown = map[string]time.Time{}
		}
		m.inspectCooldown[in.SessionID+":"+in.TextHash] = time.Now()
		if len(m.inspectCooldown) > 2048 {
			cutoff := time.Now().Add(-turnInspectCooldown)
			for k, ts := range m.inspectCooldown {
				if ts.Before(cutoff) {
					delete(m.inspectCooldown, k)
				}
			}
		}
		m.mu.Unlock()
		return
	}

	outcome := strings.ToLower(strings.TrimSpace(res.Outcome))
	switch outcome {
	case "done", "waiting", "error":
	case "blocked":
		outcome = "waiting"
		if res.Detail == "" {
			res.Detail = "blocked"
		}
	default:
		return
	}

	by := strings.TrimSpace(res.InspectedBy)
	if by == "" {
		by = "assistant"
	}

	changed := false
	m.mu.Lock()
	cur := m.sessions[in.SessionID]
	if cur != nil && cur == s && !isManuallyStoppedMeta(cur.Meta) {
		status, raw := m.displayStatus(cur.Meta)
		waitingInput := pyjson.Truthy(cur.Meta.Value("stream_input")) && cur.Meta.Value("turn_state") == "waiting"
		busy := activeStatuses[raw] && !waitingInput
		te, ok := cur.Meta.Value("turn_end").(*pyjson.Object)
		if ok && !busy && status != "errored" && strOr(te.Value("at")) == turnAt &&
			(strOr(te.Value("text_hash")) == "" || strOr(te.Value("text_hash")) == in.TextHash) {
			prevOutcome := strOr(te.Value("outcome"))
			prevReason := strOr(te.Value("reason"))
			prevWarn := strOr(te.Value("rule_warning"))
			applyTurnInspectLocked(te, outcome, res, in.LastAnswerText, by, in.TextHash)
			changed = prevOutcome != outcome || prevReason != strOr(te.Value("reason")) || prevWarn != strOr(te.Value("rule_warning"))
			m.saveLocked(cur)
		}
	}
	m.mu.Unlock()

	if changed {
		m.notify(s, EventTurnEnded)
	}
	if outcome == "waiting" && by == "assistant" {
		m.maybeAutoCorrectCompliance(s, in, turnAt, res)
	}
}

func applyTurnInspectLocked(te *pyjson.Object, outcome string, res *TurnInspectResult, lastText, by, hash string) {
	reason := pytext.Strip(res.Reason)
	if i := strings.IndexByte(reason, '\n'); i >= 0 {
		reason = pytext.Strip(reason[:i])
	}
	te.Set("outcome", outcome).Set("inspected_by", by).Set("text_hash", hash).Set("checked", true)
	if res.Detail != "" {
		te.Set("detail", limit(res.Detail, 40))
	} else {
		te.Delete("detail")
	}
	if vk := normalizeViolationKind(res.ViolationKind); vk != "" {
		te.Set("violation_kind", vk)
	} else {
		te.Delete("violation_kind")
	}
	if rw := strings.TrimSpace(res.RuleWarning); rw != "" {
		te.Set("rule_warning", limit(rw, 40))
	} else {
		te.Delete("rule_warning")
	}
	switch outcome {
	case "waiting":
		var qs []string
		for _, q := range res.Questions {
			q = pytext.Strip(q)
			if q == "" {
				continue
			}
			qs = append(qs, limit(q, waitItemMax))
			if len(qs) == waitMaxItems {
				break
			}
		}
		if len(qs) == 0 && reason != "" {
			qs = []string{limit(reason, waitItemMax)}
		}
		if reason == "" && len(qs) > 0 {
			reason = qs[0]
		}
		te.Set("reason", limit(reason, turnEndReasonMax))
		te.Set("questions", strList(qs))
		ds := mergeDecisionUIDs(res.Decisions, ExtractDecisionUIDs(lastText))
		te.Set("decisions", strList(ds))
	case "error":
		if reason == "" {
			reason = "turn ended with an unhandled error"
		}
		te.Set("reason", limit(reason, turnEndReasonMax))
		te.Delete("questions")
		te.Delete("decisions")
	default: // "done"
		te.Set("reason", "")
		te.Delete("questions")
		te.Delete("decisions")
	}
}

func mergeDecisionUIDs(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]string{a, b} {
		for _, uid := range list {
			uid = strings.TrimSpace(uid)
			if uid == "" || seen[uid] || !decisionUIDRe.MatchString(uid) {
				continue
			}
			seen[uid] = true
			out = append(out, uid)
			if len(out) >= waitDecisionMax {
				return out
			}
		}
	}
	return out
}

// lastUserText reads the most recent user message from a session transcript.
func (m *Manager) lastUserText(id string) string {
	data, err := m.TranscriptPage(id, TranscriptOptions{Tail: 24})
	if err != nil || data == nil {
		return ""
	}
	items, _ := data.Value("items").([]any)
	for i := len(items) - 1; i >= 0; i-- {
		it, ok := items[i].(*pyjson.Object)
		if !ok || strOr(it.Value("type")) != "message" {
			continue
		}
		if strOr(it.Value("role")) == "user" {
			if text := strOr(it.Value("text")); text != "" {
				return text
			}
		}
	}
	return ""
}

// PatrolTurnEnds scans recent finished main sessions whose last turn has not
// yet been semantically inspected by the Assistant API (inspected_by !=
// "assistant") and schedules asynchronous inspections for them. Returns the
// number of inspections scheduled.
func (m *Manager) PatrolTurnEnds(within time.Duration, now time.Time) int {
	if m == nil || m.TurnInspector == nil {
		return 0
	}
	scheduled := 0
	for _, s := range m.all() {
		m.mu.Lock()
		if !isMainSessionMeta(s.Meta) || isManuallyStoppedMeta(s.Meta) {
			m.mu.Unlock()
			continue
		}
		status, raw := m.displayStatus(s.Meta)
		waitingInput := pyjson.Truthy(s.Meta.Value("stream_input")) && s.Meta.Value("turn_state") == "waiting"
		if (activeStatuses[raw] && !waitingInput) || status == "errored" {
			m.mu.Unlock()
			continue
		}
		te, ok := s.Meta.Value("turn_end").(*pyjson.Object)
		outcome := ""
		at := ""
		inspectedBy := ""
		if ok {
			outcome = strOr(te.Value("outcome"))
			at = strOr(te.Value("at"))
			inspectedBy = strOr(te.Value("inspected_by"))
		}
		m.mu.Unlock()

		if !ok || (outcome != "done" && outcome != "waiting") {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, at); err == nil && within > 0 && now.Sub(t) > within {
			continue
		}
		if inspectedBy == "assistant" {
			if m.consumeComplianceRecheck(s) {
				scheduled++
			}
			continue
		}
		text := m.lastAssistantText(s.ID)
		if strings.TrimSpace(text) == "" {
			continue
		}
		fb := WaitingOn(text)
		m.mu.Lock()
		if te2, ok2 := s.Meta.Value("turn_end").(*pyjson.Object); ok2 && strOr(te2.Value("at")) == at {
			if m.scheduleTurnInspectLocked(s, text, at, fb) {
				scheduled++
			}
		}
		m.mu.Unlock()
	}
	return scheduled
}
