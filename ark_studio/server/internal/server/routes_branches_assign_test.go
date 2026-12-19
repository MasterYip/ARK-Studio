// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestBranchAssignModesSubtreeDryRunAndCapabilities(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	owner := hdrWithProject(sessionCookie(app, "owner"), projectID)

	createUnit := func(typ, title string, tags ...string) string {
		body := map[string]any{"type": typ, "title": title}
		if len(tags) > 0 {
			anyTags := make([]any, len(tags))
			for i, tg := range tags {
				anyTags[i] = tg
			}
			body["tags"] = anyTags
		}
		r := gpuCall(t, app, "POST", "/api/units", body, owner)
		if r.code != 200 {
			t.Fatalf("create %s: %d %s", title, r.code, r.raw)
		}
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	linkPartOf := func(child, parent string) {
		r := gpuCall(t, app, "POST", "/api/links", map[string]any{
			"source": child, "target": parent, "relation": "part_of",
		}, owner)
		if r.code != 200 {
			t.Fatalf("link %s->%s: %d %s", child, parent, r.code, r.raw)
		}
	}
	unitTags := func(uid string) []string {
		r := gpuCall(t, app, "GET", "/api/units/"+uid, nil, owner)
		if r.code != 200 {
			t.Fatalf("get %s: %d %s", uid, r.code, r.raw)
		}
		raw, _ := r.body["unit"].(map[string]any)["tags"].([]any)
		out := make([]string, 0, len(raw))
		for _, v := range raw {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	hasTag := func(tags []string, want string) bool {
		for _, tg := range tags {
			if tg == want {
				return true
			}
		}
		return false
	}

	rootUID := createUnit("task", "Root Goal", "branch:legacy")
	childUID := createUnit("task", "Child Task", "branch:old-a", "branch:old-b")
	grandUID := createUnit("experiment", "Grandchild Exp")
	otherUID := createUnit("note", "Standalone Note")
	linkPartOf(childUID, rootUID)
	linkPartOf(grandUID, childUID)

	// 1. Invalid branch name & invalid mode rejected with 400.
	if r := gpuCall(t, app, "POST", branchAssignPath, map[string]any{
		"branch": "bad//name", "units": []any{rootUID},
	}, owner); r.code != 400 {
		t.Fatalf("invalid branch: want 400, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", branchAssignPath, map[string]any{
		"branch": "hoi/pilot", "units": []any{rootUID}, "mode": "overwrite",
	}, owner); r.code != 400 {
		t.Fatalf("invalid mode: want 400, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", branchAssignPath, map[string]any{
		"branch": "hoi/pilot", "units": []any{},
	}, owner); r.code != 400 {
		t.Fatalf("empty units: want 400, got %d %s", r.code, r.raw)
	}

	// 2. dry_run=true with subtree=true previews all 3 units without writing (accepts optional branch: prefix).
	dry := gpuCall(t, app, "POST", branchAssignPath, map[string]any{
		"branch": "branch:hoi/pilot", "units": []any{rootUID}, "subtree": true, "mode": "add", "dry_run": true,
	}, owner)
	if dry.code != 200 || dry.body["dry_run"] != true || dry.body["branch"] != "hoi/pilot" || dry.body["tag"] != "branch:hoi/pilot" {
		t.Fatalf("dry_run assign: %d %s", dry.code, dry.raw)
	}
	if int(dry.body["matched"].(float64)) != 3 || int(dry.body["changed"].(float64)) != 3 {
		t.Fatalf("dry_run counts: %s", dry.raw)
	}
	if hasTag(unitTags(grandUID), "branch:hoi/pilot") {
		t.Fatalf("dry_run mutated grandchild tags: %v", unitTags(grandUID))
	}

	// 3. Policy classification: dry_run=true -> Tier0Read, mutating assign -> Tier2Confirm.
	if got := routeSafetyTierWithBody("POST", branchAssignPath, pyjson.NewObject("dry_run", true)); got != Tier0Read {
		t.Errorf("assign dry_run=true tier = %v, want Tier0Read", got)
	}
	if got := routeSafetyTierWithBody("POST", branchAssignPath, pyjson.NewObject("dry_run", false)); got != Tier2Confirm {
		t.Errorf("assign dry_run=false tier = %v, want Tier2Confirm", got)
	}
	if got := routeSafetyTier("POST", branchAssignPath); got != Tier2Confirm {
		t.Errorf("assign nil body tier = %v, want Tier2Confirm", got)
	}

	// 4. mode=add (default) with subtree=true writes branch:hoi/pilot on all 3 units while preserving existing branch tags.
	addRes := gpuCall(t, app, "POST", branchAssignPath, map[string]any{
		"branch": "hoi/pilot", "units": []any{rootUID}, "subtree": true,
	}, owner)
	if addRes.code != 200 || addRes.body["batch"] == nil || int(addRes.body["changed"].(float64)) != 3 {
		t.Fatalf("add subtree: %d %s", addRes.code, addRes.raw)
	}
	for _, uid := range []string{rootUID, childUID, grandUID} {
		if !hasTag(unitTags(uid), "branch:hoi/pilot") {
			t.Errorf("%s missing branch:hoi/pilot after add: %v", uid, unitTags(uid))
		}
	}
	if !hasTag(unitTags(childUID), "branch:old-a") || !hasTag(unitTags(childUID), "branch:old-b") {
		t.Errorf("add mode must preserve existing branch tags on child: %v", unitTags(childUID))
	}
	if hasTag(unitTags(otherUID), "branch:hoi/pilot") {
		t.Errorf("standalone unit should not be modified: %v", unitTags(otherUID))
	}

	// 5. mode=replace replaces all existing branch:* tags with branch:hoi/v2 on child only (subtree=false).
	repRes := gpuCall(t, app, "POST", branchAssignPath, map[string]any{
		"branch": "hoi/v2", "units": []any{childUID}, "subtree": false, "mode": "replace",
	}, owner)
	if repRes.code != 200 || int(repRes.body["changed"].(float64)) != 1 {
		t.Fatalf("replace child: %d %s", repRes.code, repRes.raw)
	}
	cTags := unitTags(childUID)
	if !hasTag(cTags, "branch:hoi/v2") || hasTag(cTags, "branch:old-a") || hasTag(cTags, "branch:old-b") || hasTag(cTags, "branch:hoi/pilot") {
		t.Errorf("replace mode failed on child: %v", cTags)
	}
	if !hasTag(unitTags(grandUID), "branch:hoi/pilot") {
		t.Errorf("subtree=false should leave grandchild untouched: %v", unitTags(grandUID))
	}

	// 6. mode=remove removes only branch:hoi/pilot on root subtree, keeping branch:legacy and child's branch:hoi/v2.
	remRes := gpuCall(t, app, "POST", branchAssignPath, map[string]any{
		"branch": "hoi/pilot", "units": []any{rootUID}, "subtree": true, "mode": "remove",
	}, owner)
	if remRes.code != 200 || int(remRes.body["changed"].(float64)) != 2 || int(remRes.body["unchanged"].(float64)) != 1 {
		t.Fatalf("remove subtree: %d %s", remRes.code, remRes.raw)
	}
	if hasTag(unitTags(rootUID), "branch:hoi/pilot") || !hasTag(unitTags(rootUID), "branch:legacy") {
		t.Errorf("remove mode on root unexpected: %v", unitTags(rootUID))
	}
	if !hasTag(unitTags(childUID), "branch:hoi/v2") {
		t.Errorf("remove mode should not remove unrelated branch on child: %v", unitTags(childUID))
	}

	// 7. edit_graph capability enforcement:
	//    - viewer -> 403
	//    - member with write + edit_graph=false -> 403 CAPABILITY_FORBIDDEN
	//    - member with read + edit_graph=true upward override -> 200!
	createTestUser(t, app, "no_graph_br", "member")
	createTestUser(t, app, "only_graph_br", "member")
	grantUserCaps(t, app, projectID, "no_graph_br", "write", map[string]any{"edit_graph": false})
	grantUserCaps(t, app, projectID, "only_graph_br", "read", map[string]any{"edit_graph": true})

	vicHdr := hdrWithProject(sessionCookie(app, "vic"), projectID)
	if r := gpuCall(t, app, "POST", branchAssignPath, map[string]any{"branch": "x", "units": []any{otherUID}}, vicHdr); r.code != 403 {
		t.Fatalf("viewer assign: want 403, got %d %s", r.code, r.raw)
	}
	noGraphHdr := hdrWithProject(sessionCookie(app, "no_graph_br"), projectID)
	if r := gpuCall(t, app, "POST", branchAssignPath, map[string]any{"branch": "x", "units": []any{otherUID}}, noGraphHdr); r.code != 403 || r.errCode() != codeCapabilityForbidden {
		t.Fatalf("edit_graph=false assign: want 403 CAPABILITY_FORBIDDEN, got %d %s", r.code, r.raw)
	}
	onlyGraphHdr := hdrWithProject(sessionCookie(app, "only_graph_br"), projectID)
	if r := gpuCall(t, app, "POST", branchAssignPath, map[string]any{"branch": "upward", "units": []any{otherUID}}, onlyGraphHdr); r.code != 200 || !hasTag(unitTags(otherUID), "branch:upward") {
		t.Fatalf("read+edit_graph=true assign should succeed: %d %s", r.code, r.raw)
	}
}

func TestBranchAgentMirrorsAndAssistantCatalog(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// Mint an admin-scoped personal agent token for owner so Agent API mirrors work in auth mode.
	tokRes := gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{"label": "br-test", "scope": "admin"}, ownerHdr)
	if tokRes.code != 200 {
		t.Fatalf("mint agent token: %d %s", tokRes.code, tokRes.raw)
	}
	agentHdr := map[string]string{
		"X-ARK-Token":   tokRes.body["token"].(string),
		"X-Agent-Name":  "claude",
		"X-ARK-Project": projectID,
	}

	uRes := gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "task", "title": "Agent branch unit"}, agentHdr)
	if uRes.code != 200 {
		t.Fatalf("create unit: %d %s", uRes.code, uRes.raw)
	}
	uid := uRes.body["unit"].(map[string]any)["uid"].(string)

	// Agent suggest mirror
	if r := gpuCall(t, app, "GET", agentBranchSuggestPath+"?depth=3", nil, agentHdr); r.code != 200 || r.body["prefix"] != "branch" {
		t.Fatalf("agent suggest mirror: %d %s", r.code, r.raw)
	}
	// Agent assign mirror
	if r := gpuCall(t, app, "POST", agentBranchAssignPath, map[string]any{
		"branch": "agent/line", "units": []any{uid}, "mode": "add",
	}, agentHdr); r.code != 200 || int(r.body["changed"].(float64)) != 1 {
		t.Fatalf("agent assign mirror: %d %s", r.code, r.raw)
	}
	// Agent rename mirror
	if r := gpuCall(t, app, "POST", agentBranchRenamePath, map[string]any{
		"from": "agent/line", "to": "agent/renamed",
	}, agentHdr); r.code != 200 || int(r.body["units"].(float64)) != 1 {
		t.Fatalf("agent rename mirror: %d %s", r.code, r.raw)
	}

	// Verify ark_api_list exposes branches/suggest (Tier 0), branches/rename (Tier 2), branches/assign (Tier 2)
	pObj, err := (&reqCtx{app: app, ctx: ctx}).projectByID(projectID)
	if err != nil || pObj == nil {
		t.Fatalf("projectByID: %v", err)
	}
	ownerRC := &reqCtx{app: app, ctx: ctx, user: "owner"}
	ownerBridge := ownerRC.assistantAPIBridge(ctx, pObj)
	listed, err := ownerBridge.ListEndpoints(ctx, projectID, "project", "branches", true)
	if err != nil {
		t.Fatalf("ListEndpoints: %v", err)
	}
	found := map[string]int64{}
	for _, raw := range listed.Value("endpoints").([]any) {
		ep := raw.(*pyjson.Object)
		key := pyjson.Str(ep.Value("method")) + " " + pyjson.Str(ep.Value("path"))
		found[key] = ep.Value("tier").(int64)
	}
	want := map[string]int64{
		"GET /api/project/branches":         0,
		"GET /api/project/branches/suggest": 0,
		"POST /api/project/branches/rename": 2,
		"POST /api/project/branches/assign": 2,
	}
	for k, wantTier := range want {
		gotTier, ok := found[k]
		if !ok || gotTier != wantTier {
			t.Errorf("ark_api_list %s: present=%v tier=%d, want tier=%d (all=%v)", k, ok, gotTier, wantTier, found)
		}
	}

	// Verify GoOnlyRoutes lists all 4 new branch endpoints.
	ids := map[string]bool{}
	for _, r := range GoOnlyRoutes {
		ids[r.ID] = true
	}
	for _, p := range []string{branchAssignPath, agentBranchSuggestPath, agentBranchRenamePath, agentBranchAssignPath} {
		if !ids["goonly:exact:"+p] {
			t.Errorf("GoOnlyRoutes missing %s", p)
		}
	}
	// Verify agent/v1 branch routes are classified properly by policy.
	if routeSafetyTier("GET", agentBranchSuggestPath) != Tier0Read {
		t.Errorf("agent suggest should be Tier0Read")
	}
	if routeSafetyTier("POST", agentBranchRenamePath) != Tier2Confirm {
		t.Errorf("agent rename should be Tier2Confirm")
	}
	if routeSafetyTierWithBody("POST", agentBranchAssignPath, pyjson.NewObject("dry_run", true)) != Tier0Read {
		t.Errorf("agent assign dry_run=true should be Tier0Read")
	}
	if !strings.Contains(pyjson.Str(listed.Value("permission_mode")), "read_write") {
		t.Errorf("expected default permission_mode=read_write in ListEndpoints, got %v", listed.Value("permission_mode"))
	}
}
