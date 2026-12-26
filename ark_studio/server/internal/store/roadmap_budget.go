// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"fmt"
	"math"

	"arkstudio/go/internal/compat/pyjson"
)

// RoadmapBudgetKnee is the evidence-unit count where the soft roadmap budget
// transitions C1-smoothly from linear growth (proportional to project scale)
// to square-root growth (condensing non-critical intermediate points rather
// than deleting nodes when the graph gets very large).
const RoadmapBudgetKnee int64 = 400

// RoadmapBudget is the suggested (soft) size of a project's roadmap (T-1005).
// For evidence <= RoadmapBudgetKnee it grows linearly with evidence so active
// growing projects do not prematurely prune turning points; past the knee it
// transitions continuously (same value and slope at E=400) to sqrt growth so
// very large graphs stay readable by condensing non-critical steps.
type RoadmapBudget struct {
	Evidence                int64
	Lanes, Points, Branches int
	ScaleMode               string // "linear" (evidence <= knee) or "sqrt" (evidence > knee)
}

func effectiveRoadmapScale(evidence int64) (float64, string) {
	if evidence <= 0 {
		return 0, "linear"
	}
	if evidence <= RoadmapBudgetKnee {
		return float64(evidence), "linear"
	}
	knee := float64(RoadmapBudgetKnee)
	return 2*math.Sqrt(knee*float64(evidence)) - knee, "sqrt"
}

func roadmapBudget(evidence int64) RoadmapBudget {
	eff, mode := effectiveRoadmapScale(evidence)
	clamp := func(v float64, lo, hi int) int {
		return min(max(int(math.Round(v)), lo), hi)
	}
	return RoadmapBudget{
		Evidence:  evidence,
		Lanes:     clamp(4+0.015*eff, 4, RoadmapMaxLanes),
		Points:    clamp(12+0.16*eff, 12, RoadmapMaxPoints),
		Branches:  clamp(2+0.004*eff, 2, RoadmapMaxBranches),
		ScaleMode: mode,
	}
}

func (b RoadmapBudget) limits() *pyjson.Object {
	mode := b.ScaleMode
	if mode == "" {
		if b.Evidence > RoadmapBudgetKnee {
			mode = "sqrt"
		} else {
			mode = "linear"
		}
	}
	return pyjson.NewObject("lanes", int64(b.Lanes), "points", int64(b.Points), "branches", int64(b.Branches),
		"evidence", b.Evidence, "soft", true, "scale_mode", mode, "knee", RoadmapBudgetKnee,
		"max", pyjson.NewObject("lanes", int64(RoadmapMaxLanes), "points", int64(RoadmapMaxPoints), "branches", int64(RoadmapMaxBranches)))
}

// warnings says where a (clean) roadmap is larger than the soft budget and
// advises condensing non-critical intermediate steps instead of deleting nodes.
func (b RoadmapBudget) warnings(doc *pyjson.Object) []string {
	lanes, _ := doc.Value("lanes").([]any)
	points, _ := doc.Value("points").([]any)
	var out []string
	if len(lanes) > b.Lanes {
		out = append(out, fmt.Sprintf("%d lanes; about %d suit this project's size: condense closely related lines instead of deleting them", len(lanes), b.Lanes))
	}
	if len(points) > b.Points {
		out = append(out, fmt.Sprintf("%d points; about %d suit this project's size (%s regime): condense consecutive non-critical intermediate points into summary milestones and keep from links intact rather than deleting nodes", len(points), b.Points, b.ScaleMode))
	}
	deepest := int64(0)
	for _, p := range points {
		if n, _ := p.(*pyjson.Object).Value("branch").(int64); n > deepest {
			deepest = n
		}
	}
	if deepest > int64(b.Branches) {
		out = append(out, fmt.Sprintf("side branch %d; up to %d suit this project's size: condense minor side tracks without dropping key forks or merges", deepest, b.Branches))
	}
	return out
}
