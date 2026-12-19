// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"testing"
)

func TestAssistantAPIPolicyTier3AndDefaultDeny(t *testing.T) {
	tier3Cases := []struct {
		method, path string
	}{
		// Host RCE / local shell / host file reveal
		{"GET", "/api/workspace/terminals"},
		{"POST", "/api/workspace/terminals"},
		{"DELETE", "/api/workspace/terminals/t1"},
		{"POST", "/api/workspace/terminals/t1/stdin"},
		{"POST", "/api/workspace/terminals/t1/resize"},
		{"POST", "/api/workspace/terminals/t1/cancel"},
		{"GET", "/api/workspace/terminals/t1/stream"},
		{"GET", "/api/workspace/terminals/shells"},
		{"POST", "/api/workspace/terminals/shells"},
		{"POST", "/api/workspace/terminals/shells/sh_0123456789abcdef/ticket"},
		{"GET", "/api/workspace/terminals/shells/sh_0123456789abcdef/ws"},
		{"GET", "/api/shells"},
		{"POST", "/api/shells"},
		{"POST", "/api/open"},
		{"POST", "/api/local/open"},
		{"POST", "/api/project/reveal"},

		// Auth & Passwords & Invites
		{"GET", "/api/auth/session"},
		{"POST", "/api/auth/logout"},
		{"GET", "/api/auth/accounts"},
		{"POST", "/api/auth/switch"},
		{"POST", "/api/auth/invite/accept"},
		{"POST", "/api/me/password"},
		{"POST", "/api/org/password"},
		{"POST", "/api/org/users/u_123/password"},

		// Token, Pairing, Desktop Link, Preview-Token Minting
		{"GET", "/api/personal/agent-tokens"},
		{"POST", "/api/personal/agent-tokens"},
		{"DELETE", "/api/personal/agent-tokens/tok_1"},
		{"GET", "/api/personal/inbox-tokens"},
		{"POST", "/api/personal/inbox-tokens"},
		{"DELETE", "/api/personal/inbox-tokens/itk_1"},
		{"POST", "/api/workers/token"},
		{"POST", "/api/mobile/pair"},
		{"POST", "/api/mobile/pair/claim"},
		{"GET", "/api/mobile/pairs"},
		{"POST", "/api/mobile/pairs/p1/revoke"},
		{"POST", "/api/mobile/login"},
		{"GET", "/api/mobile/tunnel"},
		{"POST", "/api/desktop/link"},
		{"GET", "/api/desktop/projects"},
		{"GET", "/api/workspace/preview-token"},
		{"GET", "/api/media/42/preview-token"},

		// Org / RBAC / Server Admin / Credentials
		{"POST", "/api/org/users"},
		{"PATCH", "/api/org/users/u_1"},
		{"DELETE", "/api/org/users/u_1"},
		{"POST", "/api/org/teams"},
		{"PATCH", "/api/org/teams/t_1"},
		{"DELETE", "/api/org/teams/t_1"},
		{"POST", "/api/org/projects/prj_1/grants"},
		{"POST", "/api/org/projects/prj_1/grants/revoke"},
		{"GET", "/api/org/projects/prj_1/invites"},
		{"POST", "/api/org/projects/prj_1/invites"},
		{"GET", "/api/org/audit"},
		{"GET", "/api/org/terminal"},
		{"POST", "/api/org/terminal"},
		{"GET", "/api/org/session-isolation"},
		{"POST", "/api/org/session-isolation"},
		{"GET", "/api/org/users/u_1/linux-accounts"},
		{"POST", "/api/org/users/u_1/linux-accounts"},
		{"GET", "/api/server/settings"},
		{"PATCH", "/api/server/settings/assistant"},
		{"POST", "/api/server/settings/assistant/test"},
		{"GET", "/api/server/model-accounts"},
		{"POST", "/api/server/model-accounts"},
		{"GET", "/api/personal/model-accounts"},
		{"POST", "/api/personal/model-accounts"},
		{"PATCH", "/api/personal/model-accounts/ma_abcdef12"},
		{"DELETE", "/api/personal/model-accounts/ma_abcdef12"},
		{"GET", "/api/gpu/admin/servers"},
		{"POST", "/api/gpu/servers/upsert"},
		{"POST", "/api/gpu/servers/toggle"},
		{"POST", "/api/gpu/servers/s1/toggle"},
		{"GET", "/api/assistant/config"},
		{"POST", "/api/assistant/config"},
		{"POST", "/api/assistant/config/test"},
		{"POST", "/api/providers/acp-engines"},
		{"DELETE", "/api/providers/acp-engines/custom-acp"},

		// Streams, WebSockets, Assistant Recursion, Raw Binary Uploads
		{"GET", "/api/chat"},
		{"POST", "/api/chat"},
		{"DELETE", "/api/chat"},
		{"POST", "/api/chat/stream"},
		{"GET", "/api/chat/stream"},
		{"POST", "/api/chat/stop"},
		{"POST", "/api/chat/steer"},
		{"GET", "/api/chat/proposals/ap_123"},
		{"POST", "/api/chat/proposals/ap_123/confirm"},
		{"POST", "/api/chat/proposals/ap_123/cancel"},
		{"POST", "/api/plugins/ai/chat"},
		{"GET", "/api/events"},
		{"GET", "/api/agent/v1/workers/ws"},
		{"GET", "/api/server/model-accounts/login/sh_0123456789abcdef/ws"},
		{"POST", "/api/media/upload-stream"},
		{"POST", "/api/agent/v1/media/upload-stream"},
		{"POST", "/api/media/upload"},
		{"GET", "/api/media/1/raw"},
		{"GET", "/api/workspace/raw"},
		{"POST", "/api/me/avatar"},

		// Path traversal, query smuggling, bad methods, and unlisted routes (default-deny)
		{"GET", "/api/units/../auth/session"},
		{"GET", "/api/units/%2e%2e/auth/session"},
		{"GET", "/api/units/T-0001%2fcomments"},
		{"GET", "/api/units//T-0001"},
		{"GET", "/api/units?q=1"},
		{"GET", "/api/unlisted-future-endpoint"},
		{"POST", "/api/unlisted-future-endpoint"},
		{"POST", "/api/skills/setup/confirm"},
		{"POST", "/api/agent/v1/skills/setup/confirm"},
		{"POST", "/api/skills/agent-team/tasks"},
		{"POST", "/api/skills/rrsi/decide"},
		{"POST", "/api/skills/repo-maintenance/apply"},
		{"POST", "/api/agent/v1/skills/repo-maintenance/apply"},
		{"DELETE", "/api/unknown/resource"},
		{"OPTIONS", "/api/units"},
		{"HEAD", "/api/units"},
		{"GET", "/login"},
		{"GET", "/etc/passwd"},
		{"", "/api/units"},
	}

	for _, tc := range tier3Cases {
		if got := routeSafetyTier(tc.method, tc.path); got != Tier3Deny {
			t.Errorf("routeSafetyTier(%q, %q) = %v (%s), want Tier3Deny", tc.method, tc.path, got, got.String())
		}
	}
}

func TestAssistantAPIPolicyTiers012(t *testing.T) {
	cases := []struct {
		method, path string
		want         AssistantTier
	}{
		// Tier 0: Safe Reads & Read-Only Probes
		{"GET", "/api/units", Tier0Read},
		{"GET", "/api/units/T-0001", Tier0Read},
		{"GET", "/api/units/T-0001/comments", Tier0Read},
		{"GET", "/api/units/T-0001/review", Tier0Read},
		{"GET", "/api/units/T-0001/claim-checks", Tier0Read},
		{"GET", "/api/units/T-0001/history", Tier0Read},
		{"GET", "/api/graph", Tier0Read},
		{"GET", "/api/graph/snapshot", Tier0Read},
		{"GET", "/api/timeline", Tier0Read},
		{"GET", "/api/topics", Tier0Read},
		{"GET", "/api/activity", Tier0Read},
		{"GET", "/api/trash", Tier0Read},
		{"GET", "/api/search/nodes", Tier0Read},
		{"GET", "/api/reviews", Tier0Read},
		{"GET", "/api/reviews/RG-001", Tier0Read},
		{"GET", "/api/needs/assigned", Tier0Read},
		{"GET", "/api/agent-sessions", Tier0Read},
		{"GET", "/api/agent-sessions/s_123/transcript", Tier0Read},
		{"GET", "/api/agent-sessions/s_123/notes", Tier0Read},
		{"GET", "/api/gpu/dashboard", Tier0Read},
		{"GET", "/api/gpu/status", Tier0Read},
		{"GET", "/api/gpu/jobs/j_1/logs", Tier0Read},
		{"GET", "/api/workers", Tier0Read},
		{"GET", "/api/workspace/file", Tier0Read},
		{"GET", "/api/workspace/grep", Tier0Read},
		{"GET", "/api/workspace/diff", Tier0Read},
		{"GET", "/api/project/git-graph", Tier0Read},
		{"GET", "/api/worktrees", Tier0Read},
		{"GET", "/api/inbox", Tier0Read},
		{"GET", "/api/notifications", Tier0Read},
		{"GET", "/api/me/board", Tier0Read},
		{"GET", "/api/me", Tier0Read},
		{"GET", "/api/settings/effective", Tier0Read},
		{"GET", "/api/projects", Tier0Read},
		{"GET", "/api/project/overview", Tier0Read},
		{"GET", "/api/project/assignees", Tier0Read},
		{"GET", "/api/project/mentions", Tier0Read},
		{"GET", "/api/project/branches", Tier0Read},
		{"GET", "/api/project/schedules", Tier0Read},
		{"GET", "/api/blackbox", Tier0Read},
		{"GET", "/api/setup/paths", Tier0Read},
		{"GET", "/api/setup/status", Tier0Read},
		{"GET", "/api/skills", Tier0Read},
		{"GET", "/api/providers", Tier0Read},
		{"GET", "/api/providers/acp-engines", Tier0Read},
		{"GET", "/api/infohub/browse", Tier0Read},
		{"GET", "/api/media/42", Tier0Read},
		{"POST", "/api/gpu/probe", Tier0Read},
		{"POST", "/api/gpu/dispatch/prepare", Tier0Read},
		{"POST", "/api/skills/setup/discover", Tier0Read},
		{"POST", "/api/skills/setup/verify", Tier0Read},
		{"POST", "/api/skills/rrsi/round", Tier0Read},
		{"POST", "/api/skills/rrsi/history", Tier0Read},
		{"POST", "/api/skills/rrsi/leakage", Tier0Read},
		{"POST", "/api/skills/rrsi/validate", Tier0Read},
		{"POST", "/api/skills/rrsi/render", Tier0Read},
		{"POST", "/api/skills/auto-research/decide", Tier0Read},
		{"POST", "/api/skills/auto-research/round", Tier0Read},
		{"POST", "/api/skills/auto-research/validate", Tier0Read},
		{"POST", "/api/skills/auto-research/render", Tier0Read},
		{"POST", "/api/agent/v1/skills/rrsi/round", Tier0Read},
		{"POST", "/api/agent/v1/skills/auto-research/decide", Tier0Read},
		{"POST", "/api/skills/repo-maintenance/validate", Tier0Read},
		{"POST", "/api/skills/repo-maintenance/render", Tier0Read},
		{"POST", "/api/agent/v1/skills/repo-maintenance/validate", Tier0Read},
		{"POST", "/api/agent/v1/skills/repo-maintenance/render", Tier0Read},
		{"POST", "/api/agent-sessions/s_123/context/validate", Tier0Read},

		// Tier 1: Normal Scoped Writes
		{"POST", "/api/units", Tier1Write},
		{"PATCH", "/api/units/T-0001", Tier1Write},
		{"POST", "/api/agent/v1/units", Tier1Write},
		{"POST", "/api/agent/v1/units/T-0001", Tier1Write},
		{"POST", "/api/links", Tier1Write},
		{"PATCH", "/api/links/12", Tier1Write},
		{"DELETE", "/api/links/12", Tier1Write},
		{"POST", "/api/units/T-0001/comments", Tier1Write},
		{"POST", "/api/units/T-0001/comments/5/resolve", Tier1Write},
		{"POST", "/api/reviews", Tier1Write},
		{"POST", "/api/reviews/RG-001", Tier1Write},
		{"POST", "/api/reviews/RG-001/comments", Tier1Write},
		{"POST", "/api/reviews/RG-001/comments/5/resolve", Tier1Write},
		{"POST", "/api/units/T-0001/review", Tier1Write},
		{"POST", "/api/units/T-0001/members", Tier1Write},
		{"PATCH", "/api/units/T-0001/members", Tier1Write},
		{"DELETE", "/api/units/T-0001/members/T-0002", Tier1Write},
		{"POST", "/api/agent-sessions/s_123/notes", Tier1Write},
		{"POST", "/api/messages", Tier1Write},
		{"POST", "/api/agent-messages", Tier1Write},
		{"POST", "/api/needs/seen", Tier1Write},
		{"POST", "/api/inbox/seen", Tier1Write},
		{"POST", "/api/session-notices", Tier1Write},
		{"POST", "/api/agent-sessions/notices", Tier1Write},
		{"POST", "/api/prompts", Tier1Write},
		{"PATCH", "/api/prompts", Tier1Write},
		{"DELETE", "/api/prompts/p1", Tier1Write},

		// Tier 2: High-Impact / Destructive / Compute / Governance (Confirmation Required)
		{"DELETE", "/api/project", Tier2Confirm},
		{"DELETE", "/api/trash", Tier2Confirm},
		{"DELETE", "/api/trash/T-0001", Tier2Confirm},
		{"POST", "/api/trash/empty", Tier2Confirm},
		{"DELETE", "/api/units/T-0001", Tier2Confirm},
		{"POST", "/api/units/batch", Tier2Confirm},
		{"POST", "/api/units/T-0001/archive", Tier2Confirm},
		{"POST", "/api/units/T-0001/restore", Tier2Confirm},
		{"POST", "/api/units/T-0001/history/rev1/rollback", Tier2Confirm},
		{"POST", "/api/workspace/file", Tier2Confirm},
		{"POST", "/api/workspace/create", Tier2Confirm},
		{"POST", "/api/workspace/rename", Tier2Confirm},
		{"POST", "/api/workspace/delete", Tier2Confirm},
		{"POST", "/api/workspace/replace", Tier2Confirm},
		{"POST", "/api/blackbox/bk1/restore", Tier2Confirm},
		{"POST", "/api/project-move/split", Tier2Confirm},
		{"POST", "/api/import-ark/apply", Tier2Confirm},
		{"POST", "/api/project/archive", Tier2Confirm},
		{"POST", "/api/project/unarchive", Tier2Confirm},
		{"POST", "/api/worktrees/create", Tier2Confirm},
		{"POST", "/api/worktrees/remove", Tier2Confirm},
		{"POST", "/api/gpu/jobs", Tier2Confirm},
		{"POST", "/api/gpu/workflows", Tier2Confirm},
		{"POST", "/api/gpu/jobs/j_1/cancel", Tier2Confirm},
		{"POST", "/api/workers/w1/jobs", Tier2Confirm},
		{"POST", "/api/workers/w1/jobs/j1/kill", Tier2Confirm},
		{"POST", "/api/agent-sessions", Tier2Confirm},
		{"POST", "/api/agent-sessions/s_1/stop", Tier2Confirm},
		{"POST", "/api/agent-sessions/s_1/archive", Tier2Confirm},
		{"POST", "/api/agent-sessions/s_1/continue", Tier2Confirm},
		{"POST", "/api/agent-sessions/s_1/fork", Tier2Confirm},
		{"POST", "/api/agent-sessions/s_1/relaunch", Tier2Confirm},
		{"DELETE", "/api/agent-sessions/s_1", Tier2Confirm},
		{"POST", "/api/agent-sessions/s_1/approvals/a_1", Tier2Confirm},
		{"POST", "/api/reviews/RG-001/decide", Tier2Confirm},
		{"POST", "/api/project/schedules", Tier2Confirm},
		{"POST", "/api/schedules", Tier2Confirm},
		{"PATCH", "/api/schedules/st_1", Tier2Confirm},
		{"DELETE", "/api/schedules/st_1", Tier2Confirm},
		{"POST", "/api/inbox/items/inb_1/accept", Tier2Confirm},
		{"POST", "/api/inbox/items/inb_1/delete", Tier2Confirm},
		{"POST", "/api/inbox/items/inb_1/reject", Tier2Confirm},
		{"PATCH", "/api/project/settings", Tier2Confirm},
		{"POST", "/api/agent-rules", Tier2Confirm},
		{"PUT", "/api/agent-rules", Tier2Confirm},
		{"PATCH", "/api/agent-rules", Tier2Confirm},
		{"POST", "/api/setup/workspace", Tier2Confirm},
	}

	for _, tc := range cases {
		if got := routeSafetyTier(tc.method, tc.path); got != tc.want {
			t.Errorf("routeSafetyTier(%q, %q) = %v (%s), want %v (%s)",
				tc.method, tc.path, got, got.String(), tc.want, tc.want.String())
		}
	}
}

func TestAssistantAPICatalogMatchesPolicyAndExcludesTier3(t *testing.T) {
	cat := AssistantAPICatalog()
	if len(cat) == 0 {
		t.Fatal("AssistantAPICatalog is empty")
	}
	for _, ep := range cat {
		if ep.Tier == Tier3Deny {
			t.Errorf("catalog entry %s %s must never be Tier3Deny", ep.Method, ep.Path)
		}
		sample := sampleTemplatePath(ep.Path)
		if got := routeSafetyTier(ep.Method, sample); got != ep.Tier {
			t.Errorf("catalog entry %s %s (sample %s) has tier=%v, but routeSafetyTier=%v",
				ep.Method, ep.Path, sample, ep.Tier, got)
		}
	}
}
