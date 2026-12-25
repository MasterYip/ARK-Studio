// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
)

func TestUnitAncestryMultiLevelAndDecisions(t *testing.T) {
	ctx := context.Background()
	st := openCheckoutTestStore(t)

	mk := func(typ, title, status string) string {
		t.Helper()
		u, err := st.CreateUnit(ctx, pyjson.NewObject("type", typ, "title", title, "status", status), "user", Who{})
		if err != nil {
			t.Fatalf("CreateUnit(%s): %v", title, err)
		}
		return pyjson.Str(u.Value("uid"))
	}
	link := func(src, dst, rel string) {
		t.Helper()
		if _, err := st.CreateLink(ctx, src, dst, rel, "", "user"); err != nil {
			t.Fatalf("CreateLink(%s -> %s): %v", src, dst, err)
		}
	}

	tp := mk("topic", "产品演进主线", "active")
	plan := mk("task", "Post-v2.4.2 PM 增强计划", "active")
	sub := mk("task", "Wave 1 目标血统注入", "active")
	dDone := mk("decision", "仅先批 Wave 1 范围", "done")
	dOpen := mk("decision", "未生效草案决定", "open")

	link(plan, tp, "part_of")
	link(sub, plan, "part_of")
	link(dDone, plan, "part_of")
	link(dOpen, sub, "part_of")

	t0 := time.Now()
	res, err := st.UnitAncestry(ctx, sub, DefaultAncestryMaxDepth)
	elapsed := time.Since(t0)
	if err != nil {
		t.Fatalf("UnitAncestry: %v", err)
	}
	if res.Project != "ARK_Develop" {
		t.Fatalf("Project = %q, want ARK_Develop", res.Project)
	}
	if len(res.Chain) != 3 || res.Chain[0].UID != tp || res.Chain[1].UID != plan || res.Chain[2].UID != sub {
		t.Fatalf("unexpected chain: %+v", res.Chain)
	}
	if len(res.Decisions) != 1 || res.Decisions[0].UID != dDone {
		t.Fatalf("expected only done decision %s, got %+v", dDone, res.Decisions)
	}
	if !strings.Contains(res.Summary, "ARK_Develop > "+tp) || !strings.Contains(res.Summary, dDone) || strings.Contains(res.Summary, dOpen) {
		t.Fatalf("unexpected summary: %q", res.Summary)
	}
	if utf8.RuneCountInString(res.Summary) > DefaultAncestryMaxChars {
		t.Fatalf("summary exceeded %d runes: %d", DefaultAncestryMaxChars, utf8.RuneCountInString(res.Summary))
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("UnitAncestry unexpectedly slow: %v", elapsed)
	}
}

func TestUnitAncestryOrphanCycleDepthAndCharCap(t *testing.T) {
	ctx := context.Background()
	st := openCheckoutTestStore(t)

	mk := func(typ, title, status string) string {
		t.Helper()
		u, err := st.CreateUnit(ctx, pyjson.NewObject("type", typ, "title", title, "status", status), "user", Who{})
		if err != nil {
			t.Fatalf("CreateUnit: %v", err)
		}
		return pyjson.Str(u.Value("uid"))
	}
	link := func(src, dst, rel string) {
		t.Helper()
		if _, err := st.CreateLink(ctx, src, dst, rel, "", "user"); err != nil {
			t.Fatalf("CreateLink: %v", err)
		}
	}

	// 1. Orphan unit (no parent).
	orphan := mk("task", "孤立任务", "open")
	res, err := st.UnitAncestry(ctx, orphan, 6)
	if err != nil {
		t.Fatalf("orphan UnitAncestry: %v", err)
	}
	if len(res.Chain) != 1 || res.Chain[0].UID != orphan || res.Truncated {
		t.Fatalf("unexpected orphan ancestry: %+v", res)
	}

	// 2. Cycle A -> B -> A terminates cleanly without looping.
	cycA := mk("task", "Cycle A", "active")
	cycB := mk("task", "Cycle B", "active")
	link(cycA, cycB, "part_of")
	link(cycB, cycA, "part_of")
	resCyc, err := st.UnitAncestry(ctx, cycA, 6)
	if err != nil {
		t.Fatalf("cycle UnitAncestry: %v", err)
	}
	if len(resCyc.Chain) != 2 || resCyc.Chain[0].UID != cycB || resCyc.Chain[1].UID != cycA {
		t.Fatalf("unexpected cycle chain: %+v", resCyc.Chain)
	}

	// 3. Deep chain (9 levels) with maxDepth=6 + 180-rune CJK titles & 3 long decisions -> strictly <= 600 runes.
	longTitle := strings.Repeat("超长目标血统截断压测标题文本", 12) // 168 runes
	var prev string
	var leaf string
	for i := 0; i < 9; i++ {
		uid := mk("task", fmt.Sprintf("L%d-%s", i, longTitle), "active")
		if prev != "" {
			link(uid, prev, "part_of")
		}
		prev = uid
		leaf = uid
	}
	for i := 0; i < 4; i++ {
		d := mk("decision", fmt.Sprintf("D%d-%s", i, longTitle), "done")
		link(d, leaf, "part_of")
	}

	resDeep, err := st.UnitAncestry(ctx, leaf, 6)
	if err != nil {
		t.Fatalf("deep UnitAncestry: %v", err)
	}
	if len(resDeep.Chain) != 7 || !resDeep.Truncated {
		t.Fatalf("expected depth cap 7 with Truncated=true, got len=%d truncated=%v", len(resDeep.Chain), resDeep.Truncated)
	}
	if len(resDeep.Decisions) != MaxAncestryDecisions {
		t.Fatalf("expected %d decisions cap, got %d", MaxAncestryDecisions, len(resDeep.Decisions))
	}
	if n := utf8.RuneCountInString(resDeep.Summary); n > DefaultAncestryMaxChars {
		t.Fatalf("summary exceeded %d runes: got %d (%q)", DefaultAncestryMaxChars, n, resDeep.Summary)
	}
}

func BenchmarkUnitAncestry(b *testing.B) {
	ctx := context.Background()
	dir := b.TempDir()
	manifest := NewManifest(pyjson.NewObject("id", "prj_bench", "name", "ARK_Develop"))
	st, err := Open(dir, manifest, 4)
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	b.Cleanup(func() { _ = st.Close() })
	mk := func(typ, title, status string) string {
		u, err := st.CreateUnit(ctx, pyjson.NewObject("type", typ, "title", title, "status", status), "user", Who{})
		if err != nil {
			b.Fatalf("CreateUnit: %v", err)
		}
		return pyjson.Str(u.Value("uid"))
	}
	tp := mk("topic", "产品演进主线", "active")
	prev := tp
	for i := 0; i < 5; i++ {
		cur := mk("task", fmt.Sprintf("层级任务 %d", i), "active")
		if _, err := st.CreateLink(ctx, cur, prev, "part_of", "", "user"); err != nil {
			b.Fatalf("CreateLink: %v", err)
		}
		prev = cur
	}
	dec := mk("decision", "关键范围决定", "done")
	if _, err := st.CreateLink(ctx, dec, prev, "part_of", "", "user"); err != nil {
		b.Fatalf("CreateLink decision: %v", err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := st.UnitAncestry(ctx, prev, DefaultAncestryMaxDepth); err != nil {
			b.Fatalf("UnitAncestry: %v", err)
		}
	}
}
