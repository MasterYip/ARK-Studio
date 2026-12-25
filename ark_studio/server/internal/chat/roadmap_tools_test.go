// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

type roadmapToolBridge struct {
	calls     []APICallReq
	proposals []RoadmapProposalReq
	last      *RoadmapProposalReq
}

func (b *roadmapToolBridge) ListEndpoints(context.Context, string, string, string, bool) (*pyjson.Object, error) {
	return pyjson.NewObject("endpoints", []any{}), nil
}

func (b *roadmapToolBridge) CallAPI(_ context.Context, req APICallReq) (*pyjson.Object, bool, error) {
	b.calls = append(b.calls, req)
	return pyjson.NewObject("ok", true, "data", pyjson.NewObject("revision", int64(2), "roadmap", pyjson.NewObject("goal", "G"))), false, nil
}

func (b *roadmapToolBridge) RunShell(context.Context, ShellReq) (*pyjson.Object, bool, error) {
	return pyjson.NewObject("ok", true), false, nil
}

func (b *roadmapToolBridge) ProposeRoadmap(_ context.Context, req RoadmapProposalReq) (*pyjson.Object, error) {
	b.proposals = append(b.proposals, req)
	copied := req
	b.last = &copied
	return pyjson.NewObject("ok", true, "proposed", true, "run", "sr_test123456",
		"review_unit", "F-0001", "deep_link", "#/map?roadmap=1&proposal=sr_test123456"), nil
}

func toolNamesOf(specs []any) map[string]bool {
	out := map[string]bool{}
	for _, spec := range specs {
		o, _ := spec.(*pyjson.Object)
		fn, _ := o.Value("function").(*pyjson.Object)
		if name := pyjson.Str(fn.Value("name")); name != "" {
			out[name] = true
		}
	}
	return out
}

func TestAssistantRoadmapToolsSpecsAndExecution(t *testing.T) {
	bridge := &roadmapToolBridge{}
	env := &Env{API: bridge, Config: pyjson.NewObject("permission_mode", "read_write")}
	names := toolNamesOf(env.streamTools())
	for _, want := range []string{"get_roadmap", "propose_roadmap"} {
		if !names[want] {
			t.Errorf("interactive tools missing %s: %v", want, names)
		}
	}
	// get_roadmap is a Tier 0 read through CallAPI.
	res, didWrite, err := env.executeTool("get_roadmap", pyjson.NewObject("scope", "line:x"))
	if err != nil || didWrite || !pyjson.Truthy(res.Value("ok")) {
		t.Fatalf("get_roadmap: %v %v %v", err, didWrite, res)
	}
	if len(bridge.calls) != 1 || bridge.calls[0].Method != "GET" || bridge.calls[0].Path != "/api/project/roadmap" ||
		bridge.calls[0].Query["scope"] != "line:x" {
		t.Fatalf("get_roadmap bridge call: %+v", bridge.calls)
	}
	// propose_roadmap stages a proposal card via the bridge and never writes live.
	doc := pyjson.NewObject("goal", "G", "lanes", []any{pyjson.NewObject("id", "l", "name", "L")}, "points", []any{})
	res, didWrite, err = env.executeTool("propose_roadmap", pyjson.NewObject(
		"base_revision", int64(0), "scope", "", "roadmap", doc, "summary", "my summary"))
	if err != nil || !didWrite || !pyjson.Truthy(res.Value("proposed")) ||
		pyjson.Str(res.Value("deep_link")) != "#/map?roadmap=1&proposal=sr_test123456" {
		t.Fatalf("propose_roadmap: %v %v %v", err, didWrite, res)
	}
	if bridge.last == nil || bridge.last.BaseRevision != 0 || bridge.last.Scope != "" || bridge.last.Summary != "my summary" {
		t.Fatalf("propose_roadmap request: %+v", bridge.last)
	}
	// save_roadmap is accepted as an alias too.
	if _, _, err := env.executeTool("save_roadmap", pyjson.NewObject("base_revision", int64(0), "roadmap", doc)); err != nil {
		t.Fatalf("save_roadmap alias: %v", err)
	}

	// read_only mode hides and refuses the proposal tool, keeping get_roadmap.
	ro := &Env{API: bridge, Config: pyjson.NewObject("permission_mode", "read_only")}
	roNames := toolNamesOf(ro.streamTools())
	if roNames["propose_roadmap"] || !roNames["get_roadmap"] {
		t.Fatalf("read_only tools: %v", roNames)
	}
	before := len(bridge.proposals)
	res, didWrite, err = ro.executeTool("propose_roadmap", pyjson.NewObject("base_revision", int64(0), "roadmap", doc))
	if err != nil || didWrite || pyjson.Truthy(res.Value("ok")) || pyjson.Str(res.Value("code")) != CodePermissionModeDenied {
		t.Fatalf("read_only propose_roadmap: %v %v %v", err, didWrite, res)
	}
	if len(bridge.proposals) != before {
		t.Fatalf("read_only propose_roadmap reached the bridge")
	}
}
