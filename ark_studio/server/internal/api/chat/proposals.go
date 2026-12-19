// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"strings"
	"time"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
)

func (h *Handlers) refreshMessageProposals(msg *pyjson.Object, who string) {
	if msg == nil {
		return
	}
	meta, ok := msg.Value("meta").(*pyjson.Object)
	if !ok || meta == nil {
		return
	}
	props, ok := meta.Value("action_proposals").([]any)
	if !ok || len(props) == 0 {
		return
	}
	now := time.Now().UTC()
	for _, raw := range props {
		card, ok := raw.(*pyjson.Object)
		if !ok || card == nil {
			continue
		}
		pid := strings.TrimSpace(pyjson.Str(card.Value("proposal_id")))
		if pid == "" {
			pid = strings.TrimSpace(pyjson.Str(card.Value("id")))
		}
		if pid != "" && h.Proposals != nil {
			if live, found := h.Proposals.SnapshotStatus(pid, who); found && live != nil {
				card.Set("status", live.Status)
				if !live.ResolvedAt.IsZero() {
					card.Set("resolved_at", live.ResolvedAt.UTC().Format(time.RFC3339))
				}
				if live.ResultStatus > 0 {
					card.Set("result_status", int64(live.ResultStatus))
				}
				if live.ResultSummary != "" {
					card.Set("result_summary", live.ResultSummary)
				}
				continue
			}
		}
		// If the server restarted or the proposal was pruned while still pending, mark expired once TTL passed.
		if pyjson.Str(card.Value("status")) == chat.ProposalStatusPending {
			if expStr := strings.TrimSpace(pyjson.Str(card.Value("expires_at"))); expStr != "" {
				if expAt, err := time.Parse(time.RFC3339, expStr); err == nil && !now.Before(expAt) {
					card.Set("status", chat.ProposalStatusExpired)
				}
			}
		}
	}
}

// assistantMeta is the meta of the stored assistant reply.
func assistantMeta(result, config *pyjson.Object) (*pyjson.Object, error) {
	harness := result.Value("harness")
	if !pyjson.Truthy(harness) {
		status, err := chat.HarnessStatus(config)
		if err != nil {
			return nil, err
		}
		harness = status.Value("label")
	}
	sugg := result.Value("suggestions")
	if !pyjson.Truthy(sugg) {
		sugg = []any{}
	}
	reasoning := result.Value("reasoning")
	if !pyjson.Truthy(reasoning) {
		reasoning = ""
	}
	meta := pyjson.NewObject("harness", harness, "suggestions", sugg, "refresh", pyjson.Truthy(result.Value("refresh")),
		"reasoning", reasoning)
	if config != nil {
		if raw, ok := config.Value(requestedModelKey).(string); ok {
			if model := strings.TrimSpace(raw); model != "" {
				meta.Set("model", model)
			}
		}
	}
	if actions, ok := result.Value("ui_actions").([]any); ok && len(actions) > 0 {
		meta.Set("ui_actions", actions)
	}
	if proposals, ok := result.Value("action_proposals").([]any); ok && len(proposals) > 0 {
		meta.Set("action_proposals", proposals)
	}
	return meta, nil
}
