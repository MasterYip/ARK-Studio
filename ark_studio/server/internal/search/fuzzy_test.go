// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package search

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func TestSearchNodesMultiTermFuzzyAndRegexPreserved(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "NodesDemo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	create := func(typ, title, body string, tags []any) string {
		t.Helper()
		u, err := s.CreateUnit(ctx, pyjson.NewObject(
			"type", typ, "title", title, "body", body, "status", "open", "tags", tags,
		), "tester", store.Who{})
		if err != nil {
			t.Fatal(err)
		}
		return pyjson.Str(u.Value("uid"))
	}

	uidFull := create("task", "控制台 deepseek 配置", "第一行说明", []any{"console"})
	uidCross := create("note", "模型控制台说明", "支持 DeepSeek 流式输出\n第二行无关", []any{"ai"})
	uidTagComment := create("idea", "推理架构草稿", "普通正文", []any{"控制台"})
	if _, err := s.AddComment(ctx, uidTagComment, "后续测试 deepseek 延迟", "comment", nil, "alice", "alice"); err != nil {
		t.Fatal(err)
	}
	uidPartial := create("task", "DeepSeek 模型列表", "列出所有模型", nil)
	uidUnrel := create("task", "磁盘清理脚本", "定期清理临时文件", nil)

	// 1. Plain-text multi-term query: "控制台 deepseek"
	res, err := Nodes(ctx, s.DB, "控制台 deepseek", Options{})
	if err != nil {
		t.Fatal(err)
	}
	nodes := objects(res.Value("nodes"))
	if len(nodes) != 4 {
		t.Fatalf("expected 4 matching nodes, got %d: %s", len(nodes), pyjson.Dumps(res))
	}
	gotUIDs := make([]string, len(nodes))
	for i, n := range nodes {
		gotUIDs[i] = pyjson.Str(n.Value("uid"))
		if gotUIDs[i] == uidUnrel {
			t.Fatalf("unrelated node %s should not match", uidUnrel)
		}
	}
	// All-terms-matched nodes (full phrase, cross-field, tag+comment) rank before partial 1/2 node.
	if gotUIDs[0] != uidFull || gotUIDs[1] != uidCross || gotUIDs[2] != uidTagComment || gotUIDs[3] != uidPartial {
		t.Fatalf("unexpected ranking order: got %v, want [%s %s %s %s]",
			gotUIDs, uidFull, uidCross, uidTagComment, uidPartial)
	}

	// Verify highlights exist on both title and body of uidCross with valid non-overlapping rune ranges.
	crossMatches := objects(nodes[1].Value("matches"))
	fieldsSeen := map[string]bool{}
	for _, m := range crossMatches {
		fieldsSeen[pyjson.Str(m.Value("field"))] = true
		text := []rune(pyjson.Str(m.Value("text")))
		rngs, _ := m.Value("ranges").([]any)
		if len(rngs) == 0 {
			t.Fatalf("expected non-empty highlight ranges in %s", pyjson.Dumps(m))
		}
		prevEnd := -1
		for _, rv := range rngs {
			pair := rv.([]any)
			st, en := int(pair[0].(int64)), int(pair[1].(int64))
			if st < 0 || en <= st || en > len(text) || st < prevEnd {
				t.Fatalf("invalid or overlapping range [%d,%d] for %q", st, en, string(text))
			}
			prevEnd = en
		}
	}
	if !fieldsSeen["title"] || !fieldsSeen["body"] {
		t.Fatalf("expected highlights in both title and body for cross-field node, saw %v", fieldsSeen)
	}

	// 2. UID matching works in plain-text mode.
	uidRes, err := Nodes(ctx, s.DB, uidPartial, Options{})
	if err != nil {
		t.Fatal(err)
	}
	uidNodes := objects(uidRes.Value("nodes"))
	if len(uidNodes) == 0 || pyjson.Str(uidNodes[0].Value("uid")) != uidPartial {
		t.Fatalf("expected UID search to find %s first, got %s", uidPartial, pyjson.Dumps(uidRes))
	}

	// 3. Fuzzy ASCII typo ("deepsek") highlights "DeepSeek" cleanly.
	fuzzyRes, err := Nodes(ctx, s.DB, "deepsek", Options{})
	if err != nil {
		t.Fatal(err)
	}
	fuzzyNodes := objects(fuzzyRes.Value("nodes"))
	if len(fuzzyNodes) < 3 {
		t.Fatalf("expected fuzzy matches for deepsek, got %d", len(fuzzyNodes))
	}

	// 4. Regex: true and WholeWord: true keep exact legacy behavior (single-line regex, no fuzzy splitting).
	regexRes, err := Nodes(ctx, s.DB, `DeepSeek\s+流式`, Options{Regex: true})
	if err != nil {
		t.Fatal(err)
	}
	regexNodes := objects(regexRes.Value("nodes"))
	if len(regexNodes) != 1 || pyjson.Str(regexNodes[0].Value("uid")) != uidCross {
		t.Fatalf("regex search expected only %s, got %s", uidCross, pyjson.Dumps(regexRes))
	}

	wordRes, err := Nodes(ctx, s.DB, "Deep", Options{Word: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(objects(wordRes.Value("nodes"))) != 0 {
		t.Fatalf("whole-word search for 'Deep' must not match 'DeepSeek': %s", pyjson.Dumps(wordRes))
	}
}

func TestNodesAdaptivePerNodeBudgetHighRecall(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "NodesDemo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Create 40 nodes where each of the first 25 has 90 matching body lines;
	// previously 25*90 = 2250 > MaxResults (2000) would truncate before reaching node #26..#40.
	longBody := strings.Repeat("alpha signal line\n", 90)
	for i := 0; i < 40; i++ {
		body := "alpha match"
		if i < 25 {
			body = longBody
		}
		if _, err := s.CreateUnit(ctx, pyjson.NewObject("type", "note", "title", "Doc", "body", body), "human", store.Who{}); err != nil {
			t.Fatal(err)
		}
	}

	res, err := Nodes(ctx, s.DB, "alpha", Options{})
	if err != nil {
		t.Fatal(err)
	}
	gotNodes := objects(res.Value("nodes"))
	if len(gotNodes) != 40 {
		t.Fatalf("expected all 40 matching nodes under adaptive per-node budget, got %d (total=%v)", len(gotNodes), res.Value("total"))
	}
	if res.Value("total_nodes") != int64(40) {
		t.Fatalf("expected total_nodes=40, got %v", res.Value("total_nodes"))
	}
}
