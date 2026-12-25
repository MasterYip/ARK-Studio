// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessions"
)

const (
	turnInspectMaxOutput   = 320
	turnInspectTimeoutSecs = 15
	turnInspectPatrolEvery = 5 * time.Minute
	turnInspectPatrolSpan  = 24 * time.Hour
)

// turnInspectRunner is a test seam overriding the live Assistant API call in
// inspectSessionTurn (mirrors inboxRunner in inbox_triage.go).
var turnInspectRunner func(ctx context.Context, systemPrompt, userPrompt string, cfg *pyjson.Object, maxOutput int, timeoutSecs int) (string, int64, error)

const turnInspectSystemPrompt = `You classify how an AI coding/research agent's latest turn ended for the human user.
Decide strictly from the user's request, the pending ARK Home "Needs you" items already pushed by/referenced in this session, and the agent's final reply whether the session:
- "done": the agent finished its turn normally and does NOT require a direct chat reply. This INCLUDES:
  1. Rhetorical/polite closings ("Let me know if you need anything else?", "需要其他帮助请随时告诉我？").
  2. Turns where the agent ALREADY pushed its review, plan approval, review group (RG-*), or open decision (D-*) to ARK Home "Needs you" (listed under "Pending Home Needs-you items" below), and the chat reply only summarizes or asks the user to approve/review/accept/decide those Home items without asking any separate unpushed question in chat. In this case set "detail": "covered_by_needs_you".
- "waiting": the agent explicitly asks the user one or more concrete questions DIRECTLY in chat, or requests an approval/confirmation/choice that has NOT been pushed to ARK Home "Needs you" (i.e. missing from Pending Home Needs-you items). Put ONLY the uncovered chat questions/approvals into "questions" (do not repeat items already on Home).
- "blocked": the agent could not proceed because it hit a blocker requiring direct user action in chat (missing credentials, permissions, CAPTCHA, external resource) not already represented as an open Home Needs-you item.
- "error": the reply indicates an unhandled runtime/API/tool failure that aborted the turn without completing the work.

When status is "waiting" or "blocked", also classify "violation_kind":
- "unpushed_question": agent asked a design/scope/preference question only in chat instead of creating an ARK Decision unit (POST /api/agent/v1/ask).
- "unpushed_review": agent wrote a plan or finished deliverable only in chat and asked for approval/acceptance instead of submitting status=review / review group in ARK.
- "announcement_only": agent only announced what it plans to do or asked unnecessary permission ("Shall I proceed?") instead of executing or pushing a formal review.
- "legitimate_blocker": real external blocker (missing credentials, CAPTCHA, hardware access, broken external API) that cannot be resolved by pushing an ARK unit.

Reply with ONE compact JSON object and nothing else:
{"status":"done"|"waiting"|"blocked"|"error","detail":"optional short tag such as covered_by_needs_you","violation_kind":"unpushed_question"|"unpushed_review"|"announcement_only"|"legitimate_blocker"|"","reason":"concise one-line summary in the same language as the agent reply","questions":["up to 5 short concrete uncovered questions/action items when status is waiting or blocked, else empty array"]}`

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

// inspectSessionTurn is wired into Sessions.TurnInspector. It inspects a
// finished main conversation turn via the configured ARK Assistant API and
// returns (nil, nil) when no Assistant API is configured so the caller keeps
// the transparent regex WaitingOn fallback without error noise.
func (a *App) inspectSessionTurn(ctx context.Context, in sessions.TurnInspectInput) (*sessions.TurnInspectResult, error) {
	runner := turnInspectRunner
	if runner == nil && flag.Lookup("test.v") != nil {
		// Tests never hit live external LLM APIs unless turnInspectRunner is injected.
		return nil, nil
	}
	cfg := a.turnInspectModelConfig(ctx, in.ProjectID, in.Owner)
	if runner == nil && (cfg == nil || !pyjson.Truthy(cfg.Value("api_key"))) {
		return nil, nil
	}
	if runner == nil {
		runner = chat.CompleteJSON
	}

	if len(in.PendingHomeItems) == 0 && in.ProjectID != "" {
		in.PendingHomeItems = a.sessionPendingHomeItems(ctx, in.ProjectID, in.SessionID, in.LastAnswerText)
	}
	userPrompt := buildTurnInspectPrompt(in)
	raw, _, err := runner(ctx, turnInspectSystemPrompt, userPrompt, cfg, turnInspectMaxOutput, turnInspectTimeoutSecs)
	if err != nil {
		return nil, err
	}
	res, err := parseTurnInspectJSON(raw, in.LastAnswerText)
	if err != nil {
		return nil, err
	}
	return res, nil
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
	case "blocked":
		res.Outcome = "waiting"
		res.Detail = "blocked"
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
