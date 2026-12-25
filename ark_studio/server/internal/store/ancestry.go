// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only (T-0760 / P0-2): bounded Goal Ancestry breadcrumb traversal.
//
// UnitAncestry walks upward from a unit along part_of (and topic_members /
// derived_from fallbacks) up to maxDepth hops with strict cycle detection,
// collects directly attached effective decisions (type='decision',
// status='done', archived=0), and renders a compact breadcrumb hard-capped at
// DefaultAncestryMaxChars (600) runes so session prompts and compaction
// reminders preserve strategic alignment without bloating context.

import (
	"context"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/sqlitedb"
)

const (
	// DefaultAncestryMaxDepth is the default maximum upward hop count.
	DefaultAncestryMaxDepth = 6
	// DefaultAncestryMaxChars is the hard rune ceiling on the formatted summary.
	DefaultAncestryMaxChars = 600
	// MaxAncestryDecisions caps how many effective decisions appear in the breadcrumb.
	MaxAncestryDecisions = 3
)

// AncestryNode is one step in the goal chain, ordered top ancestor -> current unit.
type AncestryNode struct {
	ID     int64  `json:"-"`
	UID    string `json:"uid"`
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status string `json:"status,omitempty"`
}

// AncestryDecision is an effective (status=done) decision linked to the ancestry chain.
type AncestryDecision struct {
	UID   string `json:"uid"`
	Title string `json:"title"`
}

// AncestryResult holds the structured ancestry chain and bounded summary string.
type AncestryResult struct {
	Project   string             `json:"project,omitempty"`
	Chain     []AncestryNode     `json:"chain"`
	Decisions []AncestryDecision `json:"decisions,omitempty"`
	Summary   string             `json:"summary"`
	Truncated bool               `json:"truncated,omitempty"`
}

func ancestryNodeFromRow(r sqlitedb.Row) AncestryNode {
	return AncestryNode{
		ID:     r.Int("id"),
		UID:    r.Str("uid"),
		Type:   r.Str("type"),
		Title:  strings.Join(strings.Fields(r.Str("title")), " "),
		Status: r.Str("status"),
	}
}

// UnitAncestry walks upward from ref (at most maxDepth hops, default 6),
// prevents cycles, gathers up to 3 effective (done) decisions attached to the
// unit or its ancestors, and returns a bounded summary (<= 600 runes).
func (s *Store) UnitAncestry(ctx context.Context, ref string, maxDepth int) (*AncestryResult, error) {
	if maxDepth <= 0 {
		maxDepth = DefaultAncestryMaxDepth
	}
	if maxDepth > 12 {
		maxDepth = 12
	}
	projectName := ""
	if s.Manifest != nil {
		if raw, ok := s.Manifest.Get("name").(string); ok {
			projectName = strings.TrimSpace(raw)
		}
	}

	var res AncestryResult
	res.Project = projectName
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		cur, err := unitRow(ctx, q, ref)
		if err != nil {
			return err
		}
		bottomUp := []AncestryNode{ancestryNodeFromRow(cur)}
		visited := map[int64]bool{cur.Int("id"): true}

		for hop := 0; hop < maxDepth; hop++ {
			curNode := bottomUp[len(bottomUp)-1]
			next, ok, err := nextAncestryParent(ctx, q, curNode, visited)
			if err != nil {
				return err
			}
			if !ok {
				break
			}
			visited[next.ID] = true
			bottomUp = append(bottomUp, next)
		}
		// Check whether an additional unvisited parent exists beyond maxDepth.
		if len(bottomUp) == maxDepth+1 {
			if _, more, err := nextAncestryParent(ctx, q, bottomUp[len(bottomUp)-1], visited); err == nil && more {
				res.Truncated = true
			}
		}

		// Reverse to top-down order: Root (TP-*) -> ... -> Current Task.
		chain := make([]AncestryNode, len(bottomUp))
		for i := range bottomUp {
			chain[i] = bottomUp[len(bottomUp)-1-i]
		}
		res.Chain = chain

		decisions, err := ancestryDecisions(ctx, q, bottomUp)
		if err != nil {
			return err
		}
		res.Decisions = decisions
		summary, clipped := formatAncestrySummary(res.Project, res.Chain, res.Decisions, DefaultAncestryMaxChars)
		res.Summary = summary
		if clipped {
			res.Truncated = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// nextAncestryParent selects the deterministic primary parent of cur:
//  1. outgoing part_of (preferring topic > task > milestone > question > claim)
//  2. enclosing topic via topic_members (when cur is not already a topic)
//  3. outgoing derived_from (when no part_of/topic parent exists)
func nextAncestryParent(ctx context.Context, q sqlitedb.Querier, cur AncestryNode, visited map[int64]bool) (AncestryNode, bool, error) {
	rows, err := sqlitedb.Query(ctx, q, `
		SELECT u.id, u.uid, u.type, u.title, u.status
		FROM unit_links l
		JOIN units u ON u.id = l.target_id
		WHERE l.source_id = ? AND l.relation = 'part_of' AND u.archived = 0
		ORDER BY
			CASE u.type
				WHEN 'topic' THEN 0
				WHEN 'task' THEN 1
				WHEN 'milestone' THEN 2
				WHEN 'question' THEN 3
				WHEN 'claim' THEN 4
				ELSE 5
			END,
			l.id ASC`, cur.ID)
	if err != nil {
		return AncestryNode{}, false, err
	}
	for _, r := range rows {
		if !visited[r.Int("id")] {
			return ancestryNodeFromRow(r), true, nil
		}
	}

	if cur.Type != "topic" {
		trows, err := sqlitedb.Query(ctx, q, `
			SELECT u.id, u.uid, u.type, u.title, u.status
			FROM topic_members tm
			JOIN units u ON u.id = tm.topic_id
			WHERE tm.unit_id = ? AND u.type = 'topic' AND u.archived = 0
			ORDER BY tm.topic_id ASC`, cur.ID)
		if err != nil {
			return AncestryNode{}, false, err
		}
		for _, r := range trows {
			if !visited[r.Int("id")] {
				return ancestryNodeFromRow(r), true, nil
			}
		}
	}

	drows, err := sqlitedb.Query(ctx, q, `
		SELECT u.id, u.uid, u.type, u.title, u.status
		FROM unit_links l
		JOIN units u ON u.id = l.target_id
		WHERE l.source_id = ? AND l.relation = 'derived_from' AND u.archived = 0
		ORDER BY
			CASE u.type
				WHEN 'topic' THEN 0
				WHEN 'task' THEN 1
				WHEN 'question' THEN 2
				WHEN 'claim' THEN 3
				ELSE 4
			END,
			l.id ASC`, cur.ID)
	if err != nil {
		return AncestryNode{}, false, err
	}
	for _, r := range drows {
		if !visited[r.Int("id")] {
			return ancestryNodeFromRow(r), true, nil
		}
	}
	return AncestryNode{}, false, nil
}

// ancestryDecisions collects up to MaxAncestryDecisions effective (status='done')
// decision units directly linked to the current unit or its ancestors, ordered
// nearest-first then most recently updated.
func ancestryDecisions(ctx context.Context, q sqlitedb.Querier, bottomUp []AncestryNode) ([]AncestryDecision, error) {
	if len(bottomUp) == 0 {
		return nil, nil
	}
	distByID := make(map[int64]int, len(bottomUp))
	idList := make([]any, len(bottomUp))
	for i, n := range bottomUp {
		distByID[n.ID] = i
		idList[i] = n.ID
	}
	currentID := bottomUp[0].ID

	// Decisions linked either as source -> ancestor (part_of/answers/supports/derived_from)
	// or ancestor -> decision (derived_from/part_of/supports/relates_to).
	qOut, err := groupRows(ctx, q, `
		SELECT l.source_id AS anchor_id, u.id, u.uid, u.title, u.updated_at
		FROM unit_links l
		JOIN units u ON u.id = l.target_id
		WHERE l.source_id IN ({marks}) AND u.type = 'decision' AND u.status = 'done' AND u.archived = 0
		ORDER BY u.updated_at DESC, u.id DESC`, idList)
	if err != nil {
		return nil, err
	}
	qIn, err := groupRows(ctx, q, `
		SELECT l.target_id AS anchor_id, u.id, u.uid, u.title, u.updated_at
		FROM unit_links l
		JOIN units u ON u.id = l.source_id
		WHERE l.target_id IN ({marks}) AND u.type = 'decision' AND u.status = 'done' AND u.archived = 0
		ORDER BY u.updated_at DESC, u.id DESC`, idList)
	if err != nil {
		return nil, err
	}

	type cand struct {
		uid       string
		title     string
		dist      int
		updatedAt string
		id        int64
	}
	best := map[string]cand{}
	consider := func(rows []sqlitedb.Row) {
		for _, r := range rows {
			id := r.Int("id")
			if id == currentID {
				continue
			}
			uid := r.Str("uid")
			d, ok := distByID[r.Int("anchor_id")]
			if !ok {
				d = len(bottomUp)
			}
			c := cand{
				uid:       uid,
				title:     strings.Join(strings.Fields(r.Str("title")), " "),
				dist:      d,
				updatedAt: r.Str("updated_at"),
				id:        id,
			}
			prev, exists := best[uid]
			if !exists || c.dist < prev.dist || (c.dist == prev.dist && (c.updatedAt > prev.updatedAt || (c.updatedAt == prev.updatedAt && c.id > prev.id))) {
				best[uid] = c
			}
		}
	}
	consider(qOut)
	consider(qIn)

	all := make([]cand, 0, len(best))
	for _, c := range best {
		all = append(all, c)
	}
	// Small slice (usually < 20): simple deterministic insertion sort.
	for i := 1; i < len(all); i++ {
		for j := i; j > 0; j-- {
			a, b := all[j], all[j-1]
			better := a.dist < b.dist ||
				(a.dist == b.dist && (a.updatedAt > b.updatedAt || (a.updatedAt == b.updatedAt && a.id > b.id)))
			if !better {
				break
			}
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	if len(all) > MaxAncestryDecisions {
		all = all[:MaxAncestryDecisions]
	}
	out := make([]AncestryDecision, len(all))
	for i, c := range all {
		out[i] = AncestryDecision{UID: c.uid, Title: c.title}
	}
	return out, nil
}

func clipRunes(s string, max int) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	if max <= 0 {
		return "", s != ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s, false
	}
	if max == 1 {
		return "…", true
	}
	return string(r[:max-1]) + "…", true
}

func formatAncestrySummary(project string, chain []AncestryNode, decisions []AncestryDecision, maxChars int) (string, bool) {
	if maxChars <= 0 {
		maxChars = DefaultAncestryMaxChars
	}
	render := func(nodeCap, decCap int, compactMiddle bool) (string, bool) {
		clipped := false
		parts := make([]string, 0, len(chain)+1)
		if p := strings.TrimSpace(project); p != "" {
			cp, c := clipRunes(p, 48)
			clipped = clipped || c
			parts = append(parts, cp)
		}
		for i, n := range chain {
			isEnd := i == 0 || i == len(chain)-1
			if compactMiddle && !isEnd {
				parts = append(parts, n.UID)
				if n.Title != "" {
					clipped = true
				}
				continue
			}
			label := n.UID
			if n.Title != "" && nodeCap > 0 {
				t, c := clipRunes(n.Title, nodeCap)
				clipped = clipped || c
				if t != "" {
					label += " " + t
				}
			}
			parts = append(parts, label)
		}
		s := strings.Join(parts, " > ")
		if len(decisions) > 0 {
			dparts := make([]string, 0, len(decisions))
			for _, d := range decisions {
				if decCap <= 0 || d.Title == "" {
					dparts = append(dparts, d.UID)
					if d.Title != "" {
						clipped = true
					}
					continue
				}
				t, c := clipRunes(d.Title, decCap)
				clipped = clipped || c
				dparts = append(dparts, d.UID+" "+t)
			}
			s += " | Decisions: " + strings.Join(dparts, "; ")
		}
		return s, clipped
	}

	profiles := []struct {
		nodeCap       int
		decCap        int
		compactMiddle bool
	}{
		{48, 40, false},
		{32, 28, false},
		{20, 18, false},
		{24, 16, true},
		{14, 0, true},
		{0, 0, true},
	}
	for _, prof := range profiles {
		s, clipped := render(prof.nodeCap, prof.decCap, prof.compactMiddle)
		if utf8.RuneCountInString(s) <= maxChars {
			return s, clipped
		}
	}
	s, _ := render(0, 0, true)
	s, _ = clipRunes(s, maxChars)
	return s, true
}
