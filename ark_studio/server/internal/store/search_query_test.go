// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestSearchQueryTokenization(t *testing.T) {
	cases := []struct {
		raw    string
		tokens []string
		quoted []bool
	}{
		{"控制台 deepseek", []string{"控制台", "deepseek"}, []bool{false, false}},
		{"deepseek 控制台", []string{"deepseek", "控制台"}, []bool{false, false}},
		{"DeepSeek控制台", []string{"deepseek", "控制台"}, []bool{false, false}},
		{"DeepSeek-V4.1控制台，API！", []string{"deepseek-v4.1", "控制台", "api"}, []bool{false, false, false}},
		{`"控制台 设置" deepseek DeepSeek`, []string{"控制台 设置", "deepseek"}, []bool{true, false}},
		{"T-0497", []string{"t-0497"}, []bool{false}},
		{"   ", nil, nil},
	}
	for _, tc := range cases {
		sq := ParseSearchQuery(tc.raw)
		if len(sq.Tokens) != len(tc.tokens) {
			t.Fatalf("%q: got %d tokens %+v, want %v", tc.raw, len(sq.Tokens), sq.Tokens, tc.tokens)
		}
		for i, want := range tc.tokens {
			if sq.Tokens[i].Raw != want {
				t.Errorf("%q[%d]: got %q, want %q", tc.raw, i, sq.Tokens[i].Raw, want)
			}
			if sq.Tokens[i].Quoted != tc.quoted[i] {
				t.Errorf("%q[%d]: quoted=%v, want %v", tc.raw, i, sq.Tokens[i].Quoted, tc.quoted[i])
			}
		}
	}
}

func TestUnitSearchMultiTermFuzzyAndRanking(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir(), NewManifest(pyjson.NewObject("id", "p1", "name", "SearchDemo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	mustCreate := func(typ, title, body string, tags []any) *pyjson.Object {
		t.Helper()
		u, err := s.CreateUnit(ctx, pyjson.NewObject(
			"type", typ,
			"title", title,
			"body", body,
			"status", "open",
			"tags", tags,
		), "tester", Who{})
		if err != nil {
			t.Fatalf("create %q: %v", title, err)
		}
		return u
	}

	uFullPhrase := mustCreate("task", "控制台 deepseek 模型接入配置", "完整短语命中测试", []any{"ai"})
	uCrossField := mustCreate("note", "配置控制台入口", "这里记录了 DeepSeek API 的密钥和调用方式", []any{"console"})
	uTagComment := mustCreate("idea", "模型接入备忘", "一般说明文档", []any{"控制台"})
	if _, err := s.AddComment(ctx, pyjson.Str(uTagComment.Value("uid")), "后续需要兼容 DeepSeek 接口", "comment", nil, "alice", "alice"); err != nil {
		t.Fatal(err)
	}
	uPartialOnly := mustCreate("task", "DeepSeek 推理性能优化", "提升流式响应速度", []any{"perf"})
	uCJKBigram := mustCreate("note", "控制面板与布局设置", "介绍面板布局", []any{"ui"})
	uUnrelated := mustCreate("task", "GPU 队列调度器", "与模型名称无关", []any{"gpu"})

	uidsOf := func(res *pyjson.Object) []string {
		list, _ := res.Value("items").([]*pyjson.Object)
		out := make([]string, len(list))
		for i, it := range list {
			out[i] = pyjson.Str(it.Value("uid"))
		}
		return out
	}

	// 1. Multi-term query "控制台 deepseek":
	// - Full phrase in title ranks #1.
	// - Cross-field title+body (2/2) ranks #2.
	// - Cross-field tag+comment (2/2) ranks #3.
	// - Partial 1/2 matches ("DeepSeek" only, and "控制面板" CJK bigram overlap) still returned below 2/2 matches.
	// - Unrelated unit excluded.
	res, err := s.ListUnits(ctx, Filters{Q: "控制台 deepseek", Sort: "updated", Limit: 20}, true)
	if err != nil {
		t.Fatal(err)
	}
	uids := uidsOf(res)
	wantFull := pyjson.Str(uFullPhrase.Value("uid"))
	wantCross := pyjson.Str(uCrossField.Value("uid"))
	wantTagCom := pyjson.Str(uTagComment.Value("uid"))
	wantPartial := pyjson.Str(uPartialOnly.Value("uid"))
	wantBigram := pyjson.Str(uCJKBigram.Value("uid"))
	wantUnrel := pyjson.Str(uUnrelated.Value("uid"))

	if len(uids) != 5 {
		t.Fatalf("expected 5 matched units (3 full + 2 partial), got %d: %v", len(uids), uids)
	}
	if uids[0] != wantFull || uids[1] != wantCross || uids[2] != wantTagCom {
		t.Fatalf("expected top 3 ranking [%s, %s, %s], got %v", wantFull, wantCross, wantTagCom, uids)
	}
	for _, id := range uids {
		if id == wantUnrel {
			t.Fatalf("unrelated unit %s should not match", wantUnrel)
		}
	}
	if res.Value("total") != int64(5) {
		t.Fatalf("expected total=5, got %v", res.Value("total"))
	}

	// 2. Reversed order "deepseek 控制台" and CJK/ASCII boundary "DeepSeek控制台" return the same top 2/2 matches.
	for _, q := range []string{"deepseek 控制台", "DeepSeek控制台"} {
		r2, err := s.ListUnits(ctx, Filters{Q: q, Sort: "updated", Limit: 20}, false)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		got := uidsOf(r2)
		if len(got) < 3 {
			t.Fatalf("%q: expected at least 3 hits, got %v", q, got)
		}
		// Top 3 must be the 3 units covering both terms.
		top3 := map[string]bool{got[0]: true, got[1]: true, got[2]: true}
		if !top3[wantFull] || !top3[wantCross] || !top3[wantTagCom] {
			t.Fatalf("%q: expected top 3 to contain all 2/2 units, got %v", q, got)
		}
	}

	// 3. Fuzzy ASCII 1-edit-distance ("deepsek") and subsequence ("dpsk") find DeepSeek units.
	for _, q := range []string{"deepsek", "dpsk"} {
		rf, err := s.ListUnits(ctx, Filters{Q: q, Limit: 20}, false)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		got := uidsOf(rf)
		foundPartial := false
		for _, id := range got {
			if id == wantPartial {
				foundPartial = true
			}
			if id == wantUnrel {
				t.Fatalf("%q: unrelated unit should not match", q)
			}
		}
		if !foundPartial {
			t.Fatalf("%q: expected fuzzy match on %s, got %v", q, wantPartial, got)
		}
	}

	// 4. CJK bigram fallback: "控制台" matches "控制面板" (bigram "控制").
	rCJK, err := s.ListUnits(ctx, Filters{Q: "控制台", Limit: 20}, false)
	if err != nil {
		t.Fatal(err)
	}
	cjkUIDs := uidsOf(rCJK)
	foundBigram := false
	for _, id := range cjkUIDs {
		if id == wantBigram {
			foundBigram = true
		}
	}
	if !foundBigram {
		t.Fatalf("expected CJK bigram fallback to include %s, got %v", wantBigram, cjkUIDs)
	}
	// Exact matches must rank ahead of bigram fallback.
	if cjkUIDs[len(cjkUIDs)-1] != wantBigram {
		t.Fatalf("expected CJK bigram fallback %s to rank below exact matches, got %v", wantBigram, cjkUIDs)
	}

	// 5. Filter semantics preserved: types + limit + offset + slim.
	rFiltered, err := s.ListUnits(ctx, Filters{
		Q:     "控制台 deepseek",
		Types: []any{"task"},
		Slim:  true,
		Limit: 1,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if rFiltered.Value("total") != int64(2) {
		t.Fatalf("expected 2 matching tasks, got total=%v", rFiltered.Value("total"))
	}
	fItems := rFiltered.Value("items").([]*pyjson.Object)
	if len(fItems) != 1 || pyjson.Str(fItems[0].Value("uid")) != wantFull {
		t.Fatalf("expected first task %s, got %v", wantFull, uidsOf(rFiltered))
	}
	if fItems[0].Has("body") || !fItems[0].Has("excerpt") {
		t.Fatalf("expected slim unit with excerpt and without body")
	}
	rPage2, err := s.ListUnits(ctx, Filters{
		Q:      "控制台 deepseek",
		Types:  []any{"task"},
		Limit:  1,
		Offset: 1,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := uidsOf(rPage2); len(got) != 1 || got[0] != wantPartial {
		t.Fatalf("expected page 2 task %s, got %v", wantPartial, got)
	}

	// 6. Field weight order: uid exact > title > tags > body > comments.
	uTitle := mustCreate("note", "QuasarX headline", "plain", nil)
	uTags := mustCreate("note", "Other headline", "plain", []any{"quasarx"})
	uBody := mustCreate("note", "Another headline", "Mentions QuasarX in body", nil)
	uComment := mustCreate("note", "Third headline", "plain", nil)
	if _, err := s.AddComment(ctx, pyjson.Str(uComment.Value("uid")), "QuasarX in comment", "comment", nil, "bob", "bob"); err != nil {
		t.Fatal(err)
	}
	rWeights, err := s.ListUnits(ctx, Filters{Q: "quasarx", Limit: 10}, false)
	if err != nil {
		t.Fatal(err)
	}
	wUIDs := uidsOf(rWeights)
	wantOrder := []string{
		pyjson.Str(uTitle.Value("uid")),
		pyjson.Str(uTags.Value("uid")),
		pyjson.Str(uBody.Value("uid")),
		pyjson.Str(uComment.Value("uid")),
	}
	if len(wUIDs) != 4 {
		t.Fatalf("expected 4 weight hits, got %v", wUIDs)
	}
	for i := range wantOrder {
		if wUIDs[i] != wantOrder[i] {
			t.Fatalf("field weight order mismatch at %d: got %v, want %v", i, wUIDs, wantOrder)
		}
	}

	// Exact UID match ranks #1 even over title containing that UID.
	targetUID := pyjson.Str(uComment.Value("uid"))
	mustCreate("note", "References "+targetUID+" in title", "body", nil)
	rUID, err := s.ListUnits(ctx, Filters{Q: targetUID, Limit: 10}, false)
	if err != nil {
		t.Fatal(err)
	}
	uidHits := uidsOf(rUID)
	if len(uidHits) < 2 || uidHits[0] != targetUID {
		t.Fatalf("expected exact UID %s to rank #1, got %v", targetUID, uidHits)
	}
}

func TestBuildSearchLIKEPatternsExactFirstForLongQueries(t *testing.T) {
	// 12-token mixed CJK/ASCII query whose fuzzy expansions exceed maxSearchLIKEPatterns.
	q := "权限隔离 服务器配置 控制台调试 deepseek-relay kubernetes deployment monitoring telemetry alerting prometheus grafana xylophone"
	sq := ParseSearchQuery(q)
	pats := buildSearchLIKEPatterns(sq)
	if len(pats) > maxSearchLIKEPatterns {
		t.Fatalf("exceeded pattern cap: %d > %d", len(pats), maxSearchLIKEPatterns)
	}
	patSet := map[string]bool{}
	for _, p := range pats {
		patSet[p] = true
	}
	// Every single token's exact LIKE pattern MUST be present (including the last token "xylophone").
	for _, tok := range sq.Tokens {
		want := "%" + escapeLIKE(tok.Raw) + "%"
		if !patSet[want] {
			t.Fatalf("exact token pattern %q was crowded out of pats (len=%d)", want, len(pats))
		}
	}
}
