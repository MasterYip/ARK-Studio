// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"math"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// T-1005: RoadmapBudget grows linearly up to RoadmapBudgetKnee (400 evidence
// units), transitions C1-smoothly to square-root growth past the knee, and
// stays within the hard ceilings.
func TestRoadmapBudgetGrowsWithTheProject(t *testing.T) {
	for _, c := range []struct {
		evidence                int64
		lanes, points, branches int
		mode                    string
	}{
		{0, 4, 12, 2, "linear"},
		{50, 5, 20, 2, "linear"},
		{100, 6, 28, 2, "linear"},
		{200, 7, 44, 3, "linear"},
		{350, 9, 68, 3, "linear"},
		{400, 10, 76, 4, "linear"},
		{600, 13, 105, 4, "sqrt"},
		{880, 16, 138, 5, "sqrt"},
		{1500, 21, 196, 6, "sqrt"},
		{3000, 31, 299, 6, "sqrt"},
		{10000, RoadmapMaxLanes, RoadmapMaxPoints, RoadmapMaxBranches, "sqrt"},
		{1000000, RoadmapMaxLanes, RoadmapMaxPoints, RoadmapMaxBranches, "sqrt"},
	} {
		b := roadmapBudget(c.evidence)
		if b.Lanes != c.lanes || b.Points != c.points || b.Branches != c.branches || b.ScaleMode != c.mode {
			t.Errorf("evidence %d: got %d lanes, %d points, %d branches (%s); want %d, %d, %d (%s)",
				c.evidence, b.Lanes, b.Points, b.Branches, b.ScaleMode, c.lanes, c.points, c.branches, c.mode)
		}
		lim := b.limits()
		if got := pyjson.Str(lim.Value("scale_mode")); got != c.mode {
			t.Errorf("evidence %d: limits.scale_mode = %q, want %q", c.evidence, got, c.mode)
		}
		if got, _ := lim.Value("knee").(int64); got != RoadmapBudgetKnee {
			t.Errorf("evidence %d: limits.knee = %d, want %d", c.evidence, got, RoadmapBudgetKnee)
		}
	}

	// Verify C1 smoothness & monotonicity across the knee (399 -> 400 -> 401).
	e399, _ := effectiveRoadmapScale(RoadmapBudgetKnee - 1)
	e400, _ := effectiveRoadmapScale(RoadmapBudgetKnee)
	e401, _ := effectiveRoadmapScale(RoadmapBudgetKnee + 1)
	if math.Abs((e400-e399)-1.0) > 1e-9 || math.Abs((e401-e400)-1.0) > 1e-3 {
		t.Fatalf("effectiveRoadmapScale not C1-smooth across knee %d: d-=%v d+=%v", RoadmapBudgetKnee, e400-e399, e401-e400)
	}
	prev := roadmapBudget(0)
	for e := int64(10); e <= 5000; e += 10 {
		cur := roadmapBudget(e)
		if cur.Lanes < prev.Lanes || cur.Points < prev.Points || cur.Branches < prev.Branches {
			t.Fatalf("budget decreased at evidence=%d: prev=%+v cur=%+v", e, prev, cur)
		}
		prev = cur
	}
}

func TestRoadmapBudgetWarningsRecommendCondensingNotDeleting(t *testing.T) {
	b := roadmapBudget(600) // sqrt regime: 13 lanes, 105 points, 4 branches
	lanes := make([]any, 14)
	points := make([]any, 110)
	for i := range points {
		points[i] = pyjson.NewObject("id", "p", "branch", int64(5))
	}
	warnings := b.warnings(pyjson.NewObject("lanes", lanes, "points", points))
	if len(warnings) != 3 {
		t.Fatalf("expected 3 warnings, got %v", warnings)
	}
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{"condense", "rather than deleting", "sqrt regime"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q: %s", want, joined)
		}
	}
}
