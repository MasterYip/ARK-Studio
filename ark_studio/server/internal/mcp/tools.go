// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Package mcp provides ARK Studio's transport-agnostic Model Context Protocol
// (MCP) tool catalog and JSON-RPC 2.0 dispatcher, shared by both the stdio CLI
// (`internal/cli/mcpserver`) and the in-process Streamable HTTP endpoint (`/api/mcp`).
package mcp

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

// Caller executes a request against ARK Studio's /api/agent/v1 routes.
// Stdio MCP uses an HTTP client; remote Streamable HTTP MCP uses an in-process
// server dispatcher with zero TCP loopback.
type Caller interface {
	Do(ctx context.Context, method, path string, query url.Values, body any) ([]byte, int, error)
}

// ToolDef describes one MCP tool exposed by ARK Studio.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Tools returns the typed schema catalog for all 33 ARK core agent tools.
func Tools() []ToolDef {
	return []ToolDef{
		{
			Name:        "ark_context_read",
			Description: "Read the project context snapshot (GET /api/agent/v1/context): project summary, active tasks, open questions, recent units, and lines.",
			InputSchema: objSchema(nil, map[string]any{}),
		},
		{
			Name:        "ark_setup_read",
			Description: "Read the project setup register (GET /api/agent/v1/setup): repositories, environments, compute hosts, commands, and writable paths.",
			InputSchema: objSchema(nil, map[string]any{}),
		},
		{
			Name:        "ark_rules_read",
			Description: "Read the current ARK agent core rules (GET /api/agent/v1/rules) or a specific embedded working-mode doc (e.g. doc='agents/working-mode-core.md').",
			InputSchema: objSchema(nil, map[string]any{
				"doc": strProp("Optional docs/-relative path such as 'agents/working-mode-core.md' or 'agents/working-mode.md'."),
			}),
		},
		{
			Name:        "ark_ask",
			Description: "Ask the human user an open design or scope question via an ARK Decision unit (POST /api/agent/v1/ask) with concrete options so it appears on ARK Home Needs-you.",
			InputSchema: objSchema([]string{"question"}, map[string]any{
				"question": strProp("Clear, concise decision question for the person."),
				"options":  strArrProp("2-4 concrete options (recommend one clearly)."),
				"context":  strProp("Optional short background/tradeoff context."),
				"part_of":  strProp("Optional parent task or topic UID to link part_of."),
				"tags":     strArrProp("Optional tags (carry branch: tags from parent)."),
				"blocking": boolProp("Whether work is blocked awaiting this decision."),
			}),
		},
		{
			Name:        "ark_presence",
			Description: "Update this session's live ARK presence badge (POST /api/agent/v1/presence) with state (active/idle/blocked/done), task UID, and short detail.",
			InputSchema: objSchema([]string{"state"}, map[string]any{
				"state":  strProp("Presence state: active, idle, blocked, or done."),
				"task":   strProp("Optional active task UID (e.g. T-0941)."),
				"detail": strProp("Optional short human-readable activity summary."),
			}),
		},
		{
			Name:        "ark_media_upload",
			Description: "Upload a base64-encoded image attachment to an ARK unit (POST /api/agent/v1/media/upload) and receive its media:<id> reference.",
			InputSchema: objSchema([]string{"unit", "filename", "data"}, map[string]any{
				"unit":     strProp("Target unit UID (e.g. X-0083 or F-0295)."),
				"filename": strProp("Image filename with extension (.png, .jpg, .webp, .gif)."),
				"data":     strProp("Raw base64-encoded image bytes (without data: URI prefix)."),
				"caption":  strProp("Optional short caption describing the visual evidence."),
			}),
		},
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
			Name:        "ark_unit_checkout",
			Description: "Atomically acquire or renew an exclusive transactional checkout lease on a unit (returns HTTP 409 UNIT_CHECKED_OUT if held by another live session; automatically reclaims expired or dead-session leases).",
			InputSchema: objSchema([]string{"uid"}, map[string]any{
				"uid":         strProp("Target unit UID (e.g. T-0759)."),
				"ttl_seconds": intProp("Optional lease TTL in seconds (default 1800, range 10..86400)."),
				"run_id":      strProp("Optional run or subagent identifier."),
				"note":        strProp("Optional short note describing the work in progress (max 240 chars)."),
			}),
		},
		{
			Name:        "ark_unit_release",
			Description: "Release this session's checkout lease on a unit so other sessions can claim it.",
			InputSchema: objSchema([]string{"uid"}, map[string]any{
				"uid": strProp("Target unit UID to release."),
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
			Description: "Submit a GPU or remote CPU job to ARK's unified job queue (backwards-compatible alias of ark_queue_submit).",
			InputSchema: objSchema([]string{"job", "command", "work_dir"}, map[string]any{
				"job":                strProp("Short job name."),
				"command":            strProp("Shell command to run."),
				"work_dir":           strProp("Absolute working directory on the target host."),
				"gpu_count":          intProp("Number of GPUs (0 for remote CPU job)."),
				"min_free_memory_mb": intProp("Minimum free VRAM per GPU in MB."),
				"server":             strProp("Optional target server name."),
				"idempotency_key":    strProp("Optional deduplication key (max 128 chars) so retries return the existing job without spawning duplicates."),
				"job_id":             strProp("Optional explicit client job ID matching ^(gpu|job)_[A-Za-z0-9_-]{8,64}$ for idempotent submission."),
				"dedupe_active_name": boolProp("If true, reject with 409 when an active (queued/starting/running) job with the same name already exists in this project."),
			}),
		},
		{
			Name:        "ark_queue_submit",
			Description: "Submit a managed GPU/CPU/direct job to ARK's unified job queue.",
			InputSchema: objSchema([]string{"job", "command", "work_dir"}, map[string]any{
				"job":                strProp("Short job name."),
				"command":            strProp("Shell command to run."),
				"work_dir":           strProp("Absolute working directory on the target host."),
				"execution_mode":     strProp("managed (default) or direct."),
				"gpu_count":          intProp("Number of GPUs (0 for CPU-only job)."),
				"cpu_cores":          intProp("Optional CPU core count requirement."),
				"min_free_memory_mb": intProp("Minimum free VRAM per GPU in MB."),
				"min_free_ram_mb":    intProp("Optional minimum free host RAM in MB."),
				"server":             strProp("Optional target server name."),
				"task":               strProp("Optional linked ARK unit UID (e.g. T-0123)."),
				"idempotency_key":    strProp("Optional deduplication key (max 128 chars)."),
				"job_id":             strProp("Optional explicit client job ID matching ^(gpu|job)_[A-Za-z0-9_-]{8,64}$."),
				"dedupe_active_name": boolProp("If true, reject with 409 when an active job with the same name already exists."),
			}),
		},
		{
			Name:        "ark_queue_watch_external",
			Description: "Register an externally submitted third-party cluster job (Inspire, Slurm, K8s, cloud eval, etc.) into ARK's unified queue with unlimited duration monitoring, optional scoped single-job webhook callback token (cbsec_*), and automatic phase/terminal session wake-ups.",
			InputSchema: objSchema([]string{"job"}, map[string]any{
				"job":             strProp("Short job name in ARK's unified queue."),
				"provider":        strProp("External platform name (e.g. inspire, slurm, k8s, webhook, custom)."),
				"external_id":     strProp("External platform job ID or run name."),
				"external_status": strProp("Optional initial platform-native status (e.g. QUEUING, RUNNING)."),
				"status_detail":   strProp("Optional human-readable queue/event detail."),
				"initial_status":  strProp("Initial queue status: queued (default) or running."),
				"server":          strProp("Optional registered external_script server for pull-mode watch_only polling."),
				"poll_interval_s": intProp("Pull-mode poll interval in seconds (10..3600, default 45 when server is set)."),
				"enable_callback": boolProp("Issue a single-job least-privilege cbsec_* webhook token (default true when server is omitted)."),
				"timeout_minutes": intProp("Optional finite timeout in minutes (0 = unlimited, default 0; max 10080 = 7 days)."),
				"notify_on":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Notification triggers: terminal (default), started, status_change, queue_stall:<seconds>."},
				"external_ref":    map[string]any{"type": "object", "description": "Optional non-secret metadata object (workspace, project, compute_group, worker_id, etc.)."},
				"task":            strProp("Optional linked ARK unit UID (e.g. T-0123)."),
				"idempotency_key": strProp("Optional deduplication key (max 128 chars)."),
			}),
		},
		{
			Name:        "ark_providers_list",
			Description: "List installed/available agent harnesses, models, effort levels, and allowed access modes (GET /api/agent/v1/providers, read-only).",
			InputSchema: objSchema(nil, map[string]any{}),
		},
		{
			Name:        "ark_sessions_list",
			Description: "List peer and child ARK sessions in the current project (GET /api/agent/v1/sessions, read-only).",
			InputSchema: objSchema(nil, map[string]any{
				"include_stopped": boolProp("If true, also include stopped/inactive sessions."),
			}),
		},
		{
			Name:        "ark_session_spawn",
			Description: "Spawn a child ARK session on any available harness/model (POST /api/agent/v1/sessions). Automatically binds parent_id to this session, clamps access_mode to parent's, enforces max 8 running children, and requires write scope.",
			InputSchema: objSchema([]string{"platform", "prompt"}, map[string]any{
				"platform":          strProp("Target harness ID from ark_providers_list (e.g. codex, claude, antigravity, dsh, opencode, gemini)."),
				"prompt":            strProp("Initial task prompt for the child session."),
				"title":             strProp("Short human-readable session title."),
				"model":             strProp("Optional model ID supported by the target harness."),
				"effort":            strProp("Optional reasoning effort supported by the target model."),
				"task_ref":          strProp("Optional linked ARK unit UID (e.g. T-1165)."),
				"access_mode":       strProp("Optional access mode (read_only, plan, ask, accept_edits, full_access); clamped to parent's mode. Only full_access grants a write-scoped $ARKT."),
				"client_request_id": strProp("Optional idempotency key so retries return the existing session (deduplicated: true)."),
				"parent_id":         strProp("Optional parent session ID (defaults to this session; same project and account only)."),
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
		{
			Name:        "ark_device_list",
			Description: "List all authorized external tunnel devices (SSH-equivalent device list) visible to this session, including online status, OS/arch, GPU telemetry, work roots, capabilities, and preferred affinity markers.",
			InputSchema: objSchema(nil, map[string]any{}),
		},
		{
			Name:        "ark_device_exec",
			Description: "Run a short synchronous SSH-equivalent shell command on an authorized external tunnel device and return stdout, stderr, and exit_code (requires full-access write session).",
			InputSchema: objSchema([]string{"device_id", "cmd"}, map[string]any{
				"device_id":   strProp("Target external device ID from ark_device_list."),
				"cmd":         strProp("Shell command to execute on the device."),
				"cwd":         strProp("Optional working directory on the device (default: primary work root / $HOME)."),
				"timeout_sec": intProp("Optional timeout in seconds (default 60, max 300)."),
				"env":         objProp("Optional extra environment variables (key/value string map)."),
			}),
		},
		{
			Name:        "ark_device_job",
			Description: "Launch, poll, view logs, or cancel a detached setsid background job on an authorized external tunnel device (survives tunnel disconnects).",
			InputSchema: objSchema([]string{"device_id", "action"}, map[string]any{
				"device_id": strProp("Target external device ID from ark_device_list."),
				"action":    strProp("Action: launch, poll, logs, or cancel."),
				"command":   strProp("Shell command (for action=launch)."),
				"work_dir":  strProp("Optional working directory (for action=launch)."),
				"job_id":    strProp("Job ID (for action=poll, logs, or cancel)."),
				"tail":      intProp("Log tail line count (for action=logs, default 200)."),
				"env":       objProp("Optional environment variables (for action=launch)."),
			}),
		},
		{
			Name:        "ark_device_fs",
			Description: "Perform sandboxed on-demand file operations on an authorized external tunnel device without mirroring (stat, list, read, or write).",
			InputSchema: objSchema([]string{"device_id", "op"}, map[string]any{
				"device_id":   strProp("Target external device ID from ark_device_list."),
				"op":          strProp("Operation: stat, list, read, or write."),
				"path":        strProp("Remote path (relative to device root, ~/..., or absolute within allowed roots)."),
				"offset":      intProp("Byte offset for read."),
				"max_bytes":   intProp("Max bytes for read."),
				"encoding":    strProp("Read encoding: utf8 (default) or base64."),
				"content":     strProp("UTF-8 content for write."),
				"content_b64": strProp("Base64 content for binary write."),
				"mkdir_all":   boolProp("Create parent directories on write."),
				"append":      boolProp("Append instead of overwrite on write."),
			}),
		},
	}
}

// IsReadOnlyTool reports whether calling name with args performs strictly
// read-only operations (permitted under `mcp:read` OAuth scope).
func IsReadOnlyTool(name string, args map[string]any) bool {
	switch name {
	case "ark_context_read", "ark_setup_read", "ark_rules_read",
		"ark_unit_read", "ark_unit_list", "ark_claim_checks", "ark_updates_poll",
		"ark_setup_paths", "ark_providers_list", "ark_sessions_list",
		"ark_rrsi_eval", "ark_auto_research_decide", "ark_repo_maintenance_validate",
		"ark_device_list":
		return true
	case "ark_auto_research_control":
		action := strings.ToLower(reqStr(args, "action"))
		return action == "" || action == "status" || action == "rounds"
	case "ark_device_job":
		action := strings.ToLower(reqStr(args, "action"))
		return action == "poll" || action == "logs"
	case "ark_device_fs":
		op := strings.ToLower(reqStr(args, "op"))
		return op == "stat" || op == "list" || op == "read"
	default:
		return false
	}
}

// CallTool executes one named MCP tool via caller and returns formatted JSON text.
func CallTool(ctx context.Context, caller Caller, defaultSessionID, name string, args map[string]any) (string, error) {
	if caller == nil {
		return "", errors.New("mcp caller is not configured")
	}
	if args == nil {
		args = map[string]any{}
	}
	var (
		data []byte
		err  error
	)
	switch name {
	case "ark_context_read":
		data, _, err = caller.Do(ctx, "GET", "/context", nil, nil)
	case "ark_setup_read":
		data, _, err = caller.Do(ctx, "GET", "/setup", nil, nil)
	case "ark_rules_read":
		if doc := strings.TrimPrefix(reqStr(args, "doc"), "/"); doc != "" {
			if strings.Contains(doc, "..") {
				return "", errors.New("invalid doc path")
			}
			data, _, err = caller.Do(ctx, "GET", "/docs/"+doc, nil, nil)
		} else {
			data, _, err = caller.Do(ctx, "GET", "/rules", nil, nil)
		}
	case "ark_ask":
		if reqStr(args, "question") == "" {
			return "", errors.New("question is required")
		}
		data, _, err = caller.Do(ctx, "POST", "/ask", nil, args)
	case "ark_presence":
		if reqStr(args, "state") == "" {
			return "", errors.New("state is required")
		}
		data, _, err = caller.Do(ctx, "POST", "/presence", nil, args)
	case "ark_media_upload":
		if reqStr(args, "unit") == "" || reqStr(args, "filename") == "" || reqStr(args, "data") == "" {
			return "", errors.New("unit, filename, and data are required")
		}
		data, _, err = caller.Do(ctx, "POST", "/media/upload", nil, args)
	case "ark_unit_read":
		uid := reqStr(args, "uid")
		if uid == "" {
			return "", errors.New("uid is required")
		}
		data, _, err = caller.Do(ctx, "GET", "/units/"+url.PathEscape(uid), nil, nil)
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
		data, _, err = caller.Do(ctx, "GET", "/units", q, nil)
	case "ark_unit_create":
		data, _, err = caller.Do(ctx, "POST", "/units", nil, args)
	case "ark_unit_update":
		uid := reqStr(args, "uid")
		if uid == "" {
			return "", errors.New("uid is required")
		}
		payload := copyWithout(args, "uid")
		data, _, err = caller.Do(ctx, "POST", "/units/"+url.PathEscape(uid), nil, payload)
	case "ark_unit_checkout":
		uid := reqStr(args, "uid")
		if uid == "" {
			return "", errors.New("uid is required")
		}
		payload := copyWithout(args, "uid")
		data, _, err = caller.Do(ctx, "POST", "/units/"+url.PathEscape(uid)+"/checkout", nil, payload)
	case "ark_unit_release":
		uid := reqStr(args, "uid")
		if uid == "" {
			return "", errors.New("uid is required")
		}
		data, _, err = caller.Do(ctx, "POST", "/units/"+url.PathEscape(uid)+"/release", nil, map[string]any{})
	case "ark_link_create":
		data, _, err = caller.Do(ctx, "POST", "/links", nil, args)
	case "ark_review_submit":
		if uid := reqStr(args, "uid"); uid != "" {
			payload := map[string]any{
				"status":      "review",
				"review_note": reqStr(args, "review_note"),
			}
			if rk := reqStr(args, "review_kind"); rk != "" {
				payload["review_kind"] = rk
			}
			data, _, err = caller.Do(ctx, "POST", "/units/"+url.PathEscape(uid), nil, payload)
		} else {
			payload := copyWithout(args, "uid")
			data, _, err = caller.Do(ctx, "POST", "/reviews", nil, payload)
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
		data, _, err = caller.Do(ctx, "GET", "/units/"+url.PathEscape(uid)+"/claim-checks", q, nil)
	case "ark_updates_poll":
		q := url.Values{}
		if cur := reqStr(args, "cursor"); cur != "" {
			q.Set("cursor", cur)
		}
		data, _, err = caller.Do(ctx, "GET", "/updates", q, nil)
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
		data, _, err = caller.Do(ctx, "POST", "/units/"+url.PathEscape(uid)+"/comments", nil, payload)
		if err == nil && hasReply && optBool(args, "resolve") {
			_, _, _ = caller.Do(ctx, "POST", fmt.Sprintf("/units/%s/comments/%d/resolve", url.PathEscape(uid), replyTo), nil, map[string]any{"resolved": true})
		}
	case "ark_setup_paths":
		q := url.Values{}
		if u := reqStr(args, "unit"); u != "" {
			q.Set("unit", u)
		}
		data, _, err = caller.Do(ctx, "GET", "/setup/paths", q, nil)
	case "ark_gpu_submit":
		payload := copyWithout(args)
		if _, ok := payload["session"]; !ok && defaultSessionID != "" {
			payload["session"] = defaultSessionID
		}
		data, _, err = caller.Do(ctx, "POST", "/gpu/jobs", nil, payload)
	case "ark_queue_submit":
		payload := copyWithout(args)
		if _, ok := payload["session"]; !ok && defaultSessionID != "" {
			payload["session"] = defaultSessionID
		}
		data, _, err = caller.Do(ctx, "POST", "/queue/jobs", nil, payload)
	case "ark_queue_watch_external":
		payload := copyWithout(args)
		if _, ok := payload["session"]; !ok && defaultSessionID != "" {
			payload["session"] = defaultSessionID
		}
		data, _, err = caller.Do(ctx, "POST", "/queue/jobs/watch", nil, payload)
	case "ark_providers_list":
		data, _, err = caller.Do(ctx, "GET", "/providers", nil, nil)
	case "ark_sessions_list":
		q := url.Values{}
		if optBool(args, "include_stopped") {
			q.Set("include_stopped", "true")
		}
		data, _, err = caller.Do(ctx, "GET", "/sessions", q, nil)
	case "ark_session_spawn":
		if reqStr(args, "platform") == "" || reqStr(args, "prompt") == "" {
			return "", errors.New("platform and prompt are required")
		}
		data, _, err = caller.Do(ctx, "POST", "/sessions", nil, args)
	case "ark_peer_message":
		sid := reqStr(args, "session_id")
		if sid == "" {
			return "", errors.New("session_id is required")
		}
		payload := copyWithout(args, "session_id")
		data, _, err = caller.Do(ctx, "POST", "/sessions/"+url.PathEscape(sid)+"/message", nil, payload)
	case "ark_rrsi_eval":
		action := strings.ToLower(reqStr(args, "action"))
		switch action {
		case "round", "history", "leakage", "validate", "render":
		default:
			return "", fmt.Errorf("invalid rrsi action %q (allowed: round, history, leakage, validate, render)", action)
		}
		payload := extractSkillPayload(args)
		data, _, err = caller.Do(ctx, "POST", "/skills/rrsi/"+action, nil, payload)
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
		data, _, err = caller.Do(ctx, "POST", "/skills/auto-research/"+action, nil, payload)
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
			data, _, err = caller.Do(ctx, "GET", base, nil, nil)
		case "rounds":
			data, _, err = caller.Do(ctx, "GET", base+"/rounds", nil, nil)
		case "start":
			data, _, err = caller.Do(ctx, "POST", base, nil, extractSkillPayload(copyWithout(args, "uid")))
		case "pause", "resume", "stop", "screen", "advance", "rollback":
			data, _, err = caller.Do(ctx, "POST", base+"/"+action, nil, extractSkillPayload(copyWithout(args, "uid")))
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
		data, _, err = caller.Do(ctx, "POST", "/skills/repo-maintenance/"+action, nil, payload)
	case "ark_device_list":
		data, _, err = caller.Do(ctx, "GET", "/devices", nil, nil)
	case "ark_device_exec":
		devID := reqStr(args, "device_id")
		cmd := reqStr(args, "cmd")
		if devID == "" || cmd == "" {
			return "", errors.New("device_id and cmd are required")
		}
		data, _, err = caller.Do(ctx, "POST", "/devices/"+url.PathEscape(devID)+"/exec", nil, copyWithout(args, "device_id"))
	case "ark_device_job":
		devID := reqStr(args, "device_id")
		action := strings.ToLower(reqStr(args, "action"))
		if devID == "" || action == "" {
			return "", errors.New("device_id and action are required")
		}
		base := "/devices/" + url.PathEscape(devID) + "/jobs"
		switch action {
		case "launch":
			data, _, err = caller.Do(ctx, "POST", base, nil, copyWithout(args, "device_id", "action"))
		case "poll":
			jid := reqStr(args, "job_id")
			if jid == "" {
				return "", errors.New("job_id is required for action=poll")
			}
			data, _, err = caller.Do(ctx, "GET", base+"/"+url.PathEscape(jid), nil, nil)
		case "logs":
			jid := reqStr(args, "job_id")
			if jid == "" {
				return "", errors.New("job_id is required for action=logs")
			}
			q := url.Values{}
			if n, ok := optInt(args, "tail"); ok && n > 0 {
				q.Set("tail", strconv.Itoa(n))
			}
			data, _, err = caller.Do(ctx, "GET", base+"/"+url.PathEscape(jid)+"/logs", q, nil)
		case "cancel":
			jid := reqStr(args, "job_id")
			if jid == "" {
				return "", errors.New("job_id is required for action=cancel")
			}
			data, _, err = caller.Do(ctx, "POST", base+"/"+url.PathEscape(jid)+"/cancel", nil, map[string]any{})
		default:
			return "", fmt.Errorf("invalid device job action %q (want launch, poll, logs, or cancel)", action)
		}
	case "ark_device_fs":
		devID := reqStr(args, "device_id")
		op := strings.ToLower(reqStr(args, "op"))
		if devID == "" || op == "" {
			return "", errors.New("device_id and op are required")
		}
		base := "/devices/" + url.PathEscape(devID) + "/fs"
		switch op {
		case "stat", "list", "read":
			q := url.Values{"op": {op}}
			if p := reqStr(args, "path"); p != "" {
				q.Set("path", p)
			}
			if enc := reqStr(args, "encoding"); enc != "" {
				q.Set("encoding", enc)
			}
			if n, ok := optInt(args, "offset"); ok && n >= 0 {
				q.Set("offset", strconv.Itoa(n))
			}
			if n, ok := optInt(args, "max_bytes"); ok && n > 0 {
				q.Set("max_bytes", strconv.Itoa(n))
			}
			data, _, err = caller.Do(ctx, "GET", base, q, nil)
		case "write":
			data, _, err = caller.Do(ctx, "POST", base, nil, copyWithout(args, "device_id"))
		default:
			return "", fmt.Errorf("invalid device fs op %q (want stat, list, read, or write)", op)
		}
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
