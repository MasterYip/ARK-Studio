// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Interactive Assistant roadmap proposal tool (T-0866): stages the same
// human-confirmed roadmap acceptance card as scheduled tasks and coding
// agents, under source_kind "assistant".  It never writes the live roadmap.

import (
	"context"
	"errors"
	"strings"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/store"
)

func (b *assistantAPIBridge) ProposeRoadmap(ctx context.Context, req chat.RoadmapProposalReq) (*pyjson.Object, error) {
	rc := b.reqFor(ctx)
	if b.permissionMode(rc) == assistcfg.PermissionReadOnly {
		return pyjson.NewObject("ok", false, "code", chat.CodePermissionModeDenied,
			"permission_mode", assistcfg.PermissionReadOnly, "status", int64(403),
			"error", "Blocked by Assistant permission_mode (read_only): propose_roadmap is not allowed in read_only mode."), nil
	}
	pid, _, p, err := b.resolveProject(rc, req.Project)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return pyjson.NewObject("ok", false, "error", "No project is available."), nil
	}
	if rc.mobileSession != nil && rc.mobileSession.Permission == "read_only" {
		return pyjson.NewObject("ok", false, "code", "MOBILE_READ_ONLY", "status", int64(403),
			"error", "This paired device has read-only access and cannot stage roadmap proposals."), nil
	}
	if rc.app.Auth() != nil && !rc.projectCapsFor(pid).Has(org.CapEditGraph) {
		return pyjson.NewObject("ok", false, "code", codeCapabilityForbidden, "status", int64(403),
			"error", capabilityDeniedMessage(org.CapEditGraph)), nil
	}
	if p.Store.Archived() {
		return pyjson.NewObject("ok", false, "code", store.ArchivedCode, "status", int64(409),
			"error", "this project is archived and read-only"), nil
	}
	sourceID := ""
	if rc.r != nil {
		if sid, _ := rc.agentSessionLink(); sid != "" {
			sourceID = sid
		}
	}
	if sourceID == "" {
		sourceID = rc.actor()
	}
	if sourceID == "" {
		sourceID = "user"
	}
	sourceName := rc.actor()
	if sourceName == "" {
		sourceName = "Assistant"
	}
	actor := "assistant:" + rc.actor()
	if rc.actor() == "" {
		actor = "assistant:local"
	}
	summary := strings.TrimSpace(req.Summary)
	if summary == "" {
		summary = roadmapSummaryForScope(req.Scope, req.BaseRevision, req.Roadmap)
	}
	res, err := stageRoadmapProposal(ctx, p, roadmapProposalStageRequest{
		SourceKind: store.RoadmapSourceAssistant, SourceID: sourceID, SourceName: sourceName,
		Scope: req.Scope, BaseRevision: req.BaseRevision, Doc: req.Roadmap, Summary: summary,
		Proposals: []any{roadmapProposalOp(req.Scope, req.BaseRevision, req.Roadmap)},
		Actor:     actor, Who: rc.who(p),
	})
	if err != nil {
		var ae *ApiError
		if errors.As(err, &ae) {
			return pyjson.NewObject("ok", false, "status", int64(ae.Status), "code", ae.Code, "error", ae.Message), nil
		}
		var se *store.Error
		if errors.As(err, &se) {
			return pyjson.NewObject("ok", false, "status", int64(400), "error", se.Message), nil
		}
		return nil, err
	}
	invalidateBoardCache()
	rc.app.onUnitNeedsReview(p, res.Unit, rc.actor())
	out := pyjson.NewObject(
		"ok", true, "proposed", true,
		"run", res.Proposal.ID, "review_unit", res.Proposal.ReviewUnit,
		"scope", res.Proposal.Scope, "base_revision", res.Proposal.BaseRevision,
		"deep_link", "#/map?roadmap=1&proposal="+res.Proposal.ID,
		"note", "请到「地图 › 路线图」预览并接受该路线图建议；接受前不会改动已生效路线图。",
	)
	if len(res.Warnings) > 0 {
		out.Set("warnings", roadmapWarnings(res.Warnings))
	}
	return out, nil
}
