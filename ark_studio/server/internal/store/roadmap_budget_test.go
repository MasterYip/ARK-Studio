// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import "testing"

// The budget grows with the project (values measured on the production
// projects, 2026-12-18) and stays within the hard ceilings.
func TestRoadmapBudgetGrowsWithTheProject(t *testing.T) {
	for _, c := range []struct {
		evidence                int64
		lanes, points, branches int
	}{
		{0, 4, 12, 2},
		{97, 4, 20, 2},
		{351, 6, 37, 3},
		{726, 9, 54, 4},
		{878, 10, 59, 4},
		{10000, 33, 200, 6},
		{1000000, RoadmapMaxLanes, RoadmapMaxPoints, RoadmapMaxBranches},
	} {
		b := roadmapBudget(c.evidence)
		if b.Lanes != c.lanes || b.Points != c.points || b.Branches != c.branches {
			t.Errorf("evidence %d: got %d lanes, %d points, %d branches; want %d, %d, %d",
				c.evidence, b.Lanes, b.Points, b.Branches, c.lanes, c.points, c.branches)
		}
	}
}
