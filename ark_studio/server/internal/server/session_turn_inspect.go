// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/settings"
	"arkstudio/go/internal/sqlitedb"
)

const (
	turnInspectPatrolEvery = 5 * time.Minute
	turnInspectPatrolSpan  = 24 * time.Hour
)

// turnInspectRunner is a test seam overriding the live Assistant API call in
// inspectSessionTurn (mirrors inboxRunner in inbox_triage.go).
var turnInspectRunner func(ctx context.Context, systemPrompt, userPrompt string, cfg *pyjson.Object, maxOutput int, timeoutSecs int) (string, int64, error)

// turnInspectDetailedRunner overrides chat.CompleteJSONDetailed when set.
var turnInspectDetailedRunner func(ctx context.Context, systemPrompt, userPrompt string, cfg *pyjson.Object, maxOutput int, timeoutSecs int) (string, string, int64, error)

const turnInspectSystemPrompt = `You classify how an AI coding/research agent's latest turn ended for the human user.
Decide strictly from the user's request, the pending ARK Home "Needs you" items already pushed by/referenced in this session, any recently handled Home items already accepted/decided within the last 30m, and the agent's final reply whether the session:
- "done": the agent finished its turn normally and does NOT require a direct chat reply. This INCLUDES:
  1. Rhetorical/polite closings ("Let me know if you need anything else?", "需要其他帮助请随时告诉我？").
  2. Turns where the agent ALREADY pushed its review, plan approval, review group (RG-*), or open decision (D-*) to ARK Home "Needs you" (listed under "Pending Home Needs-you items" below), and the chat reply only summarizes or asks the user to approve/review/accept/decide those Home items without asking any separate unpushed question in chat. In this case set "detail": "covered_by_needs_you".
  3. Turns where the items submitted to ARK Home were ALREADY accepted, sent back, decided, or closed within the last 30m (listed under "Recently handled Home items" below — e.g., auto-approved by a personal assistant or accepted by the user right before inspection). Those are NOT "unpushed_review" / "unpushed_question"; set "detail": "covered_by_needs_you".
  4. Settings › Setup proposed-layer confirmations: these live outside ARK Home NeedsCards and cannot be submitted via ark_review_submit, so NEVER classify them as "unpushed_review".
  IMPORTANT: Strictly compare each Pending/Recently handled Home item's review_kind (approval vs acceptance), title, and timestamp against the agent's latest reply. Do NOT mark brand-new plans, proposals, deliverables, or decisions left in chat as "covered_by_needs_you" just because an older unrelated open card exists for this session.
- "waiting": the agent explicitly asks the user one or more concrete questions DIRECTLY in chat, or requests an approval/confirmation/choice that has NOT been pushed to ARK Home "Needs you" (i.e. missing from both Pending Home Needs-you items and Recently handled Home items, or only an older unrelated card exists). Put ONLY the uncovered chat questions/approvals into "questions" (do not repeat items already on Home).
- "blocked": the agent could not proceed because it hit a blocker requiring direct user action in chat (missing credentials, permissions, CAPTCHA, external resource) not already represented as an open Home Needs-you item.
- "error": the reply indicates an unhandled runtime/API/tool failure that aborted the turn without completing the work.

When status is "waiting" or "blocked", also classify "violation_kind":
- "unpushed_question": agent asked a design/scope/preference question only in chat instead of creating an ARK Decision unit (POST /api/agent/v1/ask). Do NOT use this for items already present in Pending Home or Recently handled Home items.
- "unpushed_review": agent wrote a plan or finished deliverable only in chat and asked for approval/acceptance instead of submitting status=review / review group in ARK. Do NOT use this for items already present in Pending Home or Recently handled Home items, or for Settings › Setup proposed-layer confirmations.
- "announcement_only": agent only announced what it plans to do or asked unnecessary permission ("Shall I proceed?") instead of executing or pushing a formal review.
- "legitimate_blocker": real external blocker (missing credentials, CAPTCHA, hardware access, broken external API) that cannot be resolved by pushing an ARK unit.

Reply with ONE compact JSON object and nothing else:
{"status":"done"|"waiting"|"blocked"|"error","detail":"optional short tag such as covered_by_needs_you","violation_kind":"unpushed_question"|"unpushed_review"|"announcement_only"|"legitimate_blocker"|"","reason":"concise one-line summary in the same language as the agent reply","questions":["up to 5 short concrete uncovered questions/action items when status is waiting or blocked, else empty array"]}`

func (a *App) turnInspectBudget(ctx context.Context, owner string) settings.AssistantTaskBudgetSpec {
	if a != nil && a.Org != nil && strings.TrimSpace(owner) != "" {
		if profile, err := a.Org.Profile(ctx, owner); err == nil && profile != nil {
			if prefs, ok := profile.Value("prefs").(*pyjson.Object); ok {
				return settings.ResolveAssistantTaskBudgetFromPrefs(prefs)
			}
		}
	}
	return settings.ResolveAssistantTaskBudget("")
}

func tailRunesLimit(text string, maxRunes int) string {
	text = strings.TrimSpace(text)
	if maxRunes <= 0 || utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	r := []rune(text)
	return string(r[len(r)-maxRunes:])
}

func (a *App) turnInspectModelConfig(ctx context.Context, projectID, owner string) *pyjson.Object {
	if a == nil || a.Org == nil {
		return nil
	}
	global, err := assistcfg.Load()
	if err != nil {
		return nil
	}
	var summary *pyjson.Object
	if projectID != "" && a.Projects != nil {
		if p, err := (&reqCtx{app: a, ctx: ctx}).projectByID(projectID); err == nil && p != nil {
			if s, err := p.Summary(); err == nil {
				summary = s
			}
		}
	}
	cfg, err := a.Org.ResolveAssistant(ctx, summary, owner, global)
	if err != nil {
		return nil
	}
	return cfg
}

func classifyTurnInspectFailure(raw, finishReason string, err error) string {
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "timeout"
		}
		low := strings.ToLower(err.Error())
		if strings.Contains(low, "timed out") || strings.Contains(low, "deadline exceeded") {
			return "timeout"
		}
		return "api_error"
	}
	if strings.EqualFold(strings.TrimSpace(finishReason), "length") {
		return "truncated_length"
	}
	if strings.TrimSpace(raw) == "" {
		return "empty_content"
	}
	if extractFirstJSONObject(raw) == "" {
		return "no_json"
	}
	return "parse_error"
}

// inspectSessionTurn is wired into Sessions.TurnInspector. It inspects a
// finished main conversation turn via the configured ARK Assistant API using
// the session owner's prefs.assistant_task_budget (default: unlimited).
func (a *App) inspectSessionTurn(ctx context.Context, in sessions.TurnInspectInput) (*sessions.TurnInspectResult, error) {
	runner := turnInspectRunner
	detailed := turnInspectDetailedRunner
	if runner == nil && detailed == nil && flag.Lookup("test.v") != nil {
		// Tests never hit live external LLM APIs unless a test runner is injected.
		return nil, nil
	}
	cfg := a.turnInspectModelConfig(ctx, in.ProjectID, in.Owner)
	if runner == nil && detailed == nil && (cfg == nil || !pyjson.Truthy(cfg.Value("api_key"))) {
		return nil, nil
	}

	budget := a.turnInspectBudget(ctx, in.Owner)
	in.LastAnswerText = tailRunesLimit(in.LastAnswerText, budget.AnswerRunes)

	if len(in.PendingHomeItems) == 0 && in.ProjectID != "" {
		in.PendingHomeItems = a.sessionPendingHomeItems(ctx, in.ProjectID, in.SessionID, in.LastAnswerText)
	}
	if len(in.RecentHandledItems) == 0 && in.ProjectID != "" {
		in.RecentHandledItems = a.sessionRecentHandledHomeItems(ctx, in.ProjectID, in.SessionID, in.TurnAt, in.LastAnswerText)
	}
	userPrompt := buildTurnInspectPrompt(in)

	var (
		raw          string
		finishReason string
		tokens       int64
		err          error
	)
	switch {
	case detailed != nil:
		raw, finishReason, tokens, err = detailed(ctx, turnInspectSystemPrompt, userPrompt, cfg, budget.MaxOutput, budget.TimeoutSecs)
	case runner != nil:
		raw, tokens, err = runner(ctx, turnInspectSystemPrompt, userPrompt, cfg, budget.MaxOutput, budget.TimeoutSecs)
	default:
		raw, finishReason, tokens, err = chat.CompleteJSONDetailed(ctx, turnInspectSystemPrompt, userPrompt, cfg, budget.MaxOutput, budget.TimeoutSecs)
	}
	model := ""
	if cfg != nil {
		model = pyjson.Str(cfg.Value("model"))
	}
	if err != nil {
		bucket := classifyTurnInspectFailure(raw, finishReason, err)
		log.Printf("session turn inspect %s: reason=%s finish_reason=%s model=%s max_output=%d tokens=%d", in.SessionID, bucket, finishReason, model, budget.MaxOutput, tokens)
		return nil, fmt.Errorf("turn inspect %s: %w", bucket, err)
	}
	res, perr := parseTurnInspectJSON(raw, in.LastAnswerText)
	if perr != nil {
		bucket := classifyTurnInspectFailure(raw, finishReason, nil)
		log.Printf("session turn inspect %s: reason=%s finish_reason=%s model=%s max_output=%d tokens=%d", in.SessionID, bucket, finishReason, model, budget.MaxOutput, tokens)
		return nil, fmt.Errorf("turn inspect %s: %w", bucket, perr)
	}
	if res.Outcome == "done" && in.AccessMode == "full_access" && len(in.EditedCodeFiles) > 0 {
		if !a.sessionHasApprovalRecord(ctx, in.ProjectID, in.SessionID, in.TaskRef, in.PendingHomeItems, in.LastUserText) {
			res.RuleWarning = "edit_without_approval"
		}
	}
	return res, nil
}

// sessionHasApprovalRecord conservatively checks whether a full-access session
// that edited source code has an approval record (open or historical) or an
// explicit user exemption before flagging edit_without_approval.
func (a *App) sessionHasApprovalRecord(ctx context.Context, projectID, sessionID, taskRef string, pending []sessions.PendingHomeItem, lastUserText string) bool {
	for _, it := range pending {
		if it.Kind == "review" || it.Kind == "review_group" || it.Kind == "auto_group" {
			if it.BySession || it.ReviewKind == "approval" {
				return true
			}
		}
	}
	lowUser := strings.ToLower(lastUserText)
	for _, kw := range []string{"approved", "lgtm", "go ahead", "direct fix", "no approval needed", "已批准", "审批通过", "不用提审", "直接改", "无需审批"} {
		if strings.Contains(lowUser, kw) {
			return true
		}
	}
	if a == nil || a.Projects == nil || projectID == "" {
		return false
	}
	p, err := (&reqCtx{app: a, ctx: ctx}).projectByID(projectID)
	if err != nil || p == nil || p.Store == nil {
		return false
	}
	found := false
	_ = p.Store.DB.Read(ctx, func(q sqlitedb.Querier) error {
		if sessionID != "" {
			var n int64
			if err := q.QueryRowContext(ctx,
				`SELECT COUNT(1) FROM activity a WHERE json_extract(a.detail_json, '$.session') = ? AND (json_extract(a.detail_json, '$.review_kind') = 'approval' OR json_extract(a.detail_json, '$.status.to') = 'review' OR EXISTS (SELECT 1 FROM review_rounds r WHERE r.unit_id = a.unit_id AND r.kind = 'approval'))`,
				sessionID,
			).Scan(&n); err == nil && n > 0 {
				found = true
				return nil
			}
		}
		if taskRef != "" {
			var n int64
			if err := q.QueryRowContext(ctx,
				`SELECT COUNT(1) FROM review_rounds r JOIN units u ON u.id = r.unit_id WHERE u.uid = ? AND r.kind = 'approval'`,
				taskRef,
			).Scan(&n); err == nil && n > 0 {
				found = true
				return nil
			}
		}
		return nil
	})
	return found
}

func (c *reqCtx) sessionsPatchCompliance(id string, body *pyjson.Object) (bool, error) {
	v, ok := body.Get("compliance_auto_correct")
	if !ok {
		return false, nil
	}
	s, err := c.app.Sessions.SetComplianceAutoCorrect(id, pyjson.Truthy(v))
	if err != nil {
		return true, err
	}
	c.ok(pyjson.NewObject("session", s, "updated", true))
	return true, nil
}

func buildTurnInspectPrompt(in sessions.TurnInspectInput) string {
	var sb strings.Builder
	if in.Title != "" {
		sb.WriteString("Session title: ")
		sb.WriteString(in.Title)
		sb.WriteString("\n")
	}
	if in.LastUserText != "" {
		sb.WriteString("Latest user request:\n")
		sb.WriteString(in.LastUserText)
		sb.WriteString("\n\n")
	}
	if len(in.PendingHomeItems) > 0 {
		sb.WriteString("Pending Home Needs-you items already pushed for this session/reply:\n")
		for _, it := range in.PendingHomeItems {
			sb.WriteString("- [")
			sb.WriteString(it.Kind)
			if it.ReviewKind != "" {
				sb.WriteString("/")
				sb.WriteString(it.ReviewKind)
			}
			sb.WriteString("] ")
			sb.WriteString(it.Ref)
			if it.Title != "" {
				sb.WriteString(": ")
				sb.WriteString(it.Title)
			}
			if it.BySession {
				sb.WriteString(" (pushed by this session)")
			}
			if it.Since != "" {
				sb.WriteString(" [since ")
				sb.WriteString(it.Since)
				sb.WriteString("]")
			}
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}
	if len(in.RecentHandledItems) > 0 {
		sb.WriteString("Recently handled Home items (already accepted/decided within the last 30m):\n")
		for _, it := range in.RecentHandledItems {
			sb.WriteString("- [")
			sb.WriteString(it.Kind)
			if it.ReviewKind != "" {
				sb.WriteString("/")
				sb.WriteString(it.ReviewKind)
			}
			sb.WriteString("] ")
			sb.WriteString(it.Ref)
			if it.Title != "" {
				sb.WriteString(": ")
				sb.WriteString(it.Title)
			}
			outcome := it.Outcome
			if outcome == "" {
				outcome = "handled"
			}
			sb.WriteString(" (recently ")
			sb.WriteString(outcome)
			if it.By != "" {
				sb.WriteString(" by ")
				sb.WriteString(it.By)
			}
			if it.BySession {
				sb.WriteString(", initiated by this session")
			}
			sb.WriteString(")")
			if it.Since != "" {
				sb.WriteString(" [at ")
				sb.WriteString(it.Since)
				sb.WriteString("]")
			}
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}
	sb.WriteString("Agent's final reply (tail):\n")
	sb.WriteString(in.LastAnswerText)
	return sb.String()
}

type turnInspectPayload struct {
	Status        string   `json:"status"`
	Outcome       string   `json:"outcome"`
	Detail        string   `json:"detail"`
	ViolationKind string   `json:"violation_kind"`
	Reason        string   `json:"reason"`
	Questions     []string `json:"questions"`
	Decisions     []string `json:"decisions"`
}

var fallbackReviewRequestRe = regexp.MustCompile(`\b(?:approve|plan approval|awaiting approval|waiting for approval|pending approval|needs? approval|request(?:ing)? approval|for(?: your)? approval|please approve|submit(?:ting)?\s+(?:the\s+|this\s+|a\s+)?(?:plan|review|for review|to review|to ark)|ready for (?:review|acceptance)|(?:awaiting|waiting for|pending|needs?|please)\s+(?:review|acceptance)|for(?: your)? review)\b`)

func classifyFallbackViolation(reason string, questions []string, answerText string) string {
	combined := strings.ToLower(strings.TrimSpace(reason + "\n" + strings.Join(questions, "\n")))
	if combined == "" {
		combined = strings.ToLower(tailRunesLimit(answerText, 400))
	}
	if fallbackReviewRequestRe.MatchString(combined) {
		return "unpushed_review"
	}
	for _, kw := range []string{
		"请审批", "等待审批", "待审批", "需要审批", "请求审批", "审批方案", "审批计划", "确认计划", "确认方案",
		"请审阅", "待审阅", "等待审阅",
		"请验收", "等待验收", "待验收", "需要验收",
		"提审", "提交审阅", "提交审批", "提交验收", "是否通过", "是否批准",
	} {
		if strings.Contains(combined, kw) {
			return "unpushed_review"
		}
	}
	for _, kw := range []string{"decision", "question", "choice", "choose", "option", "which ", "决策", "选择", "选", "?", "？"} {
		if strings.Contains(combined, kw) {
			return "unpushed_question"
		}
	}
	return ""
}

func parseTurnInspectJSON(raw, answerText string) (*sessions.TurnInspectResult, error) {
	blob := extractFirstJSONObject(raw)
	if blob == "" {
		return nil, errors.New("assistant inspector returned no JSON object")
	}
	var p turnInspectPayload
	if err := json.Unmarshal([]byte(blob), &p); err != nil {
		return nil, fmt.Errorf("parse inspector JSON: %w", err)
	}
	status := strings.ToLower(strings.TrimSpace(p.Status))
	if status == "" {
		status = strings.ToLower(strings.TrimSpace(p.Outcome))
	}
	res := &sessions.TurnInspectResult{
		Detail:        strings.TrimSpace(p.Detail),
		ViolationKind: strings.TrimSpace(p.ViolationKind),
		Reason:        strings.TrimSpace(p.Reason),
		Questions:     p.Questions,
		Decisions:     append(p.Decisions, sessions.ExtractDecisionUIDs(answerText)...),
		InspectedBy:   "assistant",
	}
	switch status {
	case "done", "completed", "normal", "finished":
		res.Outcome = "done"
		res.Questions = nil
		res.Decisions = nil
	case "waiting", "waiting_for_user", "needs_reply", "asking":
		res.Outcome = "waiting"
		if res.ViolationKind == "" {
			res.ViolationKind = classifyFallbackViolation(res.Reason, res.Questions, answerText)
		}
	case "blocked":
		res.Outcome = "waiting"
		res.Detail = "blocked"
		if res.ViolationKind == "" {
			res.ViolationKind = classifyFallbackViolation(res.Reason, res.Questions, answerText)
		}
	case "error", "failed":
		res.Outcome = "error"
		res.Questions = nil
		res.Decisions = nil
	default:
		return nil, fmt.Errorf("unknown inspector status %q", status)
	}
	return res, nil
}

func extractFirstJSONObject(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return ""
	}
	depth := 0
	inStr := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inStr {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}

// startTurnInspectPatrol launches a lightweight periodic patrol that upgrades
// any recent finished main sessions still on regex fallback (e.g. after the
// Assistant API was configured or recovered from a transient outage).
func (a *App) startTurnInspectPatrol() {
	if a == nil || a.Sessions == nil || flag.Lookup("test.v") != nil {
		return
	}
	go func() {
		ticker := time.NewTicker(turnInspectPatrolEvery)
		defer ticker.Stop()
		for range ticker.C {
			if a.Sessions == nil {
				return
			}
			a.Sessions.PatrolTurnEnds(turnInspectPatrolSpan, time.Now())
		}
	}()
}
