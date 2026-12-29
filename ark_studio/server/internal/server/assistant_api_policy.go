// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Authoritative default-deny Assistant API safety tier policy and curated
// endpoint catalog (T-0582 / F-0138 / D-0384, Option C-1).
//
// Every HTTP endpoint reachable by the Assistant via ark_api_call MUST be
// explicitly classified here into Tier 0 (safe read), Tier 1 (normal scoped
// write), or Tier 2 (high-impact / destructive / compute / governance,
// confirmation proposal required). Anything unlisted or on the explicit Tier 3
// hard denylist returns Tier3Deny and is unconditionally blocked.

import (
	"net/url"
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
)

// AssistantTier classifies an HTTP endpoint for Assistant API execution.
type AssistantTier int

const (
	// Tier0Read auto-executes safe read operations under live caller RBAC,
	// secret redaction, and response size caps.
	Tier0Read AssistantTier = 0
	// Tier1Write auto-executes normal scoped writes under live caller RBAC,
	// archived-project guards, and activity audit logging.
	Tier1Write AssistantTier = 1
	// Tier2Confirm stages a single-use, owner-bound confirmation proposal card
	// and never executes silently.
	Tier2Confirm AssistantTier = 2
	// Tier3Deny is unconditionally blocked by Assistant safety policy
	// (explicit hard denylist + default-deny for unlisted routes).
	Tier3Deny AssistantTier = 3
)

// String returns the canonical lowercase tier label.
func (t AssistantTier) String() string {
	switch t {
	case Tier0Read:
		return "read"
	case Tier1Write:
		return "write"
	case Tier2Confirm:
		return "confirm"
	default:
		return "deny"
	}
}

// AssistantAPIEndpoint describes one discoverable endpoint in the Assistant catalog.
type AssistantAPIEndpoint struct {
	Method       string        // GET, POST, PATCH, PUT, DELETE
	Path         string        // Route template, e.g. /api/units/{id}/comments
	Tier         AssistantTier // Tier0Read, Tier1Write, or Tier2Confirm (never Tier3Deny)
	Domain       string        // Logical domain for filtering
	Description  string        // Concise summary for LLM discovery
	Capability   string        // Required T-0571 capability ("" = read/self, "admin" = project admin)
	ProjectScope bool          // True when endpoint operates on a project (supports X-ARK-Project)
}

var (
	rePolicyOrgUserPassword = regexp.MustCompile(`\A/api/org/users/[^/]+/password\z`)
	rePolicyOrgUserLinux    = regexp.MustCompile(`\A/api/org/users/[^/]+/linux-accounts(?:/[^/]+)?\z`)
	rePolicyOrgProjInvites  = regexp.MustCompile(`\A/api/org/projects/[^/]+/invites(?:/[^/]+(?:/revoke)?)?\z`)
	rePolicyOrgProject      = regexp.MustCompile(`\A/api/org/projects/[^/]+\z`)
	rePolicyGPUServerToggle = regexp.MustCompile(`\A/api/gpu/servers/[^/]+/toggle\z`)

	rePolicyUnit             = regexp.MustCompile(`\A/api/units/[^/]+\z`)
	rePolicyUnitComments     = regexp.MustCompile(`\A/api/units/[^/]+/comments\z`)
	rePolicyUnitCommentRes   = regexp.MustCompile(`\A/api/units/[^/]+/comments/\d+/resolve\z`)
	rePolicyUnitMembers      = regexp.MustCompile(`\A/api/units/[^/]+/members\z`)
	rePolicyUnitMemberDel    = regexp.MustCompile(`\A/api/units/[^/]+/members/[^/]+\z`)
	rePolicyUnitReview       = regexp.MustCompile(`\A/api/units/[^/]+/review\z`)
	rePolicyUnitClaimChecks  = regexp.MustCompile(`\A/api/units/[^/]+/claim-checks\z`)
	rePolicyUnitAutoResRead  = regexp.MustCompile(`\A/api/(?:agent/v1/)?units/[^/]+/auto-research(?:/rounds)?\z`)
	rePolicyUnitAutoResSafe  = regexp.MustCompile(`\A/api/(?:agent/v1/)?units/[^/]+/auto-research/(?:pause|stop|eval-job|config)\z`)
	rePolicyUnitAutoResCtrl  = regexp.MustCompile(`\A/api/(?:agent/v1/)?units/[^/]+/auto-research(?:/(?:resume|advance|rollback))?\z`)
	rePolicyUnitHistory      = regexp.MustCompile(`\A/api/units/[^/]+/history(?:/[^/]+)?\z`)
	rePolicyUnitHistRollback = regexp.MustCompile(`\A/api/units/[^/]+/history/[^/]+/rollback\z`)
	rePolicyUnitArchive      = regexp.MustCompile(`\A/api/units/[^/]+/archive\z`)
	rePolicyUnitRestore      = regexp.MustCompile(`\A/api/units/[^/]+/restore\z`)
	rePolicyUnitInsertBetw   = regexp.MustCompile(`\A/api/units/[^/]+/insert-between\z`)
	rePolicyUnitUngroup      = regexp.MustCompile(`\A/api/units/[^/]+/ungroup\z`)

	rePolicyAgentUnit     = regexp.MustCompile(`\A/api/agent/v1/units/[^/]+\z`)
	rePolicyAgentUnitSub  = regexp.MustCompile(`\A/api/agent/v1/units/[^/]+/(?:comments|members|links|review|claim-checks)\z`)
	rePolicyAgentUnitHist = regexp.MustCompile(`\A/api/agent/v1/units/[^/]+/history(?:/[^/]+)?\z`)
	rePolicyAgentLinkID   = regexp.MustCompile(`\A/api/agent/v1/links/\d+\z`)
	rePolicyAgentReview   = regexp.MustCompile(`\A/api/agent/v1/reviews/[^/]+\z`)
	rePolicyAgentGPUJob   = regexp.MustCompile(`\A/api/agent/v1/(?:gpu|queue)/jobs/[^/]+(?:/logs)?\z`)
	rePolicyAgentSetup    = regexp.MustCompile(`\A/api/agent/v1/setup/[a-z][a-z-]*\z`)

	rePolicyLinkID          = regexp.MustCompile(`\A/api/links/\d+\z`)
	rePolicyMediaInfo       = regexp.MustCompile(`\A/api/media/\d+\z`)
	rePolicyReview          = regexp.MustCompile(`\A/api/reviews/[^/]+\z`)
	rePolicyReviewDecide    = regexp.MustCompile(`\A/api/reviews/[^/]+/decide\z`)
	rePolicyReviewComments  = regexp.MustCompile(`\A/api/reviews/[^/]+/comments\z`)
	rePolicyReviewResolve   = regexp.MustCompile(`\A/api/reviews/[^/]+/comments/\d+/resolve\z`)
	rePolicyTrashUnit       = regexp.MustCompile(`\A/api/trash/[^/]+\z`)
	rePolicyBlackboxRestore = regexp.MustCompile(`\A/api/blackbox/[^/]+/restore\z`)

	rePolicySession         = regexp.MustCompile(`\A/api/agent-sessions/[^/]+\z`)
	rePolicySessionReadSub  = regexp.MustCompile(`\A/api/agent-sessions/[^/]+/(?:transcript|logs|artifacts|artifacts/read|media|approvals|notes|side-asks)\z`)
	rePolicySessionNotes    = regexp.MustCompile(`\A/api/agent-sessions/[^/]+/notes\z`)
	rePolicySessionValidate = regexp.MustCompile(`\A/api/agent-sessions/[^/]+/context/validate\z`)
	rePolicySessionMutate   = regexp.MustCompile(`\A/api/agent-sessions/[^/]+/(?:stop|archive|continue|fork|relaunch|input|steer)\z`)
	rePolicySessionApproval = regexp.MustCompile(`\A/api/agent-sessions/[^/]+/approvals/[^/]+\z`)
	rePolicySessionCtx      = regexp.MustCompile(`\A/api/session-contexts/[^/]+\z`)

	rePolicyGPUJob       = regexp.MustCompile(`\A/api/(?:gpu|queue)/jobs/[^/]+\z`)
	rePolicyGPUJobLogs   = regexp.MustCompile(`\A/api/(?:gpu|queue)/jobs/[^/]+/logs\z`)
	rePolicyGPUJobCancel = regexp.MustCompile(`\A/api/(?:gpu|queue)/jobs/[^/]+/cancel\z`)

	rePolicyWorkerJobs    = regexp.MustCompile(`\A/api/workers/[^/]+/jobs\z`)
	rePolicyWorkerJob     = regexp.MustCompile(`\A/api/workers/[^/]+/jobs/[^/]+\z`)
	rePolicyWorkerJobKill = regexp.MustCompile(`\A/api/workers/[^/]+/jobs/[^/]+/kill\z`)
	rePolicyWorkerSync    = regexp.MustCompile(`\A/api/workers/[^/]+/sync\z`)

	rePolicyInboxItemConfirm = regexp.MustCompile(`\A/api/inbox/items/[^/]+/(?:accept|delete|reject)\z`)
	rePolicySkill            = regexp.MustCompile(`\A/api/skills/[^/]+(?:/(?:prompt|agent))?\z`)
	rePolicySetupWrite       = regexp.MustCompile(`\A/api/setup/[^/]+(?:/[^/]+)*\z`)
)

func hasPathPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// normalizeAssistantAPIPath validates and normalizes a path for safety tier
// classification. Rejects traversal, backslashes, query/fragment smuggling,
// double slashes, control characters, and non-/api/ paths.
func normalizeAssistantAPIPath(raw string) (string, bool) {
	p := strings.TrimSpace(raw)
	if p == "" || !strings.HasPrefix(p, "/api/") {
		return "", false
	}
	if strings.ContainsAny(p, "?#\\\r\n\t\x00") {
		return "", false
	}
	for i := 0; i < len(p); i++ {
		if p[i] < 0x20 || p[i] == 0x7f {
			return "", false
		}
	}
	if strings.Contains(p, "//") {
		return "", false
	}
	// Check percent-decoded form as well so %2e%2e or %2f cannot evade denylist matching.
	decoded, err := url.PathUnescape(p)
	if err != nil {
		return "", false
	}
	if strings.ContainsAny(decoded, "?#\\\r\n\t\x00") || strings.Contains(decoded, "//") {
		return "", false
	}
	for _, candidate := range []string{p, decoded} {
		for _, seg := range strings.Split(candidate, "/") {
			if seg == "." || seg == ".." {
				return "", false
			}
		}
	}
	// Reject encoded path separators (%2f / %2F) inside a segment.
	low := strings.ToLower(p)
	if strings.Contains(low, "%2f") || strings.Contains(low, "%5c") || strings.Contains(low, "%00") {
		return "", false
	}
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		p = strings.TrimRight(p, "/")
	}
	if !strings.HasPrefix(p, "/api/") {
		return "", false
	}
	return p, true
}

// isExplicitTier3Denied enforces the hard Tier 3 denylist BEFORE any Tier 0/1/2
// matching so dangerous endpoints can never be matched by broader rules.
func isExplicitTier3Denied(method, path string) bool {
	// 1. Host RCE / local shell / host file reveal.
	if hasPathPrefix(path, "/api/workspace/terminals") ||
		hasPathPrefix(path, "/api/shells") ||
		path == "/api/open" ||
		path == "/api/local/open" ||
		path == "/api/project/reveal" {
		return true
	}

	// 2. Auth, session switching, passwords, and invites.
	if hasPathPrefix(path, "/api/auth") ||
		path == "/api/me/password" ||
		path == "/api/org/password" ||
		rePolicyOrgUserPassword.MatchString(path) ||
		strings.Contains(path, "/invites") {
		return true
	}

	// 3. Token, pairing, desktop link, ticket, and preview-token minting.
	if hasPathPrefix(path, "/api/personal/agent-tokens") ||
		hasPathPrefix(path, "/api/personal/inbox-tokens") ||
		hasPathPrefix(path, "/api/workers/token") ||
		hasPathPrefix(path, "/api/mobile") ||
		hasPathPrefix(path, "/api/desktop") ||
		strings.HasSuffix(path, "/preview-token") ||
		strings.HasSuffix(path, "/ticket") {
		return true
	}

	// 4. Org / RBAC / Server Admin / Credentials.
	if hasPathPrefix(path, "/api/org") {
		// All org writes are strictly Tier 3.
		if method != "GET" {
			return true
		}
		// Admin-only org endpoints remain strictly Tier 3 even on GET.
		if path == "/api/org/audit" ||
			hasPathPrefix(path, "/api/org/terminal") ||
			hasPathPrefix(path, "/api/org/session-isolation") ||
			hasPathPrefix(path, "/api/org/invite-settings") ||
			rePolicyOrgUserLinux.MatchString(path) ||
			rePolicyOrgProjInvites.MatchString(path) {
			return true
		}
	}
	if hasPathPrefix(path, "/api/server") ||
		hasPathPrefix(path, "/api/model-accounts") ||
		hasPathPrefix(path, "/api/personal/model-accounts") ||
		hasPathPrefix(path, "/api/project/model-accounts") ||
		hasPathPrefix(path, "/api/gpu/admin") ||
		path == "/api/gpu/servers/upsert" ||
		path == "/api/gpu/servers/toggle" ||
		rePolicyGPUServerToggle.MatchString(path) ||
		hasPathPrefix(path, "/api/assistant/config") ||
		hasPathPrefix(path, "/api/remote-access") ||
		hasPathPrefix(path, "/api/project/storage") ||
		hasPathPrefix(path, "/api/storage") {
		return true
	}
	if hasPathPrefix(path, "/api/providers/acp-engines") && method != "GET" {
		return true
	}

	// 5. Streams, WebSockets, Assistant recursion, raw binary uploads, push/task-agent APIs.
	if hasPathPrefix(path, "/api/chat") ||
		hasPathPrefix(path, "/api/plugins/ai") ||
		path == "/api/events" ||
		strings.HasSuffix(path, "/ws") ||
		strings.HasSuffix(path, "/stream") ||
		path == "/api/media/upload-stream" ||
		path == "/api/agent/v1/media/upload-stream" ||
		path == "/api/media/upload" ||
		path == "/api/media/project/upload" ||
		path == "/api/agent/v1/media/upload" ||
		path == "/api/agent/v1/assets/upload" ||
		strings.HasSuffix(path, "/upload") ||
		strings.HasSuffix(path, "/raw") ||
		strings.HasSuffix(path, "/thumb") ||
		strings.HasSuffix(path, "/download") ||
		path == "/api/me/avatar" ||
		strings.HasSuffix(path, "/avatar") ||
		hasPathPrefix(path, "/api/inbox/v1") ||
		hasPathPrefix(path, "/api/task-agent") ||
		hasPathPrefix(path, "/api/callbacks") {
		return true
	}

	return false
}

// routeSafetyTier returns the authoritative Assistant safety tier for (method, path).
// Explicit Tier 3 denylist rules run first; any route not explicitly listed in
// Tier 0, Tier 1, or Tier 2 defaults to Tier3Deny (default-deny).
func routeSafetyTier(method, rawPath string) AssistantTier {
	return routeSafetyTierWithBody(method, rawPath, nil)
}

// routeSafetyTierWithBody classifies (method, path, body), allowing explicit
// read-only dry_run previews (such as POST /api/project/branches/assign with
// dry_run=true) to run as Tier0Read without writing.
func routeSafetyTierWithBody(method, rawPath string, body *pyjson.Object) AssistantTier {
	m := strings.ToUpper(strings.TrimSpace(method))
	switch m {
	case "GET", "POST", "PATCH", "PUT", "DELETE":
	default:
		return Tier3Deny
	}
	path, ok := normalizeAssistantAPIPath(rawPath)
	if !ok {
		return Tier3Deny
	}
	if isExplicitTier3Denied(m, path) {
		return Tier3Deny
	}
	// Roadmap acceptance is a human-only confirmation on Map > Roadmap: the
	// Assistant may stage proposals with its propose_roadmap tool, but can
	// never accept/apply one (not even in full_access, and not through a
	// generic Tier 2 chat confirmation card).
	if m == "POST" && (path == "/api/project/schedules" || path == "/api/schedules" || path == "/api/agent/v1/schedules") && body != nil {
		switch strings.ToLower(strings.TrimSpace(pyjson.Str(body.Value("action")))) {
		case "accept_roadmap", "apply_roadmap":
			return Tier3Deny
		}
	}

	// ---------------- Tier 0: Safe Read ----------------
	if m == "GET" {
		if isTier0ReadPath(path) {
			return Tier0Read
		}
		return Tier3Deny
	}
	// Read-only POST probes (subset of isReadScopedPost that never mutate state).
	if m == "POST" {
		switch path {
		case "/api/gpu/probe", "/api/gpu/dispatch/prepare",
			"/api/skills/setup/discover", "/api/skills/setup/verify":
			return Tier0Read
		case "/api/project/branches/assign", "/api/agent/v1/project/branches/assign":
			if body != nil && pyjson.Truthy(body.Value("dry_run")) {
				return Tier0Read
			}
		}
		if rePolicySessionValidate.MatchString(path) || isReadOnlyComputeSkillPost(path) || isAutoResearchScreenPost(path) {
			return Tier0Read
		}
	}

	// ---------------- Tier 1: Normal Scoped Write ----------------
	if isTier1Write(m, path) {
		return Tier1Write
	}

	// ---------------- Tier 2: High-Impact / Destructive / Compute / Governance ----------------
	if isTier2Confirm(m, path) {
		return Tier2Confirm
	}

	// Default-deny: any unlisted route is strictly Tier3Deny.
	return Tier3Deny
}

func isTier0ReadPath(path string) bool {
	switch path {
	case "/api/health", "/api/bootstrap", "/api/revision", "/api/changes", "/api/unit-details",
		// Units, graph, timeline, topics, activity, trash, search
		"/api/units", "/api/units/batch", "/api/graph", "/api/graph/snapshot", "/api/graph/bodies",
		"/api/graph/activity", "/api/timeline", "/api/topics", "/api/activity", "/api/trash",
		"/api/search/nodes",
		// Reviews & Needs You
		"/api/reviews", "/api/needs/assigned", "/api/needs/new", "/api/needs/replies", "/api/needs/history",
		// Agent sessions, messages, conversations, presence, rules, prompts, notices
		"/api/agent-sessions", "/api/agent-sessions/groups", "/api/agent-sessions/presets",
		"/api/agent-sessions/start", "/api/agent-sessions/notices", "/api/session-notices",
		"/api/session-contexts", "/api/agent-messages", "/api/messages",
		"/api/agent-conversations", "/api/agent-conversations/thread",
		"/api/presence", "/api/agent-rules", "/api/prompts",
		// GPU, unified queue, workers, resources
		"/api/gpu/dashboard", "/api/gpu/status", "/api/gpu/servers", "/api/gpu/queue", "/api/gpu/jobs",
		"/api/queue/dashboard", "/api/queue/status", "/api/queue/jobs",
		"/api/workers", "/api/resources/graph", "/api/resources/connect",
		// Workspace (read-only), git graph, worktrees
		"/api/workspace/info", "/api/workspace/tree", "/api/workspace/search",
		"/api/workspace/grep", "/api/workspace/file", "/api/workspace/changes",
		"/api/workspace/diff", "/api/workspace/timeline", "/api/workspace/show",
		"/api/project/git-graph", "/api/git-graph", "/api/worktrees",
		// Inbox, notifications, me, board, settings
		"/api/inbox", "/api/inbox/count", "/api/notifications",
		"/api/me/board", "/api/me", "/api/me/device-aliases",
		"/api/settings/effective", "/api/personal/settings",
		// Projects, project overview/settings/assignees/mentions/branches/schedules/support/blackbox
		"/api/projects", "/api/project", "/api/project/overview", "/api/project/settings",
		"/api/project/assignees", "/api/project/mentions", "/api/project/support",
		"/api/project/branches", "/api/project/branches/suggest", "/api/project/branches/topic", "/api/project/branch-topic",
		"/api/project/schedules", "/api/project/schedules/transcript", "/api/schedules", "/api/project/roadmap",
		"/api/blackbox",
		// Setup, skills, providers (read-only), infohub, assistant read-only helpers, org self-summary
		"/api/setup/paths", "/api/setup/status",
		"/api/skills", "/api/skills/interface", "/api/skills/setup/state",
		"/api/providers", "/api/providers/acp-engines",
		"/api/infohub/candidates", "/api/infohub/browse", "/api/infohub/unit", "/api/infohub/graph",
		"/api/import/infohub/sources", "/api/import/infohub/preview",
		"/api/assistant/insights", "/api/assistant/dispatch", "/api/task-handoff",
		"/api/org",
		// Read-only agent API mirrors
		"/api/agent/v1/context", "/api/agent/v1/insights", "/api/agent/v1/units",
		"/api/agent/v1/reviews", "/api/agent/v1/markers", "/api/agent/v1/branches", "/api/agent/v1/roadmap",
		"/api/agent/v1/project/branches", "/api/agent/v1/project/branches/suggest",
		"/api/agent/v1/schedules", "/api/agent/v1/setup/paths", "/api/agent/v1/setup/status",
		"/api/agent/v1/rules", "/api/agent/v1/prompts", "/api/agent/v1/workers", "/api/agent/v1/gpu/jobs", "/api/agent/v1/queue/jobs":
		return true
	}

	return rePolicyUnit.MatchString(path) ||
		rePolicyUnitComments.MatchString(path) ||
		rePolicyUnitMembers.MatchString(path) ||
		rePolicyUnitReview.MatchString(path) ||
		rePolicyUnitClaimChecks.MatchString(path) ||
		path == autoResearchRunsPath ||
		rePolicyUnitAutoResRead.MatchString(path) ||
		rePolicyUnitHistory.MatchString(path) ||
		rePolicyReview.MatchString(path) ||
		rePolicySession.MatchString(path) ||
		rePolicySessionReadSub.MatchString(path) ||
		rePolicySessionCtx.MatchString(path) ||
		rePolicyGPUJob.MatchString(path) ||
		rePolicyGPUJobLogs.MatchString(path) ||
		rePolicyWorkerJobs.MatchString(path) ||
		rePolicyWorkerJob.MatchString(path) ||
		rePolicySkill.MatchString(path) ||
		rePolicyMediaInfo.MatchString(path) ||
		rePolicyOrgProject.MatchString(path) ||
		rePolicyAgentUnit.MatchString(path) ||
		rePolicyAgentUnitSub.MatchString(path) ||
		rePolicyAgentUnitHist.MatchString(path) ||
		rePolicyAgentReview.MatchString(path) ||
		rePolicyAgentGPUJob.MatchString(path)
}

func isTier1Write(method, path string) bool {
	switch method {
	case "POST":
		switch path {
		case "/api/units", "/api/agent/v1/units",
			"/api/links", "/api/agent/v1/links",
			"/api/reviews", "/api/agent/v1/reviews",
			"/api/messages", "/api/agent-messages",
			"/api/needs/seen", "/api/inbox/seen",
			"/api/agent-sessions/notices", "/api/session-notices",
			"/api/prompts", "/api/agent/v1/prompts":
			return true
		}
		if hasPathPrefix(path, "/api/session-notices") || hasPathPrefix(path, "/api/prompts") {
			return true
		}
		return rePolicyAgentUnit.MatchString(path) ||
			rePolicyUnitComments.MatchString(path) ||
			rePolicyUnitCommentRes.MatchString(path) ||
			rePolicyUnitMembers.MatchString(path) ||
			rePolicyUnitReview.MatchString(path) ||
			rePolicyUnitInsertBetw.MatchString(path) ||
			rePolicyReview.MatchString(path) ||
			rePolicyReviewComments.MatchString(path) ||
			rePolicyReviewResolve.MatchString(path) ||
			rePolicySessionNotes.MatchString(path) ||
			rePolicyUnitAutoResSafe.MatchString(path)

	case "PATCH":
		if hasPathPrefix(path, "/api/prompts") {
			return true
		}
		return rePolicyUnit.MatchString(path) ||
			rePolicyLinkID.MatchString(path) ||
			rePolicyAgentLinkID.MatchString(path) ||
			rePolicyUnitMembers.MatchString(path)

	case "DELETE":
		if hasPathPrefix(path, "/api/prompts") {
			return true
		}
		return rePolicyLinkID.MatchString(path) ||
			rePolicyAgentLinkID.MatchString(path) ||
			rePolicyUnitMemberDel.MatchString(path)
	}
	return false
}

func isTier2Confirm(method, path string) bool {
	switch method {
	case "DELETE":
		if path == "/api/project" ||
			path == "/api/trash" ||
			rePolicyTrashUnit.MatchString(path) ||
			rePolicyUnit.MatchString(path) ||
			rePolicySession.MatchString(path) ||
			hasPathPrefix(path, "/api/schedules") ||
			hasPathPrefix(path, "/api/project/schedules") {
			return true
		}

	case "PATCH":
		if path == "/api/project" ||
			path == "/api/project/settings" ||
			hasPathPrefix(path, "/api/agent-rules") ||
			hasPathPrefix(path, "/api/schedules") ||
			hasPathPrefix(path, "/api/project/schedules") ||
			rePolicySession.MatchString(path) {
			return true
		}

	case "PUT":
		if hasPathPrefix(path, "/api/agent-rules") {
			return true
		}

	case "POST":
		switch path {
		case "/api/trash/empty",
			"/api/units/batch", "/api/units/group",
			"/api/workspace/file", "/api/workspace/create", "/api/workspace/rename",
			"/api/workspace/delete", "/api/workspace/replace",
			"/api/project/archive", "/api/project/unarchive",
			"/api/projects",
			"/api/blackbox",
			"/api/gpu/jobs", "/api/gpu/jobs/watch", "/api/gpu/workflows",
			"/api/queue/jobs", "/api/queue/jobs/watch", "/api/queue/workflows",
			"/api/agent-sessions",
			"/api/task-handoff",
			"/api/project/schedules", "/api/schedules",
			"/api/project/branches/rename", "/api/project/branches/assign",
			"/api/agent/v1/project/branches/rename", "/api/agent/v1/project/branches/assign",
			"/api/inbox/accept", "/api/inbox/prefs",
			"/api/agent-rules",
			"/api/worktrees/create", "/api/worktrees/remove":
			return true
		}
		if hasPathPrefix(path, "/api/project-move") ||
			hasPathPrefix(path, "/api/import-ark") ||
			hasPathPrefix(path, "/api/worktrees") ||
			hasPathPrefix(path, "/api/schedules") ||
			hasPathPrefix(path, "/api/project/schedules") ||
			hasPathPrefix(path, "/api/agent-rules") {
			return true
		}
		return rePolicyUnitArchive.MatchString(path) ||
			rePolicyUnitRestore.MatchString(path) ||
			rePolicyUnitHistory.MatchString(path) ||
			rePolicyUnitHistRollback.MatchString(path) ||
			rePolicyUnitUngroup.MatchString(path) ||
			rePolicyBlackboxRestore.MatchString(path) ||
			rePolicyGPUJobCancel.MatchString(path) ||
			rePolicyWorkerJobs.MatchString(path) ||
			rePolicyWorkerJobKill.MatchString(path) ||
			rePolicyWorkerSync.MatchString(path) ||
			rePolicySessionMutate.MatchString(path) ||
			rePolicySessionApproval.MatchString(path) ||
			rePolicyReviewDecide.MatchString(path) ||
			rePolicyInboxItemConfirm.MatchString(path) ||
			rePolicySetupWrite.MatchString(path) ||
			rePolicyAgentSetup.MatchString(path) ||
			rePolicyUnitAutoResCtrl.MatchString(path)
	}
	return false
}

// AssistantAPICatalog returns the curated, compact endpoint directory exposed
// through ark_api_list (filtered per caller's live T-0571 capabilities).
// Tier 3 endpoints are NEVER included.
func AssistantAPICatalog() []AssistantAPIEndpoint {
	return []AssistantAPIEndpoint{
		// Units & Graph
		{Method: "GET", Path: "/api/units", Tier: Tier0Read, Domain: "units", Description: "List/filter project units (query: q, type, status, importance, tags, assignee, limit, offset, sort)", ProjectScope: true},
		{Method: "GET", Path: "/api/units/{id}", Tier: Tier0Read, Domain: "units", Description: "Get full unit details, body, links, and content_hash by UID or numeric id", ProjectScope: true},
		{Method: "POST", Path: "/api/units", Tier: Tier1Write, Domain: "units", Description: "Create a new unit (type, title, body, status, importance, tags, assignee)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "PATCH", Path: "/api/units/{id}", Tier: Tier1Write, Domain: "units", Description: "Update unit fields (title, body, status, importance, tags, assignee, start_at, end_at, review_note, review_kind, expected_hash)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "DELETE", Path: "/api/units/{id}", Tier: Tier2Confirm, Domain: "units", Description: "Archive/delete a unit (requires user confirmation)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "POST", Path: "/api/units/batch", Tier: Tier2Confirm, Domain: "units", Description: "Batch-update multiple units in one transaction (requires user confirmation)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/archive", Tier: Tier2Confirm, Domain: "units", Description: "Move a unit to Trash/archive (requires user confirmation)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/restore", Tier: Tier2Confirm, Domain: "units", Description: "Restore an archived unit from Trash (requires user confirmation)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "GET", Path: "/api/units/{id}/history", Tier: Tier0Read, Domain: "units", Description: "List text revision history of a unit", ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/history/{rev}/rollback", Tier: Tier2Confirm, Domain: "units", Description: "Roll back a unit to a prior revision (requires user confirmation)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "GET", Path: "/api/units/{id}/members", Tier: Tier0Read, Domain: "units", Description: "List members of a topic/group unit", ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/members", Tier: Tier1Write, Domain: "units", Description: "Add members to a topic/group unit", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "PATCH", Path: "/api/units/{id}/members", Tier: Tier1Write, Domain: "units", Description: "Update topic/group unit members", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "DELETE", Path: "/api/units/{id}/members/{member}", Tier: Tier1Write, Domain: "units", Description: "Remove a member from a topic/group unit", Capability: org.CapEditGraph, ProjectScope: true},

		// Graph, Timeline, Topics, Activity, Trash, Search, Links
		{Method: "GET", Path: "/api/graph", Tier: Tier0Read, Domain: "graph", Description: "Get filtered graph nodes and edges", ProjectScope: true},
		{Method: "GET", Path: "/api/graph/snapshot", Tier: Tier0Read, Domain: "graph", Description: "Get compact project graph snapshot", ProjectScope: true},
		{Method: "GET", Path: "/api/graph/activity", Tier: Tier0Read, Domain: "graph", Description: "Get recent graph activity per node", ProjectScope: true},
		{Method: "GET", Path: "/api/timeline", Tier: Tier0Read, Domain: "graph", Description: "Get chronological timeline of units", ProjectScope: true},
		{Method: "GET", Path: "/api/topics", Tier: Tier0Read, Domain: "graph", Description: "List topic hierarchy in the project", ProjectScope: true},
		{Method: "GET", Path: "/api/activity", Tier: Tier0Read, Domain: "graph", Description: "Get recent project activity log (query: limit)", ProjectScope: true},
		{Method: "GET", Path: "/api/search/nodes", Tier: Tier0Read, Domain: "graph", Description: "Search project nodes (query: q)", ProjectScope: true},
		{Method: "GET", Path: "/api/trash", Tier: Tier0Read, Domain: "graph", Description: "List archived/trashed units", ProjectScope: true},
		{Method: "DELETE", Path: "/api/trash", Tier: Tier2Confirm, Domain: "graph", Description: "Permanently empty Trash (requires user confirmation)", Capability: org.CapEditFiles, ProjectScope: true},
		{Method: "DELETE", Path: "/api/trash/{id}", Tier: Tier2Confirm, Domain: "graph", Description: "Permanently purge one trashed unit (requires user confirmation)", Capability: org.CapEditFiles, ProjectScope: true},
		{Method: "POST", Path: "/api/links", Tier: Tier1Write, Domain: "links", Description: "Create a directed link between two units (source, target, relation, note)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "PATCH", Path: "/api/links/{id}", Tier: Tier1Write, Domain: "links", Description: "Update relation of an existing link", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "DELETE", Path: "/api/links/{id}", Tier: Tier1Write, Domain: "links", Description: "Delete a link by numeric id", Capability: org.CapEditGraph, ProjectScope: true},

		// Comments
		{Method: "GET", Path: "/api/units/{id}/comments", Tier: Tier0Read, Domain: "comments", Description: "List comments on a unit", ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/comments", Tier: Tier1Write, Domain: "comments", Description: "Post a comment or reply on a unit (body, reply_to, kind)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/comments/{cid}/resolve", Tier: Tier1Write, Domain: "comments", Description: "Resolve or unresolve a unit comment (resolved)", Capability: org.CapEditGraph, ProjectScope: true},

		// Reviews, Claim Checks, Needs You
		{Method: "GET", Path: "/api/reviews", Tier: Tier0Read, Domain: "reviews", Description: "List review groups (query: status=review|sent-back, slim=1|0 or compact=1|0 [defaults to slim=1 for assistant], unit=<uid>, q=<search>, limit, offset; for a single unit's review rounds use GET /api/units/{id}/review)", ProjectScope: true},
		{Method: "GET", Path: "/api/reviews/{id}", Tier: Tier0Read, Domain: "reviews", Description: "Get one review group with members, rounds, comments, and claim checks", ProjectScope: true},
		{Method: "GET", Path: "/api/units/{id}/review", Tier: Tier0Read, Domain: "reviews", Description: "Get review rounds, note, anchors, and claim checks for a unit", ProjectScope: true},
		{Method: "GET", Path: "/api/units/{id}/claim-checks", Tier: Tier0Read, Domain: "reviews", Description: "Run/read claim-check verification report for a unit", ProjectScope: true},
		{Method: "POST", Path: "/api/reviews", Tier: Tier1Write, Domain: "reviews", Description: "Create a review group (title, summary, review_note, members)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "POST", Path: "/api/reviews/{id}", Tier: Tier1Write, Domain: "reviews", Description: "Update or resubmit a review group", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "POST", Path: "/api/reviews/{id}/comments", Tier: Tier1Write, Domain: "reviews", Description: "Post a comment on a review group", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "POST", Path: "/api/reviews/{id}/comments/{cid}/resolve", Tier: Tier1Write, Domain: "reviews", Description: "Resolve or unresolve a review group comment", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "POST", Path: "/api/reviews/{id}/decide", Tier: Tier2Confirm, Domain: "reviews", Description: "Accept or send back a review group (requires user confirmation)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "GET", Path: "/api/needs/assigned", Tier: Tier0Read, Domain: "reviews", Description: "List units assigned to you in the project", ProjectScope: true},
		{Method: "GET", Path: "/api/needs/new", Tier: Tier0Read, Domain: "reviews", Description: "List unseen Needs You items in the project", ProjectScope: true},
		{Method: "GET", Path: "/api/needs/replies", Tier: Tier0Read, Domain: "reviews", Description: "List pending replies to your comments", ProjectScope: true},
		{Method: "GET", Path: "/api/needs/history", Tier: Tier0Read, Domain: "reviews", Description: "List handled Needs You history", ProjectScope: true},
		{Method: "POST", Path: "/api/needs/seen", Tier: Tier1Write, Domain: "reviews", Description: "Mark Needs You items as seen or cleared", ProjectScope: true},

		// Agent Sessions, Messages, Presence, Rules, Prompts
		{Method: "GET", Path: "/api/agent-sessions", Tier: Tier0Read, Domain: "sessions", Description: "List agent sessions (query: scope=all for cross-project)", ProjectScope: true},
		{Method: "GET", Path: "/api/agent-sessions/{id}", Tier: Tier0Read, Domain: "sessions", Description: "Get agent session metadata and live state", ProjectScope: true},
		{Method: "GET", Path: "/api/agent-sessions/{id}/transcript", Tier: Tier0Read, Domain: "sessions", Description: "Read agent session transcript items (query: tail)", ProjectScope: true},
		{Method: "GET", Path: "/api/agent-sessions/{id}/logs", Tier: Tier0Read, Domain: "sessions", Description: "Read agent session raw logs", ProjectScope: true},
		{Method: "GET", Path: "/api/agent-sessions/{id}/artifacts", Tier: Tier0Read, Domain: "sessions", Description: "List artifacts produced by an agent session", ProjectScope: true},
		{Method: "GET", Path: "/api/agent-sessions/{id}/approvals", Tier: Tier0Read, Domain: "sessions", Description: "List pending tool approvals of an agent session", ProjectScope: true},
		{Method: "GET", Path: "/api/agent-sessions/{id}/notes", Tier: Tier0Read, Domain: "sessions", Description: "List zero-wakeup pending notes for an agent session", ProjectScope: true},
		{Method: "POST", Path: "/api/agent-sessions/{id}/notes", Tier: Tier1Write, Domain: "sessions", Description: "Append a zero-wakeup note to an agent session (body, kind, unit)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/agent-sessions", Tier: Tier2Confirm, Domain: "sessions", Description: "Launch a new agent session (requires user confirmation)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/agent-sessions/{id}/stop", Tier: Tier2Confirm, Domain: "sessions", Description: "Stop a running agent session (requires user confirmation)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/agent-sessions/{id}/continue", Tier: Tier2Confirm, Domain: "sessions", Description: "Resume/continue an agent session (requires user confirmation)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/agent-sessions/{id}/fork", Tier: Tier2Confirm, Domain: "sessions", Description: "Fork an agent session (requires user confirmation)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/agent-sessions/{id}/archive", Tier: Tier2Confirm, Domain: "sessions", Description: "Archive an agent session (requires user confirmation)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "DELETE", Path: "/api/agent-sessions/{id}", Tier: Tier2Confirm, Domain: "sessions", Description: "Delete an agent session (requires user confirmation)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/agent-sessions/{id}/approvals/{approval_id}", Tier: Tier2Confirm, Domain: "sessions", Description: "Approve or deny a pending session tool approval (requires user confirmation)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "GET", Path: "/api/agent-sessions/notices", Tier: Tier0Read, Domain: "sessions", Description: "Get session completion/waiting notices", ProjectScope: true},
		{Method: "POST", Path: "/api/agent-sessions/notices", Tier: Tier1Write, Domain: "sessions", Description: "Mark session notices as seen", ProjectScope: true},
		{Method: "GET", Path: "/api/session-contexts", Tier: Tier0Read, Domain: "sessions", Description: "List saved session context bundles", ProjectScope: true},
		{Method: "GET", Path: "/api/agent-messages", Tier: Tier0Read, Domain: "sessions", Description: "List agent messages in the project", ProjectScope: true},
		{Method: "POST", Path: "/api/agent-messages", Tier: Tier1Write, Domain: "sessions", Description: "Post a message for agents in the project (body, unit, target)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "GET", Path: "/api/presence", Tier: Tier0Read, Domain: "sessions", Description: "Get live agent presence across project units", ProjectScope: true},
		{Method: "GET", Path: "/api/agent-rules", Tier: Tier0Read, Domain: "sessions", Description: "Read effective personal and project agent rules", ProjectScope: true},
		{Method: "POST", Path: "/api/agent-rules", Tier: Tier2Confirm, Domain: "sessions", Description: "Update personal or project agent rules (requires user confirmation)", Capability: org.CapManageProject, ProjectScope: true},
		{Method: "GET", Path: "/api/prompts", Tier: Tier0Read, Domain: "prompts", Description: "List personal and project custom prompts and Home pins", ProjectScope: true},
		{Method: "POST", Path: "/api/prompts", Tier: Tier1Write, Domain: "prompts", Description: "Save, delete, or pin personal prompts (project scope requires admin)", ProjectScope: true},

		// GPU, Workers, Resources
		{Method: "GET", Path: "/api/gpu/dashboard", Tier: Tier0Read, Domain: "gpu", Description: "Get GPU cluster dashboard: servers, telemetry, queue, and recent jobs", ProjectScope: true},
		{Method: "GET", Path: "/api/gpu/status", Tier: Tier0Read, Domain: "gpu", Description: "Get live GPU server utilization status", ProjectScope: true},
		{Method: "GET", Path: "/api/gpu/servers", Tier: Tier0Read, Domain: "gpu", Description: "List configured GPU servers visible to caller", ProjectScope: true},
		{Method: "GET", Path: "/api/gpu/queue", Tier: Tier0Read, Domain: "gpu", Description: "Get GPU job queue status", ProjectScope: true},
		{Method: "GET", Path: "/api/gpu/jobs", Tier: Tier0Read, Domain: "gpu", Description: "List GPU jobs in the project", ProjectScope: true},
		{Method: "GET", Path: "/api/gpu/jobs/{id}", Tier: Tier0Read, Domain: "gpu", Description: "Get status and details of one GPU job", ProjectScope: true},
		{Method: "GET", Path: "/api/gpu/jobs/{id}/logs", Tier: Tier0Read, Domain: "gpu", Description: "Read logs of one GPU job", ProjectScope: true},
		{Method: "POST", Path: "/api/gpu/probe", Tier: Tier0Read, Domain: "gpu", Description: "Run a read-only GPU server health/availability probe", ProjectScope: true},
		{Method: "POST", Path: "/api/gpu/jobs", Tier: Tier2Confirm, Domain: "gpu", Description: "Submit a GPU compute job (requires user confirmation)", Capability: org.CapUseGPU, ProjectScope: true},
		{Method: "POST", Path: "/api/gpu/workflows", Tier: Tier2Confirm, Domain: "gpu", Description: "Submit a multi-stage GPU workflow (requires user confirmation)", Capability: org.CapUseGPU, ProjectScope: true},
		{Method: "POST", Path: "/api/gpu/jobs/{id}/cancel", Tier: Tier2Confirm, Domain: "gpu", Description: "Cancel a running/queued GPU job (requires user confirmation)", Capability: org.CapUseGPU, ProjectScope: true},
		{Method: "GET", Path: "/api/workers", Tier: Tier0Read, Domain: "workers", Description: "List caller's connected remote workstation workers"},
		{Method: "GET", Path: "/api/workers/{id}/jobs", Tier: Tier0Read, Domain: "workers", Description: "List jobs running on a remote worker"},
		{Method: "GET", Path: "/api/workers/{id}/jobs/{job_id}", Tier: Tier0Read, Domain: "workers", Description: "Poll status and output of a remote worker job"},
		{Method: "POST", Path: "/api/workers/{id}/jobs", Tier: Tier2Confirm, Domain: "workers", Description: "Run a command job on a remote worker (requires user confirmation)", Capability: org.CapRunAgents},
		{Method: "POST", Path: "/api/workers/{id}/jobs/{job_id}/kill", Tier: Tier2Confirm, Domain: "workers", Description: "Kill a running remote worker job (requires user confirmation)", Capability: org.CapRunAgents},
		{Method: "GET", Path: "/api/resources/graph", Tier: Tier0Read, Domain: "resources", Description: "Get resource/device graph for the project", ProjectScope: true},

		// Workspace, Git Graph, Worktrees
		{Method: "GET", Path: "/api/workspace/info", Tier: Tier0Read, Domain: "workspace", Description: "Get project workspace path, git status summary, and metadata", ProjectScope: true},
		{Method: "GET", Path: "/api/workspace/tree", Tier: Tier0Read, Domain: "workspace", Description: "List directory tree in project workspace (query: path, depth)", ProjectScope: true},
		{Method: "GET", Path: "/api/workspace/search", Tier: Tier0Read, Domain: "workspace", Description: "Search workspace filenames (query: q, limit)", ProjectScope: true},
		{Method: "GET", Path: "/api/workspace/grep", Tier: Tier0Read, Domain: "workspace", Description: "Search workspace file contents with ripgrep/regex (query: q, glob, case, limit)", ProjectScope: true},
		{Method: "GET", Path: "/api/workspace/file", Tier: Tier0Read, Domain: "workspace", Description: "Read a workspace text file and its base_hash (query: path)", ProjectScope: true},
		{Method: "GET", Path: "/api/workspace/changes", Tier: Tier0Read, Domain: "workspace", Description: "List uncommitted git changes in workspace (query: base)", ProjectScope: true},
		{Method: "GET", Path: "/api/workspace/diff", Tier: Tier0Read, Domain: "workspace", Description: "Get git diff for one workspace file (query: path, base)", ProjectScope: true},
		{Method: "GET", Path: "/api/workspace/timeline", Tier: Tier0Read, Domain: "workspace", Description: "Get git commit timeline for workspace or file (query: path, limit)", ProjectScope: true},
		{Method: "GET", Path: "/api/workspace/show", Tier: Tier0Read, Domain: "workspace", Description: "Read a file at a specific git revision (query: path, rev)", ProjectScope: true},
		{Method: "POST", Path: "/api/workspace/file", Tier: Tier2Confirm, Domain: "workspace", Description: "Write/overwrite a workspace file (requires user confirmation)", Capability: org.CapEditFiles, ProjectScope: true},
		{Method: "POST", Path: "/api/workspace/create", Tier: Tier2Confirm, Domain: "workspace", Description: "Create a workspace file or directory (requires user confirmation)", Capability: org.CapEditFiles, ProjectScope: true},
		{Method: "POST", Path: "/api/workspace/rename", Tier: Tier2Confirm, Domain: "workspace", Description: "Rename/move a workspace path (requires user confirmation)", Capability: org.CapEditFiles, ProjectScope: true},
		{Method: "POST", Path: "/api/workspace/delete", Tier: Tier2Confirm, Domain: "workspace", Description: "Delete a workspace file or directory (requires user confirmation)", Capability: org.CapEditFiles, ProjectScope: true},
		{Method: "POST", Path: "/api/workspace/replace", Tier: Tier2Confirm, Domain: "workspace", Description: "Search-and-replace across workspace files (requires user confirmation)", Capability: org.CapEditFiles, ProjectScope: true},
		{Method: "GET", Path: "/api/project/git-graph", Tier: Tier0Read, Domain: "workspace", Description: "Get read-only git commit graph for the project", ProjectScope: true},
		{Method: "GET", Path: "/api/worktrees", Tier: Tier0Read, Domain: "workspace", Description: "List git worktrees for the project", ProjectScope: true},
		{Method: "POST", Path: "/api/worktrees/create", Tier: Tier2Confirm, Domain: "workspace", Description: "Create a git worktree (requires user confirmation)", Capability: org.CapManageProject, ProjectScope: true},
		{Method: "POST", Path: "/api/worktrees/remove", Tier: Tier2Confirm, Domain: "workspace", Description: "Remove a git worktree (requires user confirmation)", Capability: org.CapManageProject, ProjectScope: true},

		// Board, Inbox, Notifications, Me, Settings
		{Method: "GET", Path: "/api/me/board", Tier: Tier0Read, Domain: "board", Description: "Get cross-project My Board: pending decisions, reviews, replies, waiting sessions, and assignments (query: project, fresh)"},
		{Method: "GET", Path: "/api/notifications", Tier: Tier0Read, Domain: "board", Description: "Get cross-project notification feed"},
		{Method: "GET", Path: "/api/me", Tier: Tier0Read, Domain: "board", Description: "Get current signed-in account profile"},
		{Method: "GET", Path: "/api/settings/effective", Tier: Tier0Read, Domain: "board", Description: "Get effective UI and personal settings", ProjectScope: true},
		{Method: "GET", Path: "/api/inbox", Tier: Tier0Read, Domain: "inbox", Description: "List personal Inbox items, counts, and triage proposals"},
		{Method: "GET", Path: "/api/inbox/count", Tier: Tier0Read, Domain: "inbox", Description: "Get open and unseen personal Inbox counts"},
		{Method: "POST", Path: "/api/inbox/seen", Tier: Tier1Write, Domain: "inbox", Description: "Mark personal Inbox items as read"},
		{Method: "POST", Path: "/api/inbox/items/{id}/accept", Tier: Tier2Confirm, Domain: "inbox", Description: "Accept and file an Inbox item into a project (requires user confirmation)"},
		{Method: "POST", Path: "/api/inbox/items/{id}/reject", Tier: Tier2Confirm, Domain: "inbox", Description: "Reject an Inbox item (requires user confirmation)"},
		{Method: "POST", Path: "/api/inbox/items/{id}/delete", Tier: Tier2Confirm, Domain: "inbox", Description: "Delete an Inbox item (requires user confirmation)"},

		// Project, Branches, Schedules, Blackbox, Setup, Skills, Providers, InfoHub, Media
		{Method: "GET", Path: "/api/projects", Tier: Tier0Read, Domain: "project", Description: "List all accessible projects with review/activity summaries"},
		{Method: "GET", Path: "/api/project", Tier: Tier0Read, Domain: "project", Description: "Get full current project payload, stats, and summary", ProjectScope: true},
		{Method: "GET", Path: "/api/project/overview", Tier: Tier0Read, Domain: "project", Description: "Get project overview metrics and recent highlights", ProjectScope: true},
		{Method: "GET", Path: "/api/project/settings", Tier: Tier0Read, Domain: "project", Description: "Get project settings", ProjectScope: true},
		{Method: "GET", Path: "/api/project/assignees", Tier: Tier0Read, Domain: "project", Description: "List assignable project members", ProjectScope: true},
		{Method: "GET", Path: "/api/project/mentions", Tier: Tier0Read, Domain: "project", Description: "List mentionable people and agents in the project", ProjectScope: true},
		{Method: "GET", Path: "/api/project/branches", Tier: Tier0Read, Domain: "project", Description: "List research branches/lines of work in the project", ProjectScope: true},
		{Method: "GET", Path: "/api/project/branches/suggest", Tier: Tier0Read, Domain: "project", Description: "Suggest research branch tags for untagged units from part_of/derived_from graph structure (read-only)", ProjectScope: true},
		{Method: "POST", Path: "/api/project/branches/rename", Tier: Tier2Confirm, Domain: "project", Description: "Rename or move a research branch and its sub-branches (body: from, to, units, dry_run; requires user confirmation)", Capability: org.CapManageProject, ProjectScope: true},
		{Method: "POST", Path: "/api/project/branches/assign", Tier: Tier2Confirm, Domain: "project", Description: "Batch assign/replace/remove a research branch tag on units or part_of subtrees (body: branch, units, subtree, mode=add|replace|remove, dry_run; dry_run=true previews without writing)", Capability: org.CapEditGraph, ProjectScope: true},
		{Method: "PATCH", Path: "/api/project/settings", Tier: Tier2Confirm, Domain: "project", Description: "Modify project settings (requires user confirmation)", Capability: org.CapManageProject, ProjectScope: true},
		{Method: "POST", Path: "/api/project/archive", Tier: Tier2Confirm, Domain: "project", Description: "Archive the project making it read-only (requires user confirmation)", Capability: "admin", ProjectScope: true},
		{Method: "POST", Path: "/api/project/unarchive", Tier: Tier2Confirm, Domain: "project", Description: "Unarchive a project (requires user confirmation)", Capability: "admin", ProjectScope: true},
		{Method: "DELETE", Path: "/api/project", Tier: Tier2Confirm, Domain: "project", Description: "Delete the project (requires user confirmation)", Capability: "admin", ProjectScope: true},
		{Method: "GET", Path: "/api/project/schedules", Tier: Tier0Read, Domain: "schedules", Description: "List scheduled Assistant tasks and recent runs", ProjectScope: true},
		{Method: "GET", Path: "/api/project/schedules/transcript", Tier: Tier0Read, Domain: "schedules", Description: "Read transcript of one scheduled task run (query: run)", ProjectScope: true},
		{Method: "POST", Path: "/api/project/schedules", Tier: Tier2Confirm, Domain: "schedules", Description: "Create, edit, delete, or run a scheduled Assistant task (requires user confirmation)", Capability: org.CapManageProject, ProjectScope: true},
		{Method: "GET", Path: "/api/blackbox", Tier: Tier0Read, Domain: "project", Description: "List Blackbox backup snapshots of the project", ProjectScope: true},
		{Method: "POST", Path: "/api/blackbox/{id}/restore", Tier: Tier2Confirm, Domain: "project", Description: "Restore project database from a Blackbox backup snapshot (requires user confirmation)", Capability: org.CapManageProject, ProjectScope: true},
		{Method: "GET", Path: "/api/setup/paths", Tier: Tier0Read, Domain: "system", Description: "Get task-space and workspace paths on this device", ProjectScope: true},
		{Method: "GET", Path: "/api/setup/status", Tier: Tier0Read, Domain: "system", Description: "Get setup health check status", ProjectScope: true},
		{Method: "GET", Path: "/api/skills", Tier: Tier0Read, Domain: "skills", Description: "List installed ARK skills", ProjectScope: true},
		{Method: "POST", Path: "/api/skills/rrsi/round", Tier: Tier0Read, Domain: "skills", Description: "Evaluate an RRSI candidate round (pure compute, read-only)", ProjectScope: true},
		{Method: "POST", Path: "/api/skills/rrsi/history", Tier: Tier0Read, Domain: "skills", Description: "Compute RRSI edit-history snapshot and stall/prune state (read-only)", ProjectScope: true},
		{Method: "POST", Path: "/api/skills/rrsi/leakage", Tier: Tier0Read, Domain: "skills", Description: "Scan candidate diff or text for evaluation leakage (read-only)", ProjectScope: true},
		{Method: "POST", Path: "/api/skills/auto-research/decide", Tier: Tier0Read, Domain: "skills", Description: "Evaluate an Auto-Research round for Keep/Discard/Escalate (pure compute, read-only)", ProjectScope: true},
		{Method: "POST", Path: "/api/skills/auto-research/validate", Tier: Tier0Read, Domain: "skills", Description: "Validate an Auto-Research experiment_spec.json or budget payload (read-only)", ProjectScope: true},
		{Method: "POST", Path: "/api/skills/repo-maintenance/validate", Tier: Tier0Read, Domain: "skills", Description: "Validate a repo-maintenance preflight verification report or checklist (pure compute, read-only)", ProjectScope: true},
		{Method: "GET", Path: "/api/units/{id}/auto-research", Tier: Tier0Read, Domain: "skills", Description: "Inspect Auto-Research loop status, rounds, and parsed ark-metrics on a task or experiment", ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/auto-research/pause", Tier: Tier1Write, Domain: "skills", Description: "Pause an active Auto-Research loop", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/auto-research/stop", Tier: Tier1Write, Domain: "skills", Description: "Stop an active Auto-Research loop", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/auto-research/eval-job", Tier: Tier1Write, Domain: "skills", Description: "Bind an async GPU evaluation job to an active Auto-Research loop", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/auto-research/config", Tier: Tier1Write, Domain: "skills", Description: "Update operational settings on an Auto-Research loop (tuning/budget/target fields require per-run agent_permissions; safety rules/permissions are human-only)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "POST", Path: "/api/units/{id}/auto-research", Tier: Tier2Confirm, Domain: "skills", Description: "Enable/configure an Auto-Research loop on a task (requires user confirmation)", Capability: org.CapRunAgents, ProjectScope: true},
		{Method: "GET", Path: "/api/providers", Tier: Tier0Read, Domain: "system", Description: "List available agent CLI providers and models", ProjectScope: true},
		{Method: "GET", Path: "/api/providers/acp-engines", Tier: Tier0Read, Domain: "system", Description: "List configured declarative ACP engines (read-only)", ProjectScope: true},
		{Method: "GET", Path: "/api/infohub/candidates", Tier: Tier0Read, Domain: "infohub", Description: "List available InfoHub SQLite databases", ProjectScope: true},
		{Method: "GET", Path: "/api/infohub/browse", Tier: Tier0Read, Domain: "infohub", Description: "Browse/search InfoHub topics", ProjectScope: true},
		{Method: "GET", Path: "/api/infohub/unit", Tier: Tier0Read, Domain: "infohub", Description: "Get one InfoHub topic detail (query: key)", ProjectScope: true},
		{Method: "GET", Path: "/api/media/{id}", Tier: Tier0Read, Domain: "units", Description: "Get metadata for a media attachment by numeric id", ProjectScope: true},
	}
}
