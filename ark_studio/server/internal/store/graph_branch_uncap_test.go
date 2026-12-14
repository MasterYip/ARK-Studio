// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"fmt"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestBranchTopicAndManualTopicUncappedBeyond400(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	const total = 460
	var createdIDs []int64
	var uids []string
	for i := 1; i <= total; i++ {
		u, err := st.CreateUnit(ctx, pyjson.NewObject(
			"type", "task",
			"title", fmt.Sprintf("Line node %03d", i),
			"tags", []any{"branch:bigline"},
		), "tester", Who{})
		if err != nil {
			t.Fatalf("create unit %d: %v", i, err)
		}
		createdIDs = append(createdIDs, u.Value("id").(int64))
		uids = append(uids, u.Value("uid").(string))
	}
	// Link consecutive nodes across batch boundaries to verify memberTree + topicEdges batching.
	for i := 1; i < len(uids); i++ {
		if _, err := st.CreateLink(ctx, uids[i], uids[i-1], "part_of", "", "tester"); err != nil {
			t.Fatalf("create link %d: %v", i, err)
		}
	}

	page, err := st.BranchTopic(ctx, "bigline", false, false)
	if err != nil {
		t.Fatalf("BranchTopic: %v", err)
	}
	members := page.Value("members").([]*pyjson.Object)
	if len(members) != total {
		t.Fatalf("expected all %d branch members without 400 cap, got %d", total, len(members))
	}
	edges := page.Value("edges").([]*pyjson.Object)
	if len(edges) != total-1 {
		t.Fatalf("expected %d branch edges, got %d", total-1, len(edges))
	}
	// Verify the newest node (460th) is present and updated_at is populated.
	foundLast := false
	for _, m := range members {
		if m.Value("id").(int64) == createdIDs[total-1] {
			foundLast = true
			break
		}
	}
	if !foundLast {
		t.Fatalf("expected newest node #%d to be present in branch topic", total)
	}
	topicObj := page.Value("topic").(*pyjson.Object)
	if topicObj.Value("updated_at") == nil || topicObj.Value("updated_at") == "" {
		t.Fatalf("expected non-empty updated_at on BranchTopic")
	}

	// Verify manual topic also allows >400 explicit members.
	manualTopic, err := st.CreateUnit(ctx, pyjson.NewObject("type", "topic", "title", "Big manual topic"), "tester", Who{})
	if err != nil {
		t.Fatalf("create topic: %v", err)
	}
	addList := make([]any, len(uids))
	for i, uid := range uids {
		addList[i] = uid
	}
	if _, err := st.DesignTopic(ctx, manualTopic.Value("uid").(string), pyjson.NewObject("add", addList), "tester"); err != nil {
		t.Fatalf("DesignTopic(>400): %v", err)
	}
	tp, err := st.Topic(ctx, manualTopic.Value("uid").(string), false)
	if err != nil {
		t.Fatalf("Topic: %v", err)
	}
	if got := len(tp.Value("members").([]*pyjson.Object)); got != total {
		t.Fatalf("expected %d manual topic members, got %d", total, got)
	}
}

func TestGraphUncappedAndExplicitLimitNewestDescending(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	const total = 1250
	uids := make([]string, 0, total)
	ids := make([]int64, 0, total)
	for i := 1; i <= total; i++ {
		// Give earlier nodes alphabetically earlier titles to test D-0434 newest-first override.
		u, err := st.CreateUnit(ctx, pyjson.NewObject(
			"type", "note",
			"title", fmt.Sprintf("A-%04d", i),
		), "tester", Who{})
		if err != nil {
			t.Fatalf("create unit %d: %v", i, err)
		}
		uids = append(uids, u.Value("uid").(string))
		ids = append(ids, u.Value("id").(int64))
	}
	// Add links across the graph (well past 400 and 1000).
	for i := 1; i < len(uids); i += 10 {
		if _, err := st.CreateLink(ctx, uids[i], uids[i-1], "derived_from", "", "tester"); err != nil {
			t.Fatalf("create link %d: %v", i, err)
		}
	}

	// Default / limit=0 returns ALL 1250 nodes (no 700 or 1000 cap).
	full, err := st.Graph(ctx, Filters{}, false, 0)
	if err != nil {
		t.Fatalf("Graph(limit=0): %v", err)
	}
	fullNodes := full.Value("nodes").([]*pyjson.Object)
	if len(fullNodes) != total {
		t.Fatalf("expected all %d graph nodes when limit=0, got %d", total, len(fullNodes))
	}
	if gotEdges := len(full.Value("edges").([]any)); gotEdges != 125 {
		t.Fatalf("expected 125 graph edges, got %d", gotEdges)
	}

	// Explicit positive limit MUST select newest nodes descending even when sort=title (D-0434).
	capped, err := st.Graph(ctx, Filters{Sort: "title"}, false, 25)
	if err != nil {
		t.Fatalf("Graph(limit=25, sort=title): %v", err)
	}
	cappedNodes := capped.Value("nodes").([]*pyjson.Object)
	if len(cappedNodes) != 25 {
		t.Fatalf("expected 25 capped nodes, got %d", len(cappedNodes))
	}
	// First node should be the newest created (highest id).
	if gotFirst := cappedNodes[0].Value("id").(int64); gotFirst != ids[total-1] {
		t.Fatalf("expected newest node id=%d first under explicit limit, got %d", ids[total-1], gotFirst)
	}
	if gotLast := cappedNodes[24].Value("id").(int64); gotLast != ids[total-25] {
		t.Fatalf("expected 25th newest node id=%d last under explicit limit, got %d", ids[total-25], gotLast)
	}

	// Verify ListUnits public pagination contract remains capped at 1000 (default 200).
	listed, err := st.ListUnits(ctx, Filters{Limit: 0}, false)
	if err != nil {
		t.Fatalf("ListUnits(limit=0): %v", err)
	}
	if got := len(listed.Value("items").([]*pyjson.Object)); got != 200 {
		t.Fatalf("expected ListUnits default limit=200 preserved, got %d", got)
	}
}
