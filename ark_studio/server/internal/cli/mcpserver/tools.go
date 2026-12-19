// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ToolDef describes one MCP tool exposed by `ark-server mcp`.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Tools returns the typed schema catalog for ARK's core agent tools.
func Tools() []ToolDef {
	return []ToolDef{
		{
			Name:        "ark_unit_read",
			Description: "Read an ARK unit (task/artifact/decision/experiment/note/topic) by UID, including its content_hash for safe concurrent updates.",
			InputSchema: objSchema([]string{"uid"}, map[string]any{
				"uid": strProp("Unit UID such as T-0518, F-0102, or D-0318."),
			}),
		},
		{
			Name:        "ark_unit_list",
			Description: "List ARK units in the current project with real limit/offset pagination and optional filters.",
			InputSchema: objSchema(nil, map[string]any{
				"type":   strProp("Optional unit type: task, artifact, decision, experiment, note, topic, question."),
				"status": strProp("Optional status: open, active, review, done, blocked."),
				"tag":    strProp("Optional tag filter (e.g. branch:...)."),
				"q":      strProp("Optional search query."),
				"limit":  intProp("Max items to return (1..500, default 50)."),
				"offset": intProp("Pagination offset (>= 0)."),
			}),
		},
		{
			Name:        "ark_unit_create",
			Description: "Create a new ARK unit (task, artifact, decision, experiment, note, question).",
			InputSchema: objSchema([]string{"type", "title"}, map[string]any{
				"type":       strProp("Unit type: task, artifact, decision, experiment, note, question."),
				"title":      strProp("Unit title."),
				"body":       strProp("Markdown body."),
				"status":     strProp("Initial status (open, active, done)."),
				"importance": strProp("Importance p1..p3."),
				"tags":       strArrProp("Optional tags list."),
			}),
		},
		{
			Name:        "ark_unit_update",
			Description: "Update an ARK unit with optional expected_hash optimistic concurrency protection (returns 409 on stale concurrent writes).",
			InputSchema: objSchema([]string{"uid"}, map[string]any{
				"uid":           strProp("Target unit UID."),
				"title":         strProp("Updated title."),
				"body":          strProp("Updated Markdown body."),
				"status":        strProp("Updated status (open, active, review, blocked)."),
				"review_note":   strProp("Anchored review note when setting status=review."),
				"review_kind":   strProp("Review stage: approval or acceptance."),
				"expected_hash": strProp("Optional content_hash from ark_unit_read to reject concurrent overwrites."),
			}),
		},
		{
			Name:        "ark_link_create",
			Description: "Create a semantic link (part_of, derived_from, supports, blocks, etc.) between two ARK units.",
			InputSchema: objSchema([]string{"source", "target", "relation"}, map[string]any{
				"source":   strProp("Source unit UID."),
				"target":   strProp("Target unit UID."),
				"relation": strProp("Link relation (e.g. part_of, derived_from)."),
			}),
		},
		{
			Name:        "ark_review_submit",
			Description: "Submit a single unit (uid) or multi-unit review group (members) for approval or acceptance review.",
			InputSchema: objSchema([]string{"review_note"}, map[string]any{
				"uid":         strProp("Single unit UID to set to review (omit when submitting a multi-unit group)."),
				"title":       strProp("Review group title (required for multi-unit group)."),
				"summary":     strProp("Review group summary."),
				"review_note": strProp("Anchored review note pointing the reviewer to exact headings/media."),
				"review_kind": strProp("approval or acceptance (default acceptance)."),
				"members":     strArrProp("Array of member UIDs for a multi-unit review group."),
			}),
		},
		{
			Name:        "ark_claim_checks",
			Description: "Run deterministic Delivery Claim Verification on a unit (verifies [[UID]], #anchors, media:<id>, file/task links, and live session/GPU claims).",
			InputSchema: objSchema([]string{"uid"}, map[string]any{
				"uid":         strProp("Unit UID to verify."),
				"review_note": strProp("Optional draft review_note to check before submission."),
			}),
		},
		{
			Name:        "ark_updates_poll",
			Description: "Poll GET /api/agent/v1/updates for human comments, send-backs, approvals, and decisions.",
			InputSchema: objSchema(nil, map[string]any{
				"cursor": strProp("Optional updates cursor from previous poll."),
			}),
		},
		{
			Name:        "ark_comment_reply",
			Description: "Reply to a human comment on a unit using reply_to, and optionally mark the parent comment resolved.",
			InputSchema: objSchema([]string{"uid", "body"}, map[string]any{
				"uid":      strProp("Unit UID."),
				"body":     strProp("Reply text."),
				"reply_to": intProp("Parent comment ID to reply to."),
				"resolve":  boolProp("If true, also mark reply_to comment resolved."),
			}),
		},
		{
			Name:        "ark_setup_paths",
			Description: "Query registered writable paths and exact task_folder for this host and optional unit UID.",
			InputSchema: objSchema(nil, map[string]any{
				"unit": strProp("Optional unit UID to resolve task_folder.path."),
			}),
		},
		{
			Name:        "ark_gpu_submit",
			Description: "Submit a GPU or remote CPU job to ARK's managed GPU queue.",
			InputSchema: objSchema([]string{"job", "command", "work_dir"}, map[string]any{
				"job":                strProp("Short job name."),
				"command":            strProp("Shell command to run."),
				"work_dir":           strProp("Absolute working directory on the target host."),
				"gpu_count":          intProp("Number of GPUs (0 for remote CPU job)."),
				"min_free_memory_mb": intProp("Minimum free VRAM per GPU in MB."),
				"server":             strProp("Optional target server name."),
				"idempotency_key":    strProp("Optional deduplication key (max 128 chars) so retries return the existing job without spawning duplicates."),
				"job_id":             strProp("Optional explicit client job ID matching ^gpu_[A-Za-z0-9_-]{8,64}$ for idempotent submission."),
				"dedupe_active_name": boolProp("If true, reject with 409 when an active (queued/starting/running) job with the same name already exists in this project."),
			}),
		},
		{
			Name:        "ark_peer_message",
			Description: "Send a message to a peer session in the same project. Supports delivery_mode='note' (zero-wakeup background note attached on next real turn) and idempotency_key.",
			InputSchema: objSchema([]string{"session_id", "body"}, map[string]any{
				"session_id":      strProp("Target session ID (e.g. s_...)."),
				"body":            strProp("Message or background note text."),
				"kind":            strProp("message, handoff, or fyi."),
				"unit":            strProp("Optional related unit UID."),
				"delivery_mode":   strProp("wake (default) or note (zero-wakeup queued note)."),
				"idempotency_key": strProp("Optional deduplication key so retries never double-deliver."),
			}),
		},
		{
			Name:        "ark_rrsi_eval",
			Description: "Run a read-only RRSI kernel computation (round, history, leakage, validate, or render).",
			InputSchema: objSchema([]string{"action"}, map[string]any{
				"action":  strProp("RRSI action: round, history, leakage, validate, or render."),
				"payload": objProp("JSON payload for the action (if omitted, extra top-level fields are forwarded)."),
			}),
		},
		{
			Name:        "ark_auto_research_decide",
			Description: "Evaluate an Auto-Research experiment round for Keep/Discard/Escalate (supports higher_is_better & lower_is_better, readonly_paths redlines, leakage scan, and hard budget caps), or run validate/render/history/leakage.",
			InputSchema: objSchema(nil, map[string]any{
				"action":  strProp("Optional action: decide (default), round, validate, render, history, or leakage."),
				"payload": objProp("JSON payload for the action (if omitted, extra top-level fields are forwarded)."),
			}),
		},
		{
			Name:        "ark_auto_research_control",
			Description: "Inspect or control a task's server-managed Auto-Research loop (status, rounds, start, pause, resume, stop, screen, advance, rollback).",
			InputSchema: objSchema([]string{"uid"}, map[string]any{
				"uid":     strProp("Target ARK task or experiment UID (e.g. T-0708)."),
				"action":  strProp("Action: status (default), rounds, start, pause, resume, stop, screen, advance, or rollback."),
				"payload": objProp("Optional JSON body for POST actions."),
			}),
		},
		{
			Name:        "ark_repo_maintenance_validate",
			Description: "Validate a repo-maintenance preflight verification report (HEAD SHA, branch, exit_code == 0, executed commands, zero silent-skipped mandatory gates, and domain-matched gate coverage), or render a maintenance template.",
			InputSchema: objSchema(nil, map[string]any{
				"action":  strProp("Optional action: validate (default) or render."),
				"kind":    strProp("Validation kind when action=validate: preflight (default) or checklist."),
				"payload": objProp("JSON payload for the action (if omitted, extra top-level fields are forwarded)."),
			}),
		},
	}
}

func (s *Server) callTool(ctx context.Context, name string, args map[string]any) (string, error) {
	if args == nil {
		args = map[string]any{}
	}
	var (
		data []byte
		err  error
	)
	switch name {
	case "ark_unit_read":
		uid := reqStr(args, "uid")
		if uid == "" {
			return "", errors.New("uid is required")
		}
		data, _, err = s.client.Do(ctx, "GET", "/units/"+url.PathEscape(uid), nil, nil)
	case "ark_unit_list":
		q := url.Values{}
		for _, k := range []string{"type", "status", "tag", "q"} {
			if v := reqStr(args, k); v != "" {
				q.Set(k, v)
			}
		}
		if n, ok := optInt(args, "limit"); ok {
			q.Set("limit", strconv.Itoa(n))
		}
		if n, ok := optInt(args, "offset"); ok {
			q.Set("offset", strconv.Itoa(n))
		}
		data, _, err = s.client.Do(ctx, "GET", "/units", q, nil)
	case "ark_unit_create":
		data, _, err = s.client.Do(ctx, "POST", "/units", nil, args)
	case "ark_unit_update":
		uid := reqStr(args, "uid")
		if uid == "" {
			return "", errors.New("uid is required")
		}
		payload := copyWithout(args, "uid")
		data, _, err = s.client.Do(ctx, "POST", "/units/"+url.PathEscape(uid), nil, payload)
	case "ark_link_create":
		data, _, err = s.client.Do(ctx, "POST", "/links", nil, args)
	case "ark_review_submit":
		if uid := reqStr(args, "uid"); uid != "" {
			payload := map[string]any{
				"status":      "review",
				"review_note": reqStr(args, "review_note"),
			}
			if rk := reqStr(args, "review_kind"); rk != "" {
				payload["review_kind"] = rk
			}
			data, _, err = s.client.Do(ctx, "POST", "/units/"+url.PathEscape(uid), nil, payload)
		} else {
			payload := copyWithout(args, "uid")
			data, _, err = s.client.Do(ctx, "POST", "/reviews", nil, payload)
		}
	case "ark_claim_checks":
		uid := reqStr(args, "uid")
		if uid == "" {
			return "", errors.New("uid is required")
		}
		q := url.Values{}
		if note := reqStr(args, "review_note"); note != "" {
			q.Set("review_note", note)
		}
		data, _, err = s.client.Do(ctx, "GET", "/units/"+url.PathEscape(uid)+"/claim-checks", q, nil)
	case "ark_updates_poll":
		q := url.Values{}
		if cur := reqStr(args, "cursor"); cur != "" {
			q.Set("cursor", cur)
		}
		data, _, err = s.client.Do(ctx, "GET", "/updates", q, nil)
	case "ark_comment_reply":
		uid := reqStr(args, "uid")
		if uid == "" {
			return "", errors.New("uid is required")
		}
		payload := map[string]any{"body": reqStr(args, "body")}
		replyTo, hasReply := optInt(args, "reply_to")
		if hasReply {
			payload["reply_to"] = replyTo
		}
		data, _, err = s.client.Do(ctx, "POST", "/units/"+url.PathEscape(uid)+"/comments", nil, payload)
		if err == nil && hasReply && optBool(args, "resolve") {
			_, _, _ = s.client.Do(ctx, "POST", fmt.Sprintf("/units/%s/comments/%d/resolve", url.PathEscape(uid), replyTo), nil, map[string]any{"resolved": true})
		}
	case "ark_setup_paths":
		q := url.Values{}
		if u := reqStr(args, "unit"); u != "" {
			q.Set("unit", u)
		}
		data, _, err = s.client.Do(ctx, "GET", "/setup/paths", q, nil)
	case "ark_gpu_submit":
		payload := copyWithout(args)
		if _, ok := payload["session"]; !ok && s.client.SessionID != "" {
			payload["session"] = s.client.SessionID
		}
		data, _, err = s.client.Do(ctx, "POST", "/gpu/jobs", nil, payload)
	case "ark_peer_message":
		sid := reqStr(args, "session_id")
		if sid == "" {
			return "", errors.New("session_id is required")
		}
		payload := copyWithout(args, "session_id")
		data, _, err = s.client.Do(ctx, "POST", "/sessions/"+url.PathEscape(sid)+"/message", nil, payload)
	case "ark_rrsi_eval":
		action := strings.ToLower(reqStr(args, "action"))
		switch action {
		case "round", "history", "leakage", "validate", "render":
		default:
			return "", fmt.Errorf("invalid rrsi action %q (allowed: round, history, leakage, validate, render)", action)
		}
		payload := extractSkillPayload(args)
		data, _, err = s.client.Do(ctx, "POST", "/skills/rrsi/"+action, nil, payload)
	case "ark_auto_research_decide":
		action := strings.ToLower(reqStr(args, "action"))
		if action == "" {
			action = "decide"
		}
		switch action {
		case "decide", "round", "validate", "render", "history", "leakage":
		default:
			return "", fmt.Errorf("invalid auto-research action %q (allowed: decide, round, validate, render, history, leakage)", action)
		}
		payload := extractSkillPayload(args)
		data, _, err = s.client.Do(ctx, "POST", "/skills/auto-research/"+action, nil, payload)
	case "ark_auto_research_control":
		uid := reqStr(args, "uid")
		if uid == "" {
			return "", errors.New("uid is required")
		}
		action := strings.ToLower(reqStr(args, "action"))
		if action == "" {
			action = "status"
		}
		base := "/units/" + url.PathEscape(uid) + "/auto-research"
		switch action {
		case "status":
			data, _, err = s.client.Do(ctx, "GET", base, nil, nil)
		case "rounds":
			data, _, err = s.client.Do(ctx, "GET", base+"/rounds", nil, nil)
		case "start":
			data, _, err = s.client.Do(ctx, "POST", base, nil, extractSkillPayload(copyWithout(args, "uid")))
		case "pause", "resume", "stop", "screen", "advance", "rollback":
			data, _, err = s.client.Do(ctx, "POST", base+"/"+action, nil, extractSkillPayload(copyWithout(args, "uid")))
		default:
			return "", fmt.Errorf("invalid auto-research control action %q", action)
		}
	case "ark_repo_maintenance_validate":
		action := strings.ToLower(reqStr(args, "action"))
		if action == "" {
			action = "validate"
		}
		switch action {
		case "validate", "render":
		default:
			return "", fmt.Errorf("invalid repo-maintenance action %q (allowed: validate, render)", action)
		}
		payload := extractSkillPayload(args)
		if action == "validate" {
			if k := reqStr(args, "kind"); k != "" {
				if _, has := payload["kind"]; !has {
					payload = map[string]any{"kind": k, "payload": payload}
				}
			}
		}
		data, _, err = s.client.Do(ctx, "POST", "/skills/repo-maintenance/"+action, nil, payload)
	default:
		return "", fmt.Errorf("unknown tool: %s", name)
	}
	if err != nil {
		return "", err
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, data, "", "  ") == nil {
		return pretty.String(), nil
	}
	return string(data), nil
}

func objSchema(required []string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func strArrProp(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

func objProp(desc string) map[string]any {
	return map[string]any{"type": "object", "description": desc}
}

func extractSkillPayload(args map[string]any) map[string]any {
	if p, ok := args["payload"].(map[string]any); ok && p != nil {
		return p
	}
	return copyWithout(args, "action", "payload")
}

func reqStr(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return strings.TrimSpace(v)
}

func optInt(m map[string]any, k string) (int, bool) {
	v, ok := m[k]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	}
	return 0, false
}

func optBool(m map[string]any, k string) bool {
	b, _ := m[k].(bool)
	return b
}

func copyWithout(m map[string]any, drop ...string) map[string]any {
	skip := map[string]bool{}
	for _, k := range drop {
		skip[k] = true
	}
	out := map[string]any{}
	for k, v := range m {
		if !skip[k] {
			out[k] = v
		}
	}
	return out
}
