// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestRoadmapBranchesAndMergeValidation(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	u1 := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Baseline", "tags", []any{"branch:alpha"}), "user")
	u2 := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Side alt", "tags", []any{"branch:alpha"}), "user")
	u3 := mkUnit(t, st, pyjson.NewObject("type", "decision", "title", "Merge back", "tags", []any{"branch:alpha"}), "user")
	u4 := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Other line", "tags", []any{"branch:beta"}), "user")

	doc := pyjson.NewObject(
		"goal", "Validate research line branching and merging",
		"lanes", []any{
			pyjson.NewObject(
				"id", "core", "name", "核心框架", "purpose", "构建主研究线路并探索可插拔支线",
				"now", "合流完成", "next", "扩大评测",
				"branches", []any{
					pyjson.NewObject("id", "offline", "name", "离线缓存方案", "purpose", "验证弱网下本地读写一致性", "status", "merged", "parent", "core"),
					pyjson.NewObject("id", "narrow", "name", "窄屏适配", "purpose", "适配窄栏与分屏布局", "status", "active", "parent", "offline"),
				},
			),
			pyjson.NewObject("id", "infra", "name", "底层设施", "question", "如何保证多端兼容？"),
		},
		"points", []any{
			pyjson.NewObject("id", "c1", "lane", "core", "branch", int64(0), "date", "2026-12-01", "kind", "start", "label", "建立基线", "sources", []any{u1}, "from", []any{}),
			pyjson.NewObject("id", "c2", "lane", "core", "branch", int64(1), "branch_id", "offline", "branch_name", "离线缓存方案", "branch_purpose", "验证弱网下本地读写一致性", "branch_status", "merged", "date", "2026-12-03", "kind", "ok", "label", "完成本地缓存原型", "sources", []any{u2}, "from", []any{"c1"}),
			pyjson.NewObject("id", "i1", "lane", "infra", "branch", int64(0), "date", "2026-12-02", "kind", "ok", "label", "提供存储原语", "sources", []any{u4}, "from", []any{}),
			pyjson.NewObject("id", "c3", "lane", "core", "branch", int64(0), "date", "2026-12-05", "kind", "merge", "label", "汇入离线方案与存储原语", "sources", []any{u3}, "from", []any{"c1", "c2", "i1"}),
		},
	)

	saved, err := st.SaveRoadmap(ctx, doc, 0, "user")
	if err != nil {
		t.Fatalf("SaveRoadmap with branches & merge failed: %v", err)
	}
	if saved.Revision != 1 {
		t.Fatalf("revision = %d, want 1", saved.Revision)
	}

	got, err := st.Roadmap(ctx)
	if err != nil {
		t.Fatalf("Roadmap read failed: %v", err)
	}
	rm := got.Value("roadmap").(*pyjson.Object)
	lanes := rm.Value("lanes").([]any)
	core := lanes[0].(*pyjson.Object)
	if core.Value("question") != "构建主研究线路并探索可插拔支线" || core.Value("purpose") != "构建主研究线路并探索可插拔支线" {
		t.Fatalf("purpose fallback for question broken: %s", pyjson.Dumps(core))
	}
	if brs, _ := core.Value("branches").([]any); len(brs) != 2 {
		t.Fatalf("lane.branches lost: %s", pyjson.Dumps(core))
	}
	pts := rm.Value("points").([]any)
	c2 := pts[1].(*pyjson.Object)
	if c2.Value("branch_id") != "offline" || c2.Value("branch_name") != "离线缓存方案" ||
		c2.Value("branch_purpose") != "验证弱网下本地读写一致性" || c2.Value("branch_status") != "merged" {
		t.Fatalf("point branch metadata lost: %s", pyjson.Dumps(c2))
	}
	c3 := pts[3].(*pyjson.Object)
	if c3.Value("kind") != "merge" || len(c3.Value("from").([]any)) != 3 {
		t.Fatalf("merge point not preserved: %s", pyjson.Dumps(c3))
	}

	// Derived scoped roadmap preserves point branch metadata and lane.branches.
	scoped, err := st.ScopedRoadmap(ctx, "line:alpha")
	if err != nil {
		t.Fatalf("ScopedRoadmap failed: %v", err)
	}
	srm := scoped.Value("roadmap").(*pyjson.Object)
	spts := srm.Value("points").([]any)
	if len(spts) != 3 {
		t.Fatalf("derived points = %d, want 3", len(spts))
	}
	if spts[1].(*pyjson.Object).Value("branch_id") != "offline" {
		t.Fatalf("derived point lost branch_id: %s", pyjson.Dumps(spts[1]))
	}
	if spts[2].(*pyjson.Object).Value("kind") != "merge" {
		t.Fatalf("derived merge point lost kind: %s", pyjson.Dumps(spts[2]))
	}
}

func TestRoadmapBranchesRejectInvalidInputs(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	u1 := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Step 1"), "user")

	baseLane := func() *pyjson.Object {
		return pyjson.NewObject("id", "L1", "name", "Line", "question", "Q")
	}
	cases := []struct {
		name string
		doc  *pyjson.Object
		want string
	}{
		{
			name: "merge with fewer than 2 parents",
			doc: pyjson.NewObject("goal", "G", "lanes", []any{baseLane()}, "points", []any{
				pyjson.NewObject("id", "p1", "lane", "L1", "date", "2026-12-01", "kind", "start", "label", "Start", "sources", []any{u1}, "from", []any{}),
				pyjson.NewObject("id", "p2", "lane", "L1", "date", "2026-12-02", "kind", "merge", "label", "Bad merge", "sources", []any{u1}, "from", []any{"p1"}),
			}),
			want: "at least 2 points",
		},
		{
			name: "invalid branch_status",
			doc: pyjson.NewObject("goal", "G", "lanes", []any{baseLane()}, "points", []any{
				pyjson.NewObject("id", "p1", "lane", "L1", "date", "2026-12-01", "kind", "start", "label", "Start", "sources", []any{u1}, "from", []any{}, "branch_status", "wip"),
			}),
			want: "active, merged or dropped",
		},
		{
			name: "invalid branch_id",
			doc: pyjson.NewObject("goal", "G", "lanes", []any{baseLane()}, "points", []any{
				pyjson.NewObject("id", "p1", "lane", "L1", "date", "2026-12-01", "kind", "start", "label", "Start", "sources", []any{u1}, "from", []any{}, "branch_id", "bad id!"),
			}),
			want: "branch_id",
		},
		{
			name: "duplicate lane branch id",
			doc: pyjson.NewObject("goal", "G", "lanes", []any{
				pyjson.NewObject("id", "L1", "name", "Line", "question", "Q", "branches", []any{
					pyjson.NewObject("id", "b1", "name", "A"),
					pyjson.NewObject("id", "b1", "name", "B"),
				}),
			}, "points", []any{
				pyjson.NewObject("id", "p1", "lane", "L1", "date", "2026-12-01", "kind", "start", "label", "Start", "sources", []any{u1}, "from", []any{}),
			}),
			want: "used twice",
		},
		{
			name: "missing both question and purpose",
			doc: pyjson.NewObject("goal", "G", "lanes", []any{
				pyjson.NewObject("id", "L1", "name", "Line"),
			}, "points", []any{
				pyjson.NewObject("id", "p1", "lane", "L1", "date", "2026-12-01", "kind", "start", "label", "Start", "sources", []any{u1}, "from", []any{}),
			}),
			want: "question",
		},
	}
	for _, tc := range cases {
		if _, err := st.SaveRoadmap(ctx, tc.doc, 0, "user"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got err=%v, want substring %q", tc.name, err, tc.want)
		}
	}
}
