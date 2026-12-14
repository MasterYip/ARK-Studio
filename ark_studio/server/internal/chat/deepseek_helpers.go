// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"strconv"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// collectUIAction extracts and deduplicates a whitelisted ui_action emitted by locate_ui.
func collectUIAction(nameV any, result *pyjson.Object, seen map[string]bool, out *[]any) *pyjson.Object {
	name, _ := nameV.(string)
	if name != "locate_ui" || result == nil || result.Has("error") {
		return nil
	}
	action, ok := result.Value("ui_action").(*pyjson.Object)
	if !ok || action == nil {
		return nil
	}
	targetID := pytext.Strip(orEmpty(action.Value("target_id")))
	if targetID == "" || seen[targetID] {
		return nil
	}
	seen[targetID] = true
	*out = append(*out, action)
	return action
}

// collectActionProposal extracts and deduplicates a staged Tier 2 confirmation
// proposal card returned by ark_api_call (or any Tier 2 shortcut tool).
func collectActionProposal(_ any, result *pyjson.Object, seen map[string]bool, out *[]any) *pyjson.Object {
	if result == nil || result.Has("error") || !pyjson.Truthy(result.Value("requires_confirmation")) {
		return nil
	}
	pid := pytext.Strip(orEmpty(result.Value("proposal_id")))
	if pid == "" || seen[pid] {
		return nil
	}
	seen[pid] = true
	card := pyjson.NewObject(
		"proposal_id", pid,
		"id", pid,
		"tier", orV(result.Value("tier"), int64(2)),
		"status", orV(result.Value("status"), ProposalStatusPending),
		"summary", orEmpty(result.Value("summary")),
		"method", orEmpty(result.Value("method")),
		"path", orEmpty(result.Value("path")),
		"project", orEmpty(result.Value("project")),
	)
	for _, k := range []string{"kind", "project_name", "query", "preview", "created_at", "expires_at", "resolved_at", "result_status", "result_summary"} {
		if v, ok := result.Get(k); ok && v != nil {
			card.Set(k, v)
		}
	}
	*out = append(*out, card)
	return card
}

// hashKey is a dict key for a decoded JSON value (0 == 0.0 == False).
func hashKey(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "n:1"
		}
		return "n:0"
	case int64:
		return "n:" + strconv.FormatInt(x, 10)
	case float64:
		if x == float64(int64(x)) {
			return "n:" + strconv.FormatInt(int64(x), 10)
		}
		return "f:" + strconv.FormatFloat(x, 'g', -1, 64)
	case string:
		return "s:" + x
	case nil:
		return "none"
	}
	return "x:" + string(pyjson.Dumps(v))
}
